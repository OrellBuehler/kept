# syntax=docker/dockerfile:1
# Build from the repository root: docker build -f server/Dockerfile .

# Keep the tag in sync with .bun-version; Dependabot bumps tag and digest together.
FROM --platform=$BUILDPLATFORM oven/bun:1.5.0-alpine@sha256:7e147893b5d516a55e86dddb9e2613c9ff255533f43d88ae870f5fc86e897645 AS web
WORKDIR /app
COPY package.json bun.lock ./
RUN bun install --frozen-lockfile --ignore-scripts
COPY . .
RUN bun run build:spa

FROM --platform=$BUILDPLATFORM golang:1.27.5-alpine@sha256:8a75a689dd0c842764e6df05ff6d8a06fd2c2824f3668352f747bef28e6b39fa AS build
WORKDIR /src
COPY server/go.mod server/go.sum ./
RUN go mod download
COPY server .
COPY --from=web /app/server/internal/dist/dist ./internal/dist/dist
ARG TARGETOS TARGETARCH
RUN CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH go build -trimpath -ldflags "-s -w" -o /out/kept ./cmd/kept
# What a program expects from the system it runs on: certificates, a user, a place for temporary files.
RUN mkdir -p /out/root/etc/ssl/certs /out/root/data /out/root/tmp && \
    cp /etc/ssl/certs/ca-certificates.crt /out/root/etc/ssl/certs/ && \
    echo 'kept:x:1001:1001::/data:/sbin/nologin' > /out/root/etc/passwd && \
    echo 'kept:x:1001:' > /out/root/etc/group && \
    chown 1001:1001 /out/root/data && chmod 1777 /out/root/tmp

FROM scratch
ARG APP_VERSION=dev
ARG GIT_HASH=unknown
ARG BUILD_TIMESTAMP=unknown
LABEL org.opencontainers.image.title="kept" \
      org.opencontainers.image.description="Self-hosted personal finance" \
      org.opencontainers.image.source="https://github.com/OrellBuehler/kept" \
      org.opencontainers.image.licenses="PolyForm-Noncommercial-1.0.0" \
      org.opencontainers.image.version="${APP_VERSION}" \
      org.opencontainers.image.revision="${GIT_HASH}" \
      org.opencontainers.image.created="${BUILD_TIMESTAMP}"
COPY --from=build /out/root /
COPY --from=build /out/kept /kept
USER kept
ENV PORT=3000 \
    HOST=0.0.0.0 \
    DATABASE_PATH=/data/kept.db \
    BODY_SIZE_LIMIT=25M
VOLUME ["/data"]
EXPOSE 3000
HEALTHCHECK --interval=30s --timeout=3s --start-period=10s --retries=3 CMD ["/kept", "health"]
ENTRYPOINT ["/kept"]
