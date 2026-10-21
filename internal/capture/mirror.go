package capture

import (
	"encoding/json"
	"fmt"
	"io"
	"sync"
	"time"

	"github.com/ember-workbench/briquettes/internal/history"
)

const (
	RawChunkSize  = 16 << 10
	mirrorLevel   = "INFO"
	mirrorMessage = "agent session capture"
	mirrorService = "worker"
)

// Mirror writes complete JSON lines to the corresponding container stream. Its
// byte fields are base64, preserving binary data and split UTF-8 without loss.
type Mirror struct {
	mu             sync.Mutex
	stdout, stderr io.Writer
}

func NewMirror(stdout, stderr io.Writer) *Mirror { return &Mirror{stdout: stdout, stderr: stderr} }

type mirrorEntry struct {
	history.Correlation
	Time         time.Time `json:"time"`
	Level        string    `json:"level"`
	Message      string    `json:"msg"`
	Service      string    `json:"service"`
	RecordID     string    `json:"record_id"`
	Source       string    `json:"source"`
	Format       string    `json:"format"`
	Sequence     int64     `json:"sequence"`
	Stream       string    `json:"stream,omitempty"`
	Encoding     string    `json:"encoding"`
	Part         int       `json:"part"`
	Data         []byte    `json:"data,omitempty"`
	OriginOffset *int64    `json:"origin_offset,omitempty"`
	Size         int64     `json:"size"`
}

func (m *Mirror) emit(entry mirrorEntry) error {
	writer := m.stdout
	if entry.Stream == history.StreamStderr {
		writer = m.stderr
	}
	data, err := json.Marshal(entry)
	if err != nil {
		return err
	}
	data = append(data, '\n')
	m.mu.Lock()
	defer m.mu.Unlock()
	n, err := writer.Write(data)
	if err == nil && n != len(data) {
		err = io.ErrShortWrite
	}
	return err
}

func entryFor(record history.Record) mirrorEntry {
	return mirrorEntry{
		Correlation: record.Correlation,
		Time:        record.CapturedAt,
		Level:       mirrorLevel,
		Message:     mirrorMessage,
		Service:     mirrorService,
		RecordID:    record.ID,
		Source:      record.Source,
		Format:      record.Format,
		Sequence:    record.Sequence,
		Stream:      record.Stream,
		Encoding:    history.EncodingBase64,
		Size:        record.Body.Size,
	}
}

func (m *Mirror) Contents(record history.Record, reader io.Reader) error {
	buffer := make([]byte, RawChunkSize)
	part := 0
	for {
		n, err := reader.Read(buffer)
		if n > 0 {
			entry := entryFor(record)
			entry.Part = part
			entry.Data = buffer[:n]
			if writeErr := m.emit(entry); writeErr != nil {
				return fmt.Errorf("mirror captured content: %w", writeErr)
			}
			part++
		}
		if err == io.EOF {
			break
		}
		if err != nil {
			return err
		}
	}
	if part == 0 {
		return m.emit(entryFor(record))
	}
	return nil
}

// Reference links a semantic record to already-mirrored stdout bytes. The API
// retains the semantic original too; the container does not repeat its contents.
func (m *Mirror) Reference(record history.Record, offset int64) error {
	entry := entryFor(record)
	entry.OriginOffset = &offset
	return m.emit(entry)
}
