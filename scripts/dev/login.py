#!/usr/bin/env python3
"""Signs in to the platform and prints a session token, for calling the API
from the server with curl:

    LOGIN_EMAIL=you@example.com scripts/dev/login.py > /tmp/session   (from the project root)
    curl --cacert caddy-local-ca.crt -b "__Host-session=$(cat /tmp/session)" https://localhost:8767/api/v1/me

The password is read from LOGIN_PASSWORD, or asked for. With two-factor
sign-in on, the code is read from LOGIN_CODE, or asked for. Prints nothing
secret except the session token itself.

For another stack (scripts/test-stack.sh sets these): ENV_FILE and CA_FILE.
"""
import getpass, json, os, ssl, sys, urllib.error, urllib.request

env = dict(l.strip().split("=", 1) for l in open(os.environ.get("ENV_FILE", ".env")) if "=" in l and not l.startswith("#"))
port = env.get("HTTPS_PORT", "8767")
APP = "https://" + env["APP_DOMAIN"] + ("" if port == "443" else ":" + port)
ctx = ssl.create_default_context(cafile=os.environ.get("CA_FILE", "caddy-local-ca.crt")) if "localhost" in APP else ssl.create_default_context()
email = os.environ.get("LOGIN_EMAIL") or sys.exit("set LOGIN_EMAIL")
password = os.environ.get("LOGIN_PASSWORD") or getpass.getpass("Password: ")


def post(path, body):
    req = urllib.request.Request(APP + "/api/v1/auth/" + path, data=json.dumps(body).encode(),
                                 headers={"Content-Type": "application/json", "Origin": APP})
    try:
        r = urllib.request.urlopen(req, context=ctx)
    except urllib.error.HTTPError as e:
        r = e
    raw = r.read()
    try:
        out = json.loads(raw or b"{}")
    except ValueError:
        out = {"error": raw[:200].decode(errors="replace")}
    return r.status, out


status, out = post("login", {"email": email, "password": password, "session_token": True})
if status == 200 and out.get("status") == "two_factor":
    code = os.environ.get("LOGIN_CODE") or input("Code from the authenticator app: ")
    status, out = post("two-factor", {"code": code, "challenge": out["challenge"], "session_token": True})
if status != 200 or not out.get("session_token"):
    sys.exit(f"sign-in failed: {status} {out.get('error', '')}")
print(out["session_token"])
