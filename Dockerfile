FROM golang:1.27.1-bookworm AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY api ./api
COPY cmd ./cmd
COPY internal ./internal
COPY pkg ./pkg
COPY db ./db
# Each service has its own executable and startup wiring.
RUN CGO_ENABLED=0 go build -o /out/api ./cmd/api \
    && CGO_ENABLED=0 go build -o /out/orchestrator ./cmd/orchestrator \
    && CGO_ENABLED=0 go build -o /out/worker ./cmd/worker \
    && CGO_ENABLED=0 go build -o /out/submit ./cmd/submit \
    && CGO_ENABLED=0 go build -o /out/migrate ./cmd/migrate \
    && CGO_ENABLED=0 go build -o /out/history-reprocess ./cmd/history-reprocess

FROM node:22-bookworm-slim AS runtime
RUN apt-get update && apt-get install -y --no-install-recommends git ca-certificates curl
RUN curl -fsSL https://cli.github.com/packages/githubcli-archive-keyring.gpg -o /usr/share/keyrings/githubcli-archive-keyring.gpg \
    && chmod go+r /usr/share/keyrings/githubcli-archive-keyring.gpg \
    && echo "deb [arch=$(dpkg --print-architecture) signed-by=/usr/share/keyrings/githubcli-archive-keyring.gpg] https://cli.github.com/packages stable main" > /etc/apt/sources.list.d/github-cli.list \
    && apt-get update && apt-get install -y --no-install-recommends gh \
    && rm -rf /var/lib/apt/lists/*
ARG CODEX_VERSION=0.162.1
ARG CLAUDE_VERSION=2.1.287
RUN npm install -g @openai/codex@${CODEX_VERSION} @anthropic-ai/claude-code@${CLAUDE_VERSION}
ENV CODEX_VERSION=${CODEX_VERSION}
ENV CLAUDE_VERSION=${CLAUDE_VERSION}
COPY --from=build /usr/local/go /usr/local/go
RUN ln -s /usr/local/go/bin/go /usr/local/bin/go \
    && ln -s /usr/local/go/bin/gofmt /usr/local/bin/gofmt
COPY --from=build /out/ /usr/local/bin/
ENV PATH=/usr/local/go/bin:$PATH HOME=/home/worker GOCACHE=/tmp/go-cache GOMODCACHE=/tmp/go-mod
WORKDIR /opt/factory
COPY tests/fixtures/slug-project ./fixtures/slug-project
COPY config ./config
RUN useradd --uid 10001 --create-home worker \
    && mkdir -p /workspaces /artifacts /fixtures /mock-state && chown -R worker:worker /workspaces /artifacts /fixtures /mock-state /home/worker
USER worker
CMD ["api"]

# The production image stays free of CI controller tools and mock executables.
FROM runtime AS integration
COPY tests/integration ./tests/integration

FROM runtime AS production
