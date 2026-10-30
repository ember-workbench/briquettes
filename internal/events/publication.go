package events

import (
	"strconv"
	"time"
)

// BindPublication combines a transformed event with authoritative retained source metadata.
func BindPublication(record Record, event Event, generation, version, ordinal int, cursor int64, receivedAt time.Time) Event {
	derived := event.Correlation
	event.Correlation = record.Correlation
	if derived.StepID != "" {
		event.StepID = derived.StepID
	}
	if derived.Visit > 0 {
		event.Visit = derived.Visit
	}
	if derived.WorkerID != "" {
		event.WorkerID = derived.WorkerID
	}
	if derived.WorkerRevision != "" {
		event.WorkerRevision = derived.WorkerRevision
	}
	if record.AttemptID == "" {
		event.AttemptID = derived.AttemptID
	}
	event.Cursor = strconv.FormatInt(cursor, 10)
	event.ID = EventID(record.ID, ordinal)
	event.Generation = generation
	event.TransformVersion = version
	event.SourceRecordID = record.ID
	event.SourceSequence = record.Sequence
	event.Source = record.Source
	event.ReceivedAt = receivedAt
	if event.OccurredAt == nil {
		at := record.CapturedAt
		event.OccurredAt = &at
	}

	return event
}
