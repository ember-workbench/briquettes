package config

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestHTTPSOrigin(t *testing.T) {
	for raw, want := range map[string]string{
		"https://EXAMPLE.org:443/":   "https://example.org",
		"https://[2001:db8::1]:8443": "https://[2001:db8::1]:8443",
		"https://[::1]:443":          "https://[::1]",
	} {
		got, err := HTTPSOrigin(raw)
		require.NoError(t, err, raw)
		require.Equal(t, want, got)
	}
	for _, raw := range []string{"http://example.org", "https://user@example.org", "https://example.org/path", "https://example.org?", "https://example.org#", "https://example.org:0", "https://example.org:65536"} {
		_, err := HTTPSOrigin(raw)
		require.Error(t, err, raw)
	}
}
