package executions

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"strconv"
)

const visitIdentityVersion = "application-visit-v1"

// VisitID derives a candidate key only when initially persisting a logical visit.
// Readers use the canonical stored key and never call this function.
// scope separates internally observed execution instances without exposing their identity.
// Attempts and agent sessions within a visit deliberately share this identity.
func VisitID(executionID, scope, stepID string, visit int) string {
	if stepID == "" || visit < 1 {
		return ""
	}
	data, _ := json.Marshal([]string{visitIdentityVersion, executionID, scope, stepID, strconv.Itoa(visit)})
	digest := sha256.Sum256(data)
	return hex.EncodeToString(digest[:])
}
