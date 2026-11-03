package briquettescli

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestStartUsesDiscoveredWorkflowInputs(t *testing.T) {
	for _, transport := range []string{"rest", "a2a"} {
		t.Run(transport, func(t *testing.T) {
			var started map[string]any
			calls := 0
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				switch r.URL.Path {
				case "/api/repositories/project/workflows":
					calls++
					_, _ = w.Write([]byte(`{"items":[{"id":"report","template":"report-template","inputs":{"question":{"type":"string","required":true,"description":"What to investigate"},"format":{"type":"string","required":false,"default":"text"}}}]}`))
				case "/api/executions":
					require.NoError(t, json.NewDecoder(r.Body).Decode(&started))
					w.WriteHeader(http.StatusAccepted)
					_, _ = w.Write([]byte(`{"execution_id":"execution-1","plan_id":"plan-1","status_url":"/api/executions/execution-1"}`))
				case "/api/a2a":
					var request struct {
						ID     json.RawMessage `json:"id"`
						Method string          `json:"method"`
						Params struct {
							Metadata map[string]json.RawMessage `json:"metadata"`
						} `json:"params"`
					}
					require.NoError(t, json.NewDecoder(r.Body).Decode(&request))
					require.Equal(t, "message/send", request.Method)
					require.NoError(t, json.Unmarshal(request.Params.Metadata["factory"], &started))
					_ = json.NewEncoder(w).Encode(map[string]any{"jsonrpc": "2.0", "id": request.ID, "result": map[string]any{"kind": "task", "id": "execution-1", "contextId": "context-1", "status": map[string]string{"state": "submitted"}}})
				default:
					t.Errorf("unexpected request %s", r.URL)
					w.WriteHeader(http.StatusNotFound)
				}
			}))
			defer server.Close()
			args := []string{"execution", "start", "--url", server.URL, "--repository", "project", "--workflow", "report", "--input", "question=why=a=b"}
			if transport == "a2a" {
				args = append(args, "--a2a")
			}
			var output, diagnostic bytes.Buffer
			code, err := runCLI(context.Background(), append(args, "--json"), &output, &diagnostic)
			require.NoError(t, err)
			require.Zero(t, code)
			require.Equal(t, 1, calls)
			require.Equal(t, "report", started["workflow"])
			require.Equal(t, map[string]any{"question": "why=a=b", "format": "text"}, started["inputs"])
			require.Contains(t, output.String(), `"execution_id": "execution-1"`)
		})
	}
}

func TestStartRejectsInputsAgainstDiscoveredSchema(t *testing.T) {
	for _, tc := range []struct {
		name   string
		inputs []string
		want   string
	}{
		{"missing", nil, "missing required input question"},
		{"unknown", []string{"--input", "title=old"}, "unknown input title"},
		{"blank", []string{"--input", "question= "}, "input question is blank"},
		{"invalid type", []string{"--input", "question=answer", "--input", "link=not-a-url"}, "expected an absolute HTTP(S) URL"},
		{"duplicate", []string{"--input", "question=a", "--input", "question=b"}, "duplicate input question"},
		{"malformed", []string{"--input", "question"}, "name=value"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				require.Equal(t, "/api/repositories/project/workflows", r.URL.Path)
				_, _ = w.Write([]byte(`{"items":[{"id":"report","inputs":{"question":{"type":"string","required":true},"link":{"type":"url","required":false}}}]}`))
			}))
			defer server.Close()
			args := append([]string{"execution", "start", "--url", server.URL, "--repository", "project", "--workflow", "report"}, tc.inputs...)
			_, err := runCLI(context.Background(), args, &bytes.Buffer{}, &bytes.Buffer{})
			require.ErrorContains(t, err, tc.want)
		})
	}
}

func TestReadCommandsUseCurrentAPIRoutes(t *testing.T) {
	for _, tc := range []struct {
		args        []string
		path, query string
		method      string
		status      int
	}{
		{[]string{"repository", "list", "--limit", "5", "--cursor", "next"}, "/api/repositories", "cursor=next&limit=5", "GET", 200},
		{[]string{"workflow", "list", "--repository", "project"}, "/api/repositories/project/workflows", "", "GET", 200},
		{[]string{"execution", "list", "--repository", "project", "--status", "running", "--limit", "2"}, "/api/executions", "limit=2&repository=project&status=running", "GET", 200},
		{[]string{"execution", "get", "--id", "execution-1"}, "/api/executions/execution-1", "", "GET", 200},
		{[]string{"execution", "detail", "--id", "execution-1"}, "/api/executions/execution-1/detail", "", "GET", 200},
		{[]string{"execution", "cancel", "--id", "execution-1"}, "/api/executions/execution-1/cancel", "", "POST", 202},
		{[]string{"execution", "events", "--id", "execution-1", "--session-id", "s1", "--attempt-id", "a1", "--cursor", "5", "--limit", "2", "--source", "claude", "--type", "message", "--include-raw"}, "/api/executions/execution-1/events", "attempt_id=a1&cursor=5&include_raw=true&limit=2&session_id=s1&source=claude&type=message", "GET", 200},
	} {
		t.Run(tc.args[0]+" "+tc.args[1], func(t *testing.T) {
			t.Setenv("API_SERVICE_TOKEN", "secret")
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				require.Equal(t, tc.path, r.URL.Path)
				expectedQuery, err := url.ParseQuery(tc.query)
				require.NoError(t, err)
				require.Equal(t, expectedQuery, r.URL.Query())
				require.Equal(t, tc.method, r.Method)
				require.Equal(t, "Bearer secret", r.Header.Get("Authorization"))
				w.WriteHeader(tc.status)
				_, _ = w.Write([]byte(`{"execution_id":"execution-1","plan_id":"plan-1","state":"running","items":[]}`))
			}))
			defer server.Close()
			var out bytes.Buffer
			code, err := runCLI(context.Background(), append(tc.args, "--url", server.URL, "--json"), &out, &bytes.Buffer{})
			require.NoError(t, err)
			require.Zero(t, code)
			require.True(t, json.Valid(out.Bytes()))
		})
	}
}

func TestExecutionGetPreservesAPIFields(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"execution_id":"e1","plan_id":"p1","state":"running","repository":"project","workflow":"report","recorded_cursor":"17","started_at":"2026-11-03T12:00:00Z","submitted_at":"2026-11-03T11:59:00Z"}`))
	}))
	defer server.Close()
	var out bytes.Buffer
	_, err := runCLI(context.Background(), []string{"execution", "get", "--url", server.URL, "--id", "e1", "--json"}, &out, &bytes.Buffer{})
	require.NoError(t, err)
	var status map[string]any
	require.NoError(t, json.Unmarshal(out.Bytes(), &status))
	require.Equal(t, "project", status["repository"])
	require.Equal(t, "report", status["workflow"])
	require.Equal(t, "17", status["recorded_cursor"])
	require.Equal(t, "2026-11-03T12:00:00Z", status["started_at"])
}

func TestInputsFileAndHelpContracts(t *testing.T) {
	for _, command := range []string{"repository list", "workflow list", "workflow get", "execution start", "execution list", "execution get", "execution wait", "execution detail", "execution cancel", "execution events", "execution stream"} {
		args := append(strings.Fields(command), "--help")
		var out bytes.Buffer
		code, err := runCLI(context.Background(), args, &out, &bytes.Buffer{})
		require.NoError(t, err)
		require.Zero(t, code)
		require.Contains(t, out.String(), "Usage: mr "+command)
		require.Contains(t, out.String(), "-url")
	}
	for _, tc := range []struct {
		body string
		want string
	}{
		{`null`, "JSON object"},
		{`{"question":null}`, "must be a string"},
		{`{"question":1}`, "JSON object of strings"},
		{`{"question":"one","question":"two"}`, "duplicate input question"},
	} {
		t.Run(tc.body, func(t *testing.T) {
			file := filepath.Join(t.TempDir(), "inputs.json")
			require.NoError(t, os.WriteFile(file, []byte(tc.body), 0600))
			_, err := (&commandOptions{inputsFile: file}).loadInputs(context.Background())
			require.ErrorContains(t, err, tc.want)
		})
	}
}

func TestOpenAPIConstrainsFlagsAndSuppliesHelp(t *testing.T) {
	for _, args := range [][]string{
		{"execution", "events", "--id", "e1", "--limit", "501"},
		{"execution", "events", "--id", "e1", "--limit", "0"},
		{"execution", "events", "--id", "e1", "--cursor", "invalid"},
		{"execution", "events", "--id", "e1", "--include-raw=invalid"},
	} {
		_, err := runCLI(context.Background(), args, &bytes.Buffer{}, &bytes.Buffer{})
		require.Error(t, err)
	}
	var out bytes.Buffer
	_, err := runCLI(context.Background(), []string{"help", "execution", "events"}, &out, &bytes.Buffer{})
	require.NoError(t, err)
	require.NotContains(t, out.String(), "GET /api/executions/{id}/events")
	require.Contains(t, out.String(), "Filter recorded output to this session ID from execution detail.")
	require.Contains(t, out.String(), "Maximum: 500.")
	require.Contains(t, out.String(), "API default: 100.")
}

func TestVersionReportsClientWhenAPIIsUnavailable(t *testing.T) {
	t.Setenv("MR_CONFIG", filepath.Join(t.TempDir(), "config.json"))
	t.Setenv("API_SERVICE_URL", "://invalid")
	var out bytes.Buffer
	_, err := runCLI(context.Background(), []string{"version"}, &out, &bytes.Buffer{})
	require.Error(t, err)
	require.Contains(t, out.String(), "Client Version:")
	require.Contains(t, out.String(), "Server Version: unavailable")
}

func TestStdinInputStopsOnCancellation(t *testing.T) {
	reader, writer, err := os.Pipe()
	require.NoError(t, err)
	defer func() { require.NoError(t, reader.Close()) }()
	defer func() { require.NoError(t, writer.Close()) }()
	old := os.Stdin
	os.Stdin = reader
	defer func() { os.Stdin = old }()
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { _, err := (&commandOptions{inputsFile: "-"}).loadInputs(ctx); done <- err }()
	timer := time.AfterFunc(50*time.Millisecond, cancel)
	defer timer.Stop()
	select {
	case err := <-done:
		require.ErrorIs(t, err, context.Canceled)
	case <-time.After(time.Second):
		t.Fatal("stdin read ignored cancellation")
	}
}
