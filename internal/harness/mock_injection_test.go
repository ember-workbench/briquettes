package harness

import (
	"context"
	"testing"
)

func TestMockUsesExplicitResponder(t *testing.T) {
	briquettes, err := New(Config{Backend: BackendMock, MockResponse: func(r Request) (string, error) { return r.Prompt, nil }})
	if err != nil {
		t.Fatal(err)
	}
	answer, err := briquettes.Run(context.Background(), Request{Repo: t.TempDir(), Prompt: `{"custom":42}`})
	if err != nil || answer != `{"custom":42}` {
		t.Fatalf("answer = %s, %v", answer, err)
	}
}

func TestMockRequiresExplicitResponder(t *testing.T) {
	if _, err := New(Config{Backend: BackendMock}); err == nil {
		t.Fatal("implicit mock business behavior accepted")
	}
}
