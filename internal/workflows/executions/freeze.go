package executions

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
)

// Freeze deep-copies normalized configuration and hashes it independently of a
// previous digest. All defaults are resolved before this boundary.
func Freeze(execution Snapshot) (Snapshot, error) {
	execution.Digest = ""
	encoded, err := json.Marshal(execution)
	if err != nil {
		return execution, err
	}
	if len(encoded) > SnapshotSizeLimit {
		return execution, fmt.Errorf("resolved snapshot exceeds 1 MiB")
	}
	sum := sha256.Sum256(encoded)
	var frozen Snapshot
	if err := json.Unmarshal(encoded, &frozen); err != nil {
		return execution, err
	}
	frozen.Digest = hex.EncodeToString(sum[:])
	return frozen, nil
}

// SnapshotSizeLimit bounds the encoded frozen execution snapshot.
const SnapshotSizeLimit = 1024 * 1024
