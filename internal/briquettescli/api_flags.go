package briquettescli

import (
	"encoding/json"
	"flag"
	"fmt"
	"strconv"
	"strings"

	"github.com/getkin/kin-openapi/openapi3"
)

// bindAPIFlags derives query flags, names, types and constraints from the
// generated SDK's embedded contract. Parameter structs are also SDK-generated;
// JSON tags bridge the CLI values to those structs without a second field map.
func bindAPIFlags(flags *flag.FlagSet, command string, values map[string]any) error {
	if _, ok := commandOperations[command]; !ok {
		return nil
	}
	operation, _, err := apiOperation(command)
	if err != nil {
		return err
	}
	for _, reference := range operation.Parameters {
		parameter := reference.Value
		if parameter == nil || parameter.In != openapi3.ParameterInQuery || parameter.Schema == nil || parameter.Schema.Value == nil {
			continue
		}
		name := strings.ReplaceAll(parameter.Name, "_", "-")
		flags.Var(&apiFlag{schema: parameter.Schema.Value, name: parameter.Name, values: values}, name, apiParameterHelp(command, parameter.Name, parameter.Name))
	}
	return nil
}

type apiFlag struct {
	schema *openapi3.Schema
	name   string
	values map[string]any
}

func (f *apiFlag) String() string {
	if f == nil {
		return ""
	}
	if value, ok := f.values[f.name]; ok {
		return fmt.Sprint(value)
	}
	return ""
}
func (f *apiFlag) IsBoolFlag() bool { return f.schema.Type.Is("boolean") }
func (f *apiFlag) Set(text string) error {
	var value any = text
	var err error
	switch {
	case f.schema.Type.Is("integer"):
		value, err = strconv.ParseInt(text, 10, 64)
	case f.schema.Type.Is("number"):
		value, err = strconv.ParseFloat(text, 64)
	case f.schema.Type.Is("boolean"):
		value, err = strconv.ParseBool(text)
	}
	if err != nil {
		return err
	}
	if err := f.schema.VisitJSON(value); err != nil {
		return fmt.Errorf("invalid %s: %w", f.name, err)
	}
	f.values[f.name] = value
	return nil
}

func apiParams[T any](values map[string]any) (*T, error) {
	encoded, err := json.Marshal(values)
	if err != nil {
		return nil, err
	}
	var params T
	if err := json.Unmarshal(encoded, &params); err != nil {
		return nil, fmt.Errorf("decode API parameters: %w", err)
	}
	return &params, nil
}
