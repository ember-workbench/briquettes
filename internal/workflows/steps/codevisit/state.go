package codevisit

import (
	"encoding/json"
	"os"
	"path/filepath"
)

// These records live beside the visit checkout. Their serialized layouts survive activity retries.
type repositoryState struct {
	Repository    string `json:"repository"`
	BaseBranch    string `json:"base_branch"`
	BaseCommit    string `json:"base_commit"`
	WorkingBranch string `json:"working_branch"`
	LastPushed    string `json:"last_pushed,omitempty"`
}

const (
	repositoryStateFile     = "factory-state.json"
	candidateStateFile      = "prepared-source.json"
	preparationFile         = "initialization.json"
	initializationDirectory = ".initializing"
	intentsDirectory        = "intents"
	commitIntentScope       = "standalone"
	commitMessagePattern    = ".commit-message-*"
	stateTempPattern        = ".state-*"
)

func statePath(repo string) string { return filepath.Join(filepath.Dir(repo), repositoryStateFile) }
func readState(repo string) (repositoryState, error) {
	var state repositoryState
	data, err := os.ReadFile(statePath(repo))
	if err != nil {
		return state, err
	}
	err = json.Unmarshal(data, &state)
	return state, err
}

func saveJSON(path string, value any) error {
	data, err := json.Marshal(value)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return err
	}
	f, err := os.CreateTemp(filepath.Dir(path), stateTempPattern)
	if err != nil {
		return err
	}
	defer func(path string) { _ = os.Remove(path) }(f.Name()) // Best-effort temporary-file cleanup.
	defer func(close func() error) { _ = close() }(f.Close)   // Best-effort cleanup.
	if _, err := f.Write(data); err != nil {
		return err
	}
	if err := f.Sync(); err != nil {
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	if err := os.Rename(f.Name(), path); err != nil {
		return err
	}
	dir, err := os.Open(filepath.Dir(path))
	if err != nil {
		return err
	}
	defer func(close func() error) { _ = close() }(dir.Close) // Best-effort cleanup.
	return dir.Sync()
}

func checkCandidate(candidate CandidateRef, state repositoryState) error {
	if candidate.Repository != state.Repository || candidate.BaseCommit != state.BaseCommit || candidate.WorkingBranch != state.WorkingBranch {
		return invalid("candidate repository/baseline/branch mismatch")
	}
	return nil
}

type preparation struct {
	InputDigest string          `json:"input_digest"`
	Source      CandidateRef    `json:"source"`
	State       repositoryState `json:"state"`
	Initialized bool            `json:"initialized"`
}

func candidateStatePath(repo string) string {
	return filepath.Join(filepath.Dir(repo), candidateStateFile)
}
func readCandidate(repo string) (CandidateRef, error) {
	var c CandidateRef
	data, err := os.ReadFile(candidateStatePath(repo))
	if err != nil {
		return c, err
	}
	err = json.Unmarshal(data, &c)
	return c, err
}

// commitIntent records a prepared commit before advancing the working branch.
// A retry can recover that exact object from either the parent or committed HEAD.
type commitIntent struct{ InputDigest, Parent, Commit string }

func readPreparation(path, digest string) (preparation, bool, error) {
	var value preparation
	data, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return value, false, nil
	}
	if err != nil {
		return value, false, err
	}
	if err = json.Unmarshal(data, &value); err != nil {
		return value, false, err
	}
	if value.InputDigest != digest {
		return value, false, invalid("preparation inputs changed")
	}
	return value, true, nil
}
func readCommitIntent(path, digest string) (commitIntent, bool, error) {
	var value commitIntent
	data, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return value, false, nil
	}
	if err != nil {
		return value, false, err
	}
	if err = json.Unmarshal(data, &value); err != nil {
		return value, false, err
	}
	if value.InputDigest != digest {
		return value, false, invalid("commit invocation inputs changed")
	}
	return value, true, nil
}
