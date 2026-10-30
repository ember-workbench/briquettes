package harness

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	agentconfig "github.com/ember-workbench/briquettes/internal/agent/config"
)

const (
	codexCommand               = "codex"
	codexTempPattern           = "factory-codex-"
	codexAnswerFile            = "answer.json"
	codexSchemaFile            = "review-schema.json"
	codexSandboxFullAccess     = agentconfig.CodexSandboxFullAccess
	codexSandboxReadOnly       = agentconfig.CodexSandboxReadOnly
	codexSandboxWorkspaceWrite = agentconfig.CodexSandboxWorkspaceWrite
	codexMultiAgentFeature     = "multi_agent"
	codexProviderID            = "factory_gateway"
	codexProviderPrefix        = "model_providers." + codexProviderID + "."
)

func (briquettes *Briquettes) runCodex(ctx context.Context, request Request, reviewing bool) (string, error) {
	// Codex writes its final answer to a file. Keep protocol output and the
	// review schema outside the repository being edited or inspected.
	scratch, err := os.MkdirTemp("", codexTempPattern)
	if err != nil {
		return "", fmt.Errorf("create Codex scratch directory: %w", err)
	}
	defer os.RemoveAll(scratch)

	answerPath := filepath.Join(scratch, codexAnswerFile)
	approval := agentconfig.CodexApprovalNever
	sandbox := briquettes.codexSandbox(reviewing)
	if request.Runtime != nil {
		policy := request.Runtime.Codex.WithDefaults()
		approval, sandbox = policy.ApprovalPolicy, policy.SandboxMode
	}
	args := []string{
		"-a", approval,
		"exec",
		"--json",
		"--color", "never",
		"--sandbox", sandbox,
		"--output-last-message", answerPath,
	}
	if request.Runtime != nil {
		policy := request.Runtime.Codex.WithDefaults()
		featureFlag := "--disable"
		if *policy.MultiAgent {
			featureFlag = "--enable"
		}
		// Explicit CLI selection wins over configuration in a trusted checkout.
		args = append(args, featureFlag, codexMultiAgentFeature)
	}
	args = append(args, briquettes.codexProviderArgs()...)

	schema := request.ResultSchema
	if len(schema) > 0 {
		schemaPath := filepath.Join(scratch, codexSchemaFile)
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
	processErr := briquettes.execute(ctx, request, codexCommand, args)
	answer, err := os.ReadFile(answerPath)
	if processErr != nil {
		return string(answer), processErr
	}
	if err != nil {
		return "", fmt.Errorf("read Codex final response: %w", err)
	}
	return string(answer), nil
}

func (briquettes *Briquettes) codexSandbox(reviewing bool) string {
	// Docker is the outer boundary in the default demo. This is appropriate for
	// trusted local jobs, not mutually untrusted tenants sharing one worker.
	if briquettes.config.ExternalSandbox {
		return codexSandboxFullAccess
	}
	if reviewing {
		return codexSandboxReadOnly
	}
	return codexSandboxWorkspaceWrite
}

func (briquettes *Briquettes) codexProviderArgs() []string {
	baseURL := strings.TrimRight(briquettes.config.BaseURL, "/")
	if baseURL == "" {
		return nil
	}

	// Select a provider explicitly. Merely exporting OPENAI_BASE_URL allowed
	// this Codex version to use its built-in OpenAI endpoint and auth instead.
	return []string{
		"-c", "model_provider=" + strconv.Quote(codexProviderID),
		"-c", codexProviderPrefix + `name="Factory gateway"`,
		"-c", codexProviderPrefix + "base_url=" + strconv.Quote(baseURL),
		"-c", codexProviderPrefix + `wire_api="responses"`,
		"-c", codexProviderPrefix + "env_key=" + strconv.Quote(EnvCodexAPIKey),
		"-c", codexProviderPrefix + "requires_openai_auth=false",
		"-c", codexProviderPrefix + "supports_websockets=false",
		"-c", `web_search="disabled"`,
	}
}
