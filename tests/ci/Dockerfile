# Go verification and integration controllers run beside the Docker daemon.
FROM docker:cli AS docker-cli
FROM golang:1.27.1-bookworm AS go-tests
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY api ./api
COPY cmd ./cmd
COPY internal ./internal
COPY pkg ./pkg
COPY config ./config
COPY docker ./docker
COPY tests ./tests
COPY compose.yaml ./compose.yaml

FROM go-tests AS verify
ENV GO_TEST_TIMEOUT=120s GO_VET_PARALLELISM=2
# PostgreSQL-owning packages share a Testcontainers reaper session. Serialize
# package execution so one package cannot reap another package's live database.
CMD ["bash", "-ec", "go vet -p \"$GO_VET_PARALLELISM\" ./...; go test -vet=off -failfast -p 1 -count=1 ./... -timeout \"$GO_TEST_TIMEOUT\"; go test -vet=off -failfast -race -p 1 -count=1 ./internal/... ./pkg/... ./cmd/... -timeout \"$GO_TEST_TIMEOUT\""]

FROM go-tests AS integration
RUN apt-get update && apt-get install -y --no-install-recommends rsync openssh-client \
    && rm -rf /var/lib/apt/lists/*
COPY --from=docker-cli /usr/local/bin/docker /usr/local/bin/docker
COPY --from=docker-cli /usr/local/libexec/docker/cli-plugins/docker-compose /usr/local/libexec/docker/cli-plugins/docker-compose
CMD ["go", "test", "-vet=off", "-failfast", "-p", "1", "-count=1", "./tests/integration", "-timeout", "10m"]
