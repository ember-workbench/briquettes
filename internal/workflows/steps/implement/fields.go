package implement

import (
	"fmt"
	"net/url"
	"strings"

	"github.com/ember-workbench/briquettes/internal/workflows/steps"
	"github.com/ember-workbench/briquettes/internal/workflows/steps/codevisit"
)

const (
	// Operation is the shared agent.run operation selected by this owner's result contract.
	Operation = steps.OperationAgentRun
	// FieldResultContract names the literal selector that chooses the agent response contract.
	FieldResultContract = "result_contract"
	// FieldTaskTitle names the required work-title input.
	FieldTaskTitle = "task_title"
	// FieldTaskDescription names the optional work-description input.
	FieldTaskDescription = "task_description"
	// FieldInstructions names the resolved inline instructions input.
	FieldInstructions = "instructions"
	// FieldIssueURL names the optional issue-link input.
	FieldIssueURL = "issue_url"
	// FieldFeedback names feedback supplied to or exported from this step.
	FieldFeedback = "feedback"
	// FieldSummary names the accepted summary export.
	FieldSummary = "summary"
	// FieldCommitTitle names the agent-proposed commit subject export.
	FieldCommitTitle = "commit_title"
)

// ValidateTaskTitle requires a nonblank work title.
func ValidateTaskTitle(value string) error {
	if strings.TrimSpace(value) == "" {
		return fmt.Errorf("task_title must be nonblank")
	}
	return nil
}

// ValidateIssueURL accepts an absent URL or an absolute HTTP(S) URL without credentials.
func ValidateIssueURL(value string) error {
	if value == "" {
		return nil
	}
	u, err := url.Parse(value)
	if err != nil || u.Hostname() == "" || (u.Scheme != issueHTTPS && u.Scheme != issueHTTP) || u.User != nil {
		return fmt.Errorf("issue_url must be an absolute HTTP(S) URL without credentials")
	}
	return nil
}

const issueHTTP = "http"
const issueHTTPS = "https"

// TaskTitleType validates the JSON string used for this step's required work title.
var TaskTitleType = steps.JSONType[string](steps.ValueKindString, ValidateTaskTitle)

// IssueURLType validates the optional issue URL at the binding boundary.
var IssueURLType = steps.JSONType[string](steps.ValueKindString, ValidateIssueURL)

// SummaryType validates the accepted summary exported by this step.
var SummaryType = steps.JSONType[string](steps.ValueKindString, ValidateSummary)

// CommitTitleType validates the accepted single-line Git commit subject.
var CommitTitleType = steps.JSONType[string](steps.ValueKindString, codevisit.ValidateCommitTitle)
