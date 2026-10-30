package github

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ember-workbench/briquettes/pkg/git"
)

func TestGitValueValidation(t *testing.T) {
	for _, tc := range []struct {
		value       string
		git, github bool
	}{
		{strings.Repeat("a", 40), true, true}, {strings.Repeat("a", 64), true, false},
		{strings.Repeat("A", 40), false, true}, {"--all", false, false}, {"", false, false},
	} {
		require.Equal(t, tc.git, git.ValidCommit(tc.value))
		require.Equal(t, tc.github, ValidCommit(tc.value))
	}
	name, err := RepositoryName("https://github.com/a/b.git")
	require.NoError(t, err)
	require.Equal(t, "a/b", name)
	for _, value := range []string{"https://github.com/a/.git", "https://github.com/a/%25repo.git", "https://github.com/a/b?q=1", "https://github.com/a/b#ref", "https://user@github.com/a/b", "https://example.com/a/b"} {
		_, err := RepositoryName(value)
		require.Error(t, err)
	}
	_, err = ParseURL("https://user@github.com/a/b")
	require.Error(t, err)
}
