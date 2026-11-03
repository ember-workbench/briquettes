package briquettescli

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
)

// decodeRESTResponse takes ownership of the body and bounds JSON buffering.
func decodeRESTResponse(response *http.Response, expected int, target any) error {
	defer func() { _ = response.Body.Close() }()
	if err := checkRESTResponse(response, expected); err != nil {
		return err
	}
	data, err := io.ReadAll(io.LimitReader(response.Body, responseBodyLimit+1))
	if err != nil {
		return err
	}
	if len(data) > responseBodyLimit {
		return fmt.Errorf("API response exceeds %d bytes; use a smaller page limit or omit raw output", responseBodyLimit)
	}
	decoder := json.NewDecoder(bytes.NewReader(data))
	if err := decoder.Decode(target); err != nil {
		return err
	}
	var trailing json.RawMessage
	if err := decoder.Decode(&trailing); err != io.EOF {
		return fmt.Errorf("API response must contain exactly one JSON value")
	}
	return nil
}
