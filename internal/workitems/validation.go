package workitems

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"regexp"
	"strings"

	"github.com/santhosh-tekuri/jsonschema/v6"
)

const (
	identityExpression = `^[a-zA-Z0-9][a-zA-Z0-9_-]*$`

	resultLimit      = 1024 * 1024
	instructionLimit = 1024 * 1024
	summaryLimit     = 16 * 1024
	identityLimit    = 128
)

var (
	// ErrInvalid classifies input or agent results that violate application contracts.
	ErrInvalid = errors.New("invalid request")
	// ErrNotFound indicates that the requested work item cannot be found.
	ErrNotFound = errors.New("work item not found")
	// ErrUnavailable indicates that coordination could not service an operation.
	ErrUnavailable  = errors.New("operation unavailable")
	identityPattern = regexp.MustCompile(identityExpression)
)

// ValidID reports whether id meets Briquettes's application identifier syntax and byte limit.
func ValidID(id string) bool { return len(id) <= identityLimit && identityPattern.MatchString(id) }

// ValidateSubmission checks required request fields and repository-name syntax.
// It does not resolve the repository; invalid submissions wrap ErrInvalid.
func ValidateSubmission(s Submission) error {
	if strings.TrimSpace(s.Title) == "" || strings.TrimSpace(s.Description) == "" || !ValidID(s.Repository) {
		return fmt.Errorf("title, description, and repository name are required: %w", ErrInvalid)
	}
	return nil
}

// ValidateSummary requires nonblank text within the application's byte limit.
// Invalid summaries wrap ErrInvalid.
func ValidateSummary(s string) error {
	if strings.TrimSpace(s) == "" || len(s) > summaryLimit {
		return fmt.Errorf("summary must be nonblank and at most %d bytes: %w", summaryLimit, ErrInvalid)
	}
	return nil
}

// DecodeReport validates bounded JSON against the report schema, decodes it,
// and checks summary rules. Malformed or invalid results wrap ErrInvalid.
func DecodeReport(body []byte) (Report, error) {
	var report Report
	if err := decodeResult(body, &report, reportSchema); err != nil {
		return report, err
	}
	return report, ValidateSummary(report.Summary)
}

func decodeResult(body []byte, result any, schema *jsonschema.Schema) error {
	if len(body) > resultLimit {
		return fmt.Errorf("result exceeds size limit: %w", ErrInvalid)
	}
	var document any
	if err := json.Unmarshal(body, &document); err != nil {
		return fmt.Errorf("decode result: %w", ErrInvalid)
	}
	if err := schema.Validate(document); err != nil {
		return fmt.Errorf("result does not match JSON Schema: %v: %w", err, ErrInvalid)
	}
	d := json.NewDecoder(bytes.NewReader(body))
	d.DisallowUnknownFields()
	if err := d.Decode(result); err != nil {
		return fmt.Errorf("decode result: %w", ErrInvalid)
	}
	if err := d.Decode(new(any)); err != io.EOF {
		return fmt.Errorf("result contains trailing data: %w", ErrInvalid)
	}
	return nil
}

// DecodeForemanResult validates bounded JSON against the decision schema,
// decodes it, and checks domain rules. Invalid results wrap ErrInvalid.
// Whether the selected agent is available is checked by the owning workflow.
func DecodeForemanResult(body []byte) (ForemanResult, error) {
	var result ForemanResult
	if err := decodeResult(body, &result, foremanResultSchema); err != nil {
		return result, err
	}
	return result, ValidateForemanResult(result)
}

// ValidateForemanResult checks action-specific fields on a decoded decision.
// It does not validate raw JSON structure or agent availability; callers decoding
// external answers should use DecodeForemanResult. Violations wrap ErrInvalid.
func ValidateForemanResult(result ForemanResult) error {
	switch result.Action {
	case ActionDelegate:
		if !ValidID(result.Agent) || strings.TrimSpace(result.Instructions) == "" || len(result.Instructions) > instructionLimit || result.Summary != "" {
			return fmt.Errorf("delegation requires an agent and instructions only: %w", ErrInvalid)
		}
	case ActionComplete:
		if result.Agent != "" || result.Instructions != "" {
			return fmt.Errorf("completion requires a summary only: %w", ErrInvalid)
		}
		return ValidateSummary(result.Summary)
	default:
		return fmt.Errorf("unknown foreman action: %w", ErrInvalid)
	}
	return nil
}
