package gitops

import (
	"bytes"
	"context"
	"example.com/software-factory/internal/process"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"

	"example.com/software-factory/internal/artifact"
	"example.com/software-factory/internal/contracts"
)

// Materializer reads portable candidates into a receiving worker's own checkout.
// It implements the agent's consumer-side reader interface without importing it.
type Materializer struct{ Artifacts *artifact.Store }

var commitPattern = regexp.MustCompile(`^(?:[a-f0-9]{40}|[a-f0-9]{64})$`)

func (m Materializer) Materialize(ctx context.Context, jobID string, candidate contracts.CandidateRef, destination string) error {
	if candidate.GitArtifact.MediaType != "application/x-git-bundle" || !commitPattern.MatchString(candidate.Commit) || !commitPattern.MatchString(candidate.BaseCommit) {
		return invalid("invalid portable candidate")
	}
	source, err := m.Artifacts.Open(ctx, jobID, candidate.GitArtifact)
	if err != nil {
		return err
	}
	defer source.Close()
	if err := os.MkdirAll(destination, 0700); err != nil {
		return err
	}
	bundle, err := os.CreateTemp(filepath.Dir(destination), ".review-bundle-*")
	if err != nil {
		return err
	}
	defer os.Remove(bundle.Name())
	if _, err := io.Copy(bundle, source); err != nil {
		bundle.Close()
		return err
	}
	if err := bundle.Close(); err != nil {
		return err
	}
	entries, err := os.ReadDir(destination)
	if err != nil {
		return err
	}
	for _, entry := range entries {
		if err := os.RemoveAll(filepath.Join(destination, entry.Name())); err != nil {
			return err
		}
	}
	run := func(dir string, args ...string) error {
		cmd := exec.CommandContext(ctx, "git", append([]string{"-c", "core.hooksPath=/dev/null"}, args...)...)
		cmd.Dir = dir
		var output bytes.Buffer
		cmd.Stdout, cmd.Stderr = &output, &output
		err := process.Run(ctx, cmd)
		if err != nil {
			return fmt.Errorf("materialize candidate: %w: %s", err, output.String())
		}
		return nil
	}
	if err := run(filepath.Dir(destination), "clone", "--no-checkout", bundle.Name(), destination); err != nil {
		return err
	}
	if err := run(destination, "cat-file", "-e", candidate.BaseCommit+"^{commit}"); err != nil {
		return err
	}
	return run(destination, "checkout", "--detach", candidate.Commit)
}
