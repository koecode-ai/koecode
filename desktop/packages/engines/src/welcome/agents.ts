/*
 * What the welcome's «Tus agentes» says, from what the own engine answers over KoeWire: its agent catalogue
 * (`agents.list`: every agent it can run, installed or not, with the page that tells how to install each) and its
 * agent settings (`agents.settings`: the default agent of new sessions, which the engine fixes by itself). The app
 * keeps no list of agents and never picks a default: a new agent of the engine shows up here by itself.
 */
import type { CatalogAgent, Text } from "@koecode/koewire";

/** Where each welcome step goes, between the welcome's first and last pages. The voice test's order is left free. */
export const WELCOME_STEP_ORDER = Object.freeze({
  agents: 100,
  /** Not registered here: the voice feature's «Probar la voz» (and its microphone permission) goes in this place. */
  voiceTest: 200,
  linkPhone: 300,
});

/** An agent as the step shows it. */
export interface WelcomeAgent {
  /** Its catalogue id: its icon's too. */
  readonly id: string;
  /** The product's name, never translated. */
  readonly name: string;
  /** Its CLI is found where the engine runs. */
  readonly installed: boolean;
  /** Why the engine cannot run it though it is installed (its CLI is too old); none for any other. */
  readonly blocked?: Text;
  /** The version of its CLI; none when the engine gives none. */
  readonly version?: string;
  /** The official page that tells how to install it (`install_url`); none for an agent the user added. */
  readonly installUrl?: string;
}

/** A catalogue entry as the step shows it. */
export function welcomeAgent(agent: CatalogAgent): WelcomeAgent {
  const { id, name, installed, unavailable, version, installUrl } = agent;
  return { id, name, installed, ...(installed && unavailable !== undefined ? { blocked: unavailable } : {}), ...(version === undefined ? {} : { version }), ...(installUrl === undefined ? {} : { installUrl }) };
}

/** Installed, and the engine can run it. */
export function isReady(agent: WelcomeAgent): boolean {
  return agent.installed && agent.blocked === undefined;
}

/**
 * What the step shows once the catalogue is in:
 * - `found`: the installed agents the engine can run, in the catalogue's order, with the default agent of new sessions among them;
 * - `none`: none it can run, so the agent to install first (the engine's default agent of new sessions, Claude
 *   Code, with which everything works, Koe included) stands out with its «Instalar».
 *
 * `others` are the rest, in the catalogue's order, behind «Ver otros agentes».
 */
export type AgentsView =
  | { readonly kind: "found"; readonly installed: readonly WelcomeAgent[]; readonly defaultId: string | undefined; readonly others: readonly WelcomeAgent[] }
  | { readonly kind: "none"; readonly featured: readonly WelcomeAgent[]; readonly others: readonly WelcomeAgent[] };

/**
 * The view of `agents` (the catalogue, in its order) with the engine's default agent of new sessions `sessionAgent`
 * (undefined while its settings are not known). The default is marked only while it can run; with none that
 * can, show the four featured agents first.
 */
export function agentsView(agents: readonly WelcomeAgent[], sessionAgent: string | undefined): AgentsView {
  const installed = agents.filter(isReady);
  if (installed.length > 0) {
    const defaultId = installed.some((agent) => agent.id === sessionAgent) ? sessionAgent : undefined;
    return { kind: "found", installed, defaultId, others: agents.filter((agent) => !isReady(agent)) };
  }
  const featured = ["claude_code", "codex", "opencode", "copilot"].flatMap((id) => agents.filter((agent) => agent.id === id));
  return { kind: "none", featured, others: agents.filter((agent) => !featured.includes(agent)) };
}
