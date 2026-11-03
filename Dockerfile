FROM golang:1.27.1-bookworm AS build
ARG GO_BUILD_PARALLELISM=2
ARG APP_VERSION=devel
ARG APP_REVISION=unknown
ENV GOMAXPROCS=2 GOMEMLIMIT=768MiB
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY api ./api
COPY cmd ./cmd
COPY internal ./internal
COPY pkg ./pkg
# Each service has its own executable and startup wiring.
RUN --mount=type=cache,id=briquettes-go-build,target=/root/.cache/go-build \
    app_build_flags="-X github.com/ember-workbench/briquettes/internal/buildinfo.Version=$APP_VERSION -X github.com/ember-workbench/briquettes/internal/buildinfo.Revision=$APP_REVISION" \
    && CGO_ENABLED=0 go build -ldflags "$app_build_flags" -p "$GO_BUILD_PARALLELISM" -o /out/api ./cmd/api \
    && CGO_ENABLED=0 go build -ldflags "$app_build_flags" -p "$GO_BUILD_PARALLELISM" -o /out/orchestrator ./cmd/orchestrator \
    && CGO_ENABLED=0 go build -ldflags "$app_build_flags" -p "$GO_BUILD_PARALLELISM" -o /out/worker ./cmd/worker \
    && CGO_ENABLED=0 go build -ldflags "$app_build_flags" -p "$GO_BUILD_PARALLELISM" -o /out/workspace-manager ./cmd/workspace-manager \
    && CGO_ENABLED=0 go build -ldflags "$app_build_flags" -p "$GO_BUILD_PARALLELISM" -o /out/workspace-transfer ./cmd/workspace-transfer \
    && CGO_ENABLED=0 go build -ldflags "$app_build_flags" -p "$GO_BUILD_PARALLELISM" -o /out/briquettes ./cmd/briquettes \
    && CGO_ENABLED=0 go build -ldflags "$app_build_flags" -p "$GO_BUILD_PARALLELISM" -o /out/mr ./cmd/mr \
    && CGO_ENABLED=0 go build -ldflags "$app_build_flags" -p "$GO_BUILD_PARALLELISM" -o /out/migrate ./cmd/migrate \
    && CGO_ENABLED=0 go build -ldflags "$app_build_flags" -p "$GO_BUILD_PARALLELISM" -o /out/events-reprocess ./cmd/events-reprocess

FROM node:22-bookworm-slim AS runtime
RUN apt-get update && apt-get install -y --no-install-recommends git ca-certificates curl rsync openssh-client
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
COPY docker/workspace-bootstrap.sh docker/workspace-sshd_config ./docker/
RUN useradd --uid 10001 --create-home worker \
    && mkdir -p /workspaces /workspace-store /workspace-ssh-client /artifacts /fixtures /mock-state && chown -R worker:worker /workspaces /workspace-store /workspace-ssh-client /artifacts /fixtures /mock-state /home/worker
USER worker
CMD ["api"]

# Transfer helpers contain no agent harnesses, model configuration or application role.
FROM debian:bookworm-slim AS workspace-transfer
RUN apt-get update && apt-get install -y --no-install-recommends rsync openssh-server python3 \
    && rm -rf /var/lib/apt/lists/* \
    && useradd --uid 10001 --create-home worker \
    && mkdir -p /run/sshd /workspaces /workspace-ssh-client /workspace-ssh-host \
    && chown -R worker:worker /workspaces /workspace-ssh-client /workspace-ssh-host
COPY --from=build /out/workspace-transfer /usr/local/bin/workspace-transfer
COPY docker/workspace-bootstrap.sh /opt/workspace/bootstrap.sh
COPY docker/workspace-sshd_config /opt/workspace/sshd_config
USER worker
CMD ["/usr/sbin/sshd", "-D", "-e", "-f", "/opt/workspace/sshd_config"]

# The proof executable and SSH server belong only to the integration image.
FROM build AS workspace-proof-build
COPY tests/fixtures/managedworkspace ./tests/fixtures/managedworkspace
RUN --mount=type=cache,id=briquettes-go-build,target=/root/.cache/go-build \
    CGO_ENABLED=0 go build -p "$GO_BUILD_PARALLELISM" -o /out/workspace-proof-worker ./tests/fixtures/managedworkspace/worker

# The production image stays free of CI controller tools and mock executables.
FROM runtime AS integration
USER root
RUN apt-get update && apt-get install -y --no-install-recommends rsync openssh-server python3 \
    && rm -rf /var/lib/apt/lists/* \
    && mkdir -p /run/sshd /workspace-ssh-client /workspace-ssh-host \
    && chown worker:worker /workspace-ssh-client /workspace-ssh-host
COPY --from=workspace-proof-build /out/workspace-proof-worker /usr/local/bin/workspace-proof-worker
COPY tests/integration ./tests/integration
COPY tests/fixtures/managedworkspace ./tests/fixtures/managedworkspace
USER worker

FROM runtime AS production
