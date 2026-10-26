package harness

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/ember-workbench/briquettes/internal/agentconfig"
)

const claudeMCPToolPrefix = "mcp__"

type claudeHTTPServer struct {
	Type    string            `json:"type"`
	URL     string            `json:"url"`
	Headers map[string]string `json:"headers,omitempty"`
}

func writeClaudeConfig(dir string, runtime *agentconfig.Runtime) error {
	settings := struct {
		Model string            `json:"model"`
		Env   map[string]string `json:"env"`
	}{Model: runtime.Model, Env: map[string]string{EnvClaudeBaseURL: runtime.Provider.URL, EnvClaudeAPIKey: ""}}
	if err := writeClaudeJSON(filepath.Join(dir, claudeSettingsFile), settings); err != nil {
		return err
	}
	servers := make(map[string]claudeHTTPServer, len(runtime.MCPServers))
	for name, server := range runtime.MCPServers {
		native := claudeHTTPServer{Type: "http", URL: server.URL}
		if server.BearerTokenEnv != "" {
			token := os.Getenv(server.BearerTokenEnv)
			if token == "" {
				return fmt.Errorf("missing MCP credential %s", server.BearerTokenEnv)
			}
			native.Headers = map[string]string{"Authorization": "Bearer " + token}
		}
		servers[name] = native
	}
	return writeClaudeJSON(filepath.Join(dir, claudeMCPFile), struct {
		Servers map[string]claudeHTTPServer `json:"mcpServers"`
	}{servers})
}

func writeClaudeJSON(path string, value any) error {
	data, err := json.Marshal(value)
	if err != nil {
		return fmt.Errorf("encode Claude invocation configuration: %w", err)
	}
	if err := os.WriteFile(path, data, 0600); err != nil {
		return fmt.Errorf("write Claude invocation configuration: %w", err)
	}
	return nil
}

func claudeRuntimeArgs(request Request) ([]string, []string) {
	if request.Runtime == nil {
		return nil, nil
	}
	args := []string{"--setting-sources", "", "--settings", filepath.Join(request.SessionDir, claudeSettingsFile), "--strict-mcp-config", "--mcp-config", filepath.Join(request.SessionDir, claudeMCPFile)}
	if request.Runtime.ReasoningEffort != "" {
		args = append(args, "--effort", request.Runtime.ReasoningEffort)
	}
	tools := []string{}
	for name, server := range request.Runtime.MCPServers {
		for _, tool := range server.Tools {
			tools = append(tools, strings.Join([]string{claudeMCPToolPrefix + name, tool}, "__"))
		}
	}
	slices.Sort(tools)
	return args, tools
}
