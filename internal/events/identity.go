package events

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"strconv"
)

const (
	executionIdentityVersion      = "execution-v1"
	attemptIdentityVersion        = "attempt-v1"
	temporalRecordIdentityVersion = "scheduler-record-v1"
	sessionRecordIdentityVersion  = "session-record-v1"
	eventIdentityVersion          = "event-v1"
)

func identity(parts ...string) string {
	encoded, _ := json.Marshal(parts) // A string slice always has a JSON representation.
	sum := sha256.Sum256(encoded)
	return hex.EncodeToString(sum[:])
}

// TemporalExecutionID hashes namespace, application execution and raw Temporal Run ID into a correlation ID.
func TemporalExecutionID(namespace, executionID, temporalRunID string) string {
	return identity(executionIdentityVersion, namespace, executionID, temporalRunID)
}

// AttemptID identifies one Temporal activity attempt within an application execution.
func AttemptID(namespace, executionID, temporalRunID, activityID string, attempt int) string {
	return identity(attemptIdentityVersion, namespace, executionID, temporalRunID, activityID, strconv.Itoa(attempt))
}

// TemporalRecordID identifies one original Temporal history event without using its publication cursor.
func TemporalRecordID(namespace, executionID, temporalRunID string, eventID int64) string {
	return identity(temporalRecordIdentityVersion, namespace, executionID, temporalRunID, strconv.FormatInt(eventID, 10))
}

// SessionRecordID identifies one original record at a session-local sequence.
func SessionRecordID(sessionID string, sequence int64) string {
	return identity(sessionRecordIdentityVersion, sessionID, strconv.FormatInt(sequence, 10))
}

// EventID identifies one normalized event by its original record and event ordinal.
func EventID(recordID string, ordinal int) string {
	return identity(eventIdentityVersion, recordID, strconv.Itoa(ordinal))
}
