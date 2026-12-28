#!/usr/bin/env bash
# Writes a backup of everything people's work lives in: both databases, the
# project repositories and work directories. Run on the server, from the
# project root, as root (on a Mac, as yourself).
#
#   scripts/backup.sh /path/to/backups        # writes backup-YYYYmmdd-HHMMSS/ there
#   COMPOSE_PROJECT=ap-test ENV_FILE=/var/lib/melechet-ai-test/.env scripts/backup.sh /tmp/b
#
# NOT in the backup, on purpose: the master key (MASTER_KEY_FILE) and .env.
# Without the master key the encrypted parts of a backup (transcripts,
# messages, briefs, profiles, API keys) cannot be read. Keep a copy of the
# key and of .env somewhere else than the backups: a backup that holds its
# own key protects nothing.
#
# The rest of a backup is readable by whoever holds it: ticket text, project
# memory, file contents, and password hashes (argon2id, in app_pii). Treat
# the backup as you treat the server's disk: encrypt it before it leaves.
#
# The databases and the files are copied one after another, not at one
# instant. For a backup that is exact, stop the orchestrator first.
#
# To restore on a fresh server: set the stack up as in docs/server.md with the
# same master key, stop the orchestrator, load each .sql file with psql into
# its database, unpack data.tar.gz into DATA_DIR, start the orchestrator.
# Restoring has not been rehearsed on the development machine: try it on a
# spare machine before you rely on it.
set -euo pipefail
dest="${1:?where to write the backup}"
cd "$(dirname "$0")/.."
envf="${ENV_FILE:-.env}"
project="${COMPOSE_PROJECT:-melechet-ai}"
[ -r "$envf" ] || { echo "cannot read $envf" >&2; exit 1; }
data_dir="$(sed -n 's/^DATA_DIR=//p' "$envf" | tail -1 | tr -d '"'"'"'"')"
[ -d "$data_dir" ] || { echo "DATA_DIR in $envf is not a directory: '$data_dir'" >&2; exit 1; }
[ -r "$data_dir/projects" ] && [ -w "$data_dir" ] || [ "$(id -u)" -eq 0 ] || { echo "run as root: $data_dir is not yours" >&2; exit 1; }
out="$dest/backup-$(date -u +%Y%m%d-%H%M%S)"
umask 077
mkdir -p "$out"

pg="$(docker ps --format '{{.Names}}' | { grep -E "^${project}-postgres-" || true; } | head -1)"
[ -n "$pg" ] || { echo "the postgres container of $project is not running" >&2; exit 1; }
for db in app_public app_pii; do
	docker exec "$pg" pg_dump -U postgres --clean --if-exists "$db" >"$out/$db.sql"
done
# Repositories are bare git directories; a tar of them while agents work is
# consistent enough to restore from, since git writes objects before refs.
# tar exits 1 when a file changed while it was read, which is normal while
# agents work; only a worse failure stops the backup.
tar -C "$data_dir" -czf "$out/data.tar.gz" projects work || [ $? -eq 1 ]
( cd "$out" && if command -v sha256sum >/dev/null; then sha256sum ./*; else shasum -a 256 ./*; fi >SHA256SUMS )
du -sh "$out" | cut -f1 | xargs -I{} echo "backup written: $out ({})"
echo "remember: the master key is not in it"
