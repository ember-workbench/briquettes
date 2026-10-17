package definition

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"

	"example.com/software-factory/internal/contracts"
)

// Freeze deep-copies normalized configuration and hashes it independently of a
// previous digest. Compatibility overrides must be applied before this boundary.
func Freeze(execution contracts.Execution) (contracts.Execution, error) {
	execution.Digest = ""
	encoded, err := json.Marshal(execution)
	if err != nil {
		return execution, err
	}
	if len(encoded) > 1024*1024 {
		return execution, fmt.Errorf("resolved snapshot exceeds 1 MiB")
	}
	sum := sha256.Sum256(encoded)
	var frozen contracts.Execution
	if err := json.Unmarshal(encoded, &frozen); err != nil {
		return execution, err
	}
	frozen.Digest = hex.EncodeToString(sum[:])
	return frozen, nil
}
