package jobs

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestDurableJobKinds(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name string
		args Args
	}{
		{"dispatch_expert", Dispatch{}},
		{"process_expert_response_event", ProcessExpertResponseEvent{}},
		{"notify_foreman", NotifyForeman{}},
		{"cancel_conversations", CancelConversations{}},
		{"prepare_sandbox", PrepareSandbox{}},
		{"delete_sandbox", DeleteSandbox{}},
	} {
		t.Run(tc.name, func(t *testing.T) { require.Equal(t, tc.name, tc.args.Kind()) })
	}
}
