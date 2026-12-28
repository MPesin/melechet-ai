#!/usr/bin/env bash
# Records the GIFs in the README (docs/images) from the web app itself, on the
# test stack. The scripted engine plays the agents with the answers in
# scripts/dev/demo, so it costs nothing. Record again after a change to a page
# they show.
#   scripts/test-stack.sh up && scripts/dev/record-demo.sh
# Needs Chrome or Chromium and ffmpeg on this computer.
set -euo pipefail
cd "$(dirname "$0")/../.."
ts=scripts/test-stack.sh
demo=scripts/dev/demo
images="$PWD/docs/images"
port="${DEVTOOLS_PORT:-9334}"
app="${APP_URL:-https://localhost:8769}"
for chrome in google-chrome chromium chromium-browser; do command -v "$chrome" >/dev/null && break; done
work="$(mktemp -d)"
browsers=()
finish() { [ ${#browsers[@]} -eq 0 ] || kill "${browsers[@]}" 2>/dev/null || true; wait 2>/dev/null || true; rm -rf "$work"; }
trap finish EXIT
field() { head -1 | python3 -c "import json,sys; print(json.load(sys.stdin)['$1'])"; }

# A person of their own, with a project that holds the script for the agents.
who="maya-$(date +%s)"
"$ts" person "$who" >/dev/null
"$ts" api "$who" PUT /me/api-keys/anthropic "{\"key\":\"sk-ant-api03-test-$who\"}" >/dev/null
project="$("$ts" api "$who" POST /projects '{"name":"Corner Bakery","description":"The website of a small bakery"}' | field id)"
url="$("$ts" api "$who" GET "/projects/$project/code" | field url)"
token="$("$ts" api "$who" POST "/projects/$project/code/token" | field token)"
git init -q "$work/repo"
python3 - "$demo" "$work/repo" <<'PY'
import json, pathlib, sys
demo, repo = map(pathlib.Path, sys.argv[1:])
script = json.loads((demo / "script.json").read_text())
for run in script.values():
    if "files" in run:
        run["files"] = {name: (demo / "files" / name).read_text() for name in run["files"]}
(repo / ".scripted.json").write_text(json.dumps(script))
(repo / "README.md").write_text("# Corner Bakery\n")
PY
git -C "$work/repo" add -A
git -C "$work/repo" -c user.name=Demo -c user.email=demo@example.test commit -qm "The bakery's website"
printf '#!/bin/sh\necho "$GIT_TOKEN"\n' >"$work/askpass"
chmod +x "$work/askpass"
GIT_ASKPASS="$work/askpass" GIT_TOKEN="$token" git -C "$work/repo" -c http.sslCAInfo="$("$ts" home)/ca.crt" \
	push -q --force "https://git@${url#https://}" HEAD:main

mkdir -p "$work/film" "$images"
session="$("$ts" login "$who")"
# The two parts need nothing from each other, so they are filmed side by side,
# each in a browser of its own: a browser does not draw a tab in the background.
film() { # film PART PORT
	docker run --rm --network host -u "$(id -u):$(id -g)" -e APP_URL="$app" -e DEVTOOLS_URL="http://127.0.0.1:$2" \
		-v "$PWD/$demo:/demo:ro" -v "$work/film:/film" node:24-slim node /demo/record.mjs "$session" "$project" /film "$1"
}
for p in "$port" "$((port + 1))"; do
	"$chrome" --headless=new --remote-debugging-port="$p" --user-data-dir="$work/chrome-$p" --ignore-certificate-errors \
		--no-first-run --hide-scrollbars about:blank >/dev/null 2>&1 &
	browsers+=($!)
	for _ in $(seq 50); do curl -sf "http://127.0.0.1:$p/json/version" >/dev/null && break; sleep 0.2; done
done
film schedule "$((port + 1))" &
schedule=$!
film tickets "$port"
wait "$schedule"

encoders=()
for film in "$work"/film/*/; do
	name="$(basename "$film")"
	ffmpeg -v error -y -f concat -i "$film/frames.txt" \
		-vf "fps=10,split[a][b];[a]palettegen=max_colors=96:stats_mode=diff[p];[b][p]paletteuse=dither=none:diff_mode=rectangle" \
		"$images/$name.gif" &
	encoders+=($!)
done
wait "${encoders[@]}"
ls -lh "$images" | awk 'NR>1 {print $9, $5}'
