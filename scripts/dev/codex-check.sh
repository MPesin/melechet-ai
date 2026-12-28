#!/usr/bin/env bash
# Runs the real Codex CLI of the worker image against a stand-in for OpenAI,
# with no internet and no cost, and checks what the platform relies on: our
# settings are accepted, the team's tools work, answers in a fixed form come
# back, and only the platform's address is called; with a model this Codex
# knows and with one it does not. Run it after changing the Codex version in
# worker/Dockerfile or the runner.
#   docker compose build worker && scripts/dev/codex-check.sh [IMAGE]
set -euo pipefail
image="${1:-agent-worker:latest}"
here="$(cd "$(dirname "$0")" && pwd)"
name="codex-check-$$"
tmp="$(mktemp -d)"
trap 'docker ps -aq --filter "name=^$name-" | xargs -r docker rm -f >/dev/null 2>&1; docker network rm "$name" >/dev/null 2>&1; rm -rf "$tmp"' EXIT
docker network create --internal "$name" >/dev/null

# run CASE KEY MODEL EXTRA: one task in a worker, as the orchestrator starts
# it, with a stand-in of its own. What the stand-in saw goes to $tmp/CASE.
run() {
	local stub="$name-$1" task
	docker run -d --name "$stub" --network "$name" -v "$here:/stub:ro" -e PYTHONDONTWRITEBYTECODE=1 \
		python:3-alpine python3 -u /stub/codex_check_stub.py 8080 >/dev/null
	for _ in $(seq 40); do
		docker exec "$stub" wget -qO- http://localhost:8080/internal/v1/inbox >/dev/null 2>&1 && break
		sleep 0.25
	done
	task="$(python3 -c 'import base64,json,sys; print(base64.b64encode(json.dumps({"runId":"r","provider":"codex","model":sys.argv[1],"prompt":"-do it","instructions":"ROLE-TEXT","outputSchema":{"type":"object","properties":{"done":{"type":"boolean"}},"required":["done"],"additionalProperties":False}, **json.loads(sys.argv[2])}).encode()).decode())' "$3" "$4")"
	docker run --rm --network "$name" --cap-drop ALL --security-opt no-new-privileges \
		-e TASK_B64="$task" -e ORCHESTRATOR_URL="http://$stub:8080" -e RUN_TOKEN="$2" -e CODEX_BASE_URL="http://$stub:8080/v1" -e CODEX_API_KEY="$2" \
		--entrypoint sh "$image" -c 'echo PLANTED-INSTRUCTION > AGENTS.md; exec node /app/dist/main.js' >"$tmp/$1.worker" 2>&1 || true
	docker logs "$stub" >"$tmp/$1" 2>&1
}
run known sk-proj-test-good gpt-6.2-sol '{}' &
run new sk-proj-test-good gpt-9-sol '{}' &
run nocredit sk-proj-test-nocredit gpt-6.2-sol '{}' &
run unattended sk-proj-test-good gpt-9-sol '{"unattended":true}' &
wait

fail=0
check() { # check CASE WHAT PATTERN
	if grep -q -- "$3" "$tmp/$1"; then echo "ok    $1: $2"; else echo "FAIL  $1: $2"; fail=1; touch "$tmp/$1.failed"; fi
}
check_not() { # check_not CASE WHAT PATTERN
	if grep -q -- "$3" "$tmp/$1"; then echo "FAIL  $1: $2"; fail=1; touch "$tmp/$1.failed"; else echo "ok    $1: $2"; fi
}
for c in known new; do
	check $c "the run succeeds with its structured answer" '"type": "run.completed", "status": "succeeded".*"output": {"done": true}'
	check $c "it runs commands" 'OUTPUTS.*hello-from-shell'
	check $c "the team's tools reach the platform" 'PLATFORM /internal/v1/tools/post_to_thread'
	check $c "and their answer reaches the model" 'OUTPUTS.*noted by the platform'
	check $c "the agent's role is sent" '"has_role": true'
	check $c "instructions planted in the workspace are not read" '"reads_workspace_instructions": false'
	check $c "nothing is stored at OpenAI" '"store": false'
	check_not $c "only the one address of OpenAI is called" '^[A-Z]* /v1/\([^r]\|responses[^ ]\)'
done
# Two and three calls of 1000 tokens in, 400 of them cached, and 200 out.
check known "tokens are counted once" '"inputTokens": 1200, "outputTokens": 400, "cacheReadTokens": 800'
check new "tokens are counted once" '"inputTokens": 1800, "outputTokens": 600, "cacheReadTokens": 1200'
check new "it can search the web" 'REQUEST.*"web_search"'
check_not unattended "it cannot search the web" 'REQUEST.*"web_search"'
check nocredit "the run fails" '"type": "run.completed", "status": "failed"'
for f in "$tmp"/*.failed; do
	[ -e "$f" ] || continue
	c="${f%.failed}"
	echo "--- $(basename "$c"): worker"; tail -c 3000 "$c.worker"
	echo "--- $(basename "$c"): stand-in"; tail -c 6000 "$c"
done
exit "$fail"
