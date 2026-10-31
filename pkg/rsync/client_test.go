package rsync

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestBasisDownloadArguments(t *testing.T) {
	client := Client{User: "worker", KeyFile: "/keys/client", KnownHosts: "/keys/hosts"}
	args, err := client.arguments("worker-a", "executions/job/development/", "/store/staging/", false, "/store/current", []string{"/credentials"})
	require.NoError(t, err)
	require.Contains(t, args, "--link-dest=/store/current")
	require.Contains(t, args, "--exclude=/credentials")
	require.NotContains(t, args, "--inplace")
	require.Equal(t, []string{"--", "worker@worker-a:executions/job/development/", "/store/staging/"}, args[len(args)-3:])
}

func TestBasisRequiresAbsolutePathAndDownload(t *testing.T) {
	client := Client{User: "worker"}
	_, err := client.arguments("worker-a", "source/", "/store/staging/", false, "relative", nil)
	require.Error(t, err)
	_, err = client.arguments("worker-a", "source/", "destination/", true, "/store/current", nil)
	require.Error(t, err)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	require.ErrorIs(t, client.SyncWithBasis(ctx, "worker-a", "source/", "destination/", "/store/current"), context.Canceled)
}
