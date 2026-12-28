#!/usr/bin/env bash
# Creates .env from .env.example with a fresh random value for every secret.
# Refuses to overwrite an existing .env.
set -euo pipefail
cd "$(dirname "$0")/.."
[ ! -e .env ] || { echo ".env already exists; not touching it" >&2; exit 1; }

umask 077
while IFS= read -r line; do
	case "$line" in
	*=__GENERATE__) printf '%s=%s\n' "${line%%=*}" "$(openssl rand -hex 32)" ;;
	*) printf '%s\n' "$line" ;;
	esac
done <.env.example >.env
echo "Wrote .env (mode 600). Fill in the domains, ACME_EMAIL and SMTP settings."
