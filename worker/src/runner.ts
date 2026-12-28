import type { Emit, EventBody, Task } from "./events.js";
import type { Platform } from "./platform.js";

export type Completion = Extract<EventBody, { type: "run.completed" }>;

export interface RunContext {
  emit: Emit;
  signal: AbortSignal;
  /** Null when the worker runs standalone, outside the platform. */
  platform: Platform | null;
}

/** One agent engine. Emits progress events and returns the final outcome. */
export interface Runner {
  run(task: Task, ctx: RunContext): Promise<Completion>;
}

export const NO_USAGE = { inputTokens: 0, outputTokens: 0, cacheReadTokens: 0, cacheWriteTokens: 0 };
