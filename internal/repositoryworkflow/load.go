// Package repositoryworkflow reads one conventional workflow file through Git.
package repositoryworkflow

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/ember-workbench/briquettes/internal/contracts"
	"github.com/ember-workbench/briquettes/internal/definition"
)

// LoadTimeout bounds repository workflow retrieval, including all Git subprocesses.
const LoadTimeout = 30 * time.Second

const (
	gitModeRegular    = "100644"
	gitModeExecutable = "100755"
	gitObjectBlob     = "blob"
)

// ErrInvalidSource identifies invalid locators, missing workflow files, or invalid definitions.
var ErrInvalidSource = errors.New("invalid workflow source")

// Loaded pairs a parsed workflow with its immutable source coordinates.
type Loaded struct {
	Definition contracts.Definition
	Source     contracts.WorkflowSource
}

// Loader retrieves workflow definitions through the configured Git transport.
type Loader struct{ TempDir string }

// Load reads the conventional workflow file from the requested branch and records its commit.
func (l *Loader) Load(ctx context.Context, repository, baseBranch, name string) (Loaded, error) {
	var result Loaded
	job := contracts.Job{Inputs: map[string]string{contracts.FieldRepository: repository, contracts.FieldBaseBranch: baseBranch}, Workflow: name}
	if err := definition.ValidateLocator(job); err != nil {
		return result, fmt.Errorf("%w: %v", ErrInvalidSource, err)
	}
	ctx, cancel := context.WithTimeout(ctx, LoadTimeout)
	defer cancel()
	dir, err := os.MkdirTemp(l.TempDir, "midnight-workflow-")
	if err != nil {
		return result, err
	}
	defer os.RemoveAll(dir)
	if _, err := git(ctx, dir, io.Discard, "init", "--bare", "."); err != nil {
		return result, fmt.Errorf("initialize workflow fetch: %w", err)
	}
	ref := contracts.GitBranchRefPrefix + baseBranch
	stderr, err := git(ctx, dir, io.Discard, "fetch", "--depth=1", "--no-tags", "--", repository, ref)
	if err != nil {
		if strings.Contains(stderr, "fatal: couldn't find remote ref "+ref) {
			return result, fmt.Errorf("%w: base branch %q does not exist", ErrInvalidSource, baseBranch)
		}
		return result, fmt.Errorf("fetch workflow branch: %w", err)
	}
	var out bytes.Buffer
	if _, err := git(ctx, dir, &out, "rev-parse", "--verify", "FETCH_HEAD^{commit}"); err != nil {
		return result, err
	}
	commit := strings.TrimSpace(out.String())
	path := contracts.WorkflowDirectory + "/" + name + contracts.WorkflowExtension
	out.Reset()
	if _, err := git(ctx, dir, &out, "ls-tree", "-z", commit, "--", path); err != nil {
		return result, err
	}
	fields := strings.Fields(out.String())
	if len(fields) != 4 || fields[1] != gitObjectBlob || (fields[0] != gitModeRegular && fields[0] != gitModeExecutable) {
		return result, fmt.Errorf("%w: workflow %q must exist as a regular file", ErrInvalidSource, path)
	}
	blob := fields[2]
	out.Reset()
	if _, err := git(ctx, dir, &out, "cat-file", "-s", blob); err != nil {
		return result, err
	}
	size, err := strconv.ParseInt(strings.TrimSpace(out.String()), 10, 64)
	if err != nil {
		return result, fmt.Errorf("read workflow size: %w", err)
	}
	if size > definition.MaxFileSize {
		return result, fmt.Errorf("%w: workflow exceeds %d bytes", ErrInvalidSource, definition.MaxFileSize)
	}
	out.Reset()
	if _, err := git(ctx, dir, &out, "cat-file", "blob", blob); err != nil {
		return result, err
	}
	d, err := definition.Parse(out.Bytes())
	if err != nil {
		return result, fmt.Errorf("%w: %v", ErrInvalidSource, err)
	}
	if d.Name != name {
		return result, fmt.Errorf("%w: workflow name %q does not match requested %q", ErrInvalidSource, d.Name, name)
	}
	return Loaded{Definition: d, Source: contracts.WorkflowSource{Repository: repository, BaseBranch: baseBranch, Commit: commit, Path: path}}, nil
}
