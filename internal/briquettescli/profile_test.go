package briquettescli

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestProfilesPersistDefaultAndActiveConnections(t *testing.T) {
	configFile := filepath.Join(t.TempDir(), "settings", "config.json")
	t.Setenv("MR_CONFIG", configFile)
	t.Setenv("API_SERVICE_URL", "")
	t.Setenv("API_SERVICE_TOKEN", "")
	t.Setenv("MR_LAB_TOKEN", "lab-secret")
	t.Setenv("MR_PROFILE", "")
	calls := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		require.Equal(t, "Bearer lab-secret", r.Header.Get("Authorization"))
		_, _ = w.Write([]byte(`{"items":[],"next_cursor":""}`))
	}))
	defer server.Close()
	for _, args := range [][]string{
		{"profile", "set", "--url", server.URL, "--token-env", "MR_LAB_TOKEN"},
		{"repository", "list"},
		{"profile", "set", "--profile", "lab", "--url", server.URL, "--token-env", "MR_LAB_TOKEN"},
		{"profile", "use", "--profile", "lab"},
		{"repository", "list"},
	} {
		_, err := runCLI(context.Background(), args, &bytes.Buffer{}, &bytes.Buffer{})
		require.NoError(t, err)
	}
	require.Equal(t, 2, calls)
	data, err := os.ReadFile(configFile)
	require.NoError(t, err)
	require.NotContains(t, string(data), "lab-secret")
	var config map[string]any
	require.NoError(t, json.Unmarshal(data, &config))
	require.Equal(t, "lab", config["active_profile"])
	info, err := os.Stat(configFile)
	require.NoError(t, err)
	require.Equal(t, os.FileMode(0600), info.Mode().Perm())
}

func TestProfileAndURLPrecedence(t *testing.T) {
	t.Setenv("MR_CONFIG", filepath.Join(t.TempDir(), "config.json"))
	t.Setenv("API_SERVICE_URL", "")
	t.Setenv("MR_PROFILE", "")
	urls := make(chan string, 4)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		urls <- r.URL.Path
		_, _ = w.Write([]byte(`{"items":[]}`))
	}))
	defer server.Close()
	for _, args := range [][]string{
		{"profile", "set", "--url", server.URL + "/default"},
		{"profile", "set", "--profile", "lab", "--url", server.URL + "/lab"},
		{"repository", "list"},
		{"repository", "list", "--profile", "lab"},
	} {
		_, err := runCLI(context.Background(), args, &bytes.Buffer{}, &bytes.Buffer{})
		require.NoError(t, err)
	}
	t.Setenv("API_SERVICE_URL", server.URL+"/environment")
	_, err := runCLI(context.Background(), []string{"repository", "list", "--profile", "lab"}, &bytes.Buffer{}, &bytes.Buffer{})
	require.NoError(t, err)
	_, err = runCLI(context.Background(), []string{"repository", "list", "--profile", "lab", "--url", server.URL + "/explicit"}, &bytes.Buffer{}, &bytes.Buffer{})
	require.NoError(t, err)
	require.Equal(t, "/default/api/repositories", <-urls)
	require.Equal(t, "/lab/api/repositories", <-urls)
	require.Equal(t, "/environment/api/repositories", <-urls)
	require.Equal(t, "/explicit/api/repositories", <-urls)
}

func TestVersionShowsClientAndRunningAPI(t *testing.T) {
	t.Setenv("MR_CONFIG", filepath.Join(t.TempDir(), "config.json"))
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		require.Equal(t, "/api/service-info", r.URL.Path)
		_, _ = w.Write([]byte(`{"service":"software-factory","submit":"POST /api/executions","a2a":"POST /api/a2a","version":"v0.123.0","revision":"server-commit","modified":false,"contract_version":"3.0.0"}`))
	}))
	defer server.Close()
	var out bytes.Buffer
	code, err := runCLI(context.Background(), []string{"version", "--url", server.URL}, &out, &bytes.Buffer{})
	require.NoError(t, err)
	require.Zero(t, code)
	require.Contains(t, out.String(), "Client Version:")
	require.Contains(t, out.String(), "Server Version: v0.123.0")
	require.Contains(t, out.String(), "server-commit")
	require.Contains(t, out.String(), "API 3.0.0")
	require.Len(t, bytes.Split(bytes.TrimSpace(out.Bytes()), []byte("\n")), 2)
}

func TestDefaultConfigUsesDotConfigAndXDG(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Windows uses its platform config directory")
	}
	t.Setenv("MR_CONFIG", "")
	t.Setenv("XDG_CONFIG_HOME", "")
	home := t.TempDir()
	t.Setenv("HOME", home)
	path, err := profileConfigPath()
	require.NoError(t, err)
	require.Equal(t, filepath.Join(home, ".config", "briquettes", "config.json"), path)
	xdg := filepath.Join(t.TempDir(), "settings")
	t.Setenv("XDG_CONFIG_HOME", xdg)
	path, err = profileConfigPath()
	require.NoError(t, err)
	require.Equal(t, filepath.Join(xdg, "briquettes", "config.json"), path)
}
