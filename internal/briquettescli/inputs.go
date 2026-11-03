package briquettescli

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
)

func decodeInputs(data []byte) (map[string]string, error) {
	decoder := json.NewDecoder(bytes.NewReader(data))
	opening, err := decoder.Token()
	if err != nil || opening != json.Delim('{') {
		return nil, fmt.Errorf("inputs file must contain a JSON object of strings")
	}
	inputs := map[string]string{}
	for decoder.More() {
		token, err := decoder.Token()
		if err != nil {
			return nil, fmt.Errorf("decode inputs file: %w", err)
		}
		key, ok := token.(string)
		if !ok {
			return nil, fmt.Errorf("inputs file must contain a JSON object of strings")
		}
		if _, exists := inputs[key]; exists {
			return nil, fmt.Errorf("duplicate input %s", key)
		}
		var raw json.RawMessage
		if err := decoder.Decode(&raw); err != nil {
			return nil, fmt.Errorf("decode input %s: %w", key, err)
		}
		if bytes.Equal(raw, []byte("null")) {
			return nil, fmt.Errorf("input %s must be a string", key)
		}
		var value string
		if err := json.Unmarshal(raw, &value); err != nil {
			return nil, fmt.Errorf("inputs file must contain a JSON object of strings: %w", err)
		}
		inputs[key] = value
	}
	if _, err := decoder.Token(); err != nil {
		return nil, fmt.Errorf("decode inputs file: %w", err)
	}
	var trailing json.RawMessage
	if err := decoder.Decode(&trailing); err != io.EOF {
		return nil, fmt.Errorf("inputs file must contain exactly one JSON object")
	}
	return inputs, nil
}

func readInput(ctx context.Context, file *os.File) ([]byte, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	done := make(chan struct{})
	stop := context.AfterFunc(ctx, func() { _ = file.Close(); close(done) })
	data, err := io.ReadAll(io.LimitReader(file, inputFileSizeLimit+1))
	if !stop() {
		<-done
	}
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	return data, err
}
