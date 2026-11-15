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

func TestPublicErrorLogsOnlyUnexpectedFailures(t *testing.T) {
	for _, test := range []struct {
		name    string
		cause   error
		want    error
		wantLog bool
	}{
		{"not found", serviceerror.NewNotFound("missing workflow"), workitems.ErrNotFound, false},
		{"invalid request", temporal.NewNonRetryableApplicationError("invalid input", "InvalidRequest", nil), workitems.ErrInvalid, false},
		{"unavailable", errors.New("transport unavailable"), workitems.ErrUnavailable, true},
	} {
		t.Run(test.name, func(t *testing.T) {
			var output bytes.Buffer
			previous := slog.Default()
			slog.SetDefault(slog.New(slog.NewJSONHandler(&output, nil)))
			t.Cleanup(func() { slog.SetDefault(previous) })
			require.ErrorIs(t, publicError(context.Background(), test.cause), test.want)
			if test.wantLog {
				require.Contains(t, output.String(), `"level":"ERROR"`)
			} else {
				require.Empty(t, output.String())
			}
		})
	}
}
