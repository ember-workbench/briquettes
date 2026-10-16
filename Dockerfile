FROM golang:1.26-bookworm AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY cmd ./cmd
COPY internal ./internal
# Each service has its own executable and startup wiring.
RUN CGO_ENABLED=0 go build -o /out/api ./cmd/api \
    && CGO_ENABLED=0 go build -o /out/orchestrator ./cmd/orchestrator \
    && CGO_ENABLED=0 go build -o /out/coder ./cmd/coder \
    && CGO_ENABLED=0 go build -o /out/reviewer ./cmd/reviewer \
    && CGO_ENABLED=0 go build -o /out/submit ./cmd/submit

FROM node:22-bookworm-slim
RUN apt-get update && apt-get install -y --no-install-recommends git ca-certificates curl
ARG CODEX_VERSION=0.162.1
ARG CLAUDE_VERSION=2.1.287
RUN npm install -g @openai/codex@${CODEX_VERSION} @anthropic-ai/claude-code@${CLAUDE_VERSION}
COPY --from=build /usr/local/go /usr/local/go
RUN ln -s /usr/local/go/bin/go /usr/local/bin/go \
    && ln -s /usr/local/go/bin/gofmt /usr/local/bin/gofmt
COPY --from=build /out/ /usr/local/bin/
ENV PATH=/usr/local/go/bin:$PATH HOME=/home/worker GOCACHE=/tmp/go-cache GOMODCACHE=/tmp/go-mod
WORKDIR /opt/factory
COPY demo ./demo
RUN useradd --uid 10001 --create-home worker \
    && mkdir -p /data/jobs /reviews && chown -R worker:worker /data /reviews /home/worker
USER worker
CMD ["api"]
