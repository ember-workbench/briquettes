package briquettescli

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"strings"

	wire "github.com/ember-workbench/briquettes/pkg/factoryapi"
)

const (
	streamFrameLimit = 32 << 20
	outputFrameName  = "agent-output"
	stateFrameName   = "execution-state"
)

type streamFrame struct {
	Event string          `json:"event"`
	ID    string          `json:"id,omitempty"`
	Data  json.RawMessage `json:"data"`
}

func consumeSSE(reader io.Reader, out io.Writer, asJSON bool) (string, error) {
	scanner := bufio.NewScanner(reader)
	scanner.Buffer(make([]byte, 4096), streamFrameLimit)
	var event, id, cursor string
	var data strings.Builder
	publish := func() error {
		if data.Len() == 0 {
			event = ""
			id = ""
			return nil
		}
		payload := strings.TrimSuffix(data.String(), "\n")
		if !json.Valid([]byte(payload)) {
			return fmt.Errorf("stream contains invalid JSON data")
		}
		if event == outputFrameName && id != "" {
			if err := validateAPIParameter("execution stream", "cursor", id); err != nil {
				return fmt.Errorf("invalid output cursor")
			}
			cursor = id
		}
		if asJSON {
			if err := json.NewEncoder(out).Encode(streamFrame{Event: event, ID: id, Data: json.RawMessage(payload)}); err != nil {
				return err
			}
		} else if event == stateFrameName {
			var detail wire.ExecutionDetail
			if err := json.Unmarshal([]byte(payload), &detail); err != nil {
				return err
			}
			if _, err := fmt.Fprintf(out, "Execution %s: %s\n", safeText(detail.Execution.ExecutionID), safeText(detail.Execution.State)); err != nil {
				return err
			}
		} else {
			var record wire.Event
			if err := json.Unmarshal([]byte(payload), &record); err != nil {
				return err
			}
			if err := writeHumanEvent(out, id, record); err != nil {
				return err
			}
		}
		event = ""
		id = ""
		data.Reset()
		return nil
	}
	for scanner.Scan() {
		line := scanner.Text()
		if line == "" {
			if err := publish(); err != nil {
				return cursor, err
			}
			continue
		}
		if strings.HasPrefix(line, ":") {
			continue
		}
		field, value, _ := strings.Cut(line, ":")
		value = strings.TrimPrefix(value, " ")
		switch field {
		case "event":
			event = value
		case "id":
			id = value
		case "data":
			if data.Len()+len(value)+1 > streamFrameLimit {
				return cursor, fmt.Errorf("stream frame exceeds %d bytes", streamFrameLimit)
			}
			data.WriteString(value)
			data.WriteByte('\n')
		}
	}
	if err := scanner.Err(); err != nil {
		return cursor, err
	}
	return cursor, nil
}

func writeHumanEvent(out io.Writer, cursor string, event wire.Event) error {
	session := ""
	if event.SessionID != nil {
		session = " session=" + safeText(*event.SessionID)
	}
	if _, err := fmt.Fprintf(out, "[%s] %s %s%s\n", safeText(cursor), safeText(event.Source), safeText(event.Type), session); err != nil {
		return err
	}
	// Payloads retain all provider-independent fields, displayed as readable text
	// rather than maintaining a second interpretation of every event type.
	if len(event.Payload) > 0 {
		return writeOutput(out, event.Payload, false)
	}
	return nil
}
