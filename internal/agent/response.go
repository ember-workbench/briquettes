package agent

import (
	"embed"
	"encoding/json"
	"fmt"
	"github.com/ember-workbench/briquettes/internal/contracts"
	"io"
	"strings"
)

const (
	responseLimit   = 1024 * 1024
	schemaDirectory = "schemas/"
	schemaExtension = ".json"
)

//go:embed schemas/*.json
var schemas embed.FS

func responseSchema(contract string) ([]byte, error) {
	switch contract {
	case contracts.ResultImplementation, contracts.ResultReview, contracts.ResultReport:
		return schemas.ReadFile(schemaDirectory + contract + schemaExtension)
	default:
		return nil, fmt.Errorf("unknown response contract")
	}
}
func decodeResponse(text string, out any) error {
	if len(text) > responseLimit {
		return fmt.Errorf("agent response exceeds 1 MiB; publish large content as artifacts")
	}
	dec := json.NewDecoder(strings.NewReader(text))
	dec.DisallowUnknownFields()
	if err := dec.Decode(out); err != nil {
		return fmt.Errorf("invalid agent response: %w", err)
	}
	if err := dec.Decode(new(any)); err != io.EOF {
		return fmt.Errorf("agent returned multiple JSON values")
	}
	return nil
}
