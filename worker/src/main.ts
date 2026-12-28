import { text } from "node:stream/consumers";
import { createEmitter, type Task } from "./events.js";
import { connectPlatform } from "./platform.js";
import { NO_USAGE, type Runner } from "./runner.js";
import { claudeRunner } from "./runners/claude.js";
import { codexRunner } from "./runners/codex.js";
import { fakeRunner } from "./runners/fake.js";

const runners: Record<Task["provider"], Runner> = {
  claude: claudeRunner,
  codex: codexRunner,
  fake: fakeRunner,
};

function parseTask(raw: string): Task {
  const task = JSON.parse(raw) as Partial<Task>;
  for (const field of ["runId", "provider", "model", "prompt"] as const) {
    if (typeof task[field] !== "string" || !task[field]) throw new Error(`task.${field} is required`);
  }
  return task as Task;
}

async function main(): Promise<number> {
  let task: Task;
  try {
    // The orchestrator passes the task in the environment; standalone runs pipe it in.
    const encoded = process.env.TASK_B64;
    task = parseTask(encoded ? Buffer.from(encoded, "base64").toString("utf8") : await text(process.stdin));
  } catch (error) {
    console.error(`invalid task: ${(error as Error).message}`);
    return 2;
  }
  delete process.env.TASK_B64;

  const platform = connectPlatform();
  // Events go to the orchestrator in order; standalone they go to stdout.
  let delivery: Promise<void> = Promise.resolve();
  const emit = createEmitter(task.runId, (line) => {
    if (!platform) return void process.stdout.write(line);
    delivery = delivery
      .then(() => platform.postEvent(JSON.parse(line)))
      .catch((error) => console.error(`event not delivered: ${(error as Error).message}`));
  });
  const heartbeat = platform ? setInterval(() => void platform.heartbeat(), 20_000) : undefined;
  const abort = new AbortController();
  for (const sig of ["SIGTERM", "SIGINT"] as const) process.on(sig, () => abort.abort());

  const started = Date.now();
  let code = 1;
  emit({ type: "run.started", provider: task.provider, model: task.model });
  try {
    const runner = runners[task.provider];
    if (!runner) throw new Error(`no runner for provider "${task.provider}"`);
    const completion = await runner.run(task, { emit, signal: abort.signal, platform });
    emit(completion);
    code = completion.status === "succeeded" ? 0 : 1;
  } catch (error) {
    console.error(error);
    emit({
      type: "run.completed",
      status: "failed",
      result: (error as Error).message,
      costUsd: null,
      usage: NO_USAGE,
      turns: 0,
      durationMs: Date.now() - started,
      sessionId: null,
    });
  }
  clearInterval(heartbeat);
  await delivery;
  return code;
}

// Exit explicitly: an engine may leave handles open that would keep the process alive.
process.exit(await main());
