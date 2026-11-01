package harness

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
)

const (
	codexCommand           = "codex"
	codexTempPattern       = "factory-codex-"
	codexAnswerFile        = "answer.json"
	codexSchemaFile        = "review-schema.json"
	codexMultiAgentFeature = "multi_agent"
	codexProviderID        = "factory_gateway"
)

func (briquettes *Briquettes) runCodex(ctx context.Context, request Request) (string, error) {
	// Codex writes its final answer to a file. Keep protocol output and the
	// review schema outside the repository being edited or inspected.
	scratch, err := os.MkdirTemp("", codexTempPattern)
	if err != nil {
		return "", fmt.Errorf("create Codex scratch directory: %w", err)
	}
	defer func(path string) { _ = os.RemoveAll(path) }(scratch) // Best-effort temporary-file cleanup.

	answerPath := filepath.Join(scratch, codexAnswerFile)
	policy := request.Runtime.Codex.WithDefaults()
	approval, sandbox := policy.ApprovalPolicy, policy.SandboxMode
	args := []string{
		"-a", approval,
		"exec",
		"--json",
		"--color", "never",
		"--sandbox", sandbox,
		"--output-last-message", answerPath,
	}
	if request.ResumeID != "" {
		args = []string{
			"-a", approval,
			"-c", "sandbox_mode=" + strconv.Quote(sandbox),
			"exec", "resume", "--json",
			"--output-last-message", answerPath,
		}
	}
	featureFlag := "--disable"
	if *policy.MultiAgent {
		featureFlag = "--enable"
	}
	// Explicit CLI selection wins over configuration in a trusted checkout.
	args = append(args, featureFlag, codexMultiAgentFeature)

	schema := request.ResultSchema
	if len(schema) > 0 {
		schemaPath := filepath.Join(scratch, codexSchemaFile)
		if err := os.WriteFile(schemaPath, schema, 0600); err != nil {
			return "", fmt.Errorf("write review schema: %w", err)
		}
		args = append(args, "--output-schema", schemaPath)
	}

	// '-' reads the task from stdin. Task text is never parsed as CLI options.
	if request.ResumeID != "" {
		args = append(args, request.ResumeID)
	}
	args = append(args, "-")
	processErr := briquettes.execute(ctx, request, codexCommand, args, pipeStdout)
	answer, err := os.ReadFile(answerPath)
	if processErr != nil {
		return string(answer), processErr
	}
	if err != nil {
		return "", fmt.Errorf("read Codex final response: %w", err)
	}
	return string(answer), nil
}
