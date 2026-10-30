package catalog

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"

	executionmodel "github.com/ember-workbench/briquettes/internal/workflows/executions"
)

func TestFrozenSnapshotWireContract(t *testing.T) {
	const wire = `{"request":{"workflow":"flow"},"source":{"kind":"configuration","config_digest":"config","path":"flow.yaml"},"execution_id":"job","definition":{"schema_version":1,"name":"flow","start":"report","outcomes":["done"],"inputs":{"task":{"type":"string","required":true}},"defaults":{"timeout":"1m","schedule_timeout":"2m","attempts":2,"max_visits":1,"on_limit":"end:done"},"steps":[{"id":"report","operation":"agent.run","worker":"worker","with":{"result_contract":{"value":"report"},"task":{"from":"inputs.task","default":"fallback"}},"routes":{"completed":"end:done"}}]},"inputs":{"task":"investigate"},"workers":{"worker":{"id":"worker","queue":"queue","revision":"1","operations":["agent.run"],"workspace_owner":"worker"}},"digest":""}`
	var snapshot executionmodel.Snapshot
	require.NoError(t, json.Unmarshal([]byte(wire), &snapshot))
	encoded, err := json.Marshal(snapshot)
	require.NoError(t, err)
	require.Equal(t, wire, string(encoded))
	frozen, err := executionmodel.Freeze(snapshot)
	require.NoError(t, err)
	require.Equal(t, "0a7b9883d450fc734d9ec029677c0455c08ac03d01d72ac055b88962705c0558", frozen.Digest)
}
