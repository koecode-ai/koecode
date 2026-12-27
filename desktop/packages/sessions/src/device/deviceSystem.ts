/*
 * What the engine's device calls do on this computer: the system's clipboard and its browser, through the core
 * (`@koe/platform`); and a project's folder in the file manager, from the project's menu. A test gives its own with `setDeviceSystem`.
 */
import { PlatformError, copyText, openFolder, openUrl } from "@koe/platform";
import type { ClientStore } from "@koe/state";

/** Why the system did not do it: what was given is not what it takes (`invalid`), or it cannot (`unavailable`). */
export type DeviceFailure = "invalid" | "unavailable";

export interface DeviceSystem {
  /** Puts `text` in the system's clipboard. Rejects with a {@link DeviceFailure}'s {@link PlatformError}. */
  copy(text: string): Promise<void>;
  /** Opens a web page (`http`/`https`) in the system's browser. Rejects as {@link copy}. */
  open(url: string): Promise<void>;
  /** Opens a folder of this computer (absolute, existing) in the system's file manager. Rejects as {@link copy}. */
  openFolder(path: string): Promise<void>;
}

/** The system's, through the core's `copy_text`, `open_url` and `open_folder`. */
export const SYSTEM_DEVICE: DeviceSystem = { copy: (text) => copyText(text), open: (url) => openUrl(url), openFolder: (path) => openFolder(path) };

/** How the system failed: `invalid` when it refused what it was given, `unavailable` otherwise. */
export function deviceFailure(error: unknown): DeviceFailure {
  return error instanceof PlatformError && error.kind === "invalid" ? "invalid" : "unavailable";
}

const byClient = new WeakMap<ClientStore, DeviceSystem>();

/** The device system of the app whose state is `client`: the system's, unless a test gave another. */
export function deviceSystemOf(client: ClientStore): DeviceSystem {
  return byClient.get(client) ?? SYSTEM_DEVICE;
}

/** Gives the app whose state is `client` another device system (the tests' double). */
export function setDeviceSystem(client: ClientStore, system: DeviceSystem): void {
  byClient.set(client, system);
}
