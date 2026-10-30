package main

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestTaskInputs(t *testing.T) {
	require.Equal(t, map[string]string{"task_title": "Fix login", "working_branch": "fix/login"}, taskInputs("Fix login", "", "fix/login", ""))
	require.Equal(t, map[string]string{"task_title": "Fix login", "task_description": "First line\n第二行", "working_branch": "fix/login", "issue_url": "https://example.com/1"}, taskInputs("Fix login", "First line\n第二行", "fix/login", "https://example.com/1"))
}
