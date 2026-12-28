import type { Message } from "../api/types";

/** The general chat's channel. Direct chats use the agent's slug. */
export const GENERAL = "";

export function mergeMessages(prev: Message[] | undefined, incoming: Message[]): Message[] {
  const byId = new Map<string, Message>();
  for (const m of prev ?? []) byId.set(m.id, m);
  for (const m of incoming) byId.set(m.id, m);
  return [...byId.values()].sort((a, b) => a.created_at.localeCompare(b.created_at));
}

/** Messages from others in a chat that arrived after the user last looked. */
export function unreadCount(messages: readonly Message[], channel: string, seen: string): number {
  return messages.filter((m) => m.channel === channel && m.author_kind !== "user" && m.created_at > seen).length;
}
