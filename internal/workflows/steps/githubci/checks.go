package githubci

import (
	"fmt"
	"sort"
)

type checkRun struct {
	ID         int64  `json:"id"`
	Name       string `json:"name"`
	HeadSHA    string `json:"head_sha"`
	Status     string `json:"status"`
	Conclusion string `json:"conclusion"`
	StartedAt  string `json:"started_at"`
	URL        string `json:"html_url"`
	App        struct {
		ID   int64  `json:"id"`
		Slug string `json:"slug"`
	} `json:"app"`
	Suite struct {
		ID int64 `json:"id"`
	} `json:"check_suite"`
	Output struct {
		Title       string `json:"title"`
		Summary     string `json:"summary"`
		Text        string `json:"text"`
		Annotations int    `json:"annotations_count"`
	} `json:"output"`
}
type checkSuite struct {
	ID         int64  `json:"id"`
	HeadSHA    string `json:"head_sha"`
	Status     string `json:"status"`
	Conclusion string `json:"conclusion"`
}
type commitStatus struct {
	ID          int64  `json:"id"`
	Context     string `json:"context"`
	State       string `json:"state"`
	Description string `json:"description"`
	URL         string `json:"target_url"`
	UpdatedAt   string `json:"updated_at"`
}

func checkOutcome(status, conclusion string) (string, error) {
	switch status {
	case checkStatusQueued, checkStatusInProgress, checkStatusPending, checkStatusWaiting, checkStatusRequested:
		return OutcomePending, nil
	case checkStatusCompleted:
		switch conclusion {
		case conclusionSuccess:
			return OutcomePassed, nil
		case conclusionFailure, conclusionNeutral, conclusionCancelled, conclusionSkipped, conclusionTimedOut, conclusionActionRequired, conclusionStale, conclusionStartupFailure:
			return OutcomeFailed, nil
		}
	}
	return "", fmt.Errorf("unrecognized GitHub check state %q/%q", status, conclusion)
}
func aggregate(current, next string) string {
	if current == OutcomeFailed || next == OutcomeFailed {
		return OutcomeFailed
	}
	if current == OutcomePending || next == OutcomePending {
		return OutcomePending
	}
	return OutcomePassed
}

// selectChecks reconciles reruns within an app/suite/name using increasing check IDs.
// Keeping suites and producers separate prevents an unrelated same-name success
// from hiding another workflow or app’s failure.
func selectChecks(checks []checkRun, sha string) ([]checkRun, error) {
	type identity struct {
		app, suite int64
		name       string
	}
	latest := map[identity]checkRun{}
	for _, c := range checks {
		if c.HeadSHA != sha || c.ID <= 0 || c.Name == "" || c.App.ID <= 0 || c.Suite.ID <= 0 {
			return nil, fmt.Errorf("invalid GitHub check identity or candidate SHA")
		}
		key := identity{c.App.ID, c.Suite.ID, c.Name}
		old, ok := latest[key]
		if !ok || c.ID > old.ID {
			latest[key] = c
		}
	}
	out := make([]checkRun, 0, len(latest))
	for _, c := range latest {
		out = append(out, c)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out, nil
}
func selectStatuses(statuses []commitStatus) ([]commitStatus, error) {
	latest := map[string]commitStatus{}
	for _, s := range statuses {
		if s.ID <= 0 || s.Context == "" {
			return nil, fmt.Errorf("invalid GitHub status identity")
		}
		old, ok := latest[s.Context]
		if !ok || s.ID > old.ID {
			latest[s.Context] = s
		}
	}
	out := make([]commitStatus, 0, len(latest))
	for _, s := range latest {
		out = append(out, s)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Context < out[j].Context })
	return out, nil
}
func publicCheck(c checkRun) Check {
	return Check{Name: c.Name, Source: CheckSourceRun, AppID: c.App.ID, Status: c.Status, Conclusion: c.Conclusion, URL: c.URL}
}
