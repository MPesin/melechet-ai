import { execFileSync } from "node:child_process";
import { existsSync, mkdirSync, readFileSync, writeFileSync } from "node:fs";
import { dirname, join } from "node:path";
import { NO_USAGE, type Runner } from "../runner.js";

/**
 * What a run does instead of the default below, when the project has a
 * `.scripted.json`: its key is the purpose, with the task's key for a task
 * ("plan", "implement:T1"). The README's recordings are made this way
 * (scripts/dev/demo).
 */
interface ScriptedRun {
  /** Shown in the transcript in order, each after a pause. */
  steps?: { wait?: number; say?: string; tool?: string; input?: unknown; result?: string }[];
  /** Written and committed, for a run that implements. */
  files?: Record<string, string>;
  output?: unknown;
}

// A scripted engine for testing the orchestrator end to end without calling a
// model. It refuses to run unless the orchestrator enabled it.
export const fakeRunner: Runner = {
  async run(task, { emit, platform }) {
    if (process.env.ALLOW_FAKE_PROVIDER !== "1") throw new Error("the test engine is disabled");
    const cwd = task.cwd ?? "/workspace";
    const git = (...args: string[]) => execFileSync("git", args, { cwd, encoding: "utf8" });
    const key = /## Your task: (\S+)/.exec(task.prompt)?.[1] ?? "T0";
    const scriptFile = join(cwd, ".scripted.json");
    const script = existsSync(scriptFile) ? (JSON.parse(readFileSync(scriptFile, "utf8")) as Record<string, ScriptedRun>) : {};
    const scripted = script[`${task.purpose}:${key}`] ?? script[task.purpose ?? ""];
    let output: unknown;

    for (const [i, step] of (scripted?.steps ?? []).entries()) {
      await new Promise((r) => setTimeout(r, step.wait ?? 0));
      if (step.say) emit({ type: "agent.message", text: step.say });
      if (step.tool) {
        emit({ type: "tool.call", toolCallId: `step-${i}`, name: step.tool, input: step.input ?? {} });
        emit({ type: "tool.result", toolCallId: `step-${i}`, isError: false, output: step.result ?? "" });
      }
    }

    switch (task.purpose) {
      case "intake":
        if (platform) await platform.tool("record_decision", { title: "Scope", decision: "Two files", rationale: "Smallest reading of the request" });
        output = { title: "Fake story", narrative: "As a tester I want two files.", acceptance_tests: ["T1.txt exists", "T2.txt exists"] };
        break;
      case "plan":
        output = {
          summary: "Two tasks, the second after the first.",
          tasks: [
            { key: "T1", title: "First file", description: "Create T1.txt", skill: "coding", agent: "builder", model_tier: "haiku", acceptance: "T1.txt exists", depends_on: [] },
            { key: "T2", title: "Second file", description: "Create T2.txt", skill: "coding", agent: "builder", model_tier: "haiku", acceptance: "T2.txt exists", depends_on: ["T1"] },
          ],
          new_agents: [],
        };
        break;
      case "implement":
        for (const [path, content] of Object.entries(scripted?.files ?? { [`${key}.txt`]: `${key} done\n` })) {
          mkdirSync(dirname(join(cwd, path)), { recursive: true });
          writeFileSync(join(cwd, path), content);
        }
        git("add", "-A");
        git("commit", "-m", `${key}: add file`);
        output = { summary: `Created ${key}.txt`, changes: [`${key}.txt`], how_to_verify: `cat ${key}.txt`, notes: "" };
        break;
      case "review":
      case "security":
        output = { verdict: "approve", summary: "Looks right.", comments: [] };
        break;
      case "integrate":
        output = { merged: git("status", "--porcelain").trim() === "", tests_passed: true, summary: "Merged." };
        break;
      default:
        output = {};
    }
    if (scripted?.output !== undefined) output = scripted.output;
    if (!scripted) emit({ type: "agent.message", text: `fake ${task.purpose ?? "run"} finished` });
    return {
      type: "run.completed",
      status: "succeeded",
      result: JSON.stringify(output),
      output,
      costUsd: 0,
      usage: NO_USAGE,
      turns: 1,
      durationMs: 1,
      sessionId: null,
    };
  },
};
