package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestOptionalGitHubConnection(t *testing.T) {
	t.Setenv("GITHUB_APP_ID", "")
	t.Setenv("GITHUB_APP_PRIVATE_KEY_FILE", "")
	connection, err := githubConnection()
	require.NoError(t, err)
	require.Nil(t, connection)
	t.Setenv("GITHUB_APP_ID", "123")
	_, err = githubConnection()
	require.ErrorContains(t, err, "must be set together")
	path := filepath.Join(t.TempDir(), "key.pem")
	t.Setenv("GITHUB_APP_PRIVATE_KEY_FILE", path)
	_, err = githubConnection()
	require.ErrorContains(t, err, "open github app private key")
	require.NoError(t, os.WriteFile(path, []byte(strings.Repeat("x", 64*1024+1)), 0o600))
	_, err = githubConnection()
	require.ErrorContains(t, err, "exceeds size limit")
	require.NoError(t, os.WriteFile(path, []byte("invalid-key"), 0o600))
	_, err = githubConnection()
	require.ErrorContains(t, err, "parse private key")
	t.Setenv("GITHUB_APP_ID", "not-numeric")
	_, err = githubConnection()
	require.ErrorContains(t, err, "positive integer")
}
