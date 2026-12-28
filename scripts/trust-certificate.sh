#!/usr/bin/env bash
# Tells git on this computer to trust the certificate of a Melechet AI that
# runs here on localhost. Caddy makes that certificate itself, so nothing else
# trusts it. It counts for this one address only.
#   scripts/trust-certificate.sh          # run it as yourself, not with sudo
set -euo pipefail
cd "$(dirname "$0")/.."
. scripts/lib.sh
port="$(setting HTTPS_PORT)"
address="https://$(setting APP_DOMAIN):${port:-8767}/"
file="${XDG_CONFIG_HOME:-$HOME/.config}/melechet-ai/local-ca.crt"
mkdir -p "$(dirname "$file")"
docker compose exec -T caddy cat /data/caddy/pki/authorities/local/root.crt >"$file.new"
mv "$file.new" "$file"
git config --global "http.$address.sslCAInfo" "$file"
echo "git now trusts $address"
echo "To stop your browser's warning too, import $file as an authority in its certificate settings."
