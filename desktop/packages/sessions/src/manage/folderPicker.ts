/*
 * The system's folder picker, as the new-session form uses it: only for a folder of this computer (the own
 * engine's); a remote engine's folder is written by hand. With it, this computer's home folder, which «¿Confías en
 * esta carpeta?» writes as `~`. The real ones are the core's (`@koe/platform`); a test gives its own with
 * `setFolderPicker`.
 */
import { homeFolder, pickFolder } from "@koe/platform";
import type { ClientStore } from "@koe/state";

export interface FolderPicker {
  /** The absolute path of the folder chosen, or null when the person cancelled. */
  pick(options: { readonly title: string; readonly start?: string }): Promise<string | null>;
  /** This computer's home folder, or null when it is not known (a double without one: the path shown whole). */
  home?(): Promise<string | null>;
}

/** The system's picker, through the core. */
export const SYSTEM_FOLDER_PICKER: FolderPicker = { pick: (options) => pickFolder(options), home: () => homeFolder() };

const byClient = new WeakMap<ClientStore, FolderPicker>();

/** The folder picker of the app whose state is `client`: the system's, unless a test gave another. */
export function folderPickerOf(client: ClientStore): FolderPicker {
  return byClient.get(client) ?? SYSTEM_FOLDER_PICKER;
}

/** Gives the app whose state is `client` another folder picker (the tests' double). */
export function setFolderPicker(client: ClientStore, picker: FolderPicker): void {
  byClient.set(client, picker);
}
