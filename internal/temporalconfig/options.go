// Package temporalconfig supplies the common connection settings for all clients.
package temporalconfig

import (
	"os"

	"go.temporal.io/sdk/client"
)

func Options() client.Options {
	return client.Options{HostPort: setting("TEMPORAL_ADDRESS", "localhost:7233"), Namespace: setting("TEMPORAL_NAMESPACE", "briquettes")}
}

func setting(name, fallback string) string {
	if value := os.Getenv(name); value != "" {
		return value
	}
	return fallback
}
