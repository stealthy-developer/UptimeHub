# ─── Build Stage ─────────────────────────────────────────────────────
FROM golang:1.27 AS builder

WORKDIR /app

COPY go.mod go.sum ./
RUN go mod download

# Copy source code
COPY . .

# Build the binary (VERSION is reported to the master when the agent registers)
ARG VERSION=dev
RUN CGO_ENABLED=0 GOOS=linux go build -ldflags="-w -s -X main.version=${VERSION}" -o /agent ./cmd/agent

# ─── Runtime Stage (Distroless) ──────────────────────────────────────
# Distroless static is still fine as it doesn't use package managers at runtime
FROM gcr.io/distroless/static:nonroot

COPY --from=builder /agent /agent

USER nonroot:nonroot

# /livez, /readyz and /metrics (HEALTH_ADDR)
EXPOSE 8081

ENTRYPOINT ["/agent"]
