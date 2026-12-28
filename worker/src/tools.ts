import { z } from "zod";
import { formatInbox, type Platform } from "./platform.js";

// The team's tools for communicating and for the app. Each engine offers the
// same ones to its model: Claude in-process, Codex through mcp.ts.

export interface PlatformTool {
  name: string;
  description: string;
  shape: z.ZodRawShape;
  call(platform: Platform, args: Record<string, unknown>): Promise<string>;
}

/** Describes a tool. Without a call of its own it is passed to the orchestrator under its name. */
function define(name: string, description: string, shape: z.ZodRawShape, call?: PlatformTool["call"]): PlatformTool {
  return { name, description, shape, call: call ?? ((platform, args) => platform.tool(name, args)) };
}

const DAY = z.enum(["mon", "tue", "wed", "thu", "fri", "sat", "sun"]);

export const PLATFORM_TOOLS: readonly PlatformTool[] = [
  define(
    "send_message",
    "Send a message to another agent (by slug) or to the customer (to: \"user\"). Use for things they need to know; it does not wait for a reply.",
    { to: z.string(), body: z.string() },
  ),
  define(
    "ask_agent",
    "Ask another agent a question and get its answer now. The answer comes from the ticket's records.",
    { to: z.string(), question: z.string() },
  ),
  define("read_inbox", "Read messages addressed to you that you have not seen yet.", {}, async (platform) => formatInbox(await platform.inbox())),
  define(
    "post_to_thread",
    "Post a short note on the ticket thread, where the customer and the team can read it.",
    { body: z.string() },
  ),
  define(
    "record_decision",
    "Record a decision at the moment you make it: what you chose, why, and what else you considered.",
    { title: z.string(), decision: z.string(), rationale: z.string(), alternatives: z.string().optional() },
  ),
  define(
    "read_guide",
    "Read one topic of the app guide: how the customer's web app is laid out, what they can do in it, and the rules behind tickets, briefs, schedules and agents. The topics are listed in your instructions; an unknown topic returns the list.",
    { topic: z.string() },
  ),
  define("list_schedules", "List this project's schedules: kind, days and times, state, next starts and instruction.", {}),
  define(
    "create_schedule",
    "Set something up to happen at set times, once or repeatedly, when your task says to. Read the guide topic \"schedules\" first. Use exactly the values the customer approved in the story and plan. The result gives the next start times as the server worked them out: report those, never your own.",
    {
      kind: z
        .enum(["reminder", "briefing", "work"])
        .describe("reminder: a notification with fixed text. briefing: an agent writes a short update into its chat. work: each start is a run with nobody in between: an agent does the instruction in the project's files, the reviewer checks it and it is merged."),
      name: z.string().describe("Short name, a few words"),
      instruction: z
        .string()
        .describe("The reminder's text; or what the briefing should cover; or, for work, everything the agent must do on each run, complete and written so it makes sense on every start. Nobody can answer questions during a run"),
      days: z.array(DAY).optional().describe("Days it repeats on. Leave out when once_date is given."),
      times: z.array(z.string()).describe("Times of day as HH:MM, 24-hour, in the customer's timezone, at least an hour apart"),
      once_date: z.string().optional().describe("YYYY-MM-DD, for something that happens on one date only"),
      agent: z.string().optional().describe("Agent slug: who writes the briefing, or who should do the work"),
      all_projects: z.boolean().optional().describe("Briefing only: cover every project"),
      web_search: z.boolean().optional().describe("Briefing only: let the agent search the web"),
      monthly_usd: z.number().optional().describe("Spending limit per month. Required for work."),
      allowed_hosts: z
        .array(z.string())
        .optional()
        .describe("Work only: the sites each run may reach on the internet, such as example.com (each also allows its subdomains). Every other connection is refused, and with none the run has no internet. List only sites the instruction reads from; the security agent refuses sites that take data in (file sharing, webhooks, email, chat)."),
    },
  ),
  define(
    "update_schedule",
    "Change a schedule's name, instruction, days, times, agent, monthly limit or allowed sites, when your task says to. Changes apply from the next start.",
    {
      schedule: z.string().describe("The schedule's name, as list_schedules gives it"),
      name: z.string().optional(),
      instruction: z
        .string()
        .optional()
        .describe(
          "Replaces the whole instruction: start from the full text list_schedules gives and change only what the task asks for",
        ),
      days: z.array(DAY).optional(),
      times: z.array(z.string()).optional(),
      once_date: z.string().optional(),
      agent: z.string().optional(),
      monthly_usd: z.number().optional(),
      allowed_hosts: z
        .array(z.string())
        .optional()
        .describe("Replaces the whole list of sites its runs may reach; an empty list means no internet"),
    },
  ),
  define(
    "pause_schedule",
    "Pause a schedule, when your task says to. It stays paused until the customer resumes it.",
    { schedule: z.string() },
  ),
  define(
    "start_schedule_now",
    "Start a schedule once now, outside its timetable, when your task says to. It counts against its limits.",
    { schedule: z.string() },
  ),
];
