import createClient, { type Middleware } from "openapi-fetch";
import i18n from "../i18n";
import type { paths } from "./schema";
import { passwordNeedsText } from "../lib/passwordText";
import type {
  AgentStage,
  BriefCreate,
  BriefUpdate,
  ProposalInput,
  ProjectCreate,
  ProjectUpdate,
  PushSubscriptionInput,
  ReviewInput,
  ScheduleCreate,
  ScheduleUpdate,
  ScheduleWhen,
  PasswordNeed,
  AgentUpdate,
  ModelTierChange,
  PlatformSettings,
  ShareCreate,
  TicketCreate,
  User,
} from "./types";

export const API_BASE = "/api/v1";
export const SIGNED_OUT_EVENT = "auth:signed-out";

export class ApiError extends Error {
  status: number;
  constructor(message: string, status: number) {
    super(message);
    this.name = "ApiError";
    this.status = status;
  }
}

/**
 * The server rejects mutating requests that are not application/json (CSRF
 * protection), including ones without a payload. openapi-fetch only sets the
 * header when a body is given, so bodiless mutations get "{}" here.
 */
const jsonBody: Middleware = {
  onRequest({ request }) {
    if (request.method === "GET" || request.method === "HEAD") return;
    if (request.headers.get("Content-Type")?.includes("application/json")) return;
    const headers = new Headers(request.headers);
    headers.set("Content-Type", "application/json");
    return new Request(request, { headers, body: "{}" });
  },
};

/** A 401 from the API means the session ended. */
const signedOut: Middleware = {
  onResponse({ response }) {
    if (response.status === 401) window.dispatchEvent(new Event(SIGNED_OUT_EVENT));
  },
};

/** How long to wait before each new try of a read that was cut off, in ms. */
const RETRY_AFTER = [200, 1000];

/**
 * Chrome drops the requests under way whenever a network appears on the
 * computer, and every agent run gets a Docker network of its own. A read that
 * was cut off is therefore tried again before anyone is told. A change is
 * not: it may have reached the server.
 */
async function steadyFetch(request: Request): Promise<Response> {
  if (request.method !== "GET" && request.method !== "HEAD") return fetch(request);
  for (const wait of RETRY_AFTER) {
    try {
      const r = await fetch(request.clone());
      // The answer can be cut off half way too, so take all of it here.
      return r.body && r.status !== 204 ? new Response(await r.arrayBuffer(), r) : r;
    } catch {
      await new Promise((resolve) => setTimeout(resolve, wait));
    }
  }
  return fetch(request);
}

const client = createClient<paths>({ baseUrl: API_BASE, credentials: "same-origin", fetch: steadyFetch });
client.use(jsonBody, signedOut);

function errorText(error: unknown, response: Response): string {
  // A refused password names what it lacks: say it in the active language.
  const needs = (error as { password_needs?: PasswordNeed[] } | null)?.password_needs;
  if (needs?.length) return passwordNeedsText(needs);
  if (error && typeof error === "object" && "error" in error) {
    const msg = (error as { error: unknown }).error;
    if (typeof msg === "string" && msg) return msg;
  }
  if (typeof error === "string" && error.trim() && error.length < 300) return error.trim();
  return response.statusText
    ? i18n.t("errors.requestFailedText", { status: response.status, statusText: response.statusText })
    : i18n.t("errors.requestFailed", { status: response.status });
}

/** A file's bytes, or with HEAD only what its headers say, for a preview. */
export async function fetchFile(url: string, method: "GET" | "HEAD" = "GET"): Promise<Response> {
  let r: Response;
  try {
    r = await steadyFetch(new Request(url, { method, credentials: "same-origin" }));
  } catch {
    throw new ApiError(i18n.t("errors.unreachable"), 0);
  }
  if (!r.ok) throw new ApiError(errorText(undefined, r), r.status);
  return r;
}

type Result<T> = { data?: T; error?: unknown; response: Response };

async function settle<T>(p: Promise<Result<T>>): Promise<Result<T>> {
  let r: Result<T>;
  try {
    r = await p;
  } catch {
    throw new ApiError(i18n.t("errors.unreachable"), 0);
  }
  if (!r.response.ok) throw new ApiError(errorText(r.error, r.response), r.response.status);
  return r;
}

/** Resolve with the response body or throw an ApiError carrying the server's `error` string. */
async function unwrap<T>(p: Promise<Result<T>>): Promise<NonNullable<T>> {
  const r = await settle(p);
  return r.data as NonNullable<T>;
}

/** For 204 responses. */
async function done(p: Promise<Result<unknown>>): Promise<void> {
  await settle(p);
}

export function errorMessage(e: unknown): string {
  if (e instanceof Error && e.message) return e.message;
  return i18n.t("errors.generic");
}

export const api = {
  /** Resolves to null when signed out (401). */
  async me(): Promise<User | null> {
    try {
      return await unwrap(client.GET("/me"));
    } catch (e) {
      if (e instanceof ApiError && e.status === 401) return null;
      throw e;
    }
  },

  setTimezone: (timezone: string) => unwrap(client.PATCH("/me", { body: { timezone } })),

  getSignIn: () => unwrap(client.GET("/me/sign-in")),
  connectGoogle: (password: string) => unwrap(client.POST("/me/google/connect", { body: { password } })),
  disconnectGoogle: (password: string) => done(client.POST("/me/google/disconnect", { body: { password } })),
  setPassword: (password: string, current?: string) =>
    done(client.PUT("/me/password", { body: { password, current } })),
  startTwoFactor: () => unwrap(client.POST("/me/two-factor/setup")),
  enableTwoFactor: (code: string) => unwrap(client.POST("/me/two-factor/enable", { body: { code } })),
  disableTwoFactor: (code: string) => done(client.POST("/me/two-factor/disable", { body: { code } })),
  newRecoveryCodes: (code: string) => unwrap(client.POST("/me/two-factor/recovery-codes", { body: { code } })),

  getApiKeys: () => unwrap(client.GET("/me/api-keys")),
  setApiKey: (provider: string, key: string) =>
    unwrap(client.PUT("/me/api-keys/{provider}", { params: { path: { provider } }, body: { key } })),
  checkApiKey: (provider: string) =>
    unwrap(client.POST("/me/api-keys/{provider}/check", { params: { path: { provider } } })),
  deleteApiKey: (provider: string) =>
    unwrap(client.DELETE("/me/api-keys/{provider}", { params: { path: { provider } } })),
  setDefaultProvider: (provider: string) => unwrap(client.PUT("/me/default-provider", { body: { provider } })),

  listProjects: () => unwrap(client.GET("/projects")),
  createProject: (body: ProjectCreate) => unwrap(client.POST("/projects", { body })),
  getProject: (projectId: string) =>
    unwrap(client.GET("/projects/{projectId}", { params: { path: { projectId } } })),
  updateProject: (projectId: string, body: ProjectUpdate) =>
    unwrap(client.PATCH("/projects/{projectId}", { params: { path: { projectId } }, body })),

  getProjectCode: (projectId: string) =>
    unwrap(client.GET("/projects/{projectId}/code", { params: { path: { projectId } } })),
  createCodeToken: (projectId: string) =>
    unwrap(client.POST("/projects/{projectId}/code/token", { params: { path: { projectId } } })),
  deleteCodeToken: (projectId: string) =>
    done(client.DELETE("/projects/{projectId}/code/token", { params: { path: { projectId } } })),
  listMembers: (projectId: string) =>
    unwrap(client.GET("/projects/{projectId}/members", { params: { path: { projectId } } })),
  listInvites: (projectId: string) =>
    unwrap(client.GET("/projects/{projectId}/invites", { params: { path: { projectId } } })),
  createInvite: (projectId: string, email: string) =>
    unwrap(client.POST("/projects/{projectId}/invites", { params: { path: { projectId } }, body: { email } })),
  deleteInvite: (projectId: string, inviteId: string) =>
    done(client.DELETE("/projects/{projectId}/invites/{inviteId}", { params: { path: { projectId, inviteId } } })),
  listMyInvitations: () => unwrap(client.GET("/invitations")),
  acceptInvitation: (inviteId: string) =>
    unwrap(client.POST("/invitations/{inviteId}/accept", { params: { path: { inviteId } } })),
  declineInvitation: (inviteId: string) =>
    done(client.POST("/invitations/{inviteId}/decline", { params: { path: { inviteId } } })),
  deleteMe: (email: string) => done(client.DELETE("/me", { body: { email } })),
  listAccounts: () => unwrap(client.GET("/admin/accounts")),
  suspendAccount: (userId: string) =>
    done(client.POST("/admin/accounts/{userId}/suspend", { params: { path: { userId } } })),
  restoreAccount: (userId: string) =>
    done(client.POST("/admin/accounts/{userId}/restore", { params: { path: { userId } } })),
  listAllShares: () => unwrap(client.GET("/admin/shares")),
  getPlatformSettings: () => unwrap(client.GET("/admin/settings")),
  updatePlatformSettings: (body: PlatformSettings) => unwrap(client.PUT("/admin/settings", { body })),
  sendTestEmail: () => done(client.POST("/admin/test-email")),
  removeMember: (projectId: string, userId: string) =>
    done(
      client.DELETE("/projects/{projectId}/members/{userId}", {
        params: { path: { projectId, userId } },
      }),
    ),

  listMemory: (projectId: string) =>
    unwrap(client.GET("/projects/{projectId}/memory", { params: { path: { projectId } } })),
  addMemory: (projectId: string, body: string) =>
    unwrap(
      client.POST("/projects/{projectId}/memory", { params: { path: { projectId } }, body: { body } }),
    ),
  deleteMemory: (projectId: string, memoryId: string) =>
    done(
      client.DELETE("/projects/{projectId}/memory/{memoryId}", {
        params: { path: { projectId, memoryId } },
      }),
    ),

  listTickets: (projectId: string) =>
    unwrap(client.GET("/projects/{projectId}/tickets", { params: { path: { projectId } } })),
  /** `agent` asks for one agent to do the work; `new_agent` describes one to be defined. */
  createTicket: (projectId: string, body: TicketCreate) =>
    unwrap(client.POST("/projects/{projectId}/tickets", { params: { path: { projectId } }, body })),

  getTicket: (ticketId: string) =>
    unwrap(client.GET("/tickets/{ticketId}", { params: { path: { ticketId } } })),
  reviewTicket: (ticketId: string, body: ReviewInput) =>
    unwrap(client.POST("/tickets/{ticketId}/review", { params: { path: { ticketId } }, body })),
  cancelTicket: (ticketId: string) =>
    unwrap(client.POST("/tickets/{ticketId}/cancel", { params: { path: { ticketId } } })),
  retryTicket: (ticketId: string) =>
    unwrap(client.POST("/tickets/{ticketId}/retry", { params: { path: { ticketId } } })),

  listMessages: (ticketId: string) =>
    unwrap(client.GET("/tickets/{ticketId}/messages", { params: { path: { ticketId } } })),
  postMessage: (ticketId: string, body: string) =>
    unwrap(
      client.POST("/tickets/{ticketId}/messages", { params: { path: { ticketId } }, body: { body } }),
    ),

  listRuns: (ticketId: string) =>
    unwrap(client.GET("/tickets/{ticketId}/runs", { params: { path: { ticketId } } })),
  listDecisions: (ticketId: string) =>
    unwrap(client.GET("/tickets/{ticketId}/decisions", { params: { path: { ticketId } } })),
  listProjectMessages: (projectId: string) =>
    unwrap(client.GET("/projects/{projectId}/messages", { params: { path: { projectId } } })),
  postProjectMessage: (projectId: string, body: string, to?: string) =>
    unwrap(
      client.POST("/projects/{projectId}/messages", {
        params: { path: { projectId } },
        body: to ? { body, to } : { body },
      }),
    ),
  listChatReads: (projectId: string) =>
    unwrap(client.GET("/projects/{projectId}/chat-reads", { params: { path: { projectId } } })),
  markChatRead: (projectId: string, channel: string, seen_at: string) =>
    unwrap(
      client.POST("/projects/{projectId}/chat-reads", { params: { path: { projectId } }, body: { channel, seen_at } }),
    ),
  listProjectTasks: (projectId: string) =>
    unwrap(client.GET("/projects/{projectId}/tasks", { params: { path: { projectId } } })),
  listProjectArtifacts: (projectId: string) =>
    unwrap(client.GET("/projects/{projectId}/artifacts", { params: { path: { projectId } } })),
  listProjectShares: (projectId: string) =>
    unwrap(client.GET("/projects/{projectId}/shares", { params: { path: { projectId } } })),
  listArtifactShares: (artifactId: string) =>
    unwrap(client.GET("/artifacts/{artifactId}/shares", { params: { path: { artifactId } } })),
  createArtifactShare: (artifactId: string, body: ShareCreate) =>
    unwrap(client.POST("/artifacts/{artifactId}/shares", { params: { path: { artifactId } }, body })),
  deleteShare: (shareId: string) => done(client.DELETE("/shares/{shareId}", { params: { path: { shareId } } })),
  listSharedWithMe: () => unwrap(client.GET("/shared-with-me")),
  listArtifacts: (ticketId: string) =>
    unwrap(client.GET("/tickets/{ticketId}/artifacts", { params: { path: { ticketId } } })),

  getRun: (runId: string) => unwrap(client.GET("/runs/{runId}", { params: { path: { runId } } })),
  listRunEvents: (runId: string, after?: number) =>
    unwrap(
      client.GET("/runs/{runId}/events", {
        params: { path: { runId }, query: after === undefined ? {} : { after } },
      }),
    ),
  stopRun: (runId: string) =>
    unwrap(client.POST("/runs/{runId}/stop", { params: { path: { runId } } })),

  listAgents: () => unwrap(client.GET("/agents")),
  getAgent: (slug: string) => unwrap(client.GET("/agents/{slug}", { params: { path: { slug } } })),
  updateAgent: (slug: string, body: AgentUpdate) =>
    unwrap(client.PATCH("/agents/{slug}", { params: { path: { slug } }, body })),
  resetAgent: (slug: string) => unwrap(client.POST("/agents/{slug}/reset", { params: { path: { slug } } })),
  getModels: () => unwrap(client.GET("/models")),
  setModelTiers: (changes: ModelTierChange[]) => unwrap(client.PUT("/admin/models", { body: { changes } })),
  setAgentStage: (slug: string, stage: AgentStage, reason?: string) =>
    unwrap(
      client.POST("/agents/{slug}/stage", {
        params: { path: { slug } },
        body: reason ? { stage, reason } : { stage },
      }),
    ),

  listSchedules: () => unwrap(client.GET("/schedules")),
  listProjectSchedules: (projectId: string) =>
    unwrap(client.GET("/projects/{projectId}/schedules", { params: { path: { projectId } } })),
  createSchedule: (projectId: string, body: ScheduleCreate) =>
    unwrap(client.POST("/projects/{projectId}/schedules", { params: { path: { projectId } }, body })),
  getSchedule: (scheduleId: string) =>
    unwrap(client.GET("/schedules/{scheduleId}", { params: { path: { scheduleId } } })),
  updateSchedule: (scheduleId: string, body: ScheduleUpdate) =>
    unwrap(client.PATCH("/schedules/{scheduleId}", { params: { path: { scheduleId } }, body })),
  deleteSchedule: (scheduleId: string) =>
    done(client.DELETE("/schedules/{scheduleId}", { params: { path: { scheduleId } } })),
  pauseSchedule: (scheduleId: string) =>
    unwrap(client.POST("/schedules/{scheduleId}/pause", { params: { path: { scheduleId } } })),
  resumeSchedule: (scheduleId: string) =>
    unwrap(client.POST("/schedules/{scheduleId}/resume", { params: { path: { scheduleId } } })),
  /** Start once now, outside the timetable. Resolves with the run that was recorded. */
  startScheduleNow: (scheduleId: string) =>
    unwrap(client.POST("/schedules/{scheduleId}/start", { params: { path: { scheduleId } } })),
  listScheduleRuns: (scheduleId: string) =>
    unwrap(client.GET("/schedules/{scheduleId}/runs", { params: { path: { scheduleId } } })),
  /** The timetable in words and its next starts, or an ApiError saying what is wrong with it. */
  getScheduleRun: (scheduleRunId: string) =>
    unwrap(client.GET("/schedule-runs/{scheduleRunId}", { params: { path: { scheduleRunId } } })),
  cancelScheduleRun: (scheduleRunId: string) =>
    unwrap(client.POST("/schedule-runs/{scheduleRunId}/cancel", { params: { path: { scheduleRunId } } })),
  previewSchedule: (body: ScheduleWhen) => unwrap(client.POST("/schedules/preview", { body })),

  listBriefs: (projectId: string) =>
    unwrap(client.GET("/projects/{projectId}/briefs", { params: { path: { projectId } } })),
  /** Files go as base64 in the body; the manager then proposes tickets. */
  createBrief: (projectId: string, body: BriefCreate) =>
    unwrap(client.POST("/projects/{projectId}/briefs", { params: { path: { projectId } }, body })),
  getBrief: (briefId: string) => unwrap(client.GET("/briefs/{briefId}", { params: { path: { briefId } } })),
  updateBrief: (briefId: string, body: BriefUpdate) =>
    unwrap(client.PATCH("/briefs/{briefId}", { params: { path: { briefId } }, body })),
  deleteBrief: (briefId: string) => done(client.DELETE("/briefs/{briefId}", { params: { path: { briefId } } })),
  reviewBrief: (briefId: string, body: ReviewInput) =>
    unwrap(client.POST("/briefs/{briefId}/review", { params: { path: { briefId } }, body })),
  retryBrief: (briefId: string) => unwrap(client.POST("/briefs/{briefId}/retry", { params: { path: { briefId } } })),
  addProposal: (briefId: string, body: ProposalInput) =>
    unwrap(client.POST("/briefs/{briefId}/proposals", { params: { path: { briefId } }, body })),
  /** Resolves with the whole brief, since one edit can change other proposals' states. */
  updateProposal: (proposalId: string, body: ProposalInput) =>
    unwrap(client.PATCH("/proposals/{proposalId}", { params: { path: { proposalId } }, body })),
  startProposal: (proposalId: string) =>
    unwrap(client.POST("/proposals/{proposalId}/start", { params: { path: { proposalId } } })),

  getFleetSummary: () => unwrap(client.GET("/fleet/summary")),
  getUsage: () => unwrap(client.GET("/usage")),
  listTutorials: () => unwrap(client.GET("/tutorials")),

  listNotifications: () => unwrap(client.GET("/notifications")),
  markNotificationRead: (notificationId: string) =>
    done(
      client.POST("/notifications/{notificationId}/read", { params: { path: { notificationId } } }),
    ),

  getPushConfig: () => unwrap(client.GET("/push/config")),
  addPushSubscription: (body: PushSubscriptionInput) =>
    done(client.POST("/push/subscriptions", { body })),
};

// --- Signing in (the contract's auth operations; docs/sign-in.md) ---

/**
 * Sign-in calls run before there is a session, so a 401 there is a wrong
 * password, not a signed-out session: they use a client of their own.
 */
const authClient = createClient<paths>({ baseUrl: API_BASE, credentials: "same-origin" });
authClient.use(jsonBody);

export const auth = {
  options: () => unwrap(authClient.GET("/auth/options")),
  signIn: (email: string, password: string) => unwrap(authClient.POST("/auth/login", { body: { email, password } })),
  twoFactor: (code: string) => unwrap(authClient.POST("/auth/two-factor", { body: { code } })),
  signUp: (email: string) => done(authClient.POST("/auth/signup", { body: { email } })),
  link: (token: string) => unwrap(authClient.POST("/auth/link", { body: { token } })),
  completeSignUp: (token: string, name: string, password: string) =>
    unwrap(authClient.POST("/auth/signup/complete", { body: { token, name, password } })),
  forgotPassword: (email: string) => done(authClient.POST("/auth/password/forgot", { body: { email } })),
  resetPassword: (token: string, password: string) =>
    unwrap(authClient.POST("/auth/password/reset", { body: { token, password } })),
  logout: () => done(authClient.POST("/auth/logout")),
};

/** Where "Continue with Google" goes; the server sends the person back to `returnTo`. */
export function googleUrl(returnTo: string): string {
  return `${API_BASE}/auth/google?return_to=${encodeURIComponent(returnTo)}`;
}

export async function logout(): Promise<void> {
  await auth.logout();
}
