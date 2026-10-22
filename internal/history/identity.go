package history

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"strconv"
)

const (
	executionIdentityVersion       = "execution-v1"
	attemptIdentityVersion         = "attempt-v1"
	schedulerRecordIdentityVersion = "scheduler-record-v1"
	sessionRecordIdentityVersion   = "session-record-v1"
	eventIdentityVersion           = "event-v1"
)

func identity(parts ...string) string {
	encoded, _ := json.Marshal(parts) // A string slice always has a JSON representation.
	sum := sha256.Sum256(encoded)
	return hex.EncodeToString(sum[:])
}

func ExecutionID(namespace, jobID, runID string) string {
	return identity(executionIdentityVersion, namespace, jobID, runID)
}

func AttemptID(namespace, jobID, runID, activityID string, attempt int) string {
	return identity(attemptIdentityVersion, namespace, jobID, runID, activityID, strconv.Itoa(attempt))
}

func SchedulerRecordID(namespace, jobID, runID string, eventID int64) string {
	return identity(schedulerRecordIdentityVersion, namespace, jobID, runID, strconv.FormatInt(eventID, 10))
}

func SessionRecordID(sessionID string, sequence int64) string {
	return identity(sessionRecordIdentityVersion, sessionID, strconv.FormatInt(sequence, 10))
}

func EventID(recordID string, ordinal int) string {
	return identity(eventIdentityVersion, recordID, strconv.Itoa(ordinal))
}
