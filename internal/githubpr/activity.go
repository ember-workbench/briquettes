// Package githubpr reconciles pull requests without a workspace or agent session.
package githubpr

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/url"
	"strings"

	"github.com/ember-workbench/briquettes/internal/contracts"
	"go.temporal.io/sdk/temporal"
)

type Commander interface {
	Output(context.Context, ...string) ([]byte, error)
}

// Activities publishes through the GitHub API with no checkout or model harness.
// Its worker needs PR permissions independently of any agent worker’s Git transport.
type Activities struct{ Command Commander }
type pullRequest struct {
	Number   int     `json:"number"`
	URL      string  `json:"html_url"`
	State    string  `json:"state"`
	MergedAt *string `json:"merged_at"`
	Head     prRef   `json:"head"`
	Base     prRef   `json:"base"`
}
type prRef struct {
	SHA  string `json:"sha"`
	Ref  string `json:"ref"`
	Repo struct {
		FullName string `json:"full_name"`
	} `json:"repo"`
}

func invalid(message string) error {
	return temporal.NewNonRetryableApplicationError(message, "InvalidGitHubPR", nil)
}

// Create reconciles a matching open PR for an already-pushed candidate and returns
// its URL. Branch/SHA checks prevent publishing a different candidate; uncertain
// creation responses are followed by lookup before an activity retry can create.
func (a Activities) Create(ctx context.Context, i contracts.PRInput) (contracts.PRResult, error) {
	var zero contracts.PRResult
	u, err := url.Parse(i.Candidate.Repository)
	if err != nil || u.Scheme != "https" || u.Host != "github.com" || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return zero, invalid("PR requires a canonical GitHub repository")
	}
	repo := strings.TrimSuffix(strings.Trim(u.Path, "/"), ".git")
	parts := strings.Split(repo, "/")
	if len(parts) != 2 || parts[0] == "" || parts[1] == "" || strings.ContainsAny(repo, "%?#\\") {
		return zero, invalid("invalid GitHub repository")
	}
	if _, err := hex.DecodeString(i.Candidate.Commit); err != nil || len(i.Candidate.Commit) != contracts.GitSHA1HexLength {
		return zero, invalid("PR requires an exact GitHub commit SHA")
	}
	if !contracts.ValidBranch(i.Candidate.WorkingBranch) || !contracts.ValidBranch(i.BaseBranch) || i.Candidate.WorkingBranch == i.BaseBranch {
		return zero, invalid("invalid PR head or base branch")
	}
	title := ""
	for _, line := range strings.Split(i.Title, "\n") {
		if line = strings.TrimSpace(line); line != "" {
			title = line
			break
		}
	}
	if title == "" {
		return zero, invalid("PR title is blank")
	}
	if r := []rune(title); len(r) > 256 {
		title = string(r[:256])
	}
	if err := a.verifyBranch(ctx, repo, i.Candidate); err != nil {
		return zero, err
	}
	existing, err := a.find(ctx, repo, parts[0], i)
	if err != nil {
		return zero, err
	}
	if existing != nil {
		return a.result(ctx, repo, i, *existing)
	}
	var created pullRequest
	createErr := a.read(ctx, &created, "api", "--method", "POST", "repos/"+repo+"/pulls", "-f", "head="+i.Candidate.WorkingBranch, "-f", "base="+i.BaseBranch, "-f", "title="+title, "-f", "body="+i.Body)
	if createErr != nil {
		if ctx.Err() != nil {
			return zero, ctx.Err()
		}
		// GitHub may have accepted the write even if its response was lost, or
		// another attempt may have won a duplicate-create race.
		recovered, lookupErr := a.find(ctx, repo, parts[0], i)
		if lookupErr != nil {
			// Retry classification follows the reconciliation failure: a duplicate
			// POST response does not make a subsequent rate-limited read permanent.
			return zero, fmt.Errorf("PR creation: %v; reconciliation: %w", createErr, lookupErr)
		}
		if recovered == nil {
			return zero, createErr
		}
		created = *recovered
	}
	return a.result(ctx, repo, i, created)
}
func (a Activities) verifyBranch(ctx context.Context, repo string, c contracts.CandidateRef) error {
	var branch struct {
		Commit struct {
			SHA string `json:"sha"`
		} `json:"commit"`
	}
	if err := a.read(ctx, &branch, "api", "repos/"+repo+"/branches/"+url.PathEscape(c.WorkingBranch)); err != nil {
		return err
	}
	if branch.Commit.SHA != c.Commit {
		return invalid("PR head branch no longer points at the candidate commit")
	}
	return nil
}
func (a Activities) find(ctx context.Context, repo, owner string, i contracts.PRInput) (*pullRequest, error) {
	q := url.Values{"state": {"all"}, "head": {owner + ":" + i.Candidate.WorkingBranch}, "base": {i.BaseBranch}, "per_page": {"100"}}
	var pages [][]pullRequest
	if err := a.read(ctx, &pages, "api", "--paginate", "--slurp", "repos/"+repo+"/pulls?"+q.Encode()); err != nil {
		return nil, err
	}
	var found *pullRequest
	for _, page := range pages {
		for _, p := range page {
			if err := validatePR(repo, i, p); err != nil {
				return nil, err
			}
			if found != nil {
				return nil, invalid("multiple matching PRs for candidate branch")
			}
			copy := p
			found = &copy
		}
	}
	return found, nil
}
func validatePR(repo string, i contracts.PRInput, p pullRequest) error {
	if p.Head.SHA != i.Candidate.Commit || p.Head.Ref != i.Candidate.WorkingBranch || p.Base.Ref != i.BaseBranch || !strings.EqualFold(p.Head.Repo.FullName, repo) || !strings.EqualFold(p.Base.Repo.FullName, repo) {
		return invalid("PR identity does not match candidate repository, branches, and SHA")
	}
	if p.State != "open" || p.MergedAt != nil {
		return invalid("matching PR is closed or merged")
	}
	expected := fmt.Sprintf("https://github.com/%s/pull/%d", repo, p.Number)
	if p.Number <= 0 || !strings.EqualFold(p.URL, expected) {
		return invalid("invalid PR number or URL")
	}
	return nil
}
func (a Activities) result(ctx context.Context, repo string, i contracts.PRInput, p pullRequest) (contracts.PRResult, error) {
	if err := validatePR(repo, i, p); err != nil {
		return contracts.PRResult{}, err
	}
	if err := a.verifyBranch(ctx, repo, i.Candidate); err != nil {
		return contracts.PRResult{}, err
	}
	return contracts.PRResult{Outcome: contracts.OutcomeCompleted, URL: p.URL}, nil
}
func (a Activities) read(ctx context.Context, out any, args ...string) error {
	data, err := a.Command.Output(ctx, args...)
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if err != nil {
		message := strings.ToLower(err.Error())
		rate := strings.Contains(message, "rate limit") || strings.Contains(message, "429")
		if !rate && (strings.Contains(message, "401") || strings.Contains(message, "403") || strings.Contains(message, "404") || strings.Contains(message, "422") || strings.Contains(message, "gh auth login")) {
			return temporal.NewNonRetryableApplicationError("GitHub PR access or configuration failed", "GitHubConfiguration", err)
		}
		return err
	}
	if len(data) > maxResponseBytes {
		return invalid("GitHub PR response exceeds 16 MiB")
	}
	if err := json.Unmarshal(data, out); err != nil {
		return fmt.Errorf("decode GitHub PR response: %w", err)
	}
	return nil
}

// maxResponseBytes bounds PR CLI JSON independently of the CI reader.
const maxResponseBytes = 16 * 1024 * 1024
