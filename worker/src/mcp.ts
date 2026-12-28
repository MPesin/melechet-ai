import { McpServer } from "@modelcontextprotocol/sdk/server/mcp.js";
import { StdioServerTransport } from "@modelcontextprotocol/sdk/server/stdio.js";
import { connectPlatform, formatInbox } from "./platform.js";
import { PLATFORM_TOOLS } from "./tools.js";

// Serves the team's tools over MCP on stdin and stdout, for an engine that
// runs as a program of its own and starts this one (runners/codex.ts).

const platform = connectPlatform();
if (!platform) throw new Error("the platform's tools need ORCHESTRATOR_URL and RUN_TOKEN");

const server = new McpServer(
  { name: "platform", version: "1" },
  // An engine may show only this line until its model looks for a tool.
  { instructions: "Your team and the app: message or ask other agents and the customer, record decisions, read the app guide, manage schedules." },
);
for (const t of PLATFORM_TOOLS) {
  server.registerTool(t.name, { description: t.description, inputSchema: t.shape }, async (args: Record<string, unknown>) => {
    const text = await t.call(platform, args);
    // Steering: this is the only moment the engine lets a message in.
    const messages = await platform.inbox().catch(() => []);
    const news = messages.length > 0 ? `\n\nMessages arrived while you were working.\n\n${formatInbox(messages)}` : "";
    return { content: [{ type: "text" as const, text: text + news }] };
  });
}
await server.connect(new StdioServerTransport());
// The engine closes our input when it is done.
process.stdin.on("end", () => process.exit(0));
