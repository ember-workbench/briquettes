package codevisit

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestFormatCommitMessage(t *testing.T) {
	for _, tc := range []struct{ feedback, want string }{
		{"Add expiry coverage.", "fix(auth): preserve redirect\n\nSummary:\nPreserved destination.\n\nReview feedback:\nAdd expiry coverage."},
		{"", "fix(auth): preserve redirect\n\nSummary:\nPreserved destination."},
		{" \n", "fix(auth): preserve redirect\n\nSummary:\nPreserved destination."},
	} {
		message, err := FormatCommitMessage("fix(auth): preserve redirect", "Preserved destination.", tc.feedback)
		require.NoError(t, err)
		require.Equal(t, tc.want, message)
	}
	message, err := FormatCommitMessage("fix: Unicode", "First line\n第二行 $(literal) `text`", "Review\nMore")
	require.NoError(t, err)
	require.Equal(t, "fix: Unicode\n\nSummary:\nFirst line\n第二行 $(literal) `text`\n\nReview feedback:\nReview\nMore", message)
}

func TestFormatCommitMessageBounds(t *testing.T) {
	message, err := FormatCommitMessage(strings.Repeat("x", 256), strings.Repeat("s", 16384), strings.Repeat("f", 16384))
	require.NoError(t, err)
	require.Contains(t, message, strings.Repeat("s", 16384))
	require.Contains(t, message, strings.Repeat("f", 16384))
	for _, tc := range []struct{ title, summary, feedback string }{
		{"fix: title", "", ""}, {"fix: title", " \n", ""}, {"fix: title", "x\x00y", ""}, {"fix: title", "ok", "x\x00y"},
		{"fix: title", string([]byte{255}), ""}, {"fix: title", "ok", string([]byte{255})}, {"fix: title", strings.Repeat("s", 34816), ""},
	} {
		_, err := FormatCommitMessage(tc.title, tc.summary, tc.feedback)
		require.Error(t, err)
	}
}

func TestCommitTitleValidation(t *testing.T) {
	require.NoError(t, ValidateCommitTitle(strings.Repeat("x", 256)))
	for _, title := range []string{"", "  ", "fix: one\ntwo", "fix: one\rtwo", "fix\x00title", string([]byte{255}), strings.Repeat("x", 257), strings.Repeat("界", 86)} {
		require.Error(t, ValidateCommitTitle(title), "title %q", title)
	}
}
