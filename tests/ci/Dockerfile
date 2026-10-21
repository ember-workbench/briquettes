# Only the integration test controller runs here, beside the remote containers.
# Unit tests, race checks and vet run directly on the Actions briquettes.
FROM docker:cli AS docker-cli
FROM golang:1.27.1-bookworm
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY internal ./internal
COPY pkg ./pkg
COPY config ./config
COPY tests ./tests
COPY --from=docker-cli /usr/local/bin/docker /usr/local/bin/docker
COPY --from=docker-cli /usr/local/libexec/docker/cli-plugins/docker-compose /usr/local/libexec/docker/cli-plugins/docker-compose
CMD ["go", "test", "-count=1", "-v", "./tests/integration", "-timeout", "5m"]
