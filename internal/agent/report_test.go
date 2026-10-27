package agent

import (
	"context"
	"fmt"
	"github.com/ember-workbench/briquettes/internal/artifact"
	"github.com/ember-workbench/briquettes/internal/execution"
	"github.com/stretchr/testify/require"
	"io"
	"testing"
)

type reportPublisher struct {
	store              *artifact.Store
	offline, loseReply bool
}

func (p *reportPublisher) Put(ctx context.Context, job, media string, r io.Reader) (artifact.Ref, error) {
	if p.offline {
		return artifact.Ref{}, fmt.Errorf("API offline")
	}
	ref, err := p.store.Put(ctx, job, media, r)
	if p.loseReply {
		p.loseReply = false
		return artifact.Ref{}, fmt.Errorf("reply lost")
	}
	return ref, err
}
func TestReportRecoversAcceptedContent(t *testing.T) { testReportRecovery(t, true, false) }
func TestReportLostUploadResponse(t *testing.T)      { testReportRecovery(t, false, true) }
func testReportRecovery(t *testing.T, offline, loseReply bool) {
	a, fake, input := agentFixture(t)
	fake.response = `{"code":"completed","summary":"accepted","report":"exact markdown\n9007199254740993"}`
	remote, err := artifact.New(t.TempDir())
	require.NoError(t, err)
	publisher := &reportPublisher{store: remote, offline: offline, loseReply: loseReply}
	a.Publisher = publisher
	report := ReportInput{Invocation: input.Invocation, AgentContext: input.AgentContext}
	report.ResultContract = "report"
	_, err = a.Report(context.Background(), report)
	require.Error(t, err)
	require.Len(t, fake.requests, 1)
	copy := *a
	a = &copy
	publisher.offline = false
	result, err := a.Report(context.Background(), report)
	require.NoError(t, err)
	require.Len(t, fake.requests, 1)
	reader, err := remote.Open(context.Background(), report.JobID, result.Report)
	require.NoError(t, err)
	data, err := io.ReadAll(reader)
	reader.Close()
	require.NoError(t, err)
	require.Equal(t, "exact markdown\n9007199254740993", string(data))
	report.TaskTitle = "changed"
	_, err = a.Report(context.Background(), report)
	require.Error(t, err)
	require.Len(t, fake.requests, 1)
}
func TestReportRequiresPublisherBeforeModel(t *testing.T) {
	a, fake, input := agentFixture(t)
	a.Publisher = nil
	report := ReportInput{Invocation: input.Invocation, AgentContext: input.AgentContext}
	report.ResultContract = "report"
	_, err := a.Report(context.Background(), report)
	require.ErrorContains(t, err, "publisher")
	require.Empty(t, fake.requests)
}

type failingCompletion struct {
	ReceiptStore
	fail bool
}

func (s *failingCompletion) SaveReceipt(ctx context.Context, inv execution.Invocation, digest string, result any) error {
	if s.fail {
		return fmt.Errorf("receipt disk unavailable")
	}
	return s.ReceiptStore.SaveReceipt(ctx, inv, digest, result)
}
func TestReportReceiptFailureAfterUploadDoesNotRepeatModel(t *testing.T) {
	a, fake, input := agentFixture(t)
	fake.response = `{"code":"completed","summary":"accepted","report":"markdown"}`
	receipts := &failingCompletion{ReceiptStore: a.Receipts, fail: true}
	a.Receipts = receipts
	report := ReportInput{Invocation: input.Invocation, AgentContext: input.AgentContext}
	report.ResultContract = "report"
	_, err := a.Report(context.Background(), report)
	require.ErrorContains(t, err, "receipt disk")
	require.Len(t, fake.requests, 1)
	receipts.fail = false
	_, err = a.Report(context.Background(), report)
	require.NoError(t, err)
	require.Len(t, fake.requests, 1)
}
