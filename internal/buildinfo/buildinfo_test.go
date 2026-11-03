package buildinfo

import (
	"github.com/stretchr/testify/require"
	"runtime/debug"
	"testing"
)

func TestReleaseAndCheckoutVersions(t *testing.T) {
	build := &debug.BuildInfo{Main: debug.Module{Version: "v0.123.0"}, Settings: []debug.BuildSetting{{Key: "vcs.revision", Value: "commit"}, {Key: "vcs.modified", Value: "true"}}}
	require.Equal(t, Info{Application: "briquettes", Version: "v0.123.0", Revision: "commit", Modified: true}, fromBuild(build, "", ""))
	require.Equal(t, Info{Application: "briquettes", Version: "v0.124.0", Revision: "release", Modified: true}, fromBuild(build, "v0.124.0", "release"))
	require.Equal(t, Info{Application: "briquettes", Version: "devel", Revision: "unknown"}, fromBuild(nil, "", ""))
	build.Main.Version = "(devel)"
	require.Equal(t, "devel", fromBuild(build, "", "").Version)
}
