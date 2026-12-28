#!/usr/bin/env bash
# Prepares this host for the platform. Idempotent: safe to run again, and it
# never changes a value that already exists.
#   - creates .env if missing, and adds any settings a newer .env.example has
#   - creates the data directory and the master encryption key
set -euo pipefail
[ "$(id -u)" -eq 0 ] || { echo "run as root" >&2; exit 1; }
cd "$(dirname "$0")/.."

[ -e .env ] || ./scripts/init-env.sh
# Add settings that exist in .env.example but not yet in .env.
while IFS= read -r line; do
	case "$line" in
	[A-Z]*=*)
		key="${line%%=*}"
		grep -q "^${key}=" .env && continue
		value="${line#*=}"
		[ "$value" = "__GENERATE__" ] && value="$(openssl rand -hex 32)"
		printf '%s=%s\n' "$key" "$value" >>.env
		echo "added $key to .env"
		;;
	esac
done <.env.example
chmod 600 .env

setting() { grep "^$1=" .env | tail -1 | cut -d= -f2-; }
put() { sed -i "s|^$1=.*|$1=$2|" .env; }

[ -n "$(setting DOCKER_GID)" ] || put DOCKER_GID "$(getent group docker | cut -d: -f3)"

# The orchestrator and the workers both run as uid 1000.
data_dir="$(setting DATA_DIR)"
mkdir -p "$data_dir/projects" "$data_dir/work"
chown 1000:1000 "$data_dir" "$data_dir/projects" "$data_dir/work"
chmod 750 "$data_dir"

key_file="$(setting MASTER_KEY_FILE)"
if [ ! -s "$key_file" ]; then
	mkdir -p "$(dirname "$key_file")"
	(umask 077; openssl rand -base64 32 >"$key_file")
	echo "created master key $key_file - back it up somewhere safe, separately from database backups"
fi
# Readable only by the orchestrator's user.
chown 1000:1000 "$key_file"
chmod 400 "$key_file"
echo "host ready"
