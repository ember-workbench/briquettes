package workspace

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"path/filepath"
)

const (
	EnvRoot            = "WORKSPACE_ROOT"
	DefaultRoot        = "output/workspaces"
	RunsDirectory      = "runs"
	VisitsDirectory    = "visits"
	WorkspaceDirectory = "workspace"
	IdentityFile       = "identity.json"
	LockFile           = ".lock"
	VisitHashLength    = 16
)

func visitDirectory(root string, id ID) string {
	data, _ := json.Marshal(id)
	sum := sha256.Sum256(data)
	hash := fmt.Sprintf("%x", sum)
	return filepath.Join(root, RunsDirectory, id.RunID, id.OwnerID, VisitsDirectory, hash[:VisitHashLength])
}
