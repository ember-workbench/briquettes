package postgres

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/stretchr/testify/require"

	"github.com/ember-workbench/briquettes/internal/apperr"
)

func TestInvalidDatabaseURIDoesNotExposeCredentials(t *testing.T) {
	_, err := Connect(t.Context(), "postgres://briquettes:private@localhost:bad-port/briquettes")
	require.Error(t, err)
	require.NotContains(t, err.Error(), "private")
}

func TestClassifyErrorRetainsUnexpectedCauseWithoutLogging(t *testing.T) {
	for _, test := range []struct {
		name      string
		cause     error
		want      error
		wantCause bool
	}{
		{"not found", pgx.ErrNoRows, apperr.ErrNotFound, false},
		{"invalid request", apperr.ErrInvalid, apperr.ErrInvalid, false},
		{"unavailable", errors.New("transport unavailable"), apperr.ErrUnavailable, true},
		{"canceled", context.Canceled, context.Canceled, true},
		{"deadline", context.DeadlineExceeded, context.DeadlineExceeded, true},
	} {
		t.Run(test.name, func(t *testing.T) {
			var output bytes.Buffer
			previous := slog.Default()
			slog.SetDefault(slog.New(slog.NewJSONHandler(&output, nil)))
			t.Cleanup(func() { slog.SetDefault(previous) })
			err := Classify(test.cause)
			require.ErrorIs(t, err, test.want)
			if test.wantCause {
				require.ErrorIs(t, err, test.cause)
			}
			require.Empty(t, output.String(), "the transport owns failure logging")
		})
	}
}
