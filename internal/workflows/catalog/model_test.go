package catalog

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"

	executionmodel "github.com/ember-workbench/briquettes/internal/workflows/executions"
)

func TestFrozenSnapshotWireContract(t *testing.T) {
	const wire = `{"request":{"workflow":"flow"},"source":{"kind":"configuration","config_digest":"config","path":"flow.yaml"},"execution_id":"job","definition":{"schema_version":1,"name":"flow","start":"report","outcomes":["done"],"inputs":{"task":{"type":"string","required":true}},"defaults":{"timeout":"1m","schedule_timeout":"2m","attempts":2,"max_visits":1,"on_limit":"end:done"},"steps":[{"id":"report","type":"agent.report","worker":"worker","with":{"task":{"from":"inputs.task","default":"fallback"}},"routes":{"completed":"end:done"}}]},"inputs":{"task":"investigate"},"workers":{"worker":{"id":"worker","queue":"queue","revision":"1","operations":["agent.report"],"workspace_group":"worker"}},"digest":""}`
	var snapshot executionmodel.Snapshot
	require.NoError(t, json.Unmarshal([]byte(wire), &snapshot))
	encoded, err := json.Marshal(snapshot)
	require.NoError(t, err)
	require.Equal(t, wire, string(encoded))
	frozen, err := executionmodel.Freeze(snapshot)
	require.NoError(t, err)
	require.Equal(t, "01b7f580d26d07fddbec2cc15205690bf44c31d3b3d02e6517eb1f975deaa66d", frozen.Digest)
}
