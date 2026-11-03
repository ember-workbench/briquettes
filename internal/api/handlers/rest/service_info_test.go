package rest

import (
	"context"
	"testing"

	"github.com/ember-workbench/briquettes/internal/buildinfo"
	wire "github.com/ember-workbench/briquettes/pkg/factoryapi"
	"github.com/stretchr/testify/require"
)

func TestServiceInfoReportsRunningBuildAndContractVersion(t *testing.T) {
	response, err := (&restServer{}).GetServiceInfo(context.Background(), wire.GetServiceInfoRequestObject{})
	require.NoError(t, err)
	info := response.(wire.GetServiceInfo200JSONResponse)
	build := buildinfo.Current()
	require.Equal(t, build.Version, info.Version)
	require.Equal(t, build.Revision, info.Revision)
	require.Equal(t, build.Modified, info.Modified)
	require.Equal(t, "3.0.0", info.ContractVersion)
}
