package codevisit

import (
	"strings"

	"github.com/ember-workbench/briquettes/pkg/git"
	"github.com/ember-workbench/briquettes/pkg/github"
)

func validateRepository(repository string) error {
	u, err := github.ParseURL(repository)
	if err != nil || u.RawQuery != "" || u.Fragment != "" || len(strings.Split(strings.Trim(u.Path, "/"), "/")) != 2 {
		return invalid("expected canonical GitHub repository")
	}
	return nil
}

// ValidateCandidate checks the repository, base/commit identities and working branch of a candidate.
func ValidateCandidate(candidate CandidateRef) error {
	if !git.ValidBranch(candidate.WorkingBranch) {
		return invalid("invalid candidate working branch")
	}
	if err := validateRepository(candidate.Repository); err != nil {
		return err
	}
	if !git.ValidCommit(candidate.Commit) || !git.ValidCommit(candidate.BaseCommit) {
		return invalid("invalid candidate commit or baseline")
	}
	return nil
}

func validateCheckoutInput(input CheckoutInput) error {
	if (input.SourceWorkspace != "" || input.Source != nil) && input.Candidate == nil {
		return invalid("local source workspace requires an exact candidate")
	}
	if input.Candidate != nil {
		if err := ValidateCandidate(*input.Candidate); err != nil {
			return err
		}
		if (input.Repository != "" && input.Repository != input.Candidate.Repository) || (input.WorkingBranch != "" && input.WorkingBranch != input.Candidate.WorkingBranch) {
			return invalid("candidate conflicts with repository or working branch")
		}
		if input.BaseBranch != "" && (!git.ValidBranch(input.BaseBranch) || input.BaseBranch == input.Candidate.WorkingBranch) {
			return invalid("invalid base or working branch")
		}
	} else {
		if err := validateRepository(input.Repository); err != nil {
			return err
		}
		if !git.ValidBranch(input.BaseBranch) || !git.ValidBranch(input.WorkingBranch) || input.BaseBranch == input.WorkingBranch {
			return invalid("invalid base or working branch")
		}
	}
	return nil
}
