package coordination

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"testing"

	"github.com/stretchr/testify/require"
	"go.temporal.io/api/serviceerror"
	"go.temporal.io/sdk/temporal"

	"github.com/ember-workbench/briquettes/internal/workitems"
)

func TestClassifyErrorRetainsUnexpectedCauseWithoutLogging(t *testing.T) {
	for _, test := range []struct {
		name      string
		cause     error
		want      error
		wantCause bool
	}{
		{"not found", serviceerror.NewNotFound("missing workflow"), workitems.ErrNotFound, false},
		{"invalid request", temporal.NewNonRetryableApplicationError("invalid input", "InvalidRequest", nil), workitems.ErrInvalid, false},
		{"unavailable", errors.New("transport unavailable"), workitems.ErrUnavailable, true},
		{"canceled", context.Canceled, context.Canceled, true},
		{"deadline", context.DeadlineExceeded, context.DeadlineExceeded, true},
	} {
		t.Run(test.name, func(t *testing.T) {
			var output bytes.Buffer
			previous := slog.Default()
			slog.SetDefault(slog.New(slog.NewJSONHandler(&output, nil)))
			t.Cleanup(func() { slog.SetDefault(previous) })
			err := classifyError(test.cause)
			require.ErrorIs(t, err, test.want)
			if test.wantCause {
				require.ErrorIs(t, err, test.cause)
			}
			require.Empty(t, output.String(), "the transport owns failure logging")
		})
	}
}
