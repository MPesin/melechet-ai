import type { components } from "./schema";

type S = components["schemas"];

export type User = S["User"];
export type Project = S["Project"];
export type ProjectCreate = S["ProjectCreate"];
export type ProjectUpdate = S["ProjectUpdate"];
export type MemoryEntry = S["MemoryEntry"];
export type Member = S["Member"];
export type ApiKey = S["ApiKey"];
export type ApiKeys = S["ApiKeys"];
export type Share = S["Share"];
export type Account = S["Account"];
export type PlatformSettings = S["PlatformSettings"];
export type ShareCreate = S["ShareCreate"];
export type Ticket = S["Ticket"];
export type TicketCreate = S["TicketCreate"];
export type TicketDetail = S["TicketDetail"];
export type TicketStatus = S["TicketStatus"];
export type Story = S["Story"];
export type Task = S["Task"];
export type TaskStatus = S["TaskStatus"];
export type TicketStep = S["TicketStep"];
export type TicketPhase = S["TicketPhase"];
export type ReviewInput = S["ReviewInput"];
export type Message = S["Message"];
export type TaskRef = S["TaskWait"];
export type Run = S["Run"];
export type RunStatus = S["RunStatus"];
export type RunEvent = S["RunEvent"];
export type Decision = S["Decision"];
export type Artifact = S["Artifact"];
export type Agent = S["Agent"];
export type AgentStage = S["AgentStage"];
export type AgentUpdate = S["AgentUpdate"];
export type ModelCatalog = S["ModelCatalog"];
export type ModelOption = S["ModelOption"];
export type ModelTierChange = S["ModelTierChange"];
export type FleetSummary = S["FleetSummary"];
export type Usage = S["Usage"];
export type UsageSlice = S["UsageSlice"];
export type Schedule = S["Schedule"];
export type ScheduleKind = S["ScheduleKind"];
export type ScheduleWhen = S["ScheduleWhen"];
export type SchedulePreview = S["SchedulePreview"];
export type ScheduleCreate = S["ScheduleCreate"];
export type ScheduleUpdate = S["ScheduleUpdate"];
export type ScheduleRun = S["ScheduleRun"];
export type ScheduleRunDetail = S["ScheduleRunDetail"];
export type Notification = S["Notification"];
export type PushConfig = S["PushConfig"];
export type PushSubscriptionInput = S["PushSubscriptionInput"];
export type StreamEvent = S["StreamEvent"];
export type Brief = S["Brief"];
export type BriefCreate = S["BriefCreate"];
export type BriefFileInput = S["BriefFileInput"];
export type BriefUpdate = S["BriefUpdate"];
export type Proposal = S["Proposal"];
export type ProposalInput = S["ProposalInput"];
export type ProposalState = S["ProposalState"];
export type TicketBrief = S["TicketBrief"];

export const AGENT_STAGES: readonly AgentStage[] = [
  "provisioning",
  "testing",
  "production",
  "review",
  "retired",
];
export type SignInMethods = S["SignInMethods"];
export type TwoFactorSetup = S["TwoFactorSetup"];
export type AuthOptions = S["AuthOptions"];
export type SignedIn = S["SignedIn"];
export type EmailLinkInfo = S["EmailLinkInfo"];
export type PasswordNeed = S["PasswordNeed"];
export type PasswordPolicy = S["PasswordPolicy"];
