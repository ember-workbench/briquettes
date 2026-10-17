package agent

import (
	"embed"
	"encoding/json"
	"fmt"
	"io"
	"strings"
)

//go:embed schemas/*.json
var schemas embed.FS

func responseSchema(contract string) ([]byte, error) {
	switch contract {
	case "implementation", "review", "report":
		return schemas.ReadFile("schemas/" + contract + ".json")
	default:
		return nil, fmt.Errorf("unknown response contract")
	}
}
func decodeResponse(text string, out any) error {
	if len(text) > 1024*1024 {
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
