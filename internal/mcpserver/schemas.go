package mcpserver

import (
	"embed"
	"encoding/json"
	"fmt"
)

//go:embed schemas/*.json
var toolSchemas embed.FS

const toolSchemaPath = "schemas/%s.tool-input.schema.json"

func toolSchema(name string) map[string]any {
	body, err := toolSchemas.ReadFile(fmt.Sprintf(toolSchemaPath, name))
	if err != nil {
		panic(err)
	}
	var schema map[string]any
	if err := json.Unmarshal(body, &schema); err != nil {
		panic(err)
	}
	return schema
}
