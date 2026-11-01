package repositories

import (
	"context"
	"fmt"
	"os"
	"sync"
	"testing"
	"time"

	"github.com/moby/moby/api/types/container"
	"github.com/testcontainers/testcontainers-go"
	tcpostgres "github.com/testcontainers/testcontainers-go/modules/postgres"
)

const (
	testPostgresImage           = "postgres:17"
	testPostgresMemoryBytes     = 256 * 1024 * 1024
	testPostgresNanoCPUs        = 500_000_000
	testDatabaseName            = "briquettes_api"
	testDatabaseUser            = "briquettes_api"
	testDatabasePassword        = "synthetic-service-test"
	testContainerStartupTimeout = 60 * time.Second
	testContainerCleanupTimeout = 15 * time.Second
	testSchemaCleanupTimeout    = 15 * time.Second
	testDatabaseURLEnvironment  = "TEST_DATABASE_URL"
)

var (
	postgresOnce      sync.Once
	postgresContainer *tcpostgres.PostgresContainer
	postgresURL       string
	postgresError     error
)

func postgresAddress(t *testing.T) string {
	t.Helper()
	if address := os.Getenv(testDatabaseURLEnvironment); address != "" {
		return address
	}
	postgresOnce.Do(func() {
		ctx, cancel := context.WithTimeout(context.Background(), testContainerStartupTimeout)
		defer cancel()
		postgresContainer, postgresError = tcpostgres.Run(ctx, testPostgresImage,
			tcpostgres.WithDatabase(testDatabaseName), tcpostgres.WithUsername(testDatabaseUser), tcpostgres.WithPassword(testDatabasePassword), tcpostgres.BasicWaitStrategies(),
			testcontainers.WithHostConfigModifier(func(config *container.HostConfig) {
				config.Memory = testPostgresMemoryBytes
				config.MemorySwap = testPostgresMemoryBytes
				config.NanoCPUs = testPostgresNanoCPUs
			}))
		if postgresError != nil {
			return
		}
		postgresURL, postgresError = postgresContainer.ConnectionString(ctx, "sslmode=disable")
	})
	if postgresError != nil {
		t.Fatalf("start test PostgreSQL: %v", postgresError)
	}
	return postgresURL
}

func TestMain(m *testing.M) {
	code := m.Run()
	if postgresContainer != nil {
		ctx, cancel := context.WithTimeout(context.Background(), testContainerCleanupTimeout)
		err := postgresContainer.Terminate(ctx)
		cancel()
		if err != nil {
			fmt.Fprintf(os.Stderr, "terminate test PostgreSQL: %v\n", err)
			code = 1
		}
	}
	os.Exit(code)
}
