package workspace

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"path/filepath"
)

const (
	// EnvRoot names the worker workspace root environment setting.
	EnvRoot = "WORKSPACE_ROOT"
	// DefaultRoot selects the workspace root when deployment configuration omits it.
	DefaultRoot = "output/workspaces"
	// ExecutionsDirectory groups private workspaces by application execution identity.
	ExecutionsDirectory = "executions"
	// VisitsDirectory groups a workspace owner's separately addressed step visits.
	VisitsDirectory = "visits"
	// WorkspaceDirectory contains the leased repository or report working files.
	WorkspaceDirectory = "workspace"
	// IdentityFile stores the full workspace identity used to detect addressing mismatches.
	IdentityFile = "identity.json"
	// LockFile names the file used to hold the exclusive visit lease.
	LockFile = ".lock"
	// VisitHashLength bounds the hexadecimal identity hash used in visit directory names.
	VisitHashLength = 16
)

func visitDirectory(root string, id ID) string {
	data, _ := json.Marshal(id)
	sum := sha256.Sum256(data)
	hash := fmt.Sprintf("%x", sum)
	return filepath.Join(root, ExecutionsDirectory, id.ExecutionID, id.OwnerID, VisitsDirectory, hash[:VisitHashLength])
}
