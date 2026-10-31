package harness

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/ember-workbench/briquettes/internal/agent/sessions"
)

const (
	nativeIdentityLineLimit = 64 * 1024
	nativeHistoryExtension  = ".jsonl"
	codexHistoryDirectory   = codexConfigDirectory + "/sessions"
	claudeHistoryDirectory  = claudeConfigDirectory + "/projects"
	mockHistoryDirectory    = ".mock/sessions"
	nativeThreadStarted     = "thread.started"
	nativeSystemType        = "system"
	nativeSystemInit        = "init"
)

type nativeIdentityOutput struct {
	backend, expected, id string
	record                func(string) error
	cancel                func(error)
	line                  []byte
	err                   error
}

func (w *nativeIdentityOutput) Write(data []byte) (int, error) {
	size := len(data)
	for len(data) > 0 && w.id == "" && w.err == nil {
		end := bytes.IndexByte(data, '\n')
		part := data
		if end >= 0 {
			part = data[:end]
		}
		if len(w.line)+len(part) > nativeIdentityLineLimit {
			w.fail(fmt.Errorf("native identity record exceeds size limit"))
			break
		}
		w.line = append(w.line, part...)
		if end < 0 {
			break
		}
		w.consumeLine()
		data = data[end+1:]
	}
	return size, nil
}

func (w *nativeIdentityOutput) consumeLine() {
	var event struct {
		Type      string `json:"type"`
		Subtype   string `json:"subtype"`
		ThreadID  string `json:"thread_id"`
		SessionID string `json:"session_id"`
	}
	err := json.Unmarshal(w.line, &event)
	w.line = w.line[:0]
	if err != nil {
		return
	}
	id := ""
	if w.backend == BackendClaude {
		if event.Type == nativeSystemType && event.Subtype == nativeSystemInit {
			id = event.SessionID
		}
	} else if event.Type == nativeThreadStarted {
		id = event.ThreadID
	}
	if id == "" {
		return
	}
	if err := sessions.ValidateNativeID(id); err != nil {
		w.fail(err)
		return
	}
	if w.expected != "" && id != w.expected {
		w.fail(fmt.Errorf("native agent resumed a different conversation"))
		return
	}
	if w.record != nil {
		if err := w.record(id); err != nil {
			w.fail(fmt.Errorf("persist native conversation identity: %w", err))
			return
		}
	}
	w.id = id
}

func (w *nativeIdentityOutput) fail(err error) {
	w.err = err
	if w.cancel != nil {
		w.cancel(err)
	}
}

// validateNativeHistory checks only the recorded ID inside the supplied home.
// Missing or ambiguous native state cannot become latest-session discovery.
func validateNativeHistory(ctx context.Context, home, backend, id string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := sessions.ValidateNativeID(id); err != nil {
		return err
	}
	directory := codexHistoryDirectory
	if backend == BackendClaude {
		directory = claudeHistoryDirectory
	} else if backend == BackendMock {
		directory = mockHistoryDirectory
	}
	root := filepath.Join(home, directory)
	info, err := os.Lstat(root)
	if err != nil || !info.IsDir() {
		return fmt.Errorf("recorded native history is unavailable")
	}
	matches := 0
	err = filepath.WalkDir(root, func(path string, entry fs.DirEntry, walkErr error) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		if walkErr != nil {
			return walkErr
		}
		name := entry.Name()
		matchesID := name == id+nativeHistoryExtension
		if backend == BackendCodex {
			matchesID = strings.HasSuffix(name, "-"+id+nativeHistoryExtension)
		}
		if !matchesID {
			return nil
		}
		info, err := entry.Info()
		if err != nil {
			return err
		}
		if !info.Mode().IsRegular() || info.Size() == 0 {
			return fmt.Errorf("recorded native history is not a nonempty regular file")
		}
		matches++
		return nil
	})
	if err != nil {
		return fmt.Errorf("validate native history: %w", err)
	}
	if matches != 1 {
		return fmt.Errorf("recorded native history is missing or ambiguous")
	}
	return nil
}
