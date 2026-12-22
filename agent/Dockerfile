# Build from the root of the repository: docker build -f agent/Dockerfile .

# ─── Build Stage ─────────────────────────────────────────────────────
FROM --platform=$BUILDPLATFORM golang:1.27 AS builder

WORKDIR /src

COPY checks/go.mod checks/
COPY agent/go.mod agent/go.sum agent/
RUN cd agent && go mod download

# Copy source code
COPY checks/ checks/
COPY agent/ agent/

# Build the binary (VERSION is reported to the master when the agent registers)
ARG VERSION=dev
ARG TARGETOS TARGETARCH
RUN cd agent && CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH \
    go build -ldflags="-w -s -X main.version=${VERSION}" -o /agent ./cmd/agent

# ─── Runtime Stage (Distroless) ──────────────────────────────────────
# Distroless static is still fine as it doesn't use package managers at runtime
FROM gcr.io/distroless/static:nonroot

COPY --from=builder /agent /agent

USER nonroot:nonroot

# /livez, /readyz and /metrics (HEALTH_ADDR)
EXPOSE 8081

ENTRYPOINT ["/agent"]
