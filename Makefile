.PHONY: build build-web build-server build-agent-windows build-agent-linux test up down logs

build: build-server build-agent-linux build-agent-windows

build-web:
	npm --prefix web run build

build-server: build-web
	CGO_ENABLED=0 go build -o bin/rmm-server ./cmd/rmm-server

build-agent-linux:
	CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -o bin/rmm-agent ./cmd/rmm-agent

build-agent-windows:
	CGO_ENABLED=0 GOOS=windows GOARCH=amd64 go build -o bin/rmm-agent.exe ./cmd/rmm-agent

# -p 1 serializes test packages: they share a single PostgreSQL instance and
# concurrent packages can deadlock each other's transactions.
test:
	go test -race -p 1 ./...

up: build-server
	docker compose -f deploy/docker-compose.yml up -d

down:
	docker compose -f deploy/docker-compose.yml down

logs:
	docker compose -f deploy/docker-compose.yml logs -f rmm-server
