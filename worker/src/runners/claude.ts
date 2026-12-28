import { createSdkMcpServer, query, tool } from "@anthropic-ai/claude-agent-sdk";
import { clip, type RunStatus } from "../events.js";
import { formatInbox, type Platform } from "../platform.js";
import { NO_USAGE, type Completion, type Runner } from "../runner.js";
import { PLATFORM_TOOLS } from "../tools.js";

const STATUS: Record<string, RunStatus> = {
  success: "succeeded",
  error_max_turns: "max_turns",
  error_max_budget_usd: "budget_exceeded",
};

function toolResultText(content: unknown): string {
  if (typeof content === "string") return content;
  if (!Array.isArray(content)) return "";
  return content
    .map((block) => (block?.type === "text" ? String(block.text) : `[${block?.type ?? "unknown"}]`))
    .join("\n");
}

/** The team's tools, served to the model in-process. */
function platformTools(platform: Platform) {
  return createSdkMcpServer({
    name: "platform",
    tools: PLATFORM_TOOLS.map((t) =>
      tool(t.name, t.description, t.shape, async (args) => ({
        content: [{ type: "text" as const, text: await t.call(platform, args) }],
      })),
    ),
  });
}

export const claudeRunner: Runner = {
  async run(task, { emit, signal, platform }) {
    const abortController = new AbortController();
    signal.addEventListener("abort", () => abortController.abort(), { once: true });
    const started = Date.now();
    let completion: Completion | undefined;
    let lastInboxCheck = 0;

    const stream = query({
      prompt: task.prompt,
      options: {
        model: task.model,
        cwd: task.cwd ?? "/workspace",
        maxTurns: task.maxTurns,
        maxBudgetUsd: task.maxBudgetUsd,
        systemPrompt: { type: "preset", preset: "claude_code", append: task.instructions },
        tools: task.tools?.length ? task.tools : undefined,
        outputFormat: task.outputSchema ? { type: "json_schema", schema: task.outputSchema } : undefined,
        mcpServers: platform ? { platform: platformTools(platform) } : undefined,
        hooks: platform
          ? {
              // Steering: messages sent to this agent while it works are shown
              // to it after its next tool call, without waiting for it to ask.
              PostToolUse: [
                {
                  hooks: [
                    async () => {
                      if (Date.now() - lastInboxCheck < 5000) return {};
                      lastInboxCheck = Date.now();
                      const messages = await platform.inbox().catch(() => []);
                      if (messages.length === 0) return {};
                      return {
                        hookSpecificOutput: {
                          hookEventName: "PostToolUse" as const,
                          additionalContext: "Messages arrived while you were working.\n\n" + formatInbox(messages),
                        },
                      };
                    },
                  ],
                },
              ],
            }
          : undefined,
        // The container is the sandbox: nobody is there to answer a prompt.
        permissionMode: "bypassPermissions",
        allowDangerouslySkipPermissions: true,
        // Only what the task says; never settings files found in the workspace.
        settingSources: [],
        // The platform's proxy decides which sites a run may reach; the
        // engine's own check of each domain with claude.ai would be refused
        // there and make every fetch fail.
        settings: { skipWebFetchPreflight: true },
        abortController,
      },
    });

    try {
      for await (const message of stream) {
        if (message.type === "assistant") {
          for (const block of message.message.content) {
            if (block.type === "text" && block.text.trim()) {
              emit({ type: "agent.message", text: block.text });
            } else if (block.type === "tool_use") {
              emit({ type: "tool.call", toolCallId: block.id, name: block.name, input: block.input });
            }
          }
        } else if (message.type === "user" && Array.isArray(message.message.content)) {
          for (const block of message.message.content) {
            if (block.type === "tool_result") {
              emit({
                type: "tool.result",
                toolCallId: block.tool_use_id,
                isError: block.is_error === true,
                output: clip(toolResultText(block.content)),
              });
            }
          }
        } else if (message.type === "result") {
          const ok = message.subtype === "success";
          completion = {
            type: "run.completed",
            status: STATUS[message.subtype] ?? "failed",
            result: ok ? message.result : message.subtype,
            output: ok ? message.structured_output : undefined,
            costUsd: message.total_cost_usd,
            usage: {
              inputTokens: message.usage.input_tokens ?? 0,
              outputTokens: message.usage.output_tokens ?? 0,
              cacheReadTokens: message.usage.cache_read_input_tokens ?? 0,
              cacheWriteTokens: message.usage.cache_creation_input_tokens ?? 0,
            },
            turns: message.num_turns,
            durationMs: message.duration_ms,
            sessionId: message.session_id,
          };
          if (ok && message.is_error) completion.status = "failed";
          if (ok && task.outputSchema && message.structured_output === undefined) {
            completion.status = "failed";
            completion.result = "the agent finished without the required structured answer";
          }
        }
      }
    } catch (error) {
      if (!signal.aborted && !completion) throw error;
    }

    if (signal.aborted) {
      return {
        type: "run.completed",
        status: "cancelled",
        result: "cancelled",
        costUsd: completion?.costUsd ?? null,
        usage: completion?.usage ?? NO_USAGE,
        turns: completion?.turns ?? 0,
        durationMs: Date.now() - started,
        sessionId: completion?.sessionId ?? null,
      };
    }
    if (!completion) throw new Error("the engine ended without a result message");
    return completion;
  },
};
