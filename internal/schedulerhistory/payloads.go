package schedulerhistory

import (
	"encoding/json"
	"fmt"

	"github.com/ember-workbench/briquettes/internal/agent"
	"github.com/ember-workbench/briquettes/internal/execution"
	"github.com/ember-workbench/briquettes/internal/githubci"
	"github.com/ember-workbench/briquettes/internal/githubpr"
	"github.com/ember-workbench/briquettes/internal/gitops"
	"github.com/ember-workbench/briquettes/internal/history"
	commonpb "go.temporal.io/api/common/v1"
)

type invocationInput interface{ GetInvocation() execution.Invocation }

func inputAs[T invocationInput](t *Transformer, payloads *commonpb.Payloads) (json.RawMessage, execution.Invocation, error) {
	var input T
	if err := t.decode(payloads, &input); err != nil {
		return nil, execution.Invocation{}, err
	}
	body, err := json.Marshal(input)
	return body, input.GetInvocation(), err
}

func resultAs[T any](t *Transformer, payloads *commonpb.Payloads) (json.RawMessage, error) {
	var result T
	if err := t.decode(payloads, &result); err != nil {
		return nil, err
	}
	return json.Marshal(result)
}

func (t *Transformer) activityInput(name string, payloads *commonpb.Payloads) (json.RawMessage, execution.Invocation, error) {
	switch name {
	case gitops.CheckoutActivity:
		return inputAs[gitops.CheckoutInput](t, payloads)
	case gitops.CommitWorkspaceActivity:
		return inputAs[gitops.CommitInput](t, payloads)
	case gitops.PushCandidateActivity:
		return inputAs[gitops.PushInput](t, payloads)
	case agent.ImplementActivity:
		return inputAs[agent.ImplementationInput](t, payloads)
	case agent.AgentReviewActivity:
		return inputAs[agent.AgentReviewInput](t, payloads)
	case agent.ReportActivity:
		return inputAs[agent.ReportInput](t, payloads)
	case githubci.ActivityName:
		return inputAs[githubci.Input](t, payloads)
	case githubpr.ActivityName:
		return inputAs[githubpr.Input](t, payloads)
	default:
		var raw json.RawMessage
		if err := t.decode(payloads, &raw); err != nil {
			return nil, execution.Invocation{}, err
		}
		var inv execution.Invocation
		if err := json.Unmarshal(raw, &inv); err != nil {
			return nil, inv, fmt.Errorf("%w: invocation: %v", history.ErrInvalid, err)
		}
		return raw, inv, nil
	}
}

func (t *Transformer) activityResult(name string, payloads *commonpb.Payloads) (json.RawMessage, error) {
	switch name {
	case gitops.CheckoutActivity:
		return resultAs[gitops.CheckoutResult](t, payloads)
	case gitops.CommitWorkspaceActivity:
		return resultAs[gitops.CommitResult](t, payloads)
	case gitops.PushCandidateActivity:
		return resultAs[gitops.PushResult](t, payloads)
	case agent.ImplementActivity:
		return resultAs[agent.ImplementationResult](t, payloads)
	case agent.AgentReviewActivity:
		return resultAs[agent.AgentReviewResult](t, payloads)
	case agent.ReportActivity:
		return resultAs[agent.ReportResult](t, payloads)
	case githubci.ActivityName:
		return resultAs[githubci.Result](t, payloads)
	case githubpr.ActivityName:
		return resultAs[githubpr.Result](t, payloads)
	default:
		return resultAs[json.RawMessage](t, payloads)
	}
}
