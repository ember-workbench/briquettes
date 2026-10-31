package agent

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/ember-workbench/briquettes/internal/harness"
)

type suppliedHarness struct {
	request       harness.Request
	sessionExists bool
	called        bool
}

func (h *suppliedHarness) Run(_ context.Context, r harness.Request) (string, error) {
	h.called = true
	h.request = r
	_, err := os.Stat(r.SessionDir)
	h.sessionExists = err == nil
	return `{"answer":42}`, nil
}

func TestExecutorRejectsMissingInvocationContract(t *testing.T) {
	for _, missing := range []string{"directory", "prompt", "schema"} {
		t.Run(missing, func(t *testing.T) {
			h := &suppliedHarness{}
			r := Request{Directory: t.TempDir(), Prompt: "Do the task", Schema: []byte(`{"type":"object"}`)}
			switch missing {
			case "directory":
				r.Directory = ""
			case "prompt":
				r.Prompt = ""
			case "schema":
				r.Schema = nil
			}
			_, err := (&Executor{Harness: h}).Invoke(context.Background(), r)
			if err == nil || h.called {
				t.Fatalf("missing %s invoked harness: %v", missing, err)
			}
		})
	}
}

func TestExecutorUsesSuppliedContractAndCleansSession(t *testing.T) {
	h := &suppliedHarness{}
	e := Executor{Harness: h}
	directory := t.TempDir()
	answer, err := e.Invoke(context.Background(), Request{Directory: directory, SessionRoot: t.TempDir(), Prompt: "Calculate the answer", Schema: []byte(`{"type":"object","properties":{"answer":{"type":"integer"}}}`)})
	if err != nil || answer != `{"answer":42}` {
		t.Fatalf("answer = %s, %v", answer, err)
	}
	if h.request.Prompt != "Calculate the answer" || string(h.request.ResultSchema) != `{"type":"object","properties":{"answer":{"type":"integer"}}}` || h.request.Repo != directory {
		t.Fatalf("supplied contract changed: %+v", h.request)
	}
	if !h.sessionExists {
		t.Fatal("session not prepared during invocation")
	}
	if _, err := os.Stat(h.request.SessionDir); !os.IsNotExist(err) {
		t.Fatalf("temporary session retained: %v", err)
	}
	if _, err := os.Stat(filepath.Clean(directory)); err != nil {
		t.Fatalf("working directory removed: %v", err)
	}
}

func TestExecutorRetainsSuppliedConversationHome(t *testing.T) {
	h := &suppliedHarness{}
	home := t.TempDir()
	request := Request{
		Directory: t.TempDir(),
		Prompt:    "Continue this task",
		Schema:    []byte(`{"type":"object"}`),
		Continuation: &Continuation{
			Home:     home,
			NativeID: "01900000-0000-7000-8000-000000000001",
		},
	}
	_, err := (&Executor{Harness: h}).Invoke(context.Background(), request)
	if err != nil {
		t.Fatal(err)
	}
	if h.request.SessionDir != home || h.request.ResumeID != request.Continuation.NativeID {
		t.Fatalf("conversation selection changed: %+v", h.request)
	}
	if _, err := os.Stat(home); err != nil {
		t.Fatalf("retained conversation was removed: %v", err)
	}
}
