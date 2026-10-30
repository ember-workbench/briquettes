package publication

import (
	"context"

	"github.com/jackc/pgx/v5"
)

// NextCursor allocates a publication position within the caller-owned transaction.
func NextCursor(ctx context.Context, tx pgx.Tx) (int64, error) {
	var cursor int64
	err := tx.QueryRow(ctx, "UPDATE event_publication SET value=value+1 WHERE singleton RETURNING value").Scan(&cursor)
	return cursor, err
}
