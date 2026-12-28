//go:build unit

package service

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestDeploymentPreservesLiveSlots(t *testing.T) {
	for _, slot := range []string{"", "8080", "8081"} {
		t.Run("slot_"+slot, func(t *testing.T) {
			t.Setenv("STARPOOL_DEPLOY_SLOT", slot)
			cache := &trackingConcurrencyCache{}
			ProvideConcurrencyService(cache, nil, nil)
			if slot == "" {
				require.Equal(t, RequestIDPrefix(), cache.cleanupPrefix)
			} else {
				require.Empty(t, cache.cleanupPrefix)
			}
		})
	}
}

func TestDeploymentScheduledJobsFollowActiveSlot(t *testing.T) {
	path := filepath.Join(t.TempDir(), "active")
	require.True(t, ownsScheduledJobs("", path))
	require.False(t, ownsScheduledJobs("8081", path))
	for _, active := range []string{"8080", "8081", "8080"} {
		require.NoError(t, os.WriteFile(path, []byte(active+"\n"), 0600))
		for _, slot := range []string{"8080", "8081"} {
			require.Equal(t, slot == active, ownsScheduledJobs(slot, path))
		}
	}
}
