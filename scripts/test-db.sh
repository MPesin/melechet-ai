#!/usr/bin/env bash
# Runs the Go tests with a throwaway PostgreSQL and Redis, so the tests that
# need a database run too (without them those tests are skipped).
#   scripts/test-db.sh                         # everything
#   scripts/test-db.sh ./internal/server -run TestMembers
set -euo pipefail
root="$(cd "$(dirname "$0")/.." && pwd)"
id="ap-test-$$"
net="$id-net"

cleanup() {
	docker rm -f "$id-pg" "$id-redis" >/dev/null 2>&1 || true
	docker network rm "$net" >/dev/null 2>&1 || true
}
trap cleanup EXIT

docker network create "$net" >/dev/null
docker run -d --name "$id-pg" --network "$net" -e POSTGRES_PASSWORD=test postgres:17-alpine >/dev/null
docker run -d --name "$id-redis" --network "$net" redis:8.8-alpine >/dev/null

for _ in $(seq 60); do
	# Over TCP: the image's first, temporary server listens on the socket only.
	if docker exec "$id-pg" psql -h 127.0.0.1 -U postgres -c 'select 1' >/dev/null 2>&1; then break; fi
	sleep 0.5
done
docker exec "$id-pg" psql -q -U postgres -c 'create database app_public' -c 'create database app_pii'

[ $# -gt 0 ] || set -- ./...
# -p 1: the packages share the databases.
docker run --rm --network "$net" -v "$root/orchestrator":/src -v ap-gomod:/go/pkg/mod -v ap-gocache:/root/.cache/go-build \
	-w /src -e CGO_ENABLED=0 \
	-e TEST_DATABASE_URL="postgres://postgres:test@$id-pg:5432/app_public" \
	-e TEST_PII_DATABASE_URL="postgres://postgres:test@$id-pg:5432/app_pii" \
	-e TEST_REDIS_URL="redis://$id-redis:6379/0" \
	golang:1.27-alpine go test -p 1 -count=1 "$@"
