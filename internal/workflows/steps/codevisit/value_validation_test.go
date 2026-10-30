package codevisit

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestCommitMessageValidation(t *testing.T) {
	require.NoError(t, ValidateCommitMessage(strings.Repeat("x", 34816)))
	for _, message := range []string{"", " \n", "fix\x00task", string([]byte{255}), strings.Repeat("x", 34817)} {
		require.Error(t, ValidateCommitMessage(message))
	}
}
