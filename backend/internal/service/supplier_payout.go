package service

import (
	"context"
	"encoding/json"
	"errors"
	"net/mail"
	"strings"
	"unicode"
	"unicode/utf8"

	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
)

// This is an instruction for an offline payment. It never authorizes a
// transfer. Only a receiving email is needed, not a bank or login credential.
type SupplierPayout struct {
	Method    string `json:"method"`
	Recipient string `json:"recipient"`
	Email     string `json:"email"`
}

type sealedPayout struct {
	StatementID int64
	SupplierID  int64
	Details     SupplierPayout
}

var errPayoutUnavailable = infraerrors.ServiceUnavailable("SUPPLIER_PAYOUT_UNAVAILABLE", "暂时无法读取或保存收款信息，请联系管理员")

func (s *SupplierService) RequestPayout(ctx context.Context, userID, id int64, in SupplierPayout) error {
	profile, err := s.supplierRepo.GetProfileByUserID(ctx, userID)
	if err != nil {
		return err
	}
	in.Recipient = strings.TrimSpace(in.Recipient)
	in.Email = strings.TrimSpace(in.Email)
	address, err := mail.ParseAddress(in.Email)
	if id <= 0 || err != nil || address.Address != in.Email || len(in.Email) > 254 ||
		(in.Method != "paypal" && in.Method != "wise" && in.Method != "contact") ||
		in.Recipient == "" || utf8.RuneCountInString(in.Recipient) > 80 || strings.IndexFunc(in.Recipient, unicode.IsControl) >= 0 {
		return infraerrors.BadRequest("SUPPLIER_PAYOUT_INVALID", "请核对收款方式、收款人和邮箱")
	}
	if s.vault == nil || s.vault.Encryptor == nil {
		return errPayoutUnavailable
	}
	raw, err := json.Marshal(sealedPayout{id, profile.ID, in})
	if err != nil {
		return errPayoutUnavailable
	}
	encrypted, err := s.vault.Encryptor.Encrypt(string(raw))
	if err != nil || encrypted == "" {
		return errPayoutUnavailable
	}
	return s.supplierRepo.RequestSupplierPayout(ctx, id, profile.ID, encrypted)
}

// Admin-only endpoint, never included in a list, payment note or audit log.
func (s *SupplierService) GetPayout(ctx context.Context, id int64) (*SupplierPayout, error) {
	supplierID, sealed, err := s.supplierRepo.GetSupplierPayout(ctx, id)
	if errors.Is(err, ErrSupplierSettlementNotFound) {
		return nil, err
	}
	if err != nil || s.vault == nil || s.vault.Encryptor == nil {
		return nil, errPayoutUnavailable
	}
	raw, err := s.vault.Encryptor.Decrypt(sealed)
	var p sealedPayout
	if err != nil || json.Unmarshal([]byte(raw), &p) != nil || p.StatementID != id || p.SupplierID != supplierID {
		return nil, errPayoutUnavailable
	}
	return &p.Details, nil
}

func (s *SupplierService) AcknowledgePayout(ctx context.Context, userID, id int64) error {
	profile, err := s.supplierRepo.GetProfileByUserID(ctx, userID)
	if err != nil {
		return err
	}
	return s.supplierRepo.AcknowledgeSupplierPayout(ctx, id, profile.ID)
}
