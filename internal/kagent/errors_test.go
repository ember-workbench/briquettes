package kagent

import (
	"testing"

	"github.com/a2aproject/a2a-go/v2/a2a"
	"github.com/a2aproject/a2a-go/v2/errordetails"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

func TestRetryClassificationRequiresUpstreamProof(t *testing.T) {
	require.True(t, NotAccepted(a2a.NewError(a2a.ErrUnsupportedOperation, "busy").WithErrorInfoMeta(map[string]string{"reason": "KAGENT_SEND_NOT_ACCEPTED"})))
	for _, err := range []error{status.Error(codes.Unavailable, "lost"), a2a.NewError(a2a.ErrInternalError, "lost").WithErrorInfoMeta(map[string]string{"reason": "KAGENT_SEND_NOT_ACCEPTED"}), a2a.NewError(a2a.ErrUnsupportedOperation, "busy").WithTypedDetails(errordetails.NewErrorInfo("UNSUPPORTED_OPERATION", "wrong", map[string]string{"reason": "KAGENT_SEND_NOT_ACCEPTED"}))} {
		require.False(t, NotAccepted(err))
	}
}
