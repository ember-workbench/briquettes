package harness

import (
	"bytes"
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

type observedProcess struct {
	mu             sync.Mutex
	stdout, stderr bytes.Buffer
	exited         bool
	code           *int
	err            error
	captureErr     error
}

func (o *observedProcess) CaptureError(err error) {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.captureErr = err
}

func (o *observedProcess) Output(stream string, data []byte) {
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.exited {
		panic("output after process exit")
	}
	if stream == "stdout" {
		_, _ = o.stdout.Write(data)
	} else {
		_, _ = o.stderr.Write(data)
	}
}
func (o *observedProcess) ProcessExited(code *int, err error) {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.exited = true
	o.code = code
	o.err = err
}

func TestCodexObservationSeparatesStreamsAndRetainsFailedFinalAnswer(t *testing.T) {
	binary := script(t, `answer=''
json=''
while [ "$#" -gt 0 ]; do
 if [ "$1" = '--json' ]; then json=yes; fi
 if [ "$1" = '--output-last-message' ]; then shift; answer=$1; fi
 shift
done
test "$json" = yes
printf '%s\n' '{"type":"turn.started"}'
printf 'diagnostic\n' >&2
printf '%s' '{"summary":"partial"}' > "$answer"
exit 7
`)
	briquettes, err := New(Config{Backend: "codex", APIKey: "test", Command: binary})
	require.NoError(t, err)
	observed := &observedProcess{}
	response, err := briquettes.Run(context.Background(), Request{Repo: t.TempDir(), LogPath: filepath.Join(t.TempDir(), "log"), Prompt: "task", Observer: observed})
	var exit *exec.ExitError
	require.True(t, errors.As(err, &exit))
	require.Equal(t, 7, exit.ExitCode())
	require.Equal(t, `{"summary":"partial"}`, response)
	require.Equal(t, "{\"type\":\"turn.started\"}\n", observed.stdout.String())
	require.Equal(t, "diagnostic\n", observed.stderr.String())
	require.True(t, observed.exited)
	require.NotNil(t, observed.code)
	require.Equal(t, 7, *observed.code)
}

func TestMockObservationHasLifecycleAndProcessExit(t *testing.T) {
	briquettes, err := New(Config{Backend: "mock"})
	require.NoError(t, err)
	observed := &observedProcess{}
	_, err = briquettes.Run(context.Background(), Request{Repo: t.TempDir(), LogPath: filepath.Join(t.TempDir(), "log"), ResultContract: "report", Observer: observed})
	require.NoError(t, err)
	require.Contains(t, observed.stdout.String(), "thread.started")
	require.Contains(t, observed.stdout.String(), "agent_message")
	require.True(t, observed.exited)
	require.Equal(t, 0, *observed.code)
}

func TestObservedLogFailureDoesNotStopDrainingProcessOutput(t *testing.T) {
	file, err := os.Create(filepath.Join(t.TempDir(), "log"))
	require.NoError(t, err)
	require.NoError(t, file.Close())
	observer := &observedProcess{}
	writer := streamOutput{log: &observedLog{file: file, observer: observer}, stream: "stdout"}
	data := []byte("still drain and mirror this output")
	n, err := writer.Write(data)
	require.NoError(t, err)
	require.Equal(t, len(data), n)
	require.Equal(t, data, observer.stdout.Bytes())
	require.ErrorIs(t, observer.captureErr, os.ErrClosed)
}

type slowObservation struct{ observedProcess }

func (o *slowObservation) Output(stream string, data []byte) {
	time.Sleep(1500 * time.Millisecond)
	o.observedProcess.Output(stream, data)
}

func TestSlowCaptureDoesNotFailSuccessfulProcess(t *testing.T) {
	binary := script(t, `answer=''
while [ "$#" -gt 0 ]; do
 if [ "$1" = '--output-last-message' ]; then shift; answer=$1; fi
 shift
done
printf 'complete output'
printf '%s' '{"summary":"accepted"}' > "$answer"
`)
	briquettes, err := New(Config{Backend: "codex", APIKey: "test", Command: binary})
	require.NoError(t, err)
	observed := &slowObservation{}
	response, err := briquettes.Run(context.Background(), Request{Repo: t.TempDir(), LogPath: filepath.Join(t.TempDir(), "log"), Prompt: "task", Observer: observed})
	require.NoError(t, err)
	require.Equal(t, `{"summary":"accepted"}`, response)
	require.Equal(t, "complete output", observed.stdout.String())
	require.NoError(t, observed.err)
	require.NoError(t, observed.captureErr)
	require.Equal(t, 0, *observed.code)
}
