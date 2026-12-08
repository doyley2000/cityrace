# syntax=docker/dockerfile:1
#
# One image: the Go API with the built Web Admin inside it. The API serves the
# admin on every path it does not own, so both share an origin (no CORS).
#
# Build context is the REPOSITORY ROOT, because the web admin imports
# contracts/map-schema.json:
#
#   docker build -f infra/deploy/Dockerfile --build-arg VERSION=$(git rev-parse --short HEAD) .

FROM node:22-bookworm-slim AS web
WORKDIR /src/web-admin
COPY web-admin/package.json web-admin/package-lock.json ./
RUN npm ci
# The build type-checks tests too, and those read the seed map.
COPY contracts /src/contracts
COPY docs/seed-maps /src/docs/seed-maps
COPY web-admin ./
RUN npm run build

FROM golang:1.26-bookworm AS api
WORKDIR /src/backend
COPY backend/go.mod backend/go.sum ./
RUN go mod download
COPY backend ./
ARG VERSION=dev
RUN CGO_ENABLED=0 go build -trimpath -ldflags "-s -w -X main.version=${VERSION}" -o /out/api ./cmd/api

# Static distroless: CA certificates and tzdata, no shell. It runs as root on
# purpose for now: Fly writes the JWT key file (fly.*.toml [[files]]) and its
# file mode is not documented. Each Machine is a VM that runs only this
# process. Once staging shows the key is readable by uid 65532, switch to the
# `:nonroot` tag.
FROM gcr.io/distroless/static-debian12
COPY --from=api /out/api /usr/local/bin/api
COPY --from=web /src/web-admin/dist /srv/web-admin
ENV API_ADDR=:8080 \
    WEB_ADMIN_DIR=/srv/web-admin
EXPOSE 8080
# `api` serves; `api migrate` is the release step (fly.*.toml [deploy]).
ENTRYPOINT ["/usr/local/bin/api"]
