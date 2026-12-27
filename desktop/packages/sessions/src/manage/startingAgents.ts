/*
 * The agent a new session starts on when nobody chose one: the engine's to say (`agents.starting`), in each project and
 * in one without an agent of its own, never worked out here. It decides it with the rule it creates the session with.
 */
import type { HeldListKind } from "@koe/state";
import { type AgentsStartingParams, type AgentsStartingResult, RpcMethods } from "@koecode/koewire";

/** What the engine said, and whether something that decides it changed since. */
export interface StartingAgents {
  readonly said: AgentsStartingResult;
  readonly stale?: boolean;
}

/** The engine's one answer: its key. */
export const STARTING_AGENTS = "engine";

/** {@link StartingAgents} as a held list, asked again after a change of the catalogue, the agent settings or a project. */
export const startingAgents: HeldListKind<typeof STARTING_AGENTS, AgentsStartingParams, AgentsStartingResult, StartingAgents> = {
  id: "sessions.startingAgents",
  method: RpcMethods.AgentsStarting,
  keyOf: () => STARTING_AGENTS,
  params: () => ({}),
  fromResult: (said) => ({ said }),
  reduce({ said }, { message: { type } }) {
    return type === "agents.changed" || type === "agents.settings_changed" || type === "project.upsert" ? { said, stale: true } : null;
  },
  stale: (list) => list.stale === true,
  reloading: ({ said }) => ({ said }),
};

/** An agent's id; null: none can run, and the engine refuses the session; undefined: the engine has not said it yet. */
export type StartingAgent = string | null | undefined;

/** The agent of a session in `project`. One the engine has not made yet runs the agent chosen for it, if any. */
export function startingAgentIn(starting: StartingAgents | undefined, project: { readonly id?: string; readonly agent?: string | undefined } = {}): StartingAgent {
  if (starting === undefined) return undefined;
  const { said } = starting;
  const known = said.projects.find((entry) => entry.projectId === project.id);
  return (known === undefined ? (project.agent ?? said.agent) : known.agent) ?? null;
}
