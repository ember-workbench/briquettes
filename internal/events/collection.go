package events

import (
	"encoding/json"
	"time"
)

// ActivitySnapshot captures a provider observation of a pending activity at a particular time.
type ActivitySnapshot struct {
	ActivityID      string          `json:"activity_id"`
	ActivityType    string          `json:"activity_type"`
	State           string          `json:"state"`
	Attempt         int             `json:"attempt"`
	ObservedAt      time.Time       `json:"observed_at"`
	LastHeartbeatAt *time.Time      `json:"last_heartbeat_at,omitempty"`
	LastFailure     json.RawMessage `json:"last_failure,omitempty"`
}

// CollectionCheckpoint tracks provider pagination independently of transform
// progress. Records and the advanced checkpoint must commit together.
type CollectionCheckpoint struct {
	TemporalExecutionID, ExecutionID, Namespace, TemporalRunID string
	LastEventID                                                int64
	NextPage                                                   []byte
	Status                                                     string
	Diagnostic                                                 string
	PendingActivities                                          []ActivitySnapshot
}
