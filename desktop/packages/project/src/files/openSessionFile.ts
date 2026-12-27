/*
 * The one way the app opens a file of a session in its Files tab: the engine's `editor.open_file` ({@link EditorCalls})
 * and the destination «a file in Files» (`OPEN_FILE_TARGET_ID`, the chat's «Abrir en Archivos») both land here.
 *
 * `path` is absolute, or relative to the session's folder. The engine reads it with `files.read` (it says whether it
 * exists and whether the session reaches it: its folder, and the files outside it that its agent opened); a folder is refused; the file opens in the session's
 * `FilesModel`, its range is revealed, and the window goes to the session's Files tab, shown as a click on the rail shows it.
 */
import type { AppContext, NotificationTarget, OpenFileTargetData } from "@koe/shell";
import { OPEN_FILE_TARGET_ID } from "@koe/shell";
import { type SessionRef, sessionRef } from "@koe/state";
import { RpcMethods, type RpcErrorCode } from "@koecode/koewire";
import { filesMemoryOf } from "./FilesMemory";
import { FilesModel, fileName, isWindowsPath } from "./FilesModel";
import { filesCalls } from "./filesCalls";

// The Mac's protocol texts (`MacDeviceActionError`), English, never on screen.
export const SESSION_NOT_FOUND = "session not found";
export const ENGINE_NOT_CONNECTED = "engine not connected";
export const FILES_UNAVAILABLE = "files not available on this engine";

/** `path` without `.`, `..` and repeated slashes; `..` never goes above the root. */
export function normalizePath(path: string): string {
  const parts: string[] = [];
  for (const part of path.split("/")) {
    if (part === "" || part === ".") continue;
    if (part === "..") parts.pop();
    else parts.push(part);
  }
  return `/${parts.join("/")}`;
}

/**
 * `path` as the Mac resolves it: absolute as it is, relative from `root`; normalized. On a Windows engine a file inside
 * `root` is named as the tree names it ({@link childPath}: the folder, then `/`), so that both open the same tab, and
 * one outside it keeps the path the engine gave.
 */
export function resolvePath(root: string, path: string): string {
  if (!isWindowsPath(root)) return normalizePath(path.startsWith("/") ? path : `${root}/${path}`);
  const folder = root.replace(/[\\/]+$/, "");
  const inside = path.slice(0, folder.length + 1).replaceAll("/", "\\").toLowerCase() === `${folder}\\`.replaceAll("/", "\\").toLowerCase();
  if (isWindowsPath(path) && !inside) return path;
  return folder + normalizePath((inside ? path.slice(folder.length) : path).replaceAll("\\", "/"));
}

/** The place to select in the file, from 1: a line (column 1 when not given), or a range. */
export interface OpenFileRange {
  readonly line: number;
  readonly column?: number | undefined;
  readonly endLine?: number | undefined;
  readonly endColumn?: number | undefined;
}

/** The file opened at its absolute path, or why not (the protocol's code and English text). */
export type OpenSessionFileResult =
  | { readonly kind: "opened"; readonly resolvedPath: string }
  | { readonly kind: "failed"; readonly code: RpcErrorCode; readonly message: string };

const failed = (code: RpcErrorCode, message: string): OpenSessionFileResult => ({ kind: "failed", code, message });

/** Opens `path` of session `ref` in its Files tab, selecting `range` when given. */
export async function openSessionFile(
  app: Pick<AppContext, "client" | "dispatcher" | "canCall" | "navigate">,
  ref: SessionRef,
  path: string,
  range?: OpenFileRange,
): Promise<OpenSessionFileResult> {
  const session = app.client.state.value.session(ref);
  if (session === undefined) return failed("not_found", SESSION_NOT_FOUND);
  const root = session.fullPath;
  const resolved = resolvePath(root, path);

  // The engine knows whether it is there and within the session's reach; the app reads no disk.
  const read = await app.dispatcher.request(ref, RpcMethods.FilesRead, { sessionId: ref.sessionId, path: resolved });
  switch (read.kind) {
    case "unavailable":
      return failed("unavailable", FILES_UNAVAILABLE);
    case "not_connected":
      return failed("unavailable", ENGINE_NOT_CONNECTED);
    case "failed": {
      const error = read.error.error;
      if (error?.code === "not_found") return failed("not_found", `file not found: ${resolved}`);
      if (error !== undefined) return failed(error.code, error.message);
      return failed("unavailable", read.error.message);
    }
    case "done":
      break;
  }
  if (read.value.kind === "directory") return failed("invalid_params", `path is a directory: ${resolved}`);
  // The engine reads a path that is not there as `unreadable`: its folder's list tells (a file that is there but
  // cannot be read opens, with the Mac's text for it).
  if (read.value.kind === "unreadable" && !(await listed(app, ref, resolved))) return failed("not_found", `file not found: ${resolved}`);

  const model = filesMemoryOf(app.client).model(ref, root, () => new FilesModel(root, filesCalls(app, ref)));
  await model.open(resolved, { read: read.value });
  if (range !== undefined) {
    model.reveal(resolved, { line: range.line, column: range.column ?? 1, endLine: range.endLine, endColumn: range.endColumn });
  }
  app.navigate({ kind: "session", ref, tab: "files" });
  return { kind: "opened", resolvedPath: resolved };
}

/** Whether `path` is in its folder's `files.list`. */
async function listed(app: Pick<AppContext, "dispatcher">, ref: SessionRef, path: string): Promise<boolean> {
  const folder = path.slice(0, path.lastIndexOf("/")) || "/";
  const list = await app.dispatcher.request(ref, RpcMethods.FilesList, { sessionId: ref.sessionId, path: folder });
  return list.kind === "done" && list.value.entries.some((entry) => entry.name === fileName(path));
}

function isTargetData(data: unknown): data is OpenFileTargetData {
  if (typeof data !== "object" || data === null) return false;
  const fields = data as Record<string, unknown>;
  const line = fields["line"];
  return (
    typeof fields["engineId"] === "string" &&
    typeof fields["sessionId"] === "string" &&
    typeof fields["path"] === "string" &&
    fields["path"] !== "" &&
    (line === undefined || (typeof line === "number" && Number.isInteger(line) && line > 0))
  );
}

/**
 * The destination «a file in Files»: {@link openSessionFile} on its session, path and line. False when the data is not
 * one or the session is gone; a file the engine refuses then opens nothing, as `editor.open_file` answers it.
 */
export const openFileTarget: NotificationTarget = {
  id: OPEN_FILE_TARGET_ID,
  open(data, app) {
    if (!openFileTarget.exists?.(data, app)) return false;
    const { engineId, sessionId, path, line } = data as OpenFileTargetData;
    void openSessionFile(app, sessionRef(engineId, sessionId), path, line === undefined ? undefined : { line });
    return true;
  },
  exists(data, app) {
    return isTargetData(data) && app.client.state.value.session(sessionRef(data.engineId, data.sessionId)) !== undefined;
  },
};
