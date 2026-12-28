package service

import (
	"os"
	"strings"
)

// Only the StarPool blue/green deployment sets this variable. Both slots
// serve requests during a handoff, but only one should start scheduled work.
func deploymentSlot() string {
	return os.Getenv("STARPOOL_DEPLOY_SLOT")
}

func runsScheduledJobs() bool {
	return ownsScheduledJobs(deploymentSlot(), "/app/rollout/active")
}

func ownsScheduledJobs(slot, marker string) bool {
	if slot == "" {
		return true
	}
	active, err := os.ReadFile(marker)
	return err == nil && strings.TrimSpace(string(active)) == slot
}
