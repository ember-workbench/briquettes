# The integration controller runs beside the Docker daemon.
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

FROM go-tests AS integration
RUN apt-get update && apt-get install -y --no-install-recommends rsync openssh-client \
    && rm -rf /var/lib/apt/lists/*
COPY --from=docker-cli /usr/local/bin/docker /usr/local/bin/docker
COPY --from=docker-cli /usr/local/libexec/docker/cli-plugins/docker-compose /usr/local/libexec/docker/cli-plugins/docker-compose
CMD ["go", "test", "-vet=off", "-failfast", "-p", "1", "-count=1", "./tests/integration", "-timeout", "10m"]
