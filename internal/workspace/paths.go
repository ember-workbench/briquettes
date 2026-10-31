package workspace

import (
	"fmt"
	stepcontract "github.com/ember-workbench/briquettes/internal/workflows/steps"
	"path/filepath"
)

const (
	// EnvRoot names the worker workspace root environment setting.
	EnvRoot = "WORKSPACE_ROOT"
	// DefaultRoot selects the workspace root when deployment configuration omits it.
	DefaultRoot = "output/workspaces"
	// ExecutionsDirectory groups private workspaces by application execution identity.
	ExecutionsDirectory = "executions"
	// WorkspacesDirectory groups independently selected execution directories.
	WorkspacesDirectory = "workspaces"
	// WorkspaceDirectory contains the leased repository or report working files.
	WorkspaceDirectory = "workspace"
	// IdentityFile stores the full workspace identity used to detect addressing mismatches.
	IdentityFile = "identity.json"
	// LockFile names the file used to hold the exclusive workspace lease.
	LockFile = ".lock"
)

func workspaceDirectory(root string, id ID) string {
	return filepath.Join(root, ExecutionsDirectory, id.ExecutionID, id.Group, WorkspacesDirectory, id.Name)
}

// ExecutionDirectory resolves the complete transferable state for an execution/group.
func ExecutionDirectory(root, executionID, group string) (string, error) {
	if !stepcontract.ValidID(executionID) || !stepcontract.ValidID(group) {
		return "", fmt.Errorf("invalid execution workspace identity")
	}
	return filepath.Join(root, ExecutionsDirectory, executionID, group), nil
}
