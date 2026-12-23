package service

import (
	"regexp"
	"strings"

	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
)

var (
	ErrLoginNameExists  = infraerrors.Conflict("LOGIN_NAME_EXISTS", "account name already exists")
	ErrInvalidLoginName = infraerrors.BadRequest("INVALID_LOGIN_NAME", "invalid account name")
	// Keep this in sync with the legacy name selection in migration 147 and the signup forms.
	loginNamePattern = regexp.MustCompile("^[A-Za-z0-9一-鿿][A-Za-z0-9一-鿿_.-]{0,99}$")
)

// NormalizeLoginName preserves the spelling for display. The database enforces
// case-insensitive uniqueness, independently of contact and profile changes.
func NormalizeLoginName(value string) (string, error) {
	name := strings.TrimSpace(value)
	if !loginNamePattern.MatchString(name) {
		return "", ErrInvalidLoginName
	}
	return name, nil
}
