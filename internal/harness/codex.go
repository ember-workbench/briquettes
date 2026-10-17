package harness

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

func (briquettes *Briquettes) runCodex(ctx context.Context, request Request, reviewing bool) (string, error) {
	// Codex writes its final answer to a file. Keep protocol output and the
	// review schema outside the repository being edited or inspected.
	scratch, err := os.MkdirTemp("", "factory-codex-")
	if err != nil {
		return "", fmt.Errorf("create Codex scratch directory: %w", err)
	}
	defer os.RemoveAll(scratch)

	answerPath := filepath.Join(scratch, "answer.json")
	args := []string{
		"-a", "never",
		"exec",
		"--ephemeral",
		"--color", "never",
		"--sandbox", briquettes.codexSandbox(reviewing),
		"--output-last-message", answerPath,
	}
	args = append(args, briquettes.codexProviderArgs()...)

	schema := request.ResultSchema
	if len(schema) > 0 {
		schemaPath := filepath.Join(scratch, "review-schema.json")
		if err := os.WriteFile(schemaPath, schema, 0600); err != nil {
			return "", fmt.Errorf("write review schema: %w", err)
		}
		args = append(args, "--output-schema", schemaPath)
	}
	if briquettes.config.Model != "" {
		args = append(args, "--model", briquettes.config.Model)
	}

	// '-' reads the task from stdin. Task text is never parsed as CLI options.
	args = append(args, "-")
	if err := briquettes.execute(ctx, request, "codex", args); err != nil {
		return "", err
	}
	answer, err := os.ReadFile(answerPath)
	if err != nil {
		return "", fmt.Errorf("read Codex final response: %w", err)
	}
	return string(answer), nil
}

func (briquettes *Briquettes) codexSandbox(reviewing bool) string {
	// Docker is the outer boundary in the default demo. This is appropriate for
	// trusted local jobs, not mutually untrusted tenants sharing one worker.
	if briquettes.config.ExternalSandbox {
		return "danger-full-access"
	}
	if reviewing {
		return "read-only"
	}
	return "workspace-write"
}

func (briquettes *Briquettes) codexProviderArgs() []string {
	baseURL := strings.TrimRight(briquettes.config.BaseURL, "/")
	if baseURL == "" {
		return nil
	}

	// Select a provider explicitly. Merely exporting OPENAI_BASE_URL allowed
	// this Codex version to use its built-in OpenAI endpoint and auth instead.
	return []string{
		"-c", `model_provider="factory_gateway"`,
		"-c", `model_providers.factory_gateway.name="Factory gateway"`,
		"-c", "model_providers.factory_gateway.base_url=" + strconv.Quote(baseURL),
		"-c", `model_providers.factory_gateway.wire_api="responses"`,
		"-c", `model_providers.factory_gateway.env_key="CODEX_API_KEY"`,
		"-c", "model_providers.factory_gateway.requires_openai_auth=false",
		"-c", "model_providers.factory_gateway.supports_websockets=false",
		"-c", `web_search="disabled"`,
	}
}
