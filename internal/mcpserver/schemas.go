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

//go:embed descriptions/*.txt
var toolDescriptions embed.FS

const toolDescriptionPath = "descriptions/%s.txt"

func toolDescription(operation string) string {
	body, err := toolDescriptions.ReadFile(fmt.Sprintf(toolDescriptionPath, operation))
	if err != nil {
		panic(err)
	}
	return string(body)
}
