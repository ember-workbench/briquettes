FROM node:24.23.0-bookworm-slim AS frontend
WORKDIR /src/web
COPY web/package.json web/package-lock.json ./
COPY web/patches ./patches
RUN npm ci
COPY web ./
RUN npm run build

FROM frontend AS veneer-build
RUN npm prune --omit=dev --ignore-scripts --no-audit --no-fund

FROM node:24.23.0-bookworm-slim AS veneer
WORKDIR /app
COPY --from=veneer-build /src/web/node_modules ./node_modules
COPY --from=veneer-build /src/web/dist-ssr ./dist-ssr
USER 1000:1000
ENTRYPOINT ["node", "/app/node_modules/@veneer-ts/ssr/dist/cli.js", "/app/dist-ssr/ssr.mjs"]

FROM golang:1.27.5-bookworm AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY api ./api
COPY cmd ./cmd
COPY internal ./internal
COPY pkg ./pkg
ARG APP_VERSION
ARG APP_REVISION
RUN --mount=type=cache,target=/root/.cache/go-build CGO_ENABLED=0 go build -trimpath \
    -ldflags "-X github.com/ember-workbench/briquettes/internal/buildinfo.Version=${APP_VERSION} -X github.com/ember-workbench/briquettes/internal/buildinfo.Revision=${APP_REVISION}" \
    -o /out/briquettes ./cmd/api

FROM gcr.io/distroless/static-debian12:nonroot
WORKDIR /app
COPY --from=build /out/briquettes /usr/local/bin/briquettes
COPY --from=frontend /src/web/dist ./web/dist
EXPOSE 8000
ENTRYPOINT ["/usr/local/bin/briquettes"]
