# ─── Build Stage ─────────────────────────────────────────────────────
FROM golang:1.27 AS builder

WORKDIR /app

# Copy go mod files first for caching
COPY go.mod go.sum ./
RUN go mod download

# Copy source code
COPY . .

# Build the binary (VERSION shows up in uptimehub_build_info)
ARG VERSION=dev
RUN CGO_ENABLED=0 GOOS=linux go build -ldflags="-w -s -X main.version=${VERSION}" -o /server ./cmd/server

# ─── Runtime Stage (Distroless) ──────────────────────────────────────
# distroless/static ships CA certificates (needed for HTTPS to Slack,
# webhooks and SMTP with TLS) and time zone data, and runs as non-root
FROM gcr.io/distroless/static:nonroot

COPY --from=builder /server /server

USER nonroot:nonroot

EXPOSE 8080

ENTRYPOINT ["/server"]
