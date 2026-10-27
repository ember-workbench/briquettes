package definition

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestFrozenSnapshotWireContract(t *testing.T) {
	const wire = `{"request":{"workflow":"flow"},"source":{"repository":"https://github.com/a/b.git","base_branch":"main","commit":"abc","path":".midnight/workflows/flow/workflow.yaml"},"run_id":"job","definition":{"schema_version":1,"name":"flow","start":"report","outcomes":["done"],"inputs":{"task":{"type":"string","required":true}},"defaults":{"timeout":"1m","schedule_timeout":"2m","attempts":2,"max_visits":1,"on_limit":"end:done"},"steps":[{"id":"report","operation":"agent.run","worker":"worker","with":{"result_contract":{"value":"report"},"task":{"from":"inputs.task","default":"fallback"}},"routes":{"completed":"end:done"}}]},"inputs":{"task":"investigate"},"workers":{"worker":{"id":"worker","queue":"queue","revision":"1","operations":["agent.run"],"workspace_owner":"worker"}},"digest":""}`
	var snapshot Execution
	require.NoError(t, json.Unmarshal([]byte(wire), &snapshot))
	encoded, err := json.Marshal(snapshot)
	require.NoError(t, err)
	require.Equal(t, wire, string(encoded))
	frozen, err := Freeze(snapshot)
	require.NoError(t, err)
	require.Equal(t, "396de3874dfa90ca38d5073e776f9811a57da01c0b1e5bb93e76297a12a8cd27", frozen.Digest)
}
