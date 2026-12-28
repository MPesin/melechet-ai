#!/usr/bin/env bash
# Runs the Go toolchain in a container (Go is not installed on the host).
#   scripts/go.sh build ./...      scripts/go.sh test ./...
set -euo pipefail
root="$(cd "$(dirname "$0")/.." && pwd)"
exec docker run --rm -v "$root/orchestrator":/src -v ap-gomod:/go/pkg/mod -v ap-gocache:/root/.cache/go-build \
	-w /src -e CGO_ENABLED=0 golang:1.27-alpine go "$@"
