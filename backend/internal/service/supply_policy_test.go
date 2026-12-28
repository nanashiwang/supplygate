//go:build unit

package service

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

type workspaceRepo struct {
	supplierProfileRepoStub
	creates int
}

func (r *workspaceRepo) CreateWorkspaceIfMissing(_ context.Context, id int64) error {
	r.creates++
	r.existing = &SupplierProfile{ID: 99, UserID: id, Status: SupplierStatusApproved, AccountSubmissionEnabled: true}
	return nil
}

func TestWorkspaceStartsWithoutApplicationAndPreservesRestrictions(t *testing.T) {
	r := &workspaceRepo{}
	svc := NewSupplierService(r, nil, nil, nil, nil, nil)
	profile, enabled, err := svc.EnsureSupplyWorkspace(context.Background(), 8)
	require.NoError(t, err)
	require.True(t, enabled)
	require.Equal(t, int64(8), profile.UserID)
	r.existing.Status = SupplierStatusRejected
	for range 2 {
		profile, enabled, err = svc.EnsureSupplyWorkspace(context.Background(), 8)
		require.NoError(t, err)
		require.False(t, enabled)
		require.Equal(t, SupplierStatusRejected, profile.Status)
	}
	require.Equal(t, 1, r.creates)
}

func grantForTest() SupplierAccountInput {
	return SupplierAccountInput{
		Name: "Test service", Platform: PlatformOpenAI, Type: AccountTypeAPIKey,
		ConnectionKind: "api", Authorized: true, SupportedModels: []string{"gpt-4.1-mini"},
		Credentials: map[string]any{"api_key": "test-only-credential", "base_url": "https://api.openai.com/v1"},
	}
}

func TestSupplyPreflightIgnoresLegacyConcurrency(t *testing.T) {
	for _, legacy := range []string{`{}`, `{"concurrency":0}`, `{"concurrency":1}`, `{"concurrency":9999}`, `{"concurrency":"old"}`} {
		in := SupplierAccountPretestInput{SupplierAccountInput: grantForTest()}
		require.NoError(t, json.Unmarshal([]byte(legacy), &in))
		require.NoError(t, prepareSupplyConnection(&in.SupplierAccountInput))
		a := supplierInputToTransientAccount(in.SupplierAccountInput, 42)
		require.Equal(t, 10000, a.Concurrency, "upstream capacity must remain operator-controlled")
	}
}

func TestSupplyAuthorizationValidation(t *testing.T) {
	t.Setenv("SUPPLYGATE_API_ENDPOINTS", "openai=https://api.example.test,gemini=http://example.test,anthropic=https://user@private.example.test,openai=https://localhost")
	require.Len(t, SupplyEndpoints(), 6)
	data := grantForTest()
	data.Credentials["base_url"] = "https://api.example.test/v1"
	data.Extra = map[string]any{"unapproved": true}
	require.NoError(t, prepareSupplyConnection(&data))
	require.NotContains(t, data.Extra, "unapproved")
	require.Equal(t, "api", data.Extra["supply_kind"])
	for _, alter := range []func(*SupplierAccountInput){
		func(i *SupplierAccountInput) { i.Authorized = false },
		func(i *SupplierAccountInput) { i.Type = AccountTypeOAuth },
		func(i *SupplierAccountInput) { i.Credentials["cookie"] = "unused" },
		func(i *SupplierAccountInput) { i.Credentials["base_url"] = "https://other.example.test/v1" },
		func(i *SupplierAccountInput) {
			i.Credentials["base_url"] = "https://api.example.test/v1"
			i.ConnectionKind = "service_account"
		},
		func(i *SupplierAccountInput) { i.SupportedModels = []string{"*"} },
		func(i *SupplierAccountInput) { expired := time.Now().Unix() - 10; i.ExpiresAt = &expired },
	} {
		raw := grantForTest()
		alter(&raw)
		require.Error(t, prepareSupplyConnection(&raw))
	}
}

type testGrantCodec struct{}

func (testGrantCodec) Encrypt(v string) (string, error) {
	return base64.StdEncoding.EncodeToString([]byte(v)), nil
}
func (testGrantCodec) Decrypt(v string) (string, error) {
	raw, err := base64.StdEncoding.DecodeString(v)
	return string(raw), err
}

func TestSealedGrantOnlyOpensForAuthorizedScope(t *testing.T) {
	input := grantForTest()
	a := supplierInputToTransientAccount(input, 42)
	a.SupportedModels = input.SupportedModels
	vault := &SupplyVault{Encryptor: testGrantCodec{}}
	require.Error(t, (&SupplyVault{}).protect(a))
	require.NoError(t, vault.protect(a))
	require.NotContains(t, a.Credentials, "api_key")
	require.Empty(t, a.GetCredential("api_key"), "pending authorization")
	a.ApprovalStatus = AccountApprovalStatusApproved
	payload, err := json.Marshal(a)
	require.NoError(t, err)
	require.NotContains(t, string(payload), "test-only-credential")
	var restored Account
	require.NoError(t, json.Unmarshal(payload, &restored))
	require.Empty(t, restored.GetCredential("api_key"))
	restored.AttachSupplyVault(vault)
	require.Equal(t, "test-only-credential", restored.GetCredential("api_key"))
	for _, change := range []func(*Account){
		func(acc *Account) { acc.Credentials["base_url"] = "https://other.example.test" },
		func(acc *Account) { id := int64(8); acc.SupplierID = &id },
		func(acc *Account) { acc.Platform = PlatformGemini },
		func(acc *Account) { acc.ApprovalStatus = AccountApprovalStatusReturned },
		func(acc *Account) { acc.SupportedModels = []string{"other"} },
		func(acc *Account) { expiry := time.Now(); acc.ExpiresAt = &expiry },
	} {
		var other Account
		require.NoError(t, json.Unmarshal(payload, &other))
		other.AttachSupplyVault(vault)
		change(&other)
		require.Empty(t, other.GetCredential("api_key"))
	}
}

type ownedSupplyRepo struct {
	supplierApprovalAccountRepo
	withdrawn int64
}

func (r *ownedSupplyRepo) WithdrawSupply(_ context.Context, id, owner int64) error {
	if owner != *r.account.SupplierID {
		return ErrSupplierAccountDenied
	}
	r.withdrawn = id
	return nil
}

func TestOnlyOwnerCanWithdrawEvenAfterSubmissionSuspended(t *testing.T) {
	repo := &ownedSupplyRepo{supplierApprovalAccountRepo: supplierApprovalAccountRepo{account: supplierApprovalAccount(PlatformOpenAI)}}
	users := &supplierProfileRepoStub{existing: &SupplierProfile{ID: 100, UserID: 2, Status: SupplierStatusRejected}}
	svc := NewSupplierService(users, repo, nil, nil, nil, nil)
	require.ErrorIs(t, svc.WithdrawAccount(context.Background(), 2, 7), ErrSupplierAccountDenied)
	require.Zero(t, repo.withdrawn)
	users.existing.ID = 99
	require.NoError(t, svc.WithdrawAccount(context.Background(), 2, 7))
	require.Equal(t, int64(7), repo.withdrawn)
}

func TestBindableSupplyGroupRequiresApprovedCapacityAndOperator(t *testing.T) {
	id := int64(9)
	group := &Group{ID: 17, Status: StatusActive, SubscriptionType: SubscriptionTypeSubscription, SupplierProfileID: &id}
	admin := &User{Role: RoleAdmin}
	require.False(t, bindableSupplyGroup(admin, group))
	group.ActiveAccountCount = 1
	require.True(t, bindableSupplyGroup(admin, group))
	require.False(t, bindableSupplyGroup(&User{Role: RoleUser}, group))
	account := supplierApprovalAccount(PlatformOpenAI)
	account.Schedulable = true
	require.False(t, account.IsSchedulable())
	account.ApprovalStatus = AccountApprovalStatusApproved
	require.True(t, account.IsSchedulable())
}
