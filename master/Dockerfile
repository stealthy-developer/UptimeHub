# Build from the root of the repository: docker build -f master/Dockerfile .

# ─── Web pages ───────────────────────────────────────────────────────
# Plain files, so one build serves every platform
FROM --platform=$BUILDPLATFORM node:24 AS web

WORKDIR /app

COPY frontend/package.json frontend/package-lock.json ./
RUN npm ci

COPY frontend/ .
RUN npm run build
# The master sends these to browsers that accept gzip
RUN find out -type f \( -name '*.html' -o -name '*.js' -o -name '*.css' -o -name '*.txt' -o -name '*.json' -o -name '*.svg' \) -exec gzip -9 -k {} +

# ─── Build Stage ─────────────────────────────────────────────────────
FROM --platform=$BUILDPLATFORM golang:1.27 AS builder

WORKDIR /src

# Copy go mod files first for caching
COPY checks/go.mod checks/
COPY master/go.mod master/go.sum master/
RUN cd master && go mod download

# Copy source code, and the web pages to embed
COPY checks/ checks/
COPY master/ master/
COPY --from=web /app/out/ master/internal/web/dist/

# Build the binary (VERSION shows up in uptimehub_build_info)
ARG VERSION=dev
ARG TARGETOS TARGETARCH
RUN cd master && CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH \
    go build -ldflags="-w -s -X main.version=${VERSION}" -o /server ./cmd/server
RUN mkdir /data

# ─── Runtime Stage (Distroless) ──────────────────────────────────────
# distroless/static ships CA certificates (needed for HTTPS to Slack,
# webhooks and SMTP with TLS) and time zone data, and runs as non-root
FROM gcr.io/distroless/static:nonroot

COPY --from=builder /server /server

# Without a PostgreSQL server (any DB_* setting), the data is in one file.
# Mount a volume here to keep it: docker run -v uptimehub:/data ...
COPY --from=builder --chown=nonroot:nonroot /data /data
ENV DB_DRIVER=auto SQLITE_PATH=/data/uptimehub.db

USER nonroot:nonroot

# The status page, the admin pages and the API
EXPOSE 8080

HEALTHCHECK --interval=60s --timeout=5s --start-period=60s --start-interval=2s CMD ["/server", "healthcheck"]

ENTRYPOINT ["/server"]
