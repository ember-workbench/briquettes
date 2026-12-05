package workitems

const (
	// CleanupPending means closure is awaiting sandbox cleanup.
	CleanupPending = "pending"
	// CleanupDeleted means the provider confirmed deletion or absence.
	CleanupDeleted = "deleted"
	// CleanupUnconfirmed means cleanup could not be established; expiry still applies.
	CleanupUnconfirmed = "unconfirmed"
)

// SandboxCleanup retains cleanup independently of preparation and item outcome.
// Error is a bounded public explanation; provider identities remain private.
type SandboxCleanup struct {
	Status string `json:"status"`
	Error  string `json:"error,omitempty"`
}
