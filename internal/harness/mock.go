package harness

import (
	"bytes"
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"

	"github.com/google/uuid"
)

//go:embed fixtures/mock-session.jsonl
var mockSessionOutput []byte

func runObservedMock(ctx context.Context, request Request, respond func(Request) (string, error)) (string, error) {
	transcript := mockSessionOutput
	if request.NativeSession != nil || request.ResumeID != "" {
		id := request.ResumeID
		if id == "" {
			id = uuid.NewString()
		}
		dir := filepath.Join(request.SessionDir, mockHistoryDirectory)
		if err := os.MkdirAll(dir, 0700); err != nil {
			return "", err
		}
		file, err := os.OpenFile(filepath.Join(dir, id+nativeHistoryExtension), os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0600)
		if err != nil {
			return "", err
		}
		defer func(close func() error) { _ = close() }(file.Close) // Best-effort cleanup.
		header, err := json.Marshal(map[string]string{"type": nativeThreadStarted, "thread_id": id})
		if err != nil {
			return "", err
		}
		header = append(header, '\n')
		if _, err := file.Write(header); err != nil {
			return "", err
		}
		if err := file.Sync(); err != nil {
			return "", err
		}
		_, _ = (streamOutput{destination: request.Stdout, observer: request.Observer, stream: streamStdout}).Write(header)
		if err := context.Cause(ctx); err != nil {
			return "", err
		}
		_, transcript, _ = bytes.Cut(mockSessionOutput, []byte{'\n'})
	}
	response, err := respond(request)
	_, writeErr := (streamOutput{destination: request.Stdout, observer: request.Observer, stream: streamStdout}).Write(transcript)
	err = errors.Join(err, writeErr)
	if request.Observer != nil {
		code := 0
		if err != nil {
			code = 1
		}
		request.Observer.ProcessExited(&code, err)
	}
	return response, err
}
