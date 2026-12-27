/*
 * The agent of an existing session, as the app names and treats it: its name (the catalogue's,
 * the app's own for the three native agents, else the raw id), its icon (the generic one for an agent the app has
 * none of its own for), and what only some agents have. What is Claude Code's alone is decided by the session's
 * `provider_capabilities` or by an explicit `claude_code`, never by «it is not OpenCode»: an agent the app does not
 * know is never taken as Claude Code.
 */
import type { IconSource, TextKey } from "@koe/shell";
import type { AgentProvider, Session } from "@koecode/koewire";
import { type AgentCatalog, agentIcon, providerText } from "./manage/newSession";

/** How a session's agent is shown: by the engine's name ({@link name}), or by the app's text ({@link nameKey}). */
export interface SessionAgent {
  /** The agent's id: the catalogue's (`Session.agent`) for an ACP agent, else the session's provider. */
  readonly id: string;
  /** The catalogue's name, or the raw id when the engine no longer announces the agent. Never translated. */
  readonly name?: string;
  /** The app's name of a native agent (Claude Code, Codex, OpenCode) the catalogue does not name. */
  readonly nameKey?: TextKey;
  readonly icon: IconSource;
}

/**
 * Whether `session` runs Claude Code: its provider says so, or it is an agent session that
 * names none. Any other provider, known or not, is not.
 */
export function isClaudeCode(session: Session | undefined): boolean {
  if (session?.kind !== "agent") return false;
  return session.provider === undefined || session.provider === "claude_code";
}

/**
 * Whether `session`'s agent has a terminal of its own: the session announces `agent_terminal`, and one without it works
 * in chat only. A session without `provider_capabilities` (one not described yet) has one only when it is Claude
 * Code's, as on the Mac and Android.
 */
export function hasAgentTerminal(session: Session | undefined): boolean {
  if (session?.kind !== "agent") return false;
  return session.providerCapabilities?.includes("agent_terminal") ?? isClaudeCode(session);
}

/** The id of `session`'s agent: the catalogue's for an ACP agent, else its provider; null for a shell. */
export function sessionAgentId(session: Session): string | null {
  if (session.kind !== "agent") return null;
  if (isClaudeCode(session) || session.provider === undefined) return "claude_code";
  return session.agent ?? session.provider;
}

/**
 * How the agent `id` is shown: the catalogue's entry of its id names it; without one, a native agent by the app's text
 * and any other by its raw id. The icon is its id's (agentIcon), the generic one for an id without one. `native`:
 * false for an agent known to be another's whatever its id says.
 */
export function shownAgent(id: string, catalog: AgentCatalog | undefined, native = true): SessionAgent {
  const entry = catalog?.agents.find((agent) => agent.id === id);
  const icon = agentIcon(id);
  if (entry !== undefined && entry.name.trim() !== "") return { id, name: entry.name, icon };
  const key = native ? providerText(id as AgentProvider) : null;
  return key === null ? { id, name: id, icon } : { id, nameKey: key, icon };
}

/** How `session`'s agent is shown ({@link shownAgent}). Null for a shell. */
export function sessionAgent(session: Session, catalog: AgentCatalog | undefined): SessionAgent | null {
  const id = sessionAgentId(session);
  return id === null ? null : shownAgent(id, catalog, session.provider !== "acp");
}
