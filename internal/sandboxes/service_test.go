package sandboxes

import (
	"context"
	"encoding/base64"
	"io"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/ember-workbench/briquettes/internal/workitems"
)

type testResolver struct {
	binding Binding
	err     error
}

func (r testResolver) ResolveExpertSandbox(context.Context, workitems.Attribution) (Binding, error) {
	return r.binding, r.err
}

type testRuntime struct {
	Runtime
	start    StartRequest
	id, path string
	writes   []byte
	calls    int
	expires  time.Time
}

func (r *testRuntime) Get(context.Context, string) (RuntimeSandbox, error) {
	r.calls++
	return RuntimeSandbox{State: "ready", ExpiresAt: r.expires}, nil
}
func (r *testRuntime) StartProcess(_ context.Context, id string, q StartRequest) (Process, error) {
	r.calls++
	r.id = id
	r.start = q
	return Process{ID: "same", State: "running"}, nil
}
func (r *testRuntime) ReadFile(_ context.Context, id, path string, out io.Writer) error {
	r.id = id
	r.path = path
	_, err := io.WriteString(out, "first\nsecond\nthird\n")
	return err
}
func (r *testRuntime) WriteFile(_ context.Context, id, path string, _ uint32, in io.Reader) (int64, error) {
	r.id = id
	r.path = path
	data, err := io.ReadAll(in)
	r.writes = data
	return int64(len(data)), err
}
func TestScopedToolsDefaultCheckoutAndRejectInvalidData(t *testing.T) {
	r := &testRuntime{expires: time.Now().Add(time.Hour)}
	s := &Service{Runtime: r, Resolver: testResolver{binding: Binding{SandboxID: "assigned", CheckoutPath: "/data/workspace/repository", Status: "ready"}}}
	p, err := s.StartProcess(t.Context(), StartRequest{Command: []string{"git", "status"}, Env: map[string]string{"A": "B"}}, workitems.Attribution{})
	require.NoError(t, err)
	require.Equal(t, "same", p.ID)
	require.Equal(t, "assigned", r.id)
	require.Equal(t, "/data/workspace/repository", r.start.CWD)
	require.Equal(t, "B", r.start.Env["A"])
	page, err := s.ReadFile(t.Context(), ReadRequest{Path: "README.md", Offset: 2, Limit: 1}, workitems.Attribution{})
	require.NoError(t, err)
	require.Equal(t, "2\tsecond\n", page.Text)
	require.Equal(t, 3, page.NextOffset)
	require.Equal(t, "/data/workspace/repository/README.md", r.path)
	_, err = s.WriteFile(t.Context(), WriteRequest{Path: "spec.md", DataBase64: base64.StdEncoding.EncodeToString([]byte("# Spec\n"))}, workitems.Attribution{})
	require.NoError(t, err)
	require.Equal(t, "# Spec\n", string(r.writes))
	before := r.calls
	_, err = s.WriteFile(t.Context(), WriteRequest{Path: "spec.md", DataBase64: strings.Repeat("a", 1398108)}, workitems.Attribution{})
	require.Error(t, err)
	_, err = s.StartProcess(t.Context(), StartRequest{}, workitems.Attribution{})
	require.Error(t, err)
	require.Equal(t, before, r.calls)
	r.expires = time.Now().Add(-time.Second)
	_, err = s.StartProcess(t.Context(), StartRequest{Command: []string{"git"}}, workitems.Attribution{})
	require.Error(t, err)
}
func TestTextPagesBoundLongLinesAndRejectBinary(t *testing.T) {
	page, err := ReadTextPage(strings.NewReader(strings.Repeat("x", 3000)+"\nnext\n"), 1, 1)
	require.NoError(t, err)
	require.Contains(t, page.Text, "[line cut]")
	require.Equal(t, 2, page.NextOffset)
	require.Less(t, len(page.Text), 2100)
	_, err = ReadTextPage(strings.NewReader("\x00\x01binary"), 1, 10)
	require.Error(t, err)
}

func (r *testRuntime) GetProcess(_ context.Context, id, process string) (Process, error) {
	r.id = id
	return Process{ID: process, State: "running"}, nil
}
func TestIdenticalProcessHandlesStayWithinResolvedSandbox(t *testing.T) {
	runtime := &testRuntime{expires: time.Now().Add(time.Hour)}
	for _, id := range []string{"first", "second"} {
		s := &Service{Runtime: runtime, Resolver: testResolver{binding: Binding{SandboxID: id, Status: "ready"}}}
		p, err := s.GetProcess(t.Context(), ProcessRequest{ProcessID: "same"}, workitems.Attribution{})
		require.NoError(t, err)
		require.Equal(t, "same", p.ID)
		require.Equal(t, id, runtime.id)
	}
	s := &Service{Runtime: runtime, Resolver: testResolver{err: workitems.ErrInvalid}}
	before := runtime.calls
	_, err := s.GetProcess(t.Context(), ProcessRequest{ProcessID: "same"}, workitems.Attribution{})
	require.Error(t, err)
	require.Equal(t, before, runtime.calls)
}
