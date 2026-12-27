/*
 * The pause action in Koe's menu and the agent picker in Defaults.
 */
import type { TextKey } from "@koe/shell";
import type { CallError } from "@koe/koewire-client";
import type { ActionResult } from "@koe/state";
import type { DecisionPauseParams, KoeAgentState } from "@koecode/koewire";

/** «Pausar a Koe» on (`paused`) or off: one `decision.pause`; the app shows what the engine's `decision.paused` says. */
export function pauseChange(paused: boolean): DecisionPauseParams {
  return { paused };
}

/** The text key of an agent's state that keeps it from running Koe; null when it can, raw when this app does not know it. */
export function koeAgentStateText(state: KoeAgentState | undefined): TextKey | null {
  switch (state) {
    case undefined:
    case "available":
      return null;
    case "not_installed":
      return "agent_state_not_installed";
    case "signed_out":
      return "agent_state_signed_out";
    default:
      return "koe_agent_state_not_eligible";
  }
}

// ------------------------------------------------------------------------------------------- errors

/** The engine said this connection may not do it (`unauthorized`): told apart from the rest. */
export function isUnauthorized(result: ActionResult<unknown>): boolean {
  return result.kind === "failed" && isRemoteCode(result.error, "unauthorized");
}

function isRemoteCode(error: CallError, code: string): boolean {
  return error.kind === "remote" && error.code === code;
}
