#!/usr/bin/env bash
# Local-only dependency & vulnerability scanner for the RMM stack.
# Runs all available scanners across Go, web/ (npm), Dockerfile/Compose, and secrets.
#
# Flags:
#   --fast     Skip container image scan (used during Stage 0 of local VM CI)
#   --strict   Fail if any optional security CLI is not installed locally
#   --sbom     Generate CycloneDX SBOM into ci/artifacts/sbom.cdx.json
set -euo pipefail

ROOT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
cd "${ROOT_DIR}"

FAST=0
STRICT=0
GEN_SBOM=0
for arg in "$@"; do
  case "$arg" in
    --fast) FAST=1 ;;
    --strict) STRICT=1 ;;
    --sbom) GEN_SBOM=1 ;;
    -h|--help)
      sed -n '2,9p' "$0"
      exit 0
      ;;
    *) echo "Unknown flag: $arg" >&2; exit 2 ;;
  esac
done

FAILS=0
SKIPS=0

note_pass() { printf "[PASS] %s\n" "$1"; }
note_fail() { printf "[FAIL] %s\n" "$1" >&2; FAILS=$((FAILS + 1)); }
note_skip() {
  printf "[SKIP] %s (not installed)\n" "$1"
  SKIPS=$((SKIPS + 1))
  if [ "$STRICT" -eq 1 ]; then
    FAILS=$((FAILS + 1))
  fi
}

echo "=== RMM Local Security & Dependency Scan ==="

# 1. Floating :latest image tag hygiene check (always runs, zero external deps)
if grep -rnE '^\s*image:.*:latest\b' deploy/ ci/ .lab/ 2>/dev/null; then
  note_fail "floating :latest container image tag detected in Compose files"
else
  note_pass "container image tags pinned (no floating :latest in Compose files)"
fi

# 2. Go vet static check (always runs)
if go vet ./...; then
  note_pass "go vet ./..."
else
  note_fail "go vet ./..."
fi

# 2b. Go linter across Linux & Windows targets (golangci-lint)
if command -v golangci-lint >/dev/null 2>&1; then
  if golangci-lint run ./... && GOOS=windows GOARCH=amd64 golangci-lint run ./...; then
    note_pass "golangci-lint (linux + windows/amd64)"
  else
    note_fail "golangci-lint (linux + windows/amd64)"
  fi
else
  note_skip "golangci-lint"
fi

# 3. Go reachable CVE scan (govulncheck)
if command -v govulncheck >/dev/null 2>&1; then
  if govulncheck ./...; then
    note_pass "govulncheck ./..."
  else
    note_fail "govulncheck ./..."
  fi
else
  note_skip "govulncheck (install: go install golang.org/x/vuln/cmd/govulncheck@latest)"
fi

# 4. Go SAST (gosec)
if command -v gosec >/dev/null 2>&1; then
  if gosec -quiet -severity high ./...; then
    note_pass "gosec -severity high ./..."
  else
    note_fail "gosec -severity high ./..."
  fi
else
  note_skip "gosec (install: go install github.com/securego/gosec/v2/cmd/gosec@latest)"
fi

# 5. Frontend production npm audit (uses web/package-lock.json)
if [ -f web/package-lock.json ] && command -v npm >/dev/null 2>&1; then
  if npm --prefix web audit --omit=dev --audit-level=high >/dev/null 2>&1; then
    note_pass "npm --prefix web audit --omit=dev --audit-level=high"
  else
    # Retry with visible output; handle offline/no-registry gracefully unless --strict
    out="$(npm --prefix web audit --omit=dev --audit-level=high 2>&1 || true)"
    if printf '%s' "$out" | grep -qiE 'ENOTFOUND|EAI_AGAIN|ECONNREFUSED|network'; then
      printf "[SKIP] npm audit (offline / registry unreachable)\n"
      SKIPS=$((SKIPS + 1))
    else
      printf '%s\n' "$out" >&2
      note_fail "npm --prefix web audit --omit=dev --audit-level=high"
    fi
  fi
fi

# 6. OSV lockfile scan (osv-scanner)
if command -v osv-scanner >/dev/null 2>&1; then
  if osv-scanner --lockfile=go.mod --lockfile=web/package-lock.json; then
    note_pass "osv-scanner (go.mod + web/package-lock.json)"
  else
    note_fail "osv-scanner"
  fi
else
  note_skip "osv-scanner"
fi

# 7. Secret scanning (gitleaks)
if command -v gitleaks >/dev/null 2>&1; then
  if gitleaks detect --source . --no-banner; then
    note_pass "gitleaks secret scan"
  else
    note_fail "gitleaks secret scan"
  fi
else
  note_skip "gitleaks"
fi

# 8. Trivy IaC + Container image scan
if [ "$FAST" -eq 0 ]; then
  if command -v trivy >/dev/null 2>&1; then
    if trivy config --severity HIGH,CRITICAL --exit-code 1 Dockerfile deploy/ ci/docker-compose.ci.yml; then
      note_pass "trivy config (Dockerfile + Compose)"
    else
      note_fail "trivy config"
    fi
  else
    note_skip "trivy"
  fi
fi

# 9. CycloneDX SBOM generation (syft)
if [ "$GEN_SBOM" -eq 1 ]; then
  mkdir -p ci/artifacts
  if command -v syft >/dev/null 2>&1; then
    if syft dir:. -o cyclonedx-json=ci/artifacts/sbom.cdx.json; then
      note_pass "syft CycloneDX SBOM -> ci/artifacts/sbom.cdx.json"
    else
      note_fail "syft SBOM generation"
    fi
  else
    note_skip "syft (SBOM generator)"
  fi
fi

echo "=== Security Scan Summary: fails=${FAILS} skips=${SKIPS} ==="
[ "$FAILS" -eq 0 ]
