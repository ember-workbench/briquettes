package factoryclient

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/ember-workbench/briquettes/internal/events"
	"github.com/ember-workbench/briquettes/internal/events/transport"
	wire "github.com/ember-workbench/briquettes/pkg/factoryapi"
)

// Ingest delivers original event records and returns the source identities acknowledged by the API.
func (c *Client) Ingest(ctx context.Context, records []events.Record) ([]string, error) {
	ctx, cancel := context.WithTimeout(ctx, IngestTimeout)
	defer cancel()
	batch := wire.EventBatch{Events: make([]wire.SourceRecord, len(records))}
	for i, r := range records {
		batch.Events[i] = transport.ToRecord(r)
	}
	response, err := c.client.IngestEvents(ctx, batch)
	if err != nil {
		return nil, fmt.Errorf("deliver history batch: %w", err)
	}
	data, err := readReceipt(response)
	if err != nil {
		return nil, err
	}
	var receipt wire.EventReceipt
	if err := json.Unmarshal(data, &receipt); err != nil {
		return nil, fmt.Errorf("decode history receipt: %w", err)
	}
	return receipt.EventIds, nil
}
