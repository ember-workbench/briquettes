package temporal

import (
	"encoding/json"
	"fmt"

	commonpb "go.temporal.io/api/common/v1"

	"github.com/ember-workbench/briquettes/internal/events"
	"github.com/ember-workbench/briquettes/internal/workflows/steps"
)

func (t *Transformer) activityInput(payloads *commonpb.Payloads) (json.RawMessage, steps.Invocation, error) {
	raw, err := t.activityResult(payloads)
	if err != nil {
		return nil, steps.Invocation{}, err
	}
	var inv steps.Invocation
	if err := json.Unmarshal(raw, &inv); err != nil {
		return nil, inv, fmt.Errorf("%w: invocation: %v", events.ErrInvalid, err)
	}
	return raw, inv, nil
}
func (t *Transformer) activityResult(payloads *commonpb.Payloads) (json.RawMessage, error) {
	var raw json.RawMessage
	if err := t.decode(payloads, &raw); err != nil {
		return nil, err
	}
	return raw, nil
}
