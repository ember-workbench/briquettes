package contracts

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestGitValueValidation(t *testing.T) {
	for _, tc := range []struct {
		value       string
		git, github bool
	}{
		{strings.Repeat("a", 40), true, true}, {strings.Repeat("a", 64), true, false},
		{strings.Repeat("A", 40), false, true}, {"--all", false, false}, {"", false, false},
	} {
		require.Equal(t, tc.git, ValidGitCommit(tc.value))
		require.Equal(t, tc.github, ValidGitHubCommit(tc.value))
	}
	name, err := GitHubRepositoryName("https://github.com/a/b.git")
	require.NoError(t, err)
	require.Equal(t, "a/b", name)
	for _, value := range []string{"https://github.com/a/.git", "https://github.com/a/%25repo.git", "https://github.com/a/b?q=1", "https://github.com/a/b#ref", "https://user@github.com/a/b", "https://example.com/a/b"} {
		_, err := GitHubRepositoryName(value)
		require.Error(t, err)
	}
	_, err = ParseGitHubURL("https://user@github.com/a/b")
	require.Error(t, err)
}

func TestCommitMessageValidation(t *testing.T) {
	require.NoError(t, ValidateCommitMessage(strings.Repeat("x", 8192)))
	for _, message := range []string{"", " \n", "fix\x00task", string([]byte{255}), strings.Repeat("x", 8193)} {
		require.Error(t, ValidateCommitMessage(message))
	}
}
