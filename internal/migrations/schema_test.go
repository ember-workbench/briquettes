package migrations

import (
	"context"
	"errors"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/stretchr/testify/require"
)

type schemaRow struct {
	version int
	dirty   bool
	err     error
}

func (r schemaRow) Scan(out ...any) error {
	if r.err != nil {
		return r.err
	}
	*out[0].(*int) = r.version
	*out[1].(*bool) = r.dirty
	return nil
}

type schemaQuery struct {
	row   schemaRow
	query string
}

func (q *schemaQuery) QueryRow(_ context.Context, query string, _ ...any) pgx.Row {
	q.query = query
	return q.row
}
func TestServiceSchemaCompatibility(t *testing.T) {
	failure := errors.New("database unavailable")
	for _, tc := range []struct {
		name string
		row  schemaRow
		want string
	}{
		{"current", schemaRow{version: 3}, ""}, {"old", schemaRow{version: 2}, "service database schema incompatible"}, {"dirty", schemaRow{version: 3, dirty: true}, "dirty true"}, {"missing", schemaRow{err: pgx.ErrNoRows}, "run migrate"}, {"failure", schemaRow{err: failure}, "run migrate"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			query := &schemaQuery{row: tc.row}
			err := CheckSchema(context.Background(), query)
			if tc.want == "" {
				require.NoError(t, err)
			} else {
				require.ErrorContains(t, err, tc.want)
			}
			if tc.row.err != nil {
				require.ErrorIs(t, err, tc.row.err)
			}
			require.Equal(t, "SELECT version,dirty FROM schema_migrations", query.query)
		})
	}
}
