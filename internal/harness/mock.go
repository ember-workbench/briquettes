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

func runMock(request Request, reviewing bool) (string, error) {
	err := os.WriteFile(request.LogPath, []byte("Mock backend; no model was called.\n"), 0644)
	if err != nil {
		return "", err
	}
	if reviewing {
		return `{"approved":true,"feedback":"Mock review; acceptance checks decide."}`, nil
	}

	// A deliberate first-round defect makes the feedback loop observable.
	implementation := fixedImplementation
	if request.Round == 1 {
		implementation = brokenImplementation
	}
	if err := os.WriteFile(filepath.Join(request.Repo, "slugify.go"), implementation, 0644); err != nil {
		return "", err
	}
	return "Implemented demo task using the mock backend.", nil
}

func runStructuredMock(request Request) (string, error) {
	switch request.ResultContract {
	case "implementation":
		summary, err := runMock(request, false)
		if err != nil {
			return "", err
		}
		data, err := json.Marshal(struct {
			Summary       string `json:"summary"`
			CommitMessage string `json:"commit_message"`
		}{summary, "fix: implement slugify requirements"})
		return string(data), err
	case "review":
		if _, err := runMock(request, true); err != nil {
			return "", err
		}
		return `{"summary":"Reviewed the candidate","approved":true,"feedback":"Mock review approved the candidate after CI."}`, nil
	case "report":
		if err := os.WriteFile(request.LogPath, []byte("Mock investigation; no model was called.\n"), 0600); err != nil {
			return "", err
		}
		return `{"summary":"Investigation completed","report":"Mock investigation report from explicit task context."}`, nil
	default:
		return "", fmt.Errorf("unsupported mock result contract %s", request.ResultContract)
	}
}
