package workitems

import (
	"encoding/json"
	"fmt"

	"github.com/santhosh-tekuri/jsonschema/v6"
)

const (
	resultSchemaResource    = "urn:briquettes:agent-result"
	foremanSchemaDefinition = `{"oneOf":[
 {"type":"object","properties":{"action":{"const":%q},"agent":{"type":"string","minLength":1},"instructions":{"type":"string","minLength":1}},"required":["action","agent","instructions"],"additionalProperties":false},
 {"type":"object","properties":{"action":{"const":%q},"summary":{"type":"string","minLength":1}},"required":["action","summary"],"additionalProperties":false}
 ]}`
	reportSchemaDefinition = `{"type":"object","properties":{"summary":{"type":"string","minLength":1}},"required":["summary"],"additionalProperties":false}`
)

var (
	foremanResultSchema = compileResultSchema(fmt.Sprintf(foremanSchemaDefinition, ActionDelegate, ActionComplete))
	reportSchema        = compileResultSchema(reportSchemaDefinition)
)

// These schemas are application-owned static definitions; compilation failures
// are programming errors, detected at startup rather than during an invocation.
func compileResultSchema(definition string) *jsonschema.Schema {
	var document any
	if err := json.Unmarshal([]byte(definition), &document); err != nil {
		panic(err)
	}
	compiler := jsonschema.NewCompiler()
	compiler.DefaultDraft(jsonschema.Draft2020)
	if err := compiler.AddResource(resultSchemaResource, document); err != nil {
		panic(err)
	}
	schema, err := compiler.Compile(resultSchemaResource)
	if err != nil {
		panic(err)
	}
	return schema
}
