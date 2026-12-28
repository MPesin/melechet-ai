#!/usr/bin/env python3
"""The other side of scripts/dev/codex-check.sh: a stand-in for OpenAI that has
Codex run a command and use one of the team's tools before it answers, and for
the orchestrator's worker API. It prints what it is sent."""
import json

import model_stub

ANSWER = '{"done": true}'
COMMAND = "echo hello-from-shell"
NOTE = {"body": "a note through MCP"}


class Handler(model_stub.Handler):
    def route(self, path, key, raw):
        body = json.loads(raw) if raw else {}
        if path.startswith("/internal/v1/"):
            print("PLATFORM", path, json.dumps(body), flush=True)
            return self.reply(200, [] if path.endswith("/inbox") else {"result": "noted by the platform"})
        self.openai(path, key, body)

    def answer(self, body):
        """Codex offers its tools in two ways: to a model it knows, one tool
        that runs JavaScript, which reaches the others; to any other, each
        tool by itself."""
        items = body["input"]
        sent = json.dumps(items)
        offered = body.get("tools") or [t for i in items if i.get("type") == "additional_tools" for t in i["tools"]]
        tools = {}
        for group in offered:
            for t in group.get("tools", [group]):
                tools[t.get("name") or t["type"]] = group["name"] if "tools" in group else None
        outputs = [i for i in items if i.get("type", "").endswith("_call_output")]
        if not outputs:
            print("REQUEST", json.dumps({
                "tools": sorted(tools), "store": body.get("store"),
                "reads_workspace_instructions": "PLANTED-INSTRUCTION" in sent, "has_role": "ROLE-TEXT" in sent,
            }), flush=True)
            if "exec" in tools:
                return {"type": "custom_tool_call", "id": "ctc_1", "call_id": "call_1", "namespace": tools["exec"], "name": "exec", "input":
                        f"text(await tools.exec_command({{cmd: {json.dumps(COMMAND)}}}));"
                        f"text(await tools.mcp__platform__post_to_thread({json.dumps(NOTE)}));"}
            return self.call(1, "exec_command", None, {"cmd": COMMAND})
        if len(outputs) == 1 and "exec" not in tools:
            return self.call(2, "post_to_thread", tools["post_to_thread"], NOTE)
        print("OUTPUTS", json.dumps(outputs)[:2000], flush=True)
        return self.message(ANSWER)

    @staticmethod
    def call(n, name, group, args):
        item = {"type": "function_call", "id": f"fc_{n}", "call_id": f"call_{n}", "name": name, "arguments": json.dumps(args)}
        if group:
            item["namespace"] = group
        return item


if __name__ == "__main__":
    model_stub.serve(Handler)
