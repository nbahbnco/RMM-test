.PHONY: build build-web build-server build-agent-windows build-agent-windows-arm64 build-agent-linux build-msi test test-ui audit sbom ci-local ci-local-full ci-ad up down logs

build: build-server build-agent-linux build-agent-windows build-agent-windows-arm64

build-web:
	npm --prefix web run build

build-server: build-web
	CGO_ENABLED=0 go build -o bin/rmm-server ./cmd/rmm-server

build-agent-linux:
	CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -o bin/rmm-agent ./cmd/rmm-agent

build-agent-windows:
	CGO_ENABLED=0 GOOS=windows GOARCH=amd64 go build -o bin/rmm-agent.exe ./cmd/rmm-agent

build-agent-windows-arm64:
	CGO_ENABLED=0 GOOS=windows GOARCH=arm64 go build -o bin/rmm-agent-windows-arm64.exe ./cmd/rmm-agent

build-msi:
	./scripts/build-msi.sh

# -p 1 serializes test packages: they share a single PostgreSQL instance and
# concurrent packages can deadlock each other's transactions.
test:
	go test -race -p 1 ./...

audit:
	./ci/security-scan.sh

sbom:
	./ci/security-scan.sh --sbom

# Local-only VM lab CI (runs against ephemeral qemu:///session Windows VMs via vmexec)
ci-local:
	python3 ci/run-vm-ci.py --tier fast --use-msi --ui-cdp

ci-local-full:
	python3 ci/run-vm-ci.py --tier full --use-msi --ad-lab --ui-cdp --all-modules

ci-ad:
	python3 ci/run-vm-ci.py --ad-only --use-msi

test-ui:
	python3 ci/run-vm-ci.py --ui-only --skip-build

up: build-server
	docker compose -f deploy/docker-compose.yml up -d

down:
	docker compose -f deploy/docker-compose.yml down

logs:
	docker compose -f deploy/docker-compose.yml logs -f rmm-server
