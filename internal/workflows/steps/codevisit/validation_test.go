package codevisit

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestRepositoryURLPolicy(t *testing.T) {
	for _, value := range []string{"https://github.com/a/b.git", "https://github.com/a/.git", "https://github.com/a/%25repo.git"} {
		require.NoError(t, validateRepository(value))
	}
	for _, value := range []string{"https://github.com/a/b.git?q=1", "https://github.com/a/b.git#ref", "https://user@github.com/a/b.git"} {
		require.Error(t, validateRepository(value))
	}
}
