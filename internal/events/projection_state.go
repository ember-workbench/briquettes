package events

// ApplicationExecutionState maps an observed Temporal state to its application lifecycle state.
// A continued Temporal instance leaves its application execution running.
func ApplicationExecutionState(state string) string {
	if state == StateContinued {
		return StateRunning
	}
	return state
}
