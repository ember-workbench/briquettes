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
	ErrInvalid      = errors.New("invalid request")
	ErrNotFound     = errors.New("work item not found")
	ErrUnavailable  = errors.New("operation unavailable")
	identityPattern = regexp.MustCompile(identityExpression)
)

func ValidID(id string) bool { return len(id) <= identityLimit && identityPattern.MatchString(id) }

func ValidateSubmission(s Submission) error {
	if strings.TrimSpace(s.Title) == "" || strings.TrimSpace(s.Description) == "" || !ValidID(s.Repository) {
		return fmt.Errorf("title, description, and repository name are required: %w", ErrInvalid)
	}
	return nil
}

func ValidateSummary(s string) error {
	if strings.TrimSpace(s) == "" || len(s) > summaryLimit {
		return fmt.Errorf("summary must be nonblank and at most %d bytes: %w", summaryLimit, ErrInvalid)
	}
	return nil
}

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

func DecodeForemanResult(body []byte) (ForemanResult, error) {
	var result ForemanResult
	if err := decodeResult(body, &result, foremanResultSchema); err != nil {
		return result, err
	}
	return result, ValidateForemanResult(result)
}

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
