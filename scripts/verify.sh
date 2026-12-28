#!/usr/bin/env bash
# Checks that the stack is up and locked down. Run from the project root, on the
# machine that runs it (a server or your own computer).
# Works for both setups: localhost-only (Caddy's local CA) and public (Let's Encrypt).
#   scripts/verify.sh            # your own computer
#   sudo scripts/verify.sh --server    # a server: also SSH, the firewall and fail2ban
set -uo pipefail
cd "$(dirname "$0")/.."
. scripts/lib.sh
APP_DOMAIN="$(setting APP_DOMAIN)"
HTTP_PORT="$(setting HTTP_PORT)"; HTTP_PORT="${HTTP_PORT:-8766}"
HTTPS_PORT="$(setting HTTPS_PORT)"; HTTPS_PORT="${HTTPS_PORT:-8767}"
BIND_ADDR="$(setting BIND_ADDR)"; BIND_ADDR="${BIND_ADDR:-127.0.0.1}"

fail=0
check() { # check "description" command...
	local what="$1"; shift
	if "$@" >/dev/null 2>&1; then echo "ok    $what"; else echo "FAIL  $what"; fail=1; fi
}

# Always talk to this machine, whatever DNS says.
C=(curl -s -m 10)
for d in "$APP_DOMAIN" unknown.invalid; do
	C+=(--resolve "$d:$HTTP_PORT:127.0.0.1" --resolve "$d:$HTTPS_PORT:127.0.0.1")
done
local_mode=0
if [ "$BIND_ADDR" = "127.0.0.1" ]; then
	local_mode=1
	ca="$(mktemp)"; trap 'rm -f "$ca"' EXIT
	docker compose exec -T caddy cat /data/caddy/pki/authorities/local/root.crt >"$ca" 2>/dev/null
	C+=(--cacert "$ca")
fi
redirects() { # redirects URL EXPECTED_LOCATION
	[ "$("${C[@]}" -o /dev/null -w '%{http_code} %{redirect_url}' "$1")" = "308 $2" ]
}
# The redirect target as the Caddyfile in use writes it.
if [ "$local_mode" -eq 1 ]; then tp=":$HTTPS_PORT"; else tp=""; fi

for d in "$APP_DOMAIN" unknown.invalid; do
	check "http://$d:$HTTP_PORT redirects to https" \
		redirects "http://$d:$HTTP_PORT/some/path?q=1" "https://$d$tp/some/path?q=1"
done
check "POST over http is redirected, not served" sh -c \
	"[ \"\$(curl -s -m 10 -o /dev/null -w '%{http_code}' -X POST http://127.0.0.1:$HTTP_PORT/api)\" = 308 ]"
for d in "$APP_DOMAIN"; do
	check "https://$d:$HTTPS_PORT answers with a trusted certificate" "${C[@]}" -f -o /dev/null -L "https://$d:$HTTPS_PORT/"
done
if [ "$local_mode" -eq 1 ]; then
	check "Caddy is not reachable from outside (bound to 127.0.0.1 only)" sh -c \
		"docker compose ps caddy --format '{{range .Publishers}}{{if .PublishedPort}}{{.URL}} {{end}}{{end}}' | grep -qx '\(127\.0\.0\.1 *\)\{1,\}'"
else
	for d in "$APP_DOMAIN"; do
		check "https://$d sends HSTS" sh -c "curl -sI -m 10 https://$d/ | grep -qi '^strict-transport-security: max-age=31536000'"
	done
fi

# Server hardening (scripts/harden.sh) is checked on a server: asked for with
# --server, or when the app is served beyond 127.0.0.1.
if [ "${1:-}" = --server ] || [ "$local_mode" -eq 0 ]; then
	check "sshd: password login off" sh -c "sshd -T | grep -qx 'passwordauthentication no'"
	check "sshd: keyboard-interactive off" sh -c "sshd -T | grep -qx 'kbdinteractiveauthentication no'"
	check "ssh refuses a password-only login" sh -c \
		"ssh -o PubkeyAuthentication=no -o PreferredAuthentications=password,keyboard-interactive -o StrictHostKeyChecking=no -o UserKnownHostsFile=/dev/null -o ConnectTimeout=5 nobody@127.0.0.1 true </dev/null 2>&1 | grep -q 'Permission denied (publickey)'"
	check "sshd: root login disabled" sh -c "sshd -T | grep -qx 'permitrootlogin no'"
	check "ufw active" sh -c "ufw status | grep -q 'Status: active'"
	check "fail2ban sshd jail running" fail2ban-client status sshd
else
	echo "skip  server hardening (bound to 127.0.0.1 only; --server checks it)"
fi
check "all containers running" sh -c \
	"[ -z \"\$(docker compose ps --status exited --status restarting --status dead -q)\" ] && [ -n \"\$(docker compose ps -q)\" ]"
check "the web app is served" sh -c "${C[*]} -f https://$APP_DOMAIN:$HTTPS_PORT/ | grep -qi '<div id=\"root\"'"
check "the API refuses requests without a session" sh -c \
	"[ \"\$(${C[*]} -o /dev/null -w '%{http_code}' https://$APP_DOMAIN:$HTTPS_PORT/api/v1/me)\" = 401 ]"
check "sign-in answers on the app's own first page" sh -c \
	"${C[*]} -f https://$APP_DOMAIN:$HTTPS_PORT/api/v1/auth/options | grep -q '\"signup_open\"'"
check "a wrong password is refused" sh -c \
	"[ \"\$(${C[*]} -o /dev/null -w '%{http_code}' -H 'Content-Type: application/json' -d '{\"email\":\"verify@example.invalid\",\"password\":\"not-a-password\"}' https://$APP_DOMAIN:$HTTPS_PORT/api/v1/auth/login)\" = 401 ]"
check "the worker-facing API is not reachable through Caddy" sh -c \
	"! ${C[*]} -X POST https://$APP_DOMAIN:$HTTPS_PORT/internal/v1/heartbeat | grep -q 'run token'"
check "worker image is built" docker image inspect agent-worker:latest

exit "$fail"
