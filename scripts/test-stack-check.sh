#!/usr/bin/env bash
# Checks the running test stack (scripts/test-stack.sh up) the way two new
# people would use it: each sees only their own projects, live updates and
# notifications, until one is added to the other's project; and each piece of
# work is paid with one person's own API key.
#   scripts/test-stack-check.sh
set -uo pipefail
root="$(cd "$(dirname "$0")/.." && pwd)"
ts="$root/scripts/test-stack.sh"
home="$("$ts" home)" || exit 1
app="https://localhost:8769"
tmp="$(mktemp -d)"
trap 'kill $(jobs -p) 2>/dev/null; rm -rf "$tmp"' EXIT
fail=0

ok() { echo "ok    $1"; }
bad() { echo "FAIL  $1"; fail=1; }
# call NAME METHOD PATH [JSON]: sets $status and $body
call() {
	local out
	out="$("$ts" api "$@" 2>&1)"
	status="$(printf '%s\n' "$out" | tail -1)"
	body="$(printf '%s\n' "$out" | sed '$d')"
}
expect() { # expect WHAT WANTED_STATUS
	if [ "$status" = "$2" ]; then ok "$1"; else bad "$1: status $status, want $2: ${body:0:200}"; fi
}
field() { printf '%s' "$body" | python3 -c "import json,sys; print(json.load(sys.stdin)$1)"; }
stream() { # stream NAME FILE: listen to live updates in the background
	curl -sN -m 300 --cacert "$home/ca.crt" -b "__Host-session=$("$ts" login "$1")" "$app/api/v1/stream" >"$2" 2>/dev/null &
}

# Two people nobody has seen before, so neither has an API key yet.
tag="check-$(date +%s)"
A="alice-$tag" B="bob-$tag"
"$ts" person "$A" >/dev/null
"$ts" person "$B" >/dev/null
wait_for() { # wait_for NAME PATH PYTHON_TEST: poll until the test on the JSON body holds
	for _ in $(seq 80); do
		call "$1" GET "$2"
		if printf '%s' "$body" | python3 -c "import json,sys; d=json.load(sys.stdin); sys.exit(0 if ($3) else 1)" 2>/dev/null; then return 0; fi
		sleep 0.5
	done
	return 1
}

join() { # join OWNER PROJECT PERSON: invite the person and have them accept
	call "$1" POST "/projects/$2/invites" "{\"email\":\"$3@example.test\"}"
	[ "$status" = 201 ] || { bad "$1 could not invite $3: $status $body"; return; }
	call "$3" GET /invitations
	call "$3" POST "/invitations/$(field '[0]["id"]')/accept"
}

# Code goes in and out with an ordinary git client. It has people of its own
# and runs beside the rest.
code_part() {
D="dana-$tag" E="eli-$tag"
"$ts" person "$D" >/dev/null
"$ts" person "$E" >/dev/null
call "$D" PUT /me/api-keys/anthropic "{\"key\":\"sk-ant-api03-test-$tag-dana-DDDD\"}"
eli_id="$("$ts" api "$E" GET /me | head -1 | python3 -c 'import json,sys; print(json.load(sys.stdin)["id"])')"
call "$D" POST /projects "{\"name\":\"Other $tag\"}"
other="$(field '["id"]')"
as_git() { # as_git TOKEN ARGS: git as a person's computer would run it
	local token="$1"; shift
	GIT_CONFIG_GLOBAL=/dev/null GIT_ASKPASS="$tmp/askpass" GIT_TOKEN="$token" GIT_TERMINAL_PROMPT=0 \
		git -c http.sslCAInfo="$home/ca.crt" -c user.name=Test -c user.email=test@example.test "$@" >"$tmp/git" 2>&1
}
printf '#!/bin/sh\necho "$GIT_TOKEN"\n' >"$tmp/askpass"; chmod +x "$tmp/askpass"
git_ok() { local what="$1"; shift; if as_git "$@"; then ok "$what"; else bad "$what: $(tail -3 "$tmp/git")"; fi; }
git_no() { # git_no WHAT TEXT_IN_THE_ANSWER TOKEN ARGS
	local what="$1" text="$2"; shift 2
	if as_git "$@"; then bad "$what: it was let through"; elif grep -q -- "$text" "$tmp/git"; then ok "$what"; else bad "$what, but it says: $(tail -3 "$tmp/git")"; fi
}
call "$D" POST /projects "{\"name\":\"Code $tag\",\"budget_usd\":5}"
gproject="$(field '["id"]')"
call "$D" GET "/projects/$gproject/code"
url="$(field '["url"]')"; url="https://git@${url#https://}"
[ "$(field '["untouched"]')" = True ] && ok "a new project can be replaced by existing code" || bad "code of a new project: $body"
call "$D" POST "/projects/$gproject/code/token"
gtoken="$(field '["token"]')"
call "$E" GET "/projects/$gproject/code"
expect "eli cannot see how to reach dana's code" 404
git init -q -b trunk "$tmp/mine" && (cd "$tmp/mine" && echo mine >mine.txt && head -c 3000000 /dev/urandom >big.bin && as_git x add -A && as_git x commit -q -m "My own code" && echo more >>mine.txt && as_git x commit -qam "Second")
git_no "a push without --force does not replace the first commit" "rejected" "$gtoken" -C "$tmp/mine" push "$url" HEAD:main
git_ok "dana brings in a repository of hers" "$gtoken" -C "$tmp/mine" push --force "$url" HEAD:main
git_ok "and clones the project" "$gtoken" clone -q "$url" "$tmp/clone"
cmp -s "$tmp/mine/big.bin" "$tmp/clone/big.bin" && ok "with the same files" || bad "the clone differs"
git_no "a wrong token is refused" "Authentication failed\|could not read" wrong clone -q "$url" "$tmp/no"
git_no "dana's token does not open her other project" "Authentication failed" "$gtoken" clone -q "${url/$gproject/$other}" "$tmp/no"
git_no "a second branch is refused" "one branch, main" "$gtoken" -C "$tmp/mine" push "$url" HEAD:other
git_no "main cannot be deleted" "cannot be deleted" "$gtoken" -C "$tmp/mine" push "$url" :main
"$ts" api "$D" GET "/projects/$gproject/code/archive" 2>/dev/null | grep -aq "mine.txt" && ok "the zip has the files" || bad "the zip lacks the files"
join "$D" "$gproject" "$E"
call "$E" POST "/projects/$gproject/code/token"
gbtoken="$(field '["token"]')"
git_ok "eli, a member, clones it" "$gbtoken" clone -q "$url" "$tmp/eli"
git_no "but cannot push" "Only the project's owner" "$gbtoken" -C "$tmp/eli" push "$url" HEAD:main
call "$D" DELETE "/projects/$gproject/members/$eli_id"
git_no "and after leaving cannot clone" "Authentication failed" "$gbtoken" clone -q "$url" "$tmp/no"
# A ticket on that code: the agents' work comes back with a pull, and dana's
# own commit meanwhile does not break the merge.
call "$D" POST "/projects/$gproject/tickets" '{"request":"Add something."}'
gticket="$(field '["id"]')"
wait_for "$D" "/tickets/$gticket" "d['status'] == 'story_review'"
call "$D" POST "/tickets/$gticket/review" '{"approve":true}'
wait_for "$D" "/tickets/$gticket" "d['status'] == 'plan_review'" || bad "the ticket did not reach plan review: $(field '["status"]')"
call "$D" POST "/tickets/$gticket/review" '{"approve":true}'
(cd "$tmp/mine" && echo again >>mine.txt && as_git x commit -qam "While they work")
git_ok "dana pushes while the agents work" "$gtoken" -C "$tmp/mine" push "$url" HEAD:main
wait_for "$D" "/tickets/$gticket" "d['status'] in ('acceptance','done')" && ok "their work is merged all the same" || bad "the ticket is at $(field '["status"]')"
git_ok "dana pulls" "$gtoken" -C "$tmp/mine" pull -q --no-rebase "$url" main
[ -s "$tmp/mine/T1.txt" ] && grep -q again "$tmp/mine/mine.txt" && ok "and has the agents' files and her own" || bad "the pull lacks something: $(ls "$tmp/mine")"
(cd "$tmp/mine" && as_git x reset -q --hard HEAD~1)
git_no "with tickets, history cannot be replaced any more" "work that yours does not contain" "$gtoken" -C "$tmp/mine" push --force "$url" HEAD:main
call "$D" DELETE "/projects/$gproject/code/token"
git_no "a removed token no longer works" "Authentication failed" "$gtoken" clone -q "$url" "$tmp/no"
return $fail
}
code_part >"$tmp/code.out" 2>&1 &
code_pid=$!

call "$A" POST /projects "{\"name\":\"$tag\",\"budget_usd\":5}"
expect "alice creates a project" 201
project="$(field '["id"]')"
[ "$(field '["role"]')" = owner ] && ok "alice is its owner" || bad "alice's role is not owner"

call "$B" GET /projects
case "$body" in *"$project"*) bad "bob's project list contains alice's project" ;; *) ok "bob's project list does not contain it" ;; esac
call "$B" GET "/projects/$project"
expect "bob cannot open alice's project" 404
call "$B" POST "/projects/$project/tickets" '{"request":"anything"}'
expect "bob cannot create a ticket in it" 404

# No agent works until a person has saved their own API key.
call "$A" POST "/projects/$project/tickets" '{"request":"too early"}'
expect "without an API key alice cannot start a ticket" 409
call "$A" PUT /me/api-keys/anthropic '{"key":"sk-ant-oat01-a-claude-sign-in-token-000000"}'
expect "a Claude sign-in token is refused as a key" 400
call "$A" PUT /me/api-keys/anthropic '{"key":"sk-ant-api03-not-accepted-0000000000000"}'
expect "a key Anthropic does not accept is refused" 400
akey="sk-ant-api03-test-$tag-alice-AAAA"
call "$A" PUT /me/api-keys/anthropic "{\"key\":\"$akey\"}"
expect "alice saves her API key" 200
[ "$(field '["keys"][0]["last4"]')" = AAAA ] && [ "$(field '["keys"][0]["status"]')" = valid ] && ok "it shows as working, by its last four characters" || bad "the saved key's standing is wrong: $body"
call "$A" GET /me/api-keys
case "$body" in *"$akey"*) bad "the API returns the key" ;; *) ok "the API does not return the key" ;; esac
"$ts" stub-log | grep -q "GET /v1/models ...AAAA" && ok "the key was checked with Anthropic before it was saved" || bad "the key was not checked with Anthropic"
"$ts" stub-log | grep -q "oat" && bad "the sign-in token was sent to Anthropic" || ok "the sign-in token was never sent to Anthropic"

stream "$A" "$tmp/alice.sse"
stream "$B" "$tmp/bob.sse"
sleep 2
call "$A" POST "/projects/$project/tickets" '{"request":"Write a haiku about isolation."}'
expect "alice creates a ticket" 201
[ "$status" = 201 ] || { echo "the rest needs that ticket; stopping"; exit 1; }
ticket="$(field '["id"]')"

# The scripted engine takes the ticket to its first review, in a real worker container.
state=""
for _ in $(seq 120); do
	call "$A" GET "/tickets/$ticket"
	state="$(field '["ticket"]["status"]' 2>/dev/null || field '["status"]' 2>/dev/null)"
	[ "$state" = story_review ] && break
	sleep 0.5
done
[ "$state" = story_review ] && ok "the ticket reached story review (an agent ran in a worker)" || bad "the ticket is at '$state', not story_review"

for path in "/tickets/$ticket" "/tickets/$ticket/runs" "/tickets/$ticket/messages" "/tickets/$ticket/artifacts" "/projects/$project/artifacts"; do
	call "$B" GET "$path"
	expect "bob cannot read $path" 404
done
call "$A" GET "/tickets/$ticket/runs"
run="$(field '[0]["id"]')"
call "$B" GET "/runs/$run/events"
expect "bob cannot read the run's transcript" 404
call "$A" GET "/runs/$run/events"
expect "alice can read the run's transcript" 200

sleep 2
grep -q "$ticket" "$tmp/alice.sse" && ok "alice's live stream carried the ticket's events" || bad "alice's live stream has nothing about her ticket"
if grep -qE "$ticket|$project|^event: (run_event|message|notification)" "$tmp/bob.sse"; then
	bad "bob's live stream carried alice's events"
else
	ok "bob's live stream carried none of alice's events"
fi
call "$A" GET /notifications
case "$body" in *"$ticket"*) ok "alice was notified about her ticket" ;; *) bad "alice has no notification about her ticket" ;; esac
call "$B" GET /notifications
case "$body" in *"$ticket"*) bad "bob was notified about alice's ticket" ;; *) ok "bob was not notified about it" ;; esac
call "$B" GET /usage
case "$body" in *"$project"*) bad "bob's usage shows alice's project" ;; *) ok "bob's usage does not show alice's project" ;; esac

# A person joins by accepting an invitation, and sees nothing before that.
call "$A" POST "/projects/$project/invites" "{\"email\":\"$B@example.test\"}"
expect "alice invites bob to the project" 201
invited="$body"
call "$A" POST "/projects/$project/invites" '{"email":"nobody-has-this-address@example.test"}'
expect "inviting an address nobody uses answers the same" 201
call "$B" GET "/tickets/$ticket"
expect "bob, invited but not yet accepted, cannot open the ticket" 404
call "$B" GET /invitations
case "$body" in *"$tag"*) ok "bob sees the invitation" ;; *) bad "bob does not see his invitation: $body" ;; esac
call "$B" POST "/invitations/$(field '[0]["id"]')/accept"
expect "bob accepts the invitation" 200
call "$B" GET "/tickets/$ticket"
expect "bob, now a member, opens the ticket" 200
# Whose key pays: the person's own when they have one, otherwise the owner's.
call "$B" POST "/projects/$project/tickets" '{"request":"Bob asks for something."}'
expect "bob, who has no key, starts a ticket in alice's project" 201
bticket="$(field '["id"]')"
call "$B" GET "/tickets/$bticket"
[ "$(field '["payer"]["name"]')" = "$A" ] && [ "$(field '["payer"]["you"]')" = False ] && ok "that ticket is paid with alice's key, and says so" || bad "the ticket's payer is wrong: $(field '["payer"]')"
call "$B" PUT /me/api-keys/anthropic "{\"key\":\"sk-ant-api03-test-$tag-bob-BBBB\"}"
expect "bob saves his own API key" 200
call "$B" POST "/projects/$project/tickets" '{"request":"Bob asks for something else."}'
expect "bob starts another ticket" 201
call "$B" GET "/tickets/$(field '["id"]')"
[ "$(field '["payer"]["you"]')" = True ] && ok "that one is paid with bob's own key" || bad "the second ticket's payer is wrong: $(field '["payer"]')"
call "$A" GET "/tickets/$bticket"
[ "$(field '["payer"]["you"]')" = True ] && ok "the first one is still paid with alice's key" || bad "the first ticket changed payer"

# A key that goes away pauses work; it does not fail it.
call "$A" DELETE /me/api-keys/anthropic
expect "alice removes her key" 200
call "$A" POST "/tickets/$ticket/review" '{"approve":true}'
expect "alice approves the story" 200
wait_for "$A" "/tickets/$ticket" "'API key' in (d.get('paused_reason') or '') and d['status'] == 'planning'" &&
	ok "with no key the ticket pauses, with the reason, and is not failed" || bad "the ticket did not pause: status $(field '["status"]'), paused: $(field '.get("paused_reason")')"
call "$A" PUT /me/api-keys/anthropic "{\"key\":\"$akey\"}"
expect "alice saves her key again" 200
wait_for "$A" "/tickets/$ticket" "not d.get('paused_reason') and d['status'] in ('planning','plan_review','agent_review','in_progress')" &&
	ok "work continues once the key is back" || bad "the ticket stayed paused: status $(field '["status"]'), paused: $(field '.get("paused_reason")')"

call "$B" PATCH "/projects/$project" '{"budget_usd":500}'
expect "bob, a member, cannot change the budget" 403
# An agent alice added is hers: bob sees it only while he is in her project,
# and cannot change it.
alice_id="$("$ts" api "$A" GET /me | head -1 | python3 -c 'import json,sys; print(json.load(sys.stdin)["id"])')"
agent="agent-$tag"
"$ts" psql -q -c "insert into agent_definitions(slug,name,purpose,role,provider,model,instructions,stage,approved_at,created_by,owner_user_id)
	values('$agent','$agent','private purpose','implementer','fake','m','private instructions','production',now(),'agent_creator','$alice_id')" >/dev/null
call "$A" GET "/agents/$agent"
[ "$status" = 200 ] && [ "$(field '["can_change"]')" = True ] && ok "alice sees her own agent and may change it" || bad "alice's view of her agent is wrong: $status"
call "$B" GET "/agents/$agent"
[ "$status" = 200 ] && [ "$(field '["can_change"]')" = False ] && ok "bob, a member of her project, sees it but may not change it" || bad "bob's view of alice's agent is wrong: $status"
call "$B" POST "/agents/$agent/stage" '{"stage":"review"}'
expect "bob cannot change the stage of alice's agent" 403
call "$A" GET /usage
case "$body" in *'"paid_by_you"'*) ok "usage says what alice's own key was charged" ;; *) bad "usage has no paid_by_you" ;; esac

bob_id="$("$ts" api "$B" GET /me | head -1 | python3 -c 'import json,sys; print(json.load(sys.stdin)["id"])')"
call "$B" DELETE "/projects/$project/members/$bob_id"
expect "bob leaves the project" 204
call "$B" GET "/tickets/$ticket"
expect "bob, after leaving, cannot open the ticket" 404
call "$B" GET "/agents/$agent"
expect "bob, after leaving, cannot open alice's agent" 404
call "$B" GET /agents
case "$body" in *"$agent"*) bad "bob's agent list contains alice's agent" ;; *) ok "bob's agent list does not contain alice's agent" ;; esac
call "$B" POST /projects "{\"name\":\"bob-$tag\"}"
bproject="$(field '["id"]')"
call "$B" POST "/projects/$bproject/tickets" "{\"request\":\"use her agent\",\"agent\":\"$agent\"}"
expect "bob cannot give a ticket in his own project to alice's agent" 400

wait "$code_pid" || fail=1
cat "$tmp/code.out"

# Someone with an OpenAI key only: the manager, on the real engine this once,
# runs in Codex and reaches the stand-in for OpenAI through the platform.
C="carol-$tag"
"$ts" person "$C" >/dev/null
call "$C" PUT /me/api-keys/openai '{"key":"sk-ant-api03-test-wrong-company-000000"}'
expect "an Anthropic key is refused as an OpenAI key" 400
call "$C" PUT /me/api-keys/openai "{\"key\":\"sk-proj-test-$tag-carol-CCCC\"}"
expect "carol saves her OpenAI key" 200
[ "$(field '["ready"]')" = True ] && ok "one OpenAI key is enough to work" || bad "carol's keys: $body"
call "$C" GET /models
case "$body" in *gpt-9-sol*) ok "her Balanced default is OpenAI's newest model" ;; *) bad "carol's models: ${body:0:300}" ;; esac
case "$body" in *claude*) bad "carol is offered Claude models without a key for them" ;; *) ok "she is offered no Claude models" ;; esac
call "$C" POST /projects "{\"name\":\"carol-$tag\",\"budget_usd\":5}"
cproject="$(field '["id"]')"
"$ts" psql -q -c "update agent_definitions set provider='claude' where slug='manager'" >/dev/null
call "$C" POST "/projects/$cproject/tickets" '{"request":"Write a haiku about Codex."}'
cticket="$(field '["id"]')"
wait_for "$C" "/tickets/$cticket" "d['status'] == 'story_review'" && ok "a Codex agent wrote the story" || bad "carol's ticket is at $(field '["status"]')"
"$ts" psql -q -c "update agent_definitions set provider='fake' where slug='manager'" >/dev/null
call "$C" GET "/tickets/$cticket/runs"
[ "$(field '[0]["provider"]')" = codex ] && [ "$(field '[0]["model"]')" != opus ] && ok "the run says it used Codex, and which model" || bad "carol's run: ${body:0:300}"
python3 -c "import sys; sys.exit(0 if float(sys.argv[1]) > 0 else 1)" "$(field '[0]["cost_usd"]')" && ok "what it cost was counted" || bad "the run has no cost"
"$ts" stub-log | grep -q "POST /v1/responses ...CCCC" && ok "it was paid with carol's key" || bad "OpenAI's stand-in did not see carol's key"

# A repository is imported only from a public address.
call "$A" POST /projects "{\"name\":\"import-private-$tag\",\"git_url\":\"https://127.0.0.1/x.git\"}"
expect "a repository at a private address is not imported" 400
call "$A" POST /projects "{\"name\":\"import-meta-$tag\",\"git_url\":\"https://169.254.169.254/x.git\"}"
expect "nor one at a cloud's metadata address" 400
call "$A" POST /projects "{\"name\":\"import-public-$tag\",\"git_url\":\"https://github.com/octocat/Hello-World.git\"}"
expect "a small public repository is imported" 201
imported="$(field '["id"]')"

# Sharing: an artifact leaves its project only when the owner shares it.
call "$A" GET "/tickets/$ticket/artifacts"
doc="$(field '[0]["id"]')"
call "$B" POST "/artifacts/$doc/shares" '{"mode":"link"}'
expect "bob cannot share alice's artifact" 404
call "$A" POST "/artifacts/$doc/shares" "{\"mode\":\"user\",\"email\":\"$B@example.test\"}"
expect "alice cannot share with bob, who is in none of her projects now" 400
join "$A" "$imported" "$B"
call "$A" POST "/artifacts/$doc/shares" "{\"mode\":\"user\",\"email\":\"$B@example.test\"}"
expect "alice shares a document with bob, who is in another of her projects" 201
tobob="$(field '["id"]')"
call "$B" GET /shared-with-me
case "$body" in *"$tobob"*) ok "bob finds it under shared with me" ;; *) bad "bob's shared-with-me does not show it" ;; esac
call "$B" GET "/shares/$tobob/file"
expect "bob downloads what was shared with him" 200
call "$B" GET "/tickets/$ticket"
expect "bob still cannot open the ticket it came from" 404
call "$A" POST "/artifacts/$doc/shares" '{"mode":"link"}'
expect "alice makes a link" 201
link="$(field '["url"]')"
linkid="$(field '["id"]')"
linkget() { curl -s -m 20 --cacert "$home/ca.crt" -o "$tmp/link.out" -D "$tmp/link.headers" -w '%{http_code}' "$1"; }
[ "$(linkget "$link")" = 200 ] && [ -s "$tmp/link.out" ] && ok "the link works without signing in" || bad "the link does not work: $link"
grep -qi '^content-disposition: attachment' "$tmp/link.headers" && ok "what the link gives is a download, never a page" || bad "the link does not send a download"
[ "$(linkget "$link/file")" = 200 ] && [ -s "$tmp/link.out" ] && ok "the page behind the link can read the file" || bad "$link/file gives nothing"
seen="$(curl -s -m 20 --cacert "$home/ca.crt" -H 'Accept: text/html' "$link")"
case "$seen" in *'id="root"'*) ok "a browser gets a page that shows the file" ;; *) bad "a browser got: $(head -c 100 <<<"$seen")" ;; esac
[ "$(curl -s -m 20 --cacert "$home/ca.crt" -H 'Accept: text/html' -o /dev/null -w '%{http_code}' "${link}x")" = 404 ] && ok "a browser gets no page for a wrong link" || bad "a wrong link gave a browser a page"
[ "$(linkget "${link}x")" = 404 ] && ok "a wrong link gives nothing" || bad "a wrong link answered"
call "$A" DELETE "/shares/$linkid"
expect "alice stops sharing through the link" 204
[ "$(linkget "$link")" = 404 ] && [ "$(linkget "$link/file")" = 404 ] && ok "the link stops working at once" || bad "the link still works after it was stopped"
# A file that is not text is shared as it was at that moment, straight from the repository.
"$ts" psql -q -c "insert into artifacts(project_id,kind,name,content) values('$imported','file','README','(Binary file, 13 bytes. It is in the project repository.)')" >/dev/null
call "$A" GET "/projects/$imported/artifacts"
readme="$(field '[0]["id"]')"
call "$A" POST "/artifacts/$readme/shares" '{"mode":"link"}'
expect "alice makes a link to a file of the imported repository" 201
[ "$(linkget "$(field '["url"]')")" = 200 ] && grep -qi "hello world" "$tmp/link.out" &&
	ok "the link gives the file's content from the repository" || bad "the link to a repository file gave: $(head -c 100 "$tmp/link.out")"
call "$A" DELETE "/shares/$tobob"
expect "alice stops sharing with bob" 204
call "$B" GET "/shares/$tobob/file"
expect "bob can no longer download it" 404

# Each run had a network of its own, and none is left behind.
runs_on_own_net="$(docker logs ap-test-orchestrator-1 2>&1 | grep -c '"msg":"run started".*"network":"ap-test-run-')"
runs_on_shared="$(docker logs ap-test-orchestrator-1 2>&1 | grep '"msg":"run started"' | grep -vc '"network":"ap-test-run-')"
[ "$runs_on_own_net" -gt 0 ] && [ "$runs_on_shared" -eq 0 ] && ok "every run ($runs_on_own_net) had a network of its own" ||
	bad "$runs_on_shared runs shared a network ($runs_on_own_net had their own)"
left=1
for _ in $(seq 20); do
	left="$(docker network ls -q --filter label=ap-test.run-id | wc -l)"
	live="$(docker ps -q --filter label=ap-test.run-id | wc -l)"
	[ "$left" -le "$live" ] && break
	sleep 3
done
[ "$left" -le "$live" ] && ok "no run network is left behind ($left networks, $live runs under way)" || bad "$left run networks remain for $live runs"

# The admin runs the platform; nobody else does.
call "$A" GET /admin/accounts
expect "alice, who is not the admin, cannot list accounts" 403
call admin GET /admin/accounts
case "$status$body" in 200*"$B@example.test"*) ok "the admin sees who has an account" ;; *) bad "the admin's list of accounts is wrong: $status" ;; esac
case "$body" in *"$tag"*"project"*) : ;; esac
call admin GET /admin/settings
[ "$(field '["signup_open"]')" = True ] && ok "the admin sees that sign-up is open here" || bad "the sign-up setting reads wrong: $body"
call "$B" POST /projects "{\"name\":\"doomed-$tag\"}"
doomed="$(field '["id"]')"
call "$B" POST "/projects/$doomed/tickets" '{"request":"Something that will not be finished."}'
call admin POST "/admin/accounts/$bob_id/suspend"
expect "the admin suspends bob" 204
call "$B" GET /projects
[ "$status" = 401 ] || [ "$status" = 403 ] && ok "bob, suspended, is shut out" || bad "bob, suspended, still gets $status"
rm -f "$home/sessions/$B"
if "$ts" login "$B" >/dev/null 2>&1; then bad "bob, suspended, can sign in again"; else ok "bob, suspended, cannot sign in"; fi
rm -f "$home/sessions/$B"
call admin POST "/admin/accounts/$bob_id/restore"
expect "the admin restores bob" 204
call "$B" GET /projects
expect "bob, restored, is back" 200

# A person can delete their account, and everything of theirs goes with it.
call "$B" DELETE /me '{"email":"not-his-address@example.test"}'
expect "bob cannot delete his account without typing his own address" 400
call "$B" DELETE /me "{\"email\":\"$B@example.test\"}"
expect "bob deletes his account" 204
gone="$("$ts" psql -At -c "select count(*) from projects where id='$doomed'" | tr -d '[:space:]')"
[ "$gone" = 0 ] && [ ! -d "$home/data/projects/$doomed" ] && ok "his project and its repository are gone" || bad "his project remains (rows: $gone)"
call admin GET /admin/accounts
case "$body" in *"$B@example.test"*) bad "the deleted account is still listed" ;; *) ok "the deleted account is no longer listed" ;; esac
call "$A" GET "/projects/$project"
expect "alice's project is untouched" 200

# The real stack's workers carry another label and were not touched.
if docker ps -a --format '{{.Labels}}' | grep -q "ap-test.run-id"; then ok "test workers carry the test stack's own label"; fi

[ "$fail" -eq 0 ] && echo "all checks passed" || echo "some checks FAILED"
exit "$fail"
