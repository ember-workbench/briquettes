package harness

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
)

// The mock changes only the harness invocation. Temporal, filesystem snapshots,
// acceptance checks, review decisions, and the revision loop still execute.
//
//go:embed fixtures/slugify_broken.go.txt
var brokenImplementation []byte

//go:embed fixtures/slugify_fixed.go.txt
var fixedImplementation []byte

func runStructuredMock(request Request) (string, error) {
	switch request.ResultContract {
	case ResultImplementation:
		if err := os.WriteFile(request.LogPath, []byte("Mock implementation; no model was called.\n"), 0600); err != nil {
			return "", err
		}
		implementation := fixedImplementation
		if request.Round == 1 {
			implementation = brokenImplementation
		}
		if err := os.WriteFile(filepath.Join(request.Repo, "slugify.go"), implementation, 0644); err != nil {
			return "", err
		}
		data, err := json.Marshal(struct {
			Summary       string `json:"summary"`
			CommitMessage string `json:"commit_message"`
		}{"Implemented the fixture task", "fix: implement slugify requirements"})
		return string(data), err
	case ResultReview:
		if err := os.WriteFile(request.LogPath, []byte("Mock review; no model was called.\n"), 0600); err != nil {
			return "", err
		}
		data, err := json.Marshal(struct {
			Summary       string `json:"summary"`
			Approved      bool   `json:"approved"`
			Feedback      string `json:"feedback"`
			CommitMessage string `json:"commit_message"`
		}{"Reviewed the candidate", true, "Mock review approved the candidate after CI.", "fix: address review findings"})
		return string(data), err
	case ResultReport:
		if err := os.WriteFile(request.LogPath, []byte("Mock investigation; no model was called.\n"), 0600); err != nil {
			return "", err
		}
		data, err := json.Marshal(struct {
			Summary string `json:"summary"`
			Report  string `json:"report"`
		}{"Investigation completed", "Mock investigation report from explicit task context."})
		return string(data), err
	default:
		return "", fmt.Errorf("unsupported mock result contract %s", request.ResultContract)
	}
}

//go:embed fixtures/mock-session.jsonl
var mockSessionOutput []byte

func runObservedMock(request Request) (string, error) {
	response, err := runStructuredMock(request)
	if request.Observer != nil {
		request.Observer.Output(streamStdout, mockSessionOutput)
		code := 0
		if err != nil {
			code = 1
		}
		request.Observer.ProcessExited(&code, err)
	}
	return response, err
}
