package main

import (
	"errors"
	"fmt"
	"io"
	"os"
	"strconv"

	"github.com/ember-workbench/briquettes/internal/githubapp"
	"github.com/ember-workbench/briquettes/internal/server"
)

const (
	envGitHubAppID   = "GITHUB_APP_ID"
	envGitHubKeyFile = "GITHUB_APP_PRIVATE_KEY_FILE"
	privateKeyLimit  = 64 << 10
)

func githubConnection() (server.GitHubReader, error) {
	appIDText, keyPath := os.Getenv(envGitHubAppID), os.Getenv(envGitHubKeyFile)
	if appIDText == "" && keyPath == "" {
		return nil, nil
	}
	if appIDText == "" || keyPath == "" {
		return nil, fmt.Errorf("%s and %s must be set together", envGitHubAppID, envGitHubKeyFile)
	}
	appID, err := strconv.ParseInt(appIDText, 10, 64)
	if err != nil || appID <= 0 {
		return nil, fmt.Errorf("%s must be a positive integer", envGitHubAppID)
	}
	file, err := os.Open(keyPath)
	if err != nil {
		return nil, fmt.Errorf("open github app private key: %w", err)
	}
	key, readErr := io.ReadAll(io.LimitReader(file, privateKeyLimit+1))
	if err := errors.Join(readErr, file.Close()); err != nil {
		return nil, fmt.Errorf("read github app private key: %w", err)
	}
	if len(key) > privateKeyLimit {
		return nil, errors.New("github app private key exceeds size limit")
	}
	return githubapp.New(appID, key)
}
