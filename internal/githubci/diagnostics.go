package githubci

import (
	"context"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/ember-workbench/briquettes/internal/contracts"
)

func clip(s string, n int) string {
	if len(s) <= n {
		return s
	}
	end := n - len("\n[truncated]")
	if end < 0 {
		return ""
	}
	for end > 0 && !utf8.ValidString(s[:end]) {
		end--
	}
	return s[:end] + "\n[truncated]"
}

// failureDetails gathers bounded, optional annotations and failed Actions logs.
// A diagnostics outage must not hide the already-determined failure outcome.
func (a Activities) failureDetails(ctx context.Context, repo, sha string, failed []checkRun) string {
	var details strings.Builder
	suites := map[int64]bool{}
	for index, c := range failed {
		if index >= 4 {
			details.WriteString("\n[additional diagnostics truncated]")
			break
		}
		if c.Output.Annotations > 0 {
			var pages [][]struct {
				Path    string `json:"path"`
				Line    int    `json:"start_line"`
				Message string `json:"message"`
			}
			endpoint := fmt.Sprintf("repos/%s/check-runs/%d/annotations?per_page=100", repo, c.ID)
			if a.Client.read(ctx, &pages, "api", "--paginate", "--slurp", endpoint) == nil {
				for _, p := range pages {
					for _, v := range p {
						fmt.Fprintf(&details, "\n%s:%d: %s", clip(v.Path, 512), v.Line, clip(v.Message, 2048))
					}
				}
			}
		}
		if c.App.Slug == "github-actions" {
			suites[c.Suite.ID] = true
		}
	}
	if len(suites) > 0 {
		var pages []runPage
		endpoint := fmt.Sprintf("repos/%s/actions/runs?head_sha=%s&per_page=100", repo, sha)
		if a.Client.read(ctx, &pages, "api", "--paginate", "--slurp", endpoint) == nil {
			// A suite belongs to one workflow run. Select the newest run/attempt,
			// then pass that attempt explicitly to gh rather than reading mutable latest logs.
			selected := map[int64]run{}
			for _, p := range pages {
				for _, r := range p.Runs {
					if r.HeadSHA != sha || !suites[r.CheckSuiteID] || r.ID <= 0 || r.Attempt <= 0 {
						continue
					}
					old := selected[r.CheckSuiteID]
					if r.ID > old.ID || (r.ID == old.ID && r.Attempt > old.Attempt) {
						selected[r.CheckSuiteID] = r
					}
				}
			}
			// Iterate failed checks for stable diagnostic order across retries.
			for _, c := range failed {
				r, ok := selected[c.Suite.ID]
				if !ok {
					continue
				}
				delete(selected, c.Suite.ID)
				logs, err := a.Client.Command.Output(ctx, "run", "view", strconv.FormatInt(r.ID, 10), "--repo", repo, "--attempt", strconv.Itoa(r.Attempt), "--log-failed")
				if err == nil && len(logs) > 0 {
					fmt.Fprintf(&details, "\nFailed-job log excerpt:\n%s", clip(string(logs), 8192))
				}
			}
		}
	}
	return clip(details.String(), 8192)
}

// boundResult trims presentation after every result has influenced the outcome.
// Check the encoded JSON size: escaping and duplicated feedback can exceed the
// activity limit even when each source excerpt is individually bounded.
func boundResult(r *contracts.CIResult) {
	for i := range r.Checks.Results {
		c := &r.Checks.Results[i]
		c.Name = clip(c.Name, 1024)
		c.URL = clip(c.URL, 2048)
	}
	for {
		data, _ := json.Marshal(r)
		if len(data) < 60*1024 {
			return
		}
		if len(r.Checks.Results) > 1 {
			r.Checks.Results = r.Checks.Results[:len(r.Checks.Results)/2]
		} else {
			r.Feedback = clip(r.Feedback, len(r.Feedback)/2)
		}
		if !strings.Contains(r.Feedback, "[truncated]") {
			r.Feedback += "\n[truncated]"
		}
		r.Checks.Feedback = r.Feedback
	}
}
