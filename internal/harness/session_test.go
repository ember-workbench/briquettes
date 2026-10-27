package harness

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

func script(t *testing.T, body string) string {
	t.Helper()
	file := filepath.Join(t.TempDir(), "fake-cli")
	if err := os.WriteFile(file, []byte("#!/bin/sh\nset -eu\n"+body), 0700); err != nil {
		t.Fatal(err)
	}
	return file
}

func TestFreshSession(t *testing.T) {
	trace := filepath.Join(t.TempDir(), "sessions")
	t.Setenv("SESSION_TRACE", trace)
	t.Setenv("UNAPPROVED_SECRET", "do-not-inherit")
	native := t.TempDir()
	os.Mkdir(filepath.Join(native, ".codex"), 0700)
	os.WriteFile(filepath.Join(native, ".codex", "config.toml"), []byte("# approved settings\n"), 0600)
	os.WriteFile(filepath.Join(native, ".codex", "history.jsonl"), []byte("old conversation"), 0600)
	binary := script(t, `printf '%s|%s|%s\n' "$HOME" "${UNAPPROVED_SECRET-unset}" "$CODEX_HOME" >> "$SESSION_TRACE"
test ! -e "$CODEX_HOME/history.jsonl"
test -e "$CODEX_HOME/config.toml"
answer=''
while [ "$#" -gt 0 ]; do
  if [ "$1" = '--output-last-message' ]; then shift; answer=$1; fi
  shift
done
printf '%s' '{"summary":"done","commit_title":"fix: task"}' > "$answer"
`)
	briquettes, err := New(Config{Backend: "codex", APIKey: "test", KeyVariable: "CODEX_API_KEY", Command: binary, NativeConfigDir: native, PassEnv: []string{"SESSION_TRACE"}, BaseURL: "https://service-01.example.invalid/llm/codex/v1"})
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ {
		out, err := briquettes.Run(context.Background(), Request{Repo: t.TempDir(), Prompt: "task", ResultSchema: []byte(`{"type":"object"}`)})
		if err != nil || !strings.Contains(out, "commit_title") {
			t.Fatalf("%q %v", out, err)
		}
	}
	data, err := os.ReadFile(trace)
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(string(data)), "\n")
	if len(lines) != 2 {
		t.Fatal(string(data))
	}
	a, b := strings.Split(lines[0], "|"), strings.Split(lines[1], "|")
	if a[0] == b[0] || a[1] != "unset" || b[1] != "unset" {
		t.Fatal(string(data))
	}
}

func TestCancelStopsProcessTree(t *testing.T) {
	pidFile := filepath.Join(t.TempDir(), "child")
	t.Setenv("CHILD_PID_FILE", pidFile)
	binary := script(t, "sleep 300 &\necho $! > \"$CHILD_PID_FILE\"\nwait\n")
	briquettes, _ := New(Config{Backend: "codex", APIKey: "test", KeyVariable: "CODEX_API_KEY", Command: binary, PassEnv: []string{"CHILD_PID_FILE"}})
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan error, 1)
	repo := t.TempDir()
	go func() { _, err := briquettes.Run(ctx, Request{Repo: repo, Prompt: "task"}); done <- err }()
	var data []byte
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		data, _ = os.ReadFile(pidFile)
		if len(data) > 0 {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if len(data) == 0 {
		t.Fatal("fake CLI did not start child")
	}
	pid, err := strconv.Atoi(strings.TrimSpace(string(data)))
	if err != nil {
		t.Fatal(err)
	}
	cancel()
	select {
	case err := <-done:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("want cancellation, got %v", err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("invocation did not stop")
	}
	deadline = time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if syscall.Kill(pid, 0) != nil {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("child survived invocation cancellation")
}

func TestClaudeUsesRequestedSchemaAndFreshReviewSession(t *testing.T) {
	trace := filepath.Join(t.TempDir(), "args")
	t.Setenv("ARG_TRACE", trace)
	binary := script(t, `printf '%s\n' "$@" > "$ARG_TRACE"
printf '%s' '{"type":"result","is_error":false,"structured_output":{"summary":"report","report":"details"}}'
`)
	briquettes, _ := New(Config{Backend: "claude", APIKey: "test", KeyVariable: "ANTHROPIC_API_KEY", Command: binary, PassEnv: []string{"ARG_TRACE"}, ReadOnly: true})
	schema := []byte(`{"type":"object","properties":{"report":{"type":"string"}}}`)
	response, err := briquettes.Run(context.Background(), Request{Repo: t.TempDir(), Prompt: "report", ResultSchema: schema})
	if err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(trace)
	if err != nil {
		t.Fatal(err)
	}
	args := string(data)
	for _, want := range []string{"--json-schema", string(schema), "--tools\ndefault", "--permission-mode\nbypassPermissions"} {
		if !strings.Contains(args, want) {
			t.Fatalf("missing %q in %s", want, args)
		}
	}
	if strings.Contains(args, "--no-session-persistence") {
		t.Fatal("Claude session persistence is disabled")
	}
	if strings.Contains(args, "--allowedTools") || !strings.Contains(response, `"report":"details"`) {
		t.Fatalf("%s %s", args, response)
	}
}

func TestStructuredMockResponses(t *testing.T) {
	briquettes, _ := New(Config{Backend: "mock"})
	for _, contract := range []string{"implementation", "review", "report"} {
		answer, err := briquettes.Run(context.Background(), Request{Repo: t.TempDir(), Round: 2, ResultContract: contract})
		if err != nil {
			t.Fatal(err)
		}
		var result map[string]json.RawMessage
		if err := json.Unmarshal([]byte(answer), &result); err != nil {
			t.Fatal("mock did not satisfy structured response", contract, answer)
		}
		key := map[string]string{"implementation": "commit_title", "review": "feedback", "report": "report"}[contract]
		if len(result[key]) == 0 {
			t.Fatal("missing mock output", contract, key)
		}
		wantCode := `"completed"`
		if contract == "review" {
			wantCode = `"approved"`
		}
		if string(result["code"]) != wantCode {
			t.Fatalf("mock %s code = %s, want %s", contract, result["code"], wantCode)
		}
		if _, found := result["approved"]; found {
			t.Fatal("mock returned removed approved field", contract)
		}
	}
}

func TestServiceTokenNeverReachesHarnessEnvironment(t *testing.T) {
	t.Setenv("API_TOKEN", "private-api-secret")
	t.Setenv("API_SERVICE_TOKEN", "private-sender-secret")
	briquettes, err := New(Config{Backend: "codex", APIKey: "model-key", KeyVariable: "CODEX_API_KEY", PassEnv: []string{"API_TOKEN", "API_SERVICE_TOKEN"}})
	if err != nil {
		t.Fatal(err)
	}
	environment := strings.Join(briquettes.sessionEnvironment(t.TempDir()), "\n")
	if strings.Contains(environment, "private-api-secret") || strings.Contains(environment, "API_TOKEN=") || strings.Contains(environment, "API_SERVICE_TOKEN=") {
		t.Fatal("service credential reached model process environment")
	}
	if !strings.Contains(environment, "CODEX_API_KEY=model-key") {
		t.Fatal("model credential missing")
	}
}
