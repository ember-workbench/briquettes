package jobs

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestBackoff(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name                 string
		elapsed, limit, want time.Duration
	}{
		{"initial", 0, 10 * time.Second, time.Second},
		{"before threshold", time.Second - time.Nanosecond, 10 * time.Second, time.Second},
		{"double at threshold", time.Second, 10 * time.Second, 2 * time.Second},
		{"intermediate", 5 * time.Second, 10 * time.Second, 8 * time.Second},
		{"cap between powers of two", 8 * time.Second, 10 * time.Second, 10 * time.Second},
		{"long outage", time.Hour, 30 * time.Second, 30 * time.Second},
		{"short limit", 0, time.Millisecond, time.Millisecond},
	} {
		t.Run(tc.name, func(t *testing.T) { require.Equal(t, tc.want, Backoff(tc.elapsed, tc.limit)) })
	}
}
