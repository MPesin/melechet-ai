#!/usr/bin/env bash
# A second, throwaway copy of the whole stack on this host, for trying a
# change with several people before the real stack gets it. It has its own
# databases, data directory, ports, images and worker network; the real stack
# is not touched. Agents run with the scripted "fake" engine: no model calls.
#
#   scripts/test-stack.sh up            build this checkout and start it on https://localhost:8769
#   scripts/test-stack.sh person NAME   create a person NAME@example.test who can sign in (prints nothing secret)
#   scripts/test-stack.sh login NAME    print a session cookie for NAME ("admin" is the platform's admin)
#   scripts/test-stack.sh password NAME print NAME's password, to sign in on https://localhost:8769
#   scripts/test-stack.sh api NAME METHOD PATH [JSON]   call the API as NAME
#   scripts/test-stack.sh mail ADDRESS  the newest email sent to ADDRESS (all email is caught, none leaves)
#   scripts/test-stack.sh psql [ARGS]   psql on the test stack's app_public database
#   scripts/test-stack.sh home          print the directory it keeps its files in
#   scripts/test-stack.sh stub-log      what reached the stand-in for the model providers (key endings only)
#
# API keys: the stand-in accepts any key that starts with "sk-ant-api03-test-"
# (Anthropic) or "sk-proj-test-" (OpenAI); one that contains "nocredit" is
# accepted when saved and refused when used.
#   scripts/test-stack.sh down          stop it and delete everything it stored
set -euo pipefail
root="$(cd "$(dirname "$0")/.." && pwd)"
# Its files belong to user 1000, the orchestrator's user in its container. Root
# can arrange that, and so can user 1000 in a directory of their own.
case "$(id -u)" in
0) home="${TEST_STACK_HOME:-/var/lib/melechet-ai-test}" ;;
1000) home="${TEST_STACK_HOME:-${XDG_STATE_HOME:-$HOME/.local/state}/melechet-ai-test}" ;;
*) echo "run as root, or as the user with id 1000" >&2; exit 1 ;;
esac
envf="$home/.env"
https_port=8769
app="https://localhost:$https_port"

compose() { docker compose -p ap-test --env-file "$envf" -f "$root/compose.yml" -f "$root/compose.test.yml" "$@"; }
setting() { grep "^$1=" "$envf" | tail -1 | cut -d= -f2-; }
ca() {
	[ -s "$home/ca.crt" ] || compose exec -T caddy cat /data/caddy/pki/authorities/local/root.crt >"$home/ca.crt"
	echo "$home/ca.crt"
}
# add_person NAME: an account NAME@example.test with a random password,
# kept in $home/people. The first one made is the platform's admin.
add_person() {
	mkdir -p "$home/people"
	# Random, with the capital, number and symbol every new password needs.
	(umask 077; echo "Tp-$(openssl rand -hex 16)" >"$home/people/$1")
	compose exec -T orchestrator orchestrator account add "$1@example.test" "$1" <"$home/people/$1" >/dev/null
}
session_of() {
	local f="$home/sessions/$1"
	if [ ! -s "$f" ]; then
		mkdir -p "$home/sessions"
		(cd "$root" && ENV_FILE="$envf" CA_FILE="$(ca)" LOGIN_EMAIL="$1@example.test" LOGIN_PASSWORD="$(cat "$home/people/$1")" scripts/dev/login.py) >"$f"
		chmod 600 "$f"
	fi
	cat "$f"
}

case "${1:-}" in
up)
	mkdir -p "$home/data/projects" "$home/data/work" "$home/people"
	chmod 700 "$home"
	if [ ! -e "$envf" ]; then
		while IFS= read -r line; do
			case "$line" in
			[A-Z]*=__GENERATE__) printf '%s=%s\n' "${line%%=*}" "$(openssl rand -hex 32)" ;;
			[A-Z]*=*) printf '%s\n' "$line" ;;
			esac
		done <"$root/.env.example" >"$envf"
		put() { sed -i "/^$1=/d" "$envf"; printf '%s=%s\n' "$1" "$2" >>"$envf"; }
		put HTTP_PORT 8768
		put HTTPS_PORT "$https_port"
		put DATA_DIR "$home/data"
		put MASTER_KEY_FILE "$home/master.key"
		put DOCKER_GID "$(getent group docker | cut -d: -f3)"
		put ALLOW_FAKE_PROVIDER 1
		put SIGNUP open
		put INSTANCE ap-test
		put WORKER_SUBNETS 10.214.0.0/16
		chmod 600 "$envf"
	fi
	# Settings added since this stack's .env was made. Run networks are cut from
	# a range of their own, apart from the real stack's.
	grep -q '^WORKER_SUBNETS=' "$envf" || echo 'WORKER_SUBNETS=10.214.0.0/16' >>"$envf"
	if [ ! -s "$home/master.key" ]; then
		(umask 077; openssl rand -base64 32 >"$home/master.key")
	fi
	chown 1000:1000 "$home/master.key" "$home/data" "$home/data/projects" "$home/data/work"
	chmod 400 "$home/master.key"
	chmod 755 "$home"
	compose --profile build build orchestrator worker
	compose up -d
	echo "waiting for the app to answer..."
	for _ in $(seq 120); do
		if curl -sf -m 5 -o /dev/null --cacert "$(ca)" "$app/healthz" 2>/dev/null; then
			# Every agent uses the scripted engine: nothing here calls a model.
			compose exec -T postgres psql -q -U postgres -d app_public -c "update agent_definitions set provider='fake'" || true
			# The first account made is the admin.
			[ -s "$home/people/admin" ] || add_person admin
			echo "test stack is up: $app (admin@example.test; password: scripts/test-stack.sh password admin)"
			exit 0
		fi
		sleep 5
	done
	echo "the test stack did not come up; see: docker compose -p ap-test logs" >&2
	exit 1
	;;
person)
	name="${2:?name}"
	add_person "$name"
	echo "created $name ($name@example.test)"
	;;
login)
	session_of "${2:?name}"
	;;
password)
	cat "$home/people/${2:?name}"
	;;
mail)
	to="${2:?address}"
	compose exec -T mailpit wget -qO- "http://localhost:8025/api/v1/search?limit=1&query=$(python3 -c 'import sys,urllib.parse; print(urllib.parse.quote("to:\""+sys.argv[1]+"\""))' "$to")" |
		python3 -c 'import json,sys; m=json.load(sys.stdin)["messages"]; print(m[0]["ID"] if m else "")' | {
		read -r id
		[ -n "$id" ] || { echo "no email to $to" >&2; exit 1; }
		compose exec -T mailpit wget -qO- "http://localhost:8025/view/$id.txt"
	}
	;;
api)
	name="${2:?name}" method="${3:?method}" path="${4:?path}"
	curl -sS -m 60 --cacert "$(ca)" -X "$method" "$app/api/v1$path" -b "__Host-session=$(session_of "$name")" \
		-H "Content-Type: application/json" -w '\n%{http_code}\n' ${5:+-d "$5"}
	;;
stub-log)
	compose logs --no-log-prefix model-stub
	;;
home)
	echo "$home"
	;;
psql)
	shift
	compose exec -T postgres psql -U postgres -d app_public "$@"
	;;
down)
	[ -e "$envf" ] && compose --profile build down -v --remove-orphans
	docker ps -aq --filter label=ap-test.run-id | xargs -r docker rm -f >/dev/null
	docker image rm -f agent-orchestrator:test agent-worker:test >/dev/null 2>&1 || true
	rm -rf "$home"
	echo "test stack removed"
	;;
*)
	sed -n '2,22p' "$0" | sed 's/^# \{0,1\}//'
	exit 1
	;;
esac
