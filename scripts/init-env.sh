#!/usr/bin/env bash
# Creates .env from .env.example with a fresh random value for every secret.
# Refuses to overwrite an existing .env.
#   HTTPS_PORT=9443 scripts/init-env.sh     # other ports than the usual ones
set -euo pipefail
cd "$(dirname "$0")/.."
[ ! -e .env ] || { echo ".env already exists; not touching it" >&2; exit 1; }

umask 077
while IFS= read -r line; do
	case "$line" in
	*=__GENERATE__) printf '%s=%s\n' "${line%%=*}" "$(openssl rand -hex 32)" ;;
	HTTP_PORT=*) printf 'HTTP_PORT=%s\n' "${HTTP_PORT:-${line#*=}}" ;;
	HTTPS_PORT=*) printf 'HTTPS_PORT=%s\n' "${HTTPS_PORT:-${line#*=}}" ;;
	*) printf '%s\n' "$line" ;;
	esac
done <.env.example >.env
echo "Wrote .env (mode 600). Next: sudo scripts/setup-host.sh"
