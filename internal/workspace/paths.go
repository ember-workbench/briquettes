package workspace

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"github.com/ember-workbench/briquettes/internal/contracts"
	"path/filepath"
)

const (
	EnvRoot            = "WORKSPACE_ROOT"
	DefaultRoot        = "output/workspaces"
	JobsDirectory      = "jobs"
	VisitsDirectory    = "visits"
	WorkspaceDirectory = "workspace"
	IdentityFile       = "identity.json"
	LockFile           = ".lock"
	VisitHashLength    = 16
)

func visitDirectory(root string, id contracts.WorkspaceID) string {
	data, _ := json.Marshal(id)
	sum := sha256.Sum256(data)
	hash := fmt.Sprintf("%x", sum)
	return filepath.Join(root, JobsDirectory, id.JobID, id.OwnerID, VisitsDirectory, hash[:VisitHashLength])
}
