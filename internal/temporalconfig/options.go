// Package temporalconfig supplies the common connection settings for all clients.
package temporalconfig

import (
	"log/slog"
	"os"

	"go.temporal.io/sdk/client"
	temporallog "go.temporal.io/sdk/log"
)

// Options constructs Temporal client connection options from deployment configuration.
func Options() client.Options {
	return client.Options{
		HostPort:  setting("TEMPORAL_ADDRESS", "localhost:7233"),
		Namespace: setting("TEMPORAL_NAMESPACE", "briquettes"),
		Logger:    temporallog.NewStructuredLogger(slog.Default()),
	}
}

func setting(name, fallback string) string {
	if value := os.Getenv(name); value != "" {
		return value
	}
	return fallback
}
