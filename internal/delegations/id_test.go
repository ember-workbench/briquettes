package delegations

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ember-workbench/briquettes/internal/apperr"
)

func TestIDBoundaries(t *testing.T) {
	id := NewID()
	parsed, err := ParseID(string(id))
	require.NoError(t, err)
	require.Equal(t, id, parsed)
	_, err = ParseID("a" + strings.Repeat("-", 127))
	require.NoError(t, err)
	for _, raw := range []string{"", "_prefix", "a/b", "a b", "a\n", strings.Repeat("a", 129)} {
		_, err := ParseID(raw)
		require.ErrorIs(t, err, apperr.ErrInvalid)
	}
}
