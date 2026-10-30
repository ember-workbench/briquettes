package artifact

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strconv"

	stepcontract "github.com/ember-workbench/briquettes/internal/workflows/steps"
)

type receipt struct {
	Invocation  stepcontract.Invocation `json:"invocation"`
	InputDigest string                  `json:"input_digest"`
	Result      json.RawMessage         `json:"result"`
}

// InputDigest fingerprints the serialized typed request used to reconcile an
// invocation. Receipts must not be reused when that request changes.
func InputDigest(input any) (string, error) {
	data, err := json.Marshal(input)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:]), nil
}

func (s *Store) receiptPath(inv stepcontract.Invocation) (string, error) {
	dir, err := s.jobDir(inv.ExecutionID)
	if err != nil {
		return "", err
	}
	if !stepcontract.ValidID(inv.StepID) || inv.Visit < 1 {
		return "", fmt.Errorf("invalid receipt invocation")
	}
	return filepath.Join(dir, "receipts", inv.StepID, strconv.Itoa(inv.Visit)+".json"), nil
}

// LoadReceipt reports an absent completion without error. A saved invocation or
// input mismatch is an error, not a cache miss that should repeat side effects.
func (s *Store) LoadReceipt(ctx context.Context, inv stepcontract.Invocation, inputDigest string, out any) (bool, error) {
	if err := ctx.Err(); err != nil {
		return false, err
	}
	path, err := s.receiptPath(inv)
	if err != nil {
		return false, err
	}
	data, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	var saved receipt
	if err := json.Unmarshal(data, &saved); err != nil {
		return false, err
	}
	if saved.Invocation != inv || saved.InputDigest != inputDigest {
		return false, fmt.Errorf("completed invocation has different identity or inputs")
	}
	if err := json.Unmarshal(saved.Result, out); err != nil {
		return false, err
	}
	return true, nil
}

// SaveReceipt atomically records one immutable completion. Callers must serialize
// writers for the invocation, normally with its workspace lease; the file rename
// is not a distributed compare-and-swap or a replacement for that ownership.
func (s *Store) SaveReceipt(ctx context.Context, inv stepcontract.Invocation, inputDigest string, result any) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	path, err := s.receiptPath(inv)
	if err != nil {
		return err
	}
	// An owning workspace lease serializes writes. Never overwrite an existing
	// completion with a different result, even after a lost activity response.
	var existing json.RawMessage
	if found, err := s.LoadReceipt(ctx, inv, inputDigest, &existing); err != nil {
		return err
	} else if found {
		data, err := json.Marshal(result)
		if err != nil {
			return err
		}
		if string(existing) != string(data) {
			return fmt.Errorf("completion receipt already has a different result")
		}
		return nil
	}
	data, err := json.Marshal(result)
	if err != nil {
		return err
	}
	encoded, err := json.Marshal(receipt{inv, inputDigest, data})
	if err != nil {
		return err
	}
	return writeAtomic(path, encoded)
}
