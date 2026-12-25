//go:build unit

package repository

import (
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/stretchr/testify/require"
)

func TestAccountShouldClearProxy(t *testing.T) {
	require.True(t, accountShouldClearProxy(service.StatusDisabled, service.AccountApprovalStatusApproved))
	require.True(t, accountShouldClearProxy(service.StatusActive, service.AccountApprovalStatusReturned))
	require.True(t, accountShouldClearProxy(service.StatusActive, service.AccountApprovalStatusRejected))

	// Active, error, pending, or approved accounts keep their proxy binding.
	require.False(t, accountShouldClearProxy(service.StatusActive, service.AccountApprovalStatusApproved))
	require.False(t, accountShouldClearProxy(service.StatusError, service.AccountApprovalStatusApproved))
	require.False(t, accountShouldClearProxy(service.StatusActive, service.AccountApprovalStatusPending))
}
