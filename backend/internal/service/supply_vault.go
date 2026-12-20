package service

import (
	"encoding/json"
	"slices"
	"time"

	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
)

// SupplyVault uses a separate key from other application secrets. Only sealed
// credentials travel through the account repositories and the scheduler.
type SupplyVault struct {
	Encryptor SecretEncryptor
}

const sealedSupplyKey = "supply_authorization_v1"

type supplyAuthorization struct {
	SupplierID int64
	Platform   string
	BaseURL    string
	Models     []string
	ExpiresAt  int64
	Key        string
}

func (a *Account) supplyScope() supplyAuthorization {
	scope := supplyAuthorization{Platform: a.Platform, Models: a.SupportedModels}
	scope.BaseURL, _ = a.Credentials["base_url"].(string)
	if a.SupplierID != nil {
		scope.SupplierID = *a.SupplierID
	}
	if a.ExpiresAt != nil {
		scope.ExpiresAt = a.ExpiresAt.Unix()
	}
	return scope
}

func (v *SupplyVault) protect(a *Account) error {
	if v == nil || v.Encryptor == nil {
		return infraerrors.ServiceUnavailable("SUPPLY_VAULT_UNAVAILABLE", "请管理员先配置持久化加密密钥")
	}
	scope := a.supplyScope()
	scope.Key, _ = a.Credentials["api_key"].(string)
	if a.OwnerType != AccountOwnerTypeSupplier || a.Type != AccountTypeAPIKey || scope.SupplierID < 1 || scope.Key == "" || scope.BaseURL == "" || len(scope.Models) == 0 {
		return ErrSupplierAccountInvalid
	}
	data, err := json.Marshal(scope)
	if err != nil {
		return err
	}
	sealed, err := v.Encryptor.Encrypt(string(data))
	if err != nil {
		return err
	}
	a.Credentials = map[string]any{"base_url": scope.BaseURL, sealedSupplyKey: sealed}
	a.AttachSupplyVault(v)
	return nil
}

// AttachSupplyVault restores the runtime-only dependency after DB/cache reads.
// The private field and the open key are never part of a serialized account.
func (a *Account) AttachSupplyVault(v *SupplyVault) {
	if a != nil && a.OwnerType == AccountOwnerTypeSupplier {
		a.supplyVault = v
	}
}

func (a *Account) openSupplyKey(sealed string) string {
	if a.supplyVault == nil || a.supplyVault.Encryptor == nil || a.OwnerType != AccountOwnerTypeSupplier || a.Type != AccountTypeAPIKey {
		return ""
	}
	if a.ApprovalStatus != AccountApprovalStatusApproved || (a.ExpiresAt != nil && !a.ExpiresAt.After(time.Now())) {
		return ""
	}
	data, err := a.supplyVault.Encryptor.Decrypt(sealed)
	if err != nil {
		return ""
	}
	var bound supplyAuthorization
	if json.Unmarshal([]byte(data), &bound) != nil {
		return ""
	}
	scope := a.supplyScope()
	if bound.SupplierID != scope.SupplierID || bound.BaseURL != scope.BaseURL || bound.Platform != scope.Platform ||
		bound.ExpiresAt != scope.ExpiresAt || !slices.Equal(bound.Models, scope.Models) {
		return ""
	}
	return bound.Key
}
