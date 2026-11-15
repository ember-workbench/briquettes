package workitems

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestCreationAndCompletionValidation(t *testing.T) {
	require.NoError(t, ValidateCreation(Creation{Title: "Title", Description: "Details", Repository: "demo"}))
	for _, r := range []Creation{{}, {Title: " ", Description: "Details", Repository: "demo"}, {Title: "Title", Description: "Details", Repository: "bad/name"}, {Title: strings.Repeat("x", 16385), Description: "Details", Repository: "demo"}} {
		require.ErrorIs(t, ValidateCreation(r), ErrInvalid)
	}
	for _, s := range []string{"", " ", strings.Repeat("x", 16385)} {
		require.ErrorIs(t, ValidateSummary(s), ErrInvalid)
	}
	require.NoError(t, ValidateSummary("Done"))
}
