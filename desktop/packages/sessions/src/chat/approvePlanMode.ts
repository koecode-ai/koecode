/*
 * «Approve the plan and continue»: when it shows in a session's chat and which mode it asks
 * for. Nothing here paints (`ApprovePlan.tsx`).
 */
import { type AgentSettings, type PermissionMode, type Session } from "@koecode/koewire";
import { type ChatEntry, isKoe } from "@koe/state";
import type { AgentCatalog } from "../manage/newSession";
import { isClaudeCode, sessionAgentId } from "../sessionAgent";

/**
 * The mode «Approve the plan and continue» asks for in `session`, or null when the chat does not offer it. It shows
 * only in a session in mode `plan` whose agent can change it while open
 * (`permission_mode_switch`) and that is idle after its answer (`agentAnswered`): running, not in a turn, waiting on nothing. Never
 * in Claude Code's sessions (it has its own way out of plan mode) nor in Koe's.
 *
 * The mode is its agent's default (the user's saved one, as the agent settings or the catalogue give it), or
 * `default` when that is `plan` or unknown.
 */
export function approvePlanMode(
  session: Session | undefined,
  catalog: AgentCatalog | undefined,
  settings: AgentSettings | undefined,
): PermissionMode | null {
  if (session === undefined) return null;
  if (session.kind !== "agent" || isClaudeCode(session) || isKoe(session)) return null;
  if (session.permissionMode !== "plan" || session.providerCapabilities?.includes("permission_mode_switch") !== true) return null;
  if (session.status !== "running" || session.activity !== "idle" || session.pendingPermission !== undefined) return null;
  const agentId = sessionAgentId(session);
  const agentDefault =
    settings?.agents.find((config) => config.id === agentId)?.effectivePermissionMode ?? catalog?.agents.find((agent) => agent.id === agentId)?.defaultPermissionMode;
  return agentDefault === undefined || agentDefault === "plan" ? "default" : agentDefault;
}

/**
 * Whether the agent answered the newest prompt of a chat's `entries`: an answer of the agent comes after the user's
 * last prompt. Before it, there is no plan to approve (as on Android).
 */
export function agentAnswered(entries: readonly ChatEntry[]): boolean {
  for (let index = entries.length - 1; index >= 0; index--) {
    const kind = entries[index]?.kind;
    if (kind === "assistant") return true;
    if (kind === "user") return false;
  }
  return false;
}
