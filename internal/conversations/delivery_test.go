package conversations

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/ember-workbench/briquettes/internal/jobs"
	"github.com/ember-workbench/briquettes/internal/workitems"
)

type deliveryProbe struct {
	session, messageID string
	failure            error
	busyLane           string
	sent               []ForemanNotification
	mu                 sync.Mutex
	canceled           []string
}

func (p *deliveryProbe) delivery() *Delivery {
	return NewDelivery(DeliveryDependencies{Client: p, Assignments: p, Locks: p, Experts: p, Sandboxes: sandboxNotices{}})
}

func (p *deliveryProbe) TryLock(_ context.Context, _, lane string) (func(), error) {
	if lane == p.busyLane {
		return nil, jobs.RetryAfter(time.Second)
	}
	return func() {}, nil
}
func (p *deliveryProbe) GetOpenForemanSession(context.Context, workitems.ID) (string, error) {
	return p.session, nil
}
func (p *deliveryProbe) ListSessions(context.Context, workitems.ID) ([]string, error) {
	return []string{"lead", "spec", "review"}, nil
}
func (p *deliveryProbe) BuildForemanNotification(context.Context, jobs.NotifyForeman) (string, string, error) {
	return p.messageID, "Expert reply", nil
}

type sandboxNotices struct{}

func (sandboxNotices) BuildForemanNotification(context.Context, workitems.ID) (string, string, error) {
	return "sandbox-ready", "Ready", nil
}

func (p *deliveryProbe) SendForemanNotification(_ context.Context, n ForemanNotification) error {
	p.sent = append(p.sent, n)
	return p.failure
}
func (p *deliveryProbe) NotificationRetryable(err error) bool {
	return errors.Is(err, context.DeadlineExceeded)
}
func (p *deliveryProbe) CancelRequests(_ context.Context, item, session string) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.canceled = append(p.canceled, item+"/"+session)
	return nil
}

func TestNotify(t *testing.T) {
	t.Parallel()
	expert := ForemanNotification{WorkItemID: "item", SessionID: "lead", MessageID: "event", Message: "Expert reply"}
	sandbox := ForemanNotification{WorkItemID: "item", SessionID: "lead", MessageID: "sandbox-ready", Message: "Ready"}
	for _, tc := range []struct {
		name, session, task, message string
		failure, wantErr             error
		want                         []ForemanNotification
	}{
		{"closed item", "", "task", "event", nil, nil, nil},
		{"stale callback", "lead", "task", "", nil, nil, nil},
		{"sandbox update", "lead", "", "", nil, nil, []ForemanNotification{sandbox}},
		{"expert response", "lead", "task", "event", nil, nil, []ForemanNotification{expert}},
		{"definite rejection", "lead", "task", "event", errors.New("rejected"), nil, []ForemanNotification{expert}},
		{"temporary failure", "lead", "task", "event", context.DeadlineExceeded, jobs.RetryAfter(30 * time.Second), []ForemanNotification{expert}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := &deliveryProbe{session: tc.session, messageID: tc.message, failure: tc.failure}
			err := p.delivery().NotifyForeman(t.Context(), jobs.NotifyForeman{WorkItemID: "item", DelegationID: tc.task}, time.Now().Add(-time.Hour))
			require.ErrorIs(t, err, tc.wantErr)
			require.Equal(t, tc.want, p.sent)
		})
	}
}

func TestCancelConversationsDrainsSendsBeforeSweep(t *testing.T) {
	t.Parallel()
	p := &deliveryProbe{}
	d := p.delivery()
	for _, lane := range []string{"dispatch", "notice"} {
		p.busyLane = lane
		require.ErrorIs(t, d.CancelConversations(t.Context(), "item"), jobs.RetryAfter(time.Second))
		require.Empty(t, p.canceled)
	}
	p.busyLane = ""
	require.NoError(t, d.CancelConversations(t.Context(), "item"))
	require.ElementsMatch(t, []string{"item/lead", "item/spec", "item/review"}, p.canceled)
}
