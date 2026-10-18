package gitops

import (
	"strings"

	"github.com/ember-workbench/briquettes/internal/contracts"
)

func validateRepository(repository string) error {
	u, err := contracts.ParseGitHubURL(repository)
	if err != nil || u.RawQuery != "" || u.Fragment != "" || len(strings.Split(strings.Trim(u.Path, "/"), "/")) != 2 {
		return invalid("expected canonical GitHub repository")
	}
	return nil
}

func validateCandidate(candidate contracts.CandidateRef) error {
	if !contracts.ValidBranch(candidate.WorkingBranch) {
		return invalid("invalid candidate working branch")
	}
	if err := validateRepository(candidate.Repository); err != nil {
		return err
	}
	if !contracts.ValidGitCommit(candidate.Commit) || !contracts.ValidGitCommit(candidate.BaseCommit) {
		return invalid("invalid candidate commit or baseline")
	}
	return nil
}

func validateCheckoutInput(input contracts.CheckoutInput) error {
	if input.Candidate != nil {
		if err := validateCandidate(*input.Candidate); err != nil {
			return err
		}
		if (input.Repository != "" && input.Repository != input.Candidate.Repository) || (input.WorkingBranch != "" && input.WorkingBranch != input.Candidate.WorkingBranch) {
			return invalid("candidate conflicts with repository or working branch")
		}
		if input.BaseBranch != "" && (!contracts.ValidBranch(input.BaseBranch) || input.BaseBranch == input.Candidate.WorkingBranch) {
			return invalid("invalid base or working branch")
		}
	} else {
		if err := validateRepository(input.Repository); err != nil {
			return err
		}
		if !contracts.ValidBranch(input.BaseBranch) || !contracts.ValidBranch(input.WorkingBranch) || input.BaseBranch == input.WorkingBranch {
			return invalid("invalid base or working branch")
		}
	}
	return nil
}
