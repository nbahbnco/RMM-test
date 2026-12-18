# Multi-stage build:
# 1. Compiles the IBM Carbon v11 React SPA (web/) into internal/server/api/webdist
# 2. Compiles matching Windows and Linux agent binaries into internal/server/agentbin/assets
# 3. Embeds both directly into rmm-server via go:embed and produces a minimal Alpine image.
ARG NODE_IMAGE=node:22-alpine
ARG GO_IMAGE=golang:1.27-alpine

FROM ${NODE_IMAGE} AS web-builder
WORKDIR /src
# Reuse a console already built into the build context (CI runs
# scripts/build-server.sh before docker build); only run npm when absent, so
# clean-checkout `docker build` still works standalone.
COPY internal/server/api/webdist ./internal/server/api/webdist
COPY web/package.json web/package-lock.json ./web/
COPY web/ ./web/
RUN if [ ! -s internal/server/api/webdist/index.html ]; then \
      cd web && npm ci --ignore-scripts && npm run build; \
    fi

FROM ${GO_IMAGE} AS builder

ENV GOTOOLCHAIN=auto \
    CGO_ENABLED=0

WORKDIR /src

COPY go.mod go.sum ./
RUN go mod download

COPY . .
COPY --from=web-builder /src/internal/server/api/webdist ./internal/server/api/webdist

# 1. Stage bundled RustDesk MSI (keep custom sidecar fork if copied into build context)
ARG BUNDLE_RUSTDESK=1
ARG RUSTDESK_VERSION=1.5.3
ARG RUSTDESK_SHA256=27f6bfb48a93d524860dd7f4a79e349be14b6dc71295746cf132a060ba4869c8
RUN mkdir -p internal/server/agentbin/assets && \
    if [ "${BUNDLE_RUSTDESK}" = "1" ] && \
       [ ! -s internal/server/agentbin/assets/rmm-rustdesk-windows-amd64.msi ] && \
       [ ! -s internal/server/agentbin/assets/rustdesk-windows-amd64.msi ]; then \
      apk add --no-cache curl && \
      curl -fsSL "https://github.com/rustdesk/rustdesk/releases/download/${RUSTDESK_VERSION}/rustdesk-${RUSTDESK_VERSION}-x86_64.msi" \
        -o internal/server/agentbin/assets/rustdesk-windows-amd64.msi && \
      if [ -n "${RUSTDESK_SHA256}" ]; then \
        echo "${RUSTDESK_SHA256}  internal/server/agentbin/assets/rustdesk-windows-amd64.msi" | sha256sum -c -; \
      fi; \
    fi

# 2. Reuse (or build) matching bundled agent binaries in internal/server/agentbin/assets
RUN mkdir -p internal/server/agentbin/assets && \
    if [ ! -s internal/server/agentbin/assets/rmm-agent-windows-amd64.exe ]; then \
      GOOS=windows GOARCH=amd64 go build -trimpath -ldflags="-s -w" \
        -o internal/server/agentbin/assets/rmm-agent-windows-amd64.exe \
        ./cmd/rmm-agent; \
    fi && \
    if [ ! -s internal/server/agentbin/assets/rmm-agent-linux-amd64 ]; then \
      GOOS=linux GOARCH=amd64 go build -trimpath -ldflags="-s -w" \
        -o internal/server/agentbin/assets/rmm-agent-linux-amd64 \
        ./cmd/rmm-agent; \
    fi

# 3. Build rmm-server with the compiled web SPA, RustDesk MSI, and agent binaries embedded
RUN go build -trimpath -ldflags="-s -w" \
      -o /out/rmm-server \
      ./cmd/rmm-server

FROM alpine:3.24
RUN apk add --no-cache ca-certificates tzdata
COPY --from=builder /out/rmm-server /usr/local/bin/rmm-server
# Run unprivileged (trivy DS-0002); both ports are >1024 and the server
# writes no files at runtime (certs/config come from env or mounts).
RUN adduser -D -u 10001 rmm
USER rmm
EXPOSE 8090 8443
ENTRYPOINT ["/usr/local/bin/rmm-server"]
