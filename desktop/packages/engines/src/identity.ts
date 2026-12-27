/*
 * Where the client identity lives (the crate koe-engines): the system's secret store, or a fallback file when the
 * system has none, and whether the store lets it be read. The identity itself never reaches the page.
 */
import { invoke, isTauri } from "@tauri-apps/api/core";

/** The plugin of this package's crate. */
export const ENGINES_PLUGIN = "koe-engines";

export type IdentityStorage = "keyring" | "file";
/**
 * `none`: there is none yet (made on the first pairing); `unreadable`: the store refuses, remote engines wait; `lost`: the
 * store no longer has it, and they wait until it is back or the user asks for another ({@link replaceLostIdentity}).
 */
export type IdentityState = "ready" | "none" | "unreadable" | "lost";

export interface IdentityStatus {
  readonly storage: IdentityStorage;
  readonly state: IdentityState;
}

/** The text key of the warning the engines' list shows for a status, or null when there is nothing to say. */
export function identityWarning(status: IdentityStatus | null): "engines_identity_in_file" | "engines_identity_unreadable" | "engines_identity_lost" | null {
  if (status === null) return null;
  if (status.state === "lost") return "engines_identity_lost";
  if (status.state === "unreadable") return "engines_identity_unreadable";
  if (status.storage === "file") return "engines_identity_in_file";
  return null;
}

/** How the package reaches its crate; tests give a double. */
export type EnginesIpc = <T>(command: string, args?: Record<string, unknown>) => Promise<T>;

export const tauriEnginesIpc: EnginesIpc = (command, args) => invoke(`plugin:${ENGINES_PLUGIN}|${command}`, args);

/**
 * The identity's status, read again on each call (the user's «try again» after unlocking the store). Outside Tauri
 * (`npm run dev:web`) there is no core and so no status: null.
 */
export async function identityStatus(ipc: EnginesIpc = tauriEnginesIpc): Promise<IdentityStatus | null> {
  if (ipc === tauriEnginesIpc && !isTauri()) return null;
  return ipc<IdentityStatus>("identity_status");
}

/** Makes another identity in place of a lost one: the engines paired with that one are paired again. */
export async function replaceLostIdentity(ipc: EnginesIpc = tauriEnginesIpc): Promise<void> {
  await ipc<null>("replace_lost_identity");
}
