// Package temporalconfig supplies the common connection settings for all clients.
package temporalconfig

import (
	"log/slog"
	"os"

	"go.temporal.io/sdk/client"
	"go.temporal.io/sdk/log"
)

const (
	envAddress       = "TEMPORAL_ADDRESS"
	envNamespace     = "TEMPORAL_NAMESPACE"
	defaultAddress   = "localhost:7233"
	defaultNamespace = "briquettes"
)

// Options constructs Temporal client connection options from deployment configuration.
func Options() client.Options {
	return client.Options{
		HostPort:  setting(envAddress, defaultAddress),
		Namespace: setting(envNamespace, defaultNamespace),
		Logger:    log.NewStructuredLogger(slog.Default()),
	}
}

func setting(name, fallback string) string {
	if value := os.Getenv(name); value != "" {
		return value
	}
	return fallback
}
