package capture

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/ember-workbench/briquettes/internal/factoryclient"
	wire "github.com/ember-workbench/briquettes/pkg/factoryapi"
	"github.com/stretchr/testify/require"
)

func TestSenderRetainsOutagesAndPartialAcknowledgements(t *testing.T) {
	box, err := OpenOutbox(t.TempDir(), 1048576)
	require.NoError(t, err)
	defer box.Close()
	ctx := context.Background()
	for i, id := range []string{"one", "two"} {
		require.NoError(t, box.Append(ctx, outboxRecord(id, int64(i+1))))
	}
	status := 503
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		require.Equal(t, "/api/internal/history/records", r.URL.Path)
		require.Equal(t, "Bearer test-secret", r.Header.Get("Authorization"))
		w.WriteHeader(status)
		if status == 200 {
			_, _ = w.Write([]byte(`{"record_ids":["one"]}`))
		}
	}))
	defer server.Close()
	client, err := factoryclient.New(server.URL, "test-secret")
	require.NoError(t, err)
	sender, err := NewSender(box, client)
	require.NoError(t, err)
	require.Error(t, sender.Deliver(ctx))
	status = 401
	require.Error(t, sender.Deliver(ctx))
	status = 200
	require.Error(t, sender.Deliver(ctx))
	pending, err := box.Pending(ctx, 128, 4194304)
	require.NoError(t, err)
	require.Len(t, pending, 2)
}

func TestSenderRetriesTheSameRecordAfterCommitWithoutReceipt(t *testing.T) {
	box, err := OpenOutbox(t.TempDir(), 1048576)
	require.NoError(t, err)
	defer box.Close()
	ctx := context.Background()
	require.NoError(t, box.Append(ctx, outboxRecord("one", 1)))
	var received []wire.SourceRecord
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var batch wire.RecordBatch
		require.NoError(t, json.NewDecoder(r.Body).Decode(&batch))
		require.Len(t, batch.Records, 1)
		received = append(received, batch.Records[0])
		if len(received) == 1 {
			w.WriteHeader(503)
			return
		}
		_, _ = w.Write([]byte(`{"record_ids":["one"]}`))
	}))
	defer server.Close()
	client, err := factoryclient.New(server.URL, "secret")
	require.NoError(t, err)
	sender, err := NewSender(box, client)
	require.NoError(t, err)
	require.Error(t, sender.Deliver(ctx))
	require.NoError(t, sender.Deliver(ctx))
	require.Len(t, received, 2)
	require.Equal(t, received[0], received[1])
	pending, err := box.Pending(ctx, 128, 4194304)
	require.NoError(t, err)
	require.Empty(t, pending)
}

func TestSenderIsolatesRejectedRecordsAndReplaysLostAcknowledgement(t *testing.T) {
	box, err := OpenOutbox(t.TempDir(), 1048576)
	require.NoError(t, err)
	defer box.Close()
	ctx := context.Background()
	for i, id := range []string{"one", "bad", "two"} {
		require.NoError(t, box.Append(ctx, outboxRecord(id, int64(i+1))))
	}
	committed := map[string]int{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var batch wire.IngestHistoryRecordsJSONRequestBody
		require.NoError(t, json.NewDecoder(r.Body).Decode(&batch))
		for _, record := range batch.Records {
			if record.Id == "bad" {
				w.WriteHeader(409)
				return
			}
		}
		ids := make([]string, 0, len(batch.Records))
		for _, record := range batch.Records {
			committed[record.Id]++
			ids = append(ids, record.Id)
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"record_ids": ids})
	}))
	defer server.Close()
	client, err := factoryclient.New(server.URL, "secret")
	require.NoError(t, err)
	sender, err := NewSender(box, client)
	require.NoError(t, err)
	require.NoError(t, sender.Deliver(ctx))
	pending, err := box.Pending(ctx, 128, 4194304)
	require.NoError(t, err)
	require.Empty(t, pending)
	require.Equal(t, map[string]int{"one": 1, "two": 1}, committed)
	require.NoError(t, box.Append(ctx, outboxRecord("one", 1)))
	require.NoError(t, sender.Deliver(ctx))
	require.Equal(t, 2, committed["one"])
}

func TestSenderRunCancelsDuringRetry(t *testing.T) {
	box, err := OpenOutbox(t.TempDir(), 1048576)
	require.NoError(t, err)
	defer box.Close()
	require.NoError(t, box.Append(context.Background(), outboxRecord("one", 1)))
	requested := make(chan struct{}, 1)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case requested <- struct{}{}:
		default:
		}
		w.WriteHeader(503)
	}))
	defer server.Close()
	client, err := factoryclient.New(server.URL, "secret")
	require.NoError(t, err)
	sender, err := NewSender(box, client)
	require.NoError(t, err)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan error, 1)
	go func() { done <- sender.Run(ctx) }()
	select {
	case <-requested:
	case <-time.After(2 * time.Second):
		t.Fatal("no delivery attempt")
	}
	cancel()
	select {
	case err := <-done:
		require.ErrorIs(t, err, context.Canceled)
	case <-time.After(time.Second):
		t.Fatal("sender did not stop")
	}
	pending, err := box.Pending(context.Background(), 128, 4194304)
	require.NoError(t, err)
	require.Len(t, pending, 1)
}
