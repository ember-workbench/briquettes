package steps

import (
	"strconv"
	"strings"
)

// ActivityIDSeparator separates step, visit and phase in a Temporal activity ID.
const ActivityIDSeparator = "/"

// ActivityIDParts is the number of components in a step activity ID.
const ActivityIDParts = 3

// ActivityID identifies one scheduled phase or polling call within a visit.
func ActivityID(inv Invocation, suffix string) string {
	return inv.StepID + ActivityIDSeparator + strconv.Itoa(inv.Visit) + ActivityIDSeparator + suffix
}

// ParseActivityID extracts a step ID, positive visit and phase from an activity ID.
func ParseActivityID(value string) (step string, visit int, suffix string, ok bool) {
	parts := strings.Split(value, ActivityIDSeparator)
	if len(parts) != ActivityIDParts || !ValidID(parts[0]) || parts[2] == "" {
		return
	}
	parsed, err := strconv.Atoi(parts[1])
	if err != nil || parsed < 1 {
		return
	}
	return parts[0], parsed, parts[2], true
}
