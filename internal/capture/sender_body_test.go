package capture

import (
	"context"
	"fmt"
	"io"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ember-workbench/briquettes/internal/artifact"
	"github.com/ember-workbench/briquettes/internal/events"
	"github.com/ember-workbench/briquettes/internal/factoryclient"
)

type deliveryProbe struct {
	store                            *artifact.Store
	uploaded                         bool
	loseUpload, loseIngest, mismatch bool
	failure                          error
	originals                        map[string]events.Record
}

func (p *deliveryProbe) Put(ctx context.Context, job, media string, r io.Reader) (artifact.Ref, error) {
	if p.failure != nil {
		return artifact.Ref{}, p.failure
	}
	ref, err := p.store.Put(ctx, job, media, r)
	if err != nil {
		return ref, err
	}
	p.uploaded = true
	if p.loseUpload {
		p.loseUpload = false
		return artifact.Ref{}, fmt.Errorf("lost upload reply")
	}
	if p.mismatch {
		ref.ID = "wrong"
	}
	return ref, nil
}
func (p *deliveryProbe) Ingest(ctx context.Context, records []events.Record) ([]string, error) {
	var ids []string
	for _, record := range records {
		if record.Body.Artifact != nil {
			reader, err := p.store.Open(ctx, record.ExecutionID, *record.Body.Artifact)
			if err != nil {
				return nil, err
			}
			if err := reader.Close(); err != nil {
				return nil, err
			}
		}
		p.originals[record.ID] = record
		ids = append(ids, record.ID)
	}
	if p.loseIngest {
		p.loseIngest = false
		return nil, fmt.Errorf("lost ingestion reply")
	}
	return ids, nil
}
func TestSenderUploadsBeforeIngest(t *testing.T) { testSenderBodyRecovery(t, false, false, false) }
func TestSenderLostReplies(t *testing.T)         { testSenderBodyRecovery(t, true, true, false) }
func TestSenderRestartAfterUpload(t *testing.T)  { testSenderBodyRecovery(t, false, true, true) }
func testSenderBodyRecovery(t *testing.T, loseUpload, loseIngest, restart bool) {
	ctx := context.Background()
	root := t.TempDir()
	box, err := OpenOutbox(root, 32<<20)
	require.NoError(t, err)
	record := outboxRecord("body", 1)
	record.Body = events.Body{}
	require.NoError(t, box.AppendContent(ctx, record, "application/json", io.LimitReader(zeroBody{}, 5<<20), 5<<20))
	store, err := artifact.New(t.TempDir())
	require.NoError(t, err)
	client := &deliveryProbe{store: store, originals: map[string]events.Record{}, loseUpload: loseUpload, loseIngest: loseIngest}
	sender, err := NewSender(box, client)
	require.NoError(t, err)
	for attempts := 0; attempts < 3; attempts++ {
		err = sender.Deliver(ctx)
		if err == nil {
			break
		}
		pending, pendingErr := box.Pending(ctx, 128, 8<<20)
		require.NoError(t, pendingErr)
		require.Len(t, pending, 1)
		if restart {
			require.NoError(t, box.Close())
			box, pendingErr = OpenOutbox(root, 32<<20)
			require.NoError(t, pendingErr)
			sender, pendingErr = NewSender(box, client)
			require.NoError(t, pendingErr)
		}
	}
	require.NoError(t, err)
	require.True(t, client.uploaded)
	require.Len(t, client.originals, 1)
	pending, err := box.Pending(ctx, 128, 8<<20)
	require.NoError(t, err)
	require.Empty(t, pending)
	require.NoError(t, box.Close())
}
func TestSenderUploadFailureRetainsBody(t *testing.T) {
	for _, failure := range []error{&factoryclient.ResponseError{StatusCode: 413}, context.Canceled, fmt.Errorf("offline")} {
		box, err := OpenOutbox(t.TempDir(), 32<<20)
		require.NoError(t, err)
		record := outboxRecord("body", 1)
		record.Body = events.Body{}
		require.NoError(t, box.AppendContent(context.Background(), record, "application/json", io.LimitReader(zeroBody{}, 5<<20), 5<<20))
		sender, err := NewSender(box, &deliveryProbe{failure: failure})
		require.NoError(t, err)
		require.Error(t, sender.Deliver(context.Background()))
		reader, staged, err := box.OpenBody(context.Background(), "body")
		require.NoError(t, err)
		require.True(t, staged)
		if err := reader.Close(); err != nil {
			t.Fatal(err)
		}
		if err := box.Close(); err != nil {
			t.Fatal(err)
		}
	}
}
