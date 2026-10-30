package githubpr

import (
	"encoding/json"
	"fmt"
	"net/url"
	"strconv"
	"strings"

	"github.com/ember-workbench/briquettes/internal/workflows/steps"
	"github.com/ember-workbench/briquettes/pkg/github"
)

// PhaseCreate names pull request reconciliation in step phase observations.
const PhaseCreate = "create"

func activityPhases() []steps.Phase {
	return []steps.Phase{{Name: PhaseCreate, Activity: ActivityName, Completion: func(input, raw json.RawMessage) (steps.Completion, error) {
		if _, err := Descriptor().DecodeResult(raw); err != nil {
			return steps.Completion{}, err
		}
		var supplied Input
		var result Result
		if err := steps.Decode(input, &supplied); err != nil {
			return steps.Completion{}, err
		}
		if err := steps.Decode(raw, &result); err != nil {
			return steps.Completion{}, err
		}
		repo, err := github.RepositoryName(supplied.Candidate.Repository)
		if err != nil {
			return steps.Completion{}, err
		}
		parsed, err := url.Parse(result.URL)
		if err != nil {
			return steps.Completion{}, err
		}
		prefix := "/" + repo + "/pull/"
		number, err := strconv.Atoi(strings.TrimPrefix(parsed.Path, prefix))
		if parsed.Scheme != "https" || parsed.Host != "github.com" || !strings.HasPrefix(parsed.Path, prefix) || err != nil || number <= 0 || parsed.RawQuery != "" || parsed.Fragment != "" || parsed.User != nil {
			return steps.Completion{}, fmt.Errorf("PR completion URL does not match repository")
		}
		return steps.Completion{State: steps.CompletionCompleted, Outcome: result.Outcome}, nil
	}}}
}
