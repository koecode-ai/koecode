import { BaseDirectory } from "@tauri-apps/api/path";
import { PlatformError, type PlatformIpc, command, tauriPlatformIpc } from "./ipc";

/** What the system's folder picker is opened with. */
export interface PickFolderOptions {
  /** The picker's title, already in the app's language. */
  readonly title?: string;
  /** The folder it opens at. */
  readonly start?: string;
}

/**
 * The system's folder picker over the window (the core's `pick_folder`, `tauri-plugin-dialog`): the absolute path
 * of the folder chosen, or null when the person cancelled. A folder of this computer: only the own engine's.
 */
export async function pickFolder(options: PickFolderOptions = {}, ipc: PlatformIpc = tauriPlatformIpc): Promise<string | null> {
  try {
    const chosen = await ipc.invoke<unknown>(command("pick_folder"), {
      ...(options.title === undefined ? {} : { title: options.title }),
      ...(options.start === undefined ? {} : { start: options.start }),
    });
    return typeof chosen === "string" && chosen !== "" ? chosen : null;
  } catch (e) {
    throw PlatformError.from(e);
  }
}

/**
 * This computer's home folder (Tauri's path plugin, `core:path:default`), to show its folders with `~`: null when the
 * core cannot say (the page opened without it).
 */
export async function homeFolder(ipc: PlatformIpc = tauriPlatformIpc): Promise<string | null> {
  try {
    const home = await ipc.invoke<unknown>("plugin:path|resolve_directory", { directory: BaseDirectory.Home });
    return typeof home === "string" && home !== "" ? home : null;
  } catch {
    return null;
  }
}

/**
 * `path` with `home` written `~`, as the engine writes a session's folder under the home and the Mac's
 * `tildeAbbreviatedPath` does: `~` for the home itself, `~/…` (or `~\…` on Windows) inside it, and the path as it is
 * outside it or without a home.
 */
export function abbreviateHome(path: string, home: string | null): string {
  const root = home?.replace(/[\\/]+$/, "") ?? "";
  if (root === "") return path;
  if (path === root) return "~";
  const separator = path.charAt(root.length);
  return path.startsWith(root) && (separator === "/" || separator === "\\") ? `~${path.slice(root.length)}` : path;
}
