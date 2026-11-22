FROM golang:1.27.3-bookworm AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY api ./api
COPY cmd ./cmd
COPY internal ./internal
COPY pkg ./pkg
ARG APP_VERSION
ARG APP_REVISION
RUN --mount=type=cache,target=/root/.cache/go-build CGO_ENABLED=0 go build -trimpath -o /out/mr-sandbox-tools ./cmd/sandbox-tools
RUN --mount=type=cache,target=/root/.cache/go-build CGO_ENABLED=0 go build -trimpath \
    -ldflags "-X github.com/ember-workbench/briquettes/internal/buildinfo.Version=${APP_VERSION} -X github.com/ember-workbench/briquettes/internal/buildinfo.Revision=${APP_REVISION}" \
    -o /out/briquettes ./cmd/api

FROM gcr.io/distroless/static-debian12:nonroot
WORKDIR /app
COPY --from=build /out/briquettes /usr/local/bin/briquettes
COPY --from=build /out/mr-sandbox-tools ./bin/mr-sandbox-tools
COPY config/briquettes.yaml ./config/briquettes.yaml
EXPOSE 8000
ENTRYPOINT ["/usr/local/bin/briquettes"]
