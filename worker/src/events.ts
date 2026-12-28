// The contract between a worker and the orchestrator. A worker reads one Task
// as JSON on stdin and writes one Event per line on stdout. Every engine
// (Claude, Codex, ...) is translated into these same events.

export type Provider = "claude" | "codex" | "fake";

export interface Task {
  runId: string;
  provider: Provider;
  model: string;
  prompt: string;
  /** Role instructions for this agent, added to the engine's own system prompt. */
  instructions?: string;
  /** What the run is for (intake, plan, implement, ...). */
  purpose?: string;
  agentSlug?: string;
  /** Built-in tools the agent may use. Empty or missing means all. */
  tools?: string[];
  /** JSON Schema the final answer must match; the parsed answer is returned as `output`. */
  outputSchema?: Record<string, unknown>;
  /** Directory the agent works in. Defaults to /workspace. */
  cwd?: string;
  maxTurns?: number;
  /** Hard stop for this run, in USD. */
  maxBudgetUsd?: number;
  /** A schedule's run: nobody is there, and it may reach only the sites its schedule lists. */
  unattended?: boolean;
}

export interface Usage {
  inputTokens: number;
  outputTokens: number;
  cacheReadTokens: number;
  cacheWriteTokens: number;
}

export type RunStatus = "succeeded" | "failed" | "max_turns" | "budget_exceeded" | "cancelled";

export type EventBody =
  | { type: "run.started"; provider: Provider; model: string }
  | { type: "agent.message"; text: string }
  | { type: "tool.call"; toolCallId: string; name: string; input: unknown }
  | { type: "tool.result"; toolCallId: string; isError: boolean; output: string }
  | {
      type: "run.completed";
      status: RunStatus;
      result: string;
      /** The structured answer, when the task gave an outputSchema. */
      output?: unknown;
      /** Estimated by the engine; null when the engine reports tokens only. */
      costUsd: number | null;
      usage: Usage;
      turns: number;
      durationMs: number;
      sessionId: string | null;
    };

export type Event = EventBody & { v: 1; runId: string; seq: number; ts: string };

export type Emit = (body: EventBody) => void;

export function createEmitter(runId: string, write: (line: string) => void): Emit {
  let seq = 0;
  return (body) => {
    const event: Event = { v: 1, runId, seq: seq++, ts: new Date().toISOString(), ...body };
    write(JSON.stringify(event) + "\n");
  };
}

const MAX_TOOL_OUTPUT = 4000;

/** Tool output can be huge (whole files). Events carry a bounded preview. */
export function clip(text: string): string {
  return text.length <= MAX_TOOL_OUTPUT
    ? text
    : text.slice(0, MAX_TOOL_OUTPUT) + `\n[... ${text.length - MAX_TOOL_OUTPUT} more characters]`;
}
