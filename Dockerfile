# Multi-stage build: compiles matching Windows and Linux agent binaries first,
# embeds them directly into rmm-server via go:embed, and produces a minimal image.
ARG GO_IMAGE=golang:1.27-alpine
FROM ${GO_IMAGE} AS builder

ENV GOTOOLCHAIN=auto \
    CGO_ENABLED=0

WORKDIR /src

COPY go.mod go.sum ./
RUN go mod download

COPY . .

# 1. Build matching bundled agent binaries into internal/server/agentbin/assets
RUN mkdir -p internal/server/agentbin/assets && \
    GOOS=windows GOARCH=amd64 go build -trimpath -ldflags="-s -w" \
      -o internal/server/agentbin/assets/rmm-agent-windows-amd64.exe \
      ./cmd/rmm-agent && \
    GOOS=linux GOARCH=amd64 go build -trimpath -ldflags="-s -w" \
      -o internal/server/agentbin/assets/rmm-agent-linux-amd64 \
      ./cmd/rmm-agent

# 2. Build rmm-server with the compiled agent binaries embedded
RUN go build -trimpath -ldflags="-s -w" \
      -o /out/rmm-server \
      ./cmd/rmm-server

FROM alpine:3.21
RUN apk add --no-cache ca-certificates tzdata
COPY --from=builder /out/rmm-server /usr/local/bin/rmm-server
EXPOSE 8090 8443
ENTRYPOINT ["/usr/local/bin/rmm-server"]
