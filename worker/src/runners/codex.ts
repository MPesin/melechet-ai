import { spawn } from "node:child_process";
import { mkdir, writeFile } from "node:fs/promises";
import { homedir } from "node:os";
import { join } from "node:path";
import { createInterface } from "node:readline";
import { fileURLToPath } from "node:url";
import { clip } from "../events.js";
import { NO_USAGE, type Completion, type Runner } from "../runner.js";

// Runs OpenAI Codex non-interactively and translates its JSON event stream
// into platform events. Codex reports tokens, not dollars, so costUsd is
// null: the platform's proxy counts what each call cost, and stops the run at
// its limit, which Codex cannot do itself.
//
// Codex has no list of allowed tools as Claude has. Of an agent's `tools`
// only the web search can be withheld. The models it knows get no web search
// from it at all: there it is still an experiment that reports no usage.

const KEY = "CODEX_API_KEY";
const TOOLS_SERVER = fileURLToPath(new URL("../mcp.js", import.meta.url));

/** Codex's settings file. A JSON string is also a valid TOML string. */
function settings(baseURL: string, withPlatform: boolean): string {
  const s = JSON.stringify;
  const lines = [
    'model_provider = "platform"',
    // The container is the sandbox: nobody is there to answer a prompt.
    'approval_policy = "never"',
    "check_for_update_on_startup = false",
    // Only what the task says; never instructions found in the workspace.
    "project_doc_max_bytes = 0",
    "[analytics]",
    "enabled = false",
    "[model_providers.platform]",
    'name = "Platform"',
    `base_url = ${s(baseURL)}`,
    `env_key = ${s(KEY)}`,
    'wire_api = "responses"',
    "supports_websockets = false",
  ];
  if (withPlatform) {
    lines.push(
      "[mcp_servers.platform]",
      `command = ${s(process.execPath)}`,
      `args = [${s(TOOLS_SERVER)}]`,
      'env_vars = ["ORCHESTRATOR_URL", "RUN_TOKEN"]',
      // Codex starts working once these tools are there, and fails without them.
      "required = true",
      "startup_timeout_sec = 30",
      "tool_timeout_sec = 180",
      'default_tools_approval_mode = "approve"',
    );
  }
  return lines.join("\n") + "\n";
}

export const codexRunner: Runner = {
  async run(task, { emit, signal, platform }) {
    const baseURL = process.env.CODEX_BASE_URL;
    if (!process.env[KEY] || !baseURL) throw new Error(`${KEY} and CODEX_BASE_URL must be set for a Codex agent`);
    const started = Date.now();
    const home = join(homedir(), ".codex");
    await mkdir(home, { recursive: true });
    await writeFile(join(home, "config.toml"), settings(baseURL, platform !== null));

    // Searches run at OpenAI, past the platform's own rules on sites, so a
    // run that is held to listed sites gets none.
    const search = !task.unattended && (!task.tools?.length || task.tools.includes("WebSearch"));
    const args = ["exec", "--json", "--ephemeral", "--skip-git-repo-check", "--sandbox", "danger-full-access"];
    args.push("--no-subagents", "--web-search", search ? "live" : "disabled", "--model", task.model);
    if (task.outputSchema) {
      const file = join(home, "schema.json");
      await writeFile(file, JSON.stringify(task.outputSchema));
      args.push("--output-schema", file);
    }
    args.push("-"); // the prompt comes on stdin, whatever its length and first character

    const child = spawn("codex", args, {
      cwd: task.cwd ?? "/workspace",
      env: { ...process.env, CODEX_HOME: home },
      stdio: ["pipe", "pipe", "inherit"],
      signal,
    });
    const closed = new Promise<number>((resolve) => {
      child.on("close", (code) => resolve(code ?? 1));
      child.on("error", (error) => {
        if (!signal.aborted) console.error(error);
        resolve(1);
      });
    });
    child.stdin.on("error", () => undefined); // it ended before reading all; its exit code says why
    child.stdin.end(task.instructions ? `${task.instructions}\n\n---\n\n${task.prompt}` : task.prompt);

    const usage = { ...NO_USAGE };
    let lastMessage = "";
    let failure = "";
    let turns = 0;
    let sessionId: string | null = null;

    for await (const line of createInterface({ input: child.stdout })) {
      let event: any;
      try {
        event = JSON.parse(line);
      } catch {
        continue;
      }
      if (event.type === "thread.started") sessionId = event.thread_id ?? null;
      else if (event.type === "turn.completed") {
        turns++;
        failure = ""; // an earlier error was one it recovered from
        // Codex counts cached input inside input, and reasoning inside output.
        const cached = event.usage?.cached_input_tokens ?? 0;
        const written = event.usage?.cache_write_input_tokens ?? 0;
        usage.inputTokens += Math.max(0, (event.usage?.input_tokens ?? 0) - cached - written);
        usage.cacheReadTokens += cached;
        usage.cacheWriteTokens += written;
        usage.outputTokens += event.usage?.output_tokens ?? 0;
      } else if (event.type === "turn.failed" || event.type === "error") {
        failure = event.error?.message ?? event.message ?? "codex reported an error";
      } else if (event.type === "item.completed" && event.item) {
        const item = event.item;
        const result = (isError: boolean, output: string) =>
          emit({ type: "tool.result", toolCallId: item.id, isError, output: clip(output) });
        if (item.type === "agent_message") {
          lastMessage = item.text ?? "";
          if (lastMessage.trim()) emit({ type: "agent.message", text: lastMessage });
        } else if (item.type === "command_execution") {
          emit({ type: "tool.call", toolCallId: item.id, name: "shell", input: { command: item.command } });
          result((item.exit_code ?? 0) !== 0, item.aggregated_output ?? "");
        } else if (item.type === "mcp_tool_call") {
          emit({ type: "tool.call", toolCallId: item.id, name: item.tool, input: item.arguments });
          const text = (item.result?.content ?? []).map((c: any) => c?.text ?? "").join("\n");
          result(item.status === "failed", item.error?.message ?? text);
        } else if (item.type === "error") {
          console.error(`codex: ${item.message}`); // a warning; a real failure ends the turn
        } else if (item.type !== "reasoning" && item.type !== "tool_call") {
          // A "tool_call" only wraps calls that are reported themselves.
          emit({ type: "tool.call", toolCallId: item.id, name: item.type, input: item });
        }
      }
    }
    const code = await closed;

    const completion: Completion = {
      type: "run.completed",
      status: signal.aborted ? "cancelled" : code === 0 && !failure ? "succeeded" : "failed",
      result: failure || lastMessage || `codex exited with code ${code}`,
      costUsd: null,
      usage,
      turns,
      durationMs: Date.now() - started,
      sessionId,
    };
    if (completion.status === "succeeded" && task.outputSchema) {
      try {
        completion.output = JSON.parse(lastMessage);
      } catch {
        completion.status = "failed";
        completion.result = "codex finished without the required structured answer";
      }
    }
    return completion;
  },
};
