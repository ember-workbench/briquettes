package gitops

import (
	"context"
	"os"
	"path/filepath"

	"example.com/software-factory/internal/contracts"
)

func (a *Activities) bundle(ctx context.Context, jobID, repo string) (contracts.ArtifactRef, error) {
	var ref contracts.ArtifactRef
	f, err := os.CreateTemp(filepath.Dir(repo), ".git-bundle-*")
	if err != nil {
		return ref, err
	}
	path := f.Name()
	f.Close()
	defer os.Remove(path)
	if _, err := a.git(ctx, repo, nil, "bundle", "create", path, "--all"); err != nil {
		return ref, err
	}
	f, err = os.Open(path)
	if err != nil {
		return ref, err
	}
	defer f.Close()
	return a.Artifacts.Put(ctx, jobID, "application/x-git-bundle", f)
}
