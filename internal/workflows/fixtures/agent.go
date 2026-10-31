// Package fixtures supplies explicit deterministic agents for the isolated demo.
package fixtures

import (
	"bytes"
	_ "embed"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/ember-workbench/briquettes/internal/harness"
	"github.com/ember-workbench/briquettes/internal/workflows/steps/agent/implement"
	"github.com/ember-workbench/briquettes/internal/workflows/steps/agent/report"
	"github.com/ember-workbench/briquettes/internal/workflows/steps/agent/review"
)

//go:embed slugify_broken.go.txt
var broken []byte

//go:embed slugify_fixed.go.txt
var fixed []byte

// AgentResponse returns deterministic mock answers for the configured integration scenarios.
func AgentResponse(r harness.Request) (string, error) {
	var value any
	switch {
	case bytes.Equal(r.ResultSchema, implement.ResponseSchema()):
		data := broken
		if strings.Contains(r.Prompt, "\nFeedback:\n") {
			data = fixed
		}
		if err := os.WriteFile(filepath.Join(r.Repo, "slugify.go"), data, 0644); err != nil {
			return "", err
		}
		value = map[string]string{"code": "completed", "summary": "Implemented the fixture task", "commit_title": "fix: implement slugify requirements"}
	case bytes.Equal(r.ResultSchema, review.ResponseSchema()):
		value = map[string]string{"code": "approved", "summary": "Reviewed the candidate", "feedback": "Mock review approved the candidate after CI.", "commit_title": "fix: address review findings"}
	case bytes.Equal(r.ResultSchema, report.ResponseSchema()):
		value = map[string]string{"code": "completed", "summary": "Investigation completed", "report": "Mock investigation report from explicit task context."}
	default:
		return "", fmt.Errorf("unsupported demo response schema")
	}
	data, err := json.Marshal(value)
	return string(data), err
}
