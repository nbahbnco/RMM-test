# Multi-stage build:
# 1. Compiles the IBM Carbon v11 React SPA (web/) into internal/server/api/webdist
# 2. Compiles matching Windows and Linux agent binaries into internal/server/agentbin/assets
# 3. Embeds both directly into rmm-server via go:embed and produces a minimal Alpine image.
ARG NODE_IMAGE=node:22-alpine
ARG GO_IMAGE=golang:1.27-alpine

FROM ${NODE_IMAGE} AS web-builder
WORKDIR /src/web
COPY web/package.json web/package-lock.json ./
RUN npm ci --ignore-scripts
COPY web/ ./
RUN npm run build

FROM ${GO_IMAGE} AS builder

ENV GOTOOLCHAIN=auto \
    CGO_ENABLED=0

WORKDIR /src

COPY go.mod go.sum ./
RUN go mod download

COPY . .
COPY --from=web-builder /src/internal/server/api/webdist ./internal/server/api/webdist

# 1. Build matching bundled agent binaries into internal/server/agentbin/assets
RUN mkdir -p internal/server/agentbin/assets && \
    GOOS=windows GOARCH=amd64 go build -trimpath -ldflags="-s -w" \
      -o internal/server/agentbin/assets/rmm-agent-windows-amd64.exe \
      ./cmd/rmm-agent && \
    GOOS=linux GOARCH=amd64 go build -trimpath -ldflags="-s -w" \
      -o internal/server/agentbin/assets/rmm-agent-linux-amd64 \
      ./cmd/rmm-agent

# 2. Build rmm-server with the compiled web SPA and agent binaries embedded
RUN go build -trimpath -ldflags="-s -w" \
      -o /out/rmm-server \
      ./cmd/rmm-server

FROM alpine:3.21
RUN apk add --no-cache ca-certificates tzdata
COPY --from=builder /out/rmm-server /usr/local/bin/rmm-server
EXPOSE 8090 8443
ENTRYPOINT ["/usr/local/bin/rmm-server"]
