package service

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"strings"
)

var ErrSupplySystemProxyFull = newSupplierNoAvailableSystemProxyError()

// SupplyAntigravityProxy is the supplier-selected route for one RT authorization.
// A system proxy ID is always assigned by the server.
type SupplyAntigravityProxy struct {
	AccountID   int64               `json:"account_id,omitempty"`
	ProxyMode   string              `json:"proxy_mode,omitempty"`
	CustomProxy *SupplierProxyInput `json:"custom_proxy,omitempty"`
}

// Only the encrypted grant holds this binding. Do not send proxy IDs or
// credentials back to the client in a grant response.
type antigravityProxyBinding struct {
	AccountID   int64
	Mode        string
	ProxyID     int64
	Fingerprint [32]byte
	Replacing   bool
}

func (s *SupplierService) startAntigravityProxy(ctx context.Context, userID int64, option SupplyAntigravityProxy, rt string) (*antigravityProxyBinding, *Proxy, error) {
	in := SupplierAccountInput{ProxyMode: option.ProxyMode, CustomProxy: option.CustomProxy}
	if option.AccountID < 0 {
		return nil, nil, ErrSupplierAccountDenied
	}
	if option.AccountID > 0 {
		_, current, err := s.getOwnedSupplierAccount(ctx, userID, option.AccountID)
		if err != nil {
			return nil, nil, err
		}
		if current.Platform != PlatformAntigravity || current.Type != AccountTypeOAuth ||
			(current.ApprovalStatus != AccountApprovalStatusReturned && current.ApprovalStatus != AccountApprovalStatusApproved) {
			return nil, nil, ErrSupplierAccountDenied
		}
		in.existingAccount = current
		if current.SupplierProxySummary() != nil {
			in.existingProxyID, in.existingProxy = current.ProxyID, current.Proxy
		}
	}
	if err := prepareSupplierProxy(ctx, &in, true); err != nil {
		return nil, nil, err
	}
	binding := &antigravityProxyBinding{Mode: in.ProxyMode, AccountID: option.AccountID}
	proxy := in.resolvedProxy
	if in.ProxyMode == SupplyProxyModeSystem {
		binding.Replacing = in.existingAccount != nil && !s.vault.sameAntigravityRefreshToken(in.existingAccount, rt)
		_, selected, err := s.resolveSupplierSystemProxy(ctx, PlatformAntigravity, in.existingAccount, nil, binding.Replacing)
		if err != nil {
			return nil, nil, err
		}
		if selected == nil {
			return nil, nil, ErrSupplySystemProxyFull
		}
		proxy = selected
	}
	if proxy == nil || !proxy.IsActive() {
		return nil, nil, errSupplyOAuthInactive
	}
	binding.ProxyID = proxy.ID
	binding.Fingerprint = sha256.Sum256([]byte(proxy.URL()))
	return binding, proxy, nil
}

// Revalidate the same route during both preflight and submission. A stale or
// full system proxy must not cause a silent change of IP after authorization.
func (s *SupplierService) prepareAntigravityProxy(ctx context.Context, in *SupplierAccountInput, binding *antigravityProxyBinding) error {
	var accountID int64
	if in.existingAccount != nil {
		accountID = in.existingAccount.ID
	}
	if binding == nil || binding.AccountID != accountID {
		return errSupplyOAuthExpired
	}
	if err := prepareSupplierProxy(ctx, in, true); err != nil {
		return err
	}
	if binding.Mode != in.ProxyMode {
		return errSupplyOAuthExpired
	}
	if in.ProxyMode == SupplyProxyModeSystem {
		pool := s.getSystemProxyPool()
		var current *int64
		if old := in.existingAccount; old != nil && !isSupplierOwnedProxy(old) {
			current = old.ProxyID
		}
		p, ok, err := pool.checkBinding(ctx, binding.ProxyID, PlatformAntigravity, current, binding.Replacing)
		if err != nil {
			return err
		}
		if !ok || p == nil {
			return ErrSupplySystemProxyFull
		}
		in.resolvedProxy = p
		in.replacingRT = binding.Replacing
	}
	p := in.resolvedProxy
	if p == nil || !p.IsActive() || binding.ProxyID != p.ID || binding.Fingerprint != sha256.Sum256([]byte(p.URL())) {
		return errSupplyOAuthExpired
	}
	return nil
}

// Compare the pre-rotation RT so a routine renewal keeps its existing slot,
// while a replacement consumes a new system proxy slot.
func (v *SupplyVault) sameAntigravityRefreshToken(a *Account, rt string) bool {
	if v == nil || v.Encryptor == nil || a.SupplierID == nil || !a.IsSupplyAntigravity() {
		return false
	}
	raw, err := v.Encryptor.Decrypt(a.GetCredential(sealedSupplyKey))
	if err != nil {
		return false
	}
	var bound supplyAuthorization
	return json.Unmarshal([]byte(raw), &bound) == nil && bound.SupplierID == *a.SupplierID && bound.Platform == PlatformAntigravity &&
		bound.OAuth != nil && bound.OAuth.OAuthType == "antigravity" && bound.OAuth.Refresh == rt
}

func (a *Account) antigravitySupplyProxyURL() (string, error) {
	if a.ProxyID == nil && a.Proxy == nil && a.Extra["supply_proxy_mode"] == nil {
		// Older imports were explicitly direct.
		return "", nil
	}
	if a.ProxyID == nil || a.Proxy == nil || !a.Proxy.IsActive() {
		return "", errSupplyOAuthInactive
	}
	// Only a verified preflight can use a new custom proxy before it is saved.
	newCustom := a.ID == 0 && a.supplyPreflight != nil && a.supplyPreflight.OAuthType == "antigravity" &&
		a.Extra["supply_proxy_mode"] == SupplyProxyModeCustom && *a.ProxyID == transientSupplierProxyID && a.Proxy.ID == 0
	if !newCustom && (*a.ProxyID <= 0 || a.Proxy.ID != *a.ProxyID) {
		return "", errSupplyOAuthInactive
	}
	if a.Extra["supply_proxy_mode"] == SupplyProxyModeCustom && a.ID != 0 &&
		(a.SupplierID == nil || !strings.HasPrefix(a.Proxy.Name, fmt.Sprintf("供号#%d · ", *a.SupplierID))) {
		return "", errSupplyOAuthInactive
	}
	return a.Proxy.URL(), nil
}
