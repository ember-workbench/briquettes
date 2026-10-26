package migrations

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5"
)

// SchemaVersion describes the complete API service schema, whose current
// migrations happen to establish history persistence. Applied SQL stays immutable.
const SchemaVersion = 4

type schemaReader interface {
	QueryRow(context.Context, string, ...any) pgx.Row
}

// CheckSchema validates service compatibility without applying any migrations.
func CheckSchema(ctx context.Context, database schemaReader) error {
	var version int
	var dirty bool
	if err := database.QueryRow(ctx, "SELECT version,dirty FROM schema_migrations").Scan(&version, &dirty); err != nil {
		return fmt.Errorf("service database schema missing; run migrate: %w", err)
	}
	if version != SchemaVersion || dirty {
		return fmt.Errorf("service database schema incompatible: version %d, dirty %t; expected %d", version, dirty, SchemaVersion)
	}
	return nil
}
