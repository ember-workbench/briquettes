package harness

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
)

const (
	mockCompletedCode = "completed"
	mockApprovedCode  = "approved"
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
		implementation := fixedImplementation
		if request.Round == 1 {
			implementation = brokenImplementation
		}
		if err := os.WriteFile(filepath.Join(request.Repo, "slugify.go"), implementation, 0644); err != nil {
			return "", err
		}
		data, err := json.Marshal(struct {
			Code        string `json:"code"`
			Summary     string `json:"summary"`
			CommitTitle string `json:"commit_title"`
		}{mockCompletedCode, "Implemented the fixture task", "fix: implement slugify requirements"})
		return string(data), err
	case ResultReview:
		data, err := json.Marshal(struct {
			Code        string `json:"code"`
			Summary     string `json:"summary"`
			Feedback    string `json:"feedback"`
			CommitTitle string `json:"commit_title"`
		}{mockApprovedCode, "Reviewed the candidate", "Mock review approved the candidate after CI.", "fix: address review findings"})
		return string(data), err
	case ResultReport:
		data, err := json.Marshal(struct {
			Code    string `json:"code"`
			Summary string `json:"summary"`
			Report  string `json:"report"`
		}{mockCompletedCode, "Investigation completed", "Mock investigation report from explicit task context."})
		return string(data), err
	default:
		return "", fmt.Errorf("unsupported mock result contract %s", request.ResultContract)
	}
}

//go:embed fixtures/mock-session.jsonl
var mockSessionOutput []byte

func runObservedMock(request Request) (string, error) {
	response, err := runStructuredMock(request)
	_, _ = (streamOutput{destination: request.Stdout, observer: request.Observer, stream: streamStdout}).Write(mockSessionOutput)
	if request.Observer != nil {
		code := 0
		if err != nil {
			code = 1
		}
		request.Observer.ProcessExited(&code, err)
	}
	return response, err
}
