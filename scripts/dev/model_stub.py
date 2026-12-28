#!/usr/bin/env python3
"""Stands in for Anthropic's and OpenAI's APIs in the test stack
(scripts/test-stack.sh), so that saving and using API keys can be tried
without a real key or any cost.

A key is accepted when it starts with "sk-ant-api03-test-" or "sk-proj-test-".
A key that also contains "nocredit" is accepted when it is checked but
refused, as out of credit, when a message is sent with it. Every request is
logged as "METHOD path ...last4", never the whole key.
"""
import json
import sys
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer

ANTHROPIC_KEY, OPENAI_KEY = "sk-ant-api03-test-", "sk-proj-test-"


def model(id, name, line, released):
    return {
        "type": "model", "id": id, "display_name": name, "line": line, "created_at": released, "lifecycle": "active",
        "capabilities": {"effort": {"supported": True}, "structured_outputs": {"supported": True}},
    }


# "Opus 9" and "gpt-9-sol" are made up: newer than anything the platform
# knows, to see that a default follows the newest model.
ANTHROPIC_MODELS = [
    model("claude-opus-9", "Claude Opus 9 (stub)", "opus", "2030-01-01T00:00:00Z"),
    model("claude-opus-5-6", "Claude Opus 5.6", "opus", "2026-12-01T00:00:00Z"),
    model("claude-sonnet-5-6", "Claude Sonnet 5.6", "sonnet", "2026-12-01T00:00:00Z"),
    model("claude-haiku-5-5", "Claude Haiku 5.5", "haiku", "2026-07-01T00:00:00Z"),
]
OPENAI_MODELS = [
    {"id": id, "object": "model", "created": created, "owned_by": "openai"}
    for id, created in [("gpt-9-sol", 1900000000), ("gpt-6.3-astra", 1790000000), ("gpt-6.2-sol", 1780000000), ("gpt-6-luna", 1770000000), ("gpt-image-2", 1790000000)]
]


def example(schema):
    """The smallest answer that fits a JSON schema."""
    kind = schema.get("type")
    if "enum" in schema:
        return schema["enum"][0]
    if kind == "object":
        return {name: example(p) for name, p in schema.get("properties", {}).items()}
    if kind == "array":
        return [example(schema["items"])]
    return {"string": "stub", "integer": 1, "number": 1, "boolean": True}.get(kind)


class Handler(BaseHTTPRequestHandler):
    def reply(self, status, body):
        raw = json.dumps(body).encode()
        self.send_response(status)
        self.send_header("Content-Type", "application/json")
        self.send_header("Content-Length", str(len(raw)))
        self.end_headers()
        self.wfile.write(raw)

    def handle_any(self):
        length = int(self.headers.get("Content-Length") or 0)
        raw = self.rfile.read(length) if length else b""
        key = self.headers.get("x-api-key") or (self.headers.get("Authorization") or "").removeprefix("Bearer ")
        path = self.path.split("?")[0]
        print(f"{self.command} {path} ...{key[-4:]}", flush=True)
        self.route(path, key, raw)

    def route(self, path, key, raw):
        if self.headers.get("anthropic-version"):
            self.anthropic(path, key)
        else:
            self.openai(path, key, json.loads(raw) if raw else {})

    def anthropic(self, path, key):
        def error(status, kind, message):
            self.reply(status, {"type": "error", "error": {"type": kind, "message": message}})

        if not key.startswith(ANTHROPIC_KEY):
            return error(401, "authentication_error", "invalid x-api-key")
        if path == "/v1/models":
            return self.reply(200, {"data": ANTHROPIC_MODELS, "has_more": False, "first_id": None, "last_id": None})
        if path == "/v1/messages":
            if "nocredit" in key:
                return error(402, "billing_error", "Your credit balance is too low to access the Anthropic API.")
            return self.reply(200, {
                "id": "msg_stub", "type": "message", "role": "assistant", "model": "stub",
                "content": [{"type": "text", "text": "[recorded] (stub) ok"}],
                "stop_reason": "end_turn", "stop_sequence": None,
                "usage": {"input_tokens": 10, "output_tokens": 5},
            })
        if path == "/v1/messages/count_tokens":
            return self.reply(200, {"input_tokens": 10})
        return error(404, "not_found_error", "not found")

    def openai(self, path, key, body):
        def error(status, code, message):
            self.reply(status, {"error": {"type": "invalid_request_error", "code": code, "message": message}})

        if not key.startswith(OPENAI_KEY):
            return error(401, "invalid_api_key", "Incorrect API key provided")
        if path == "/v1/models":
            return self.reply(200, {"object": "list", "data": OPENAI_MODELS})
        if path != "/v1/responses":
            return error(404, "not_found", "not found")
        if "nocredit" in key:
            return error(429, "credit_balance_exhausted", "You have no credit left.")
        output = [self.answer(body)]
        done = {
            "id": "resp_stub", "object": "response", "status": "completed", "model": body.get("model"), "output": output,
            "usage": {"input_tokens": 1000, "input_tokens_details": {"cached_tokens": 400}, "output_tokens": 200,
                      "output_tokens_details": {"reasoning_tokens": 50}, "total_tokens": 1200},
        }
        if not body.get("stream"):
            return self.reply(200, done)
        self.send_response(200)
        self.send_header("Content-Type", "text/event-stream")
        self.end_headers()
        for kind, data in [
            ("response.created", {"response": {"id": "resp_stub"}}),
            ("response.output_item.done", {"output_index": 0, "item": output[0]}),
            ("response.completed", {"response": done}),
        ]:
            self.wfile.write(f"event: {kind}\ndata: {json.dumps({'type': kind, **data})}\n\n".encode())

    def answer(self, body):
        form = (body.get("text") or {}).get("format") or {}
        return self.message(json.dumps(example(form["schema"])) if "schema" in form else "[recorded] (stub) ok")

    @staticmethod
    def message(text):
        return {"type": "message", "id": "msg_stub", "role": "assistant", "status": "completed",
                "content": [{"type": "output_text", "text": text, "annotations": []}]}

    do_GET = do_POST = do_DELETE = do_PUT = handle_any

    def log_message(self, *args):
        pass


def serve(handler):
    port = int(sys.argv[1]) if len(sys.argv) > 1 else 8080
    ThreadingHTTPServer(("0.0.0.0", port), handler).serve_forever()


if __name__ == "__main__":
    serve(Handler)
