/*
 * The engine's `editor.*` calls to this computer, as the Mac answers them (`MacDeviceActions`,
 * `MacEngineDeviceSinks`), over KoeWire instead of the disk:
 *
 * - `editor.open_file {session_id, path, line?, column?, end_line?, end_column?}`: `path` absolute, or relative to the
 *   session's folder. The app reads it with `files.read` (the engine says whether it exists and whether the session
 *   reaches it: `not_found`, `invalid_params` with its text), refuses a folder, opens it in the session's
 *   Files tab (shown as a click on the rail shows it) and selects the range → `{resolved_path}`. The opening is
 *   {@link openSessionFile}'s, the same the chat's «Abrir en Archivos» uses.
 * - `editor.state {session_id}`: what the session's Files tab on screen shows → `{open, path, relative_path, language,
 *   cursor, selection}`; `{open: false}` with no file open or the tab not on screen. Before Monaco is ready, only the
 *   file (the Mac's).
 *
 * The handlers are one value for every app: {@link EditorCalls.bind} gives them the app when it starts, and until
 * then they answer `unavailable`.
 */
import type { DeviceAnswer, DeviceCall, DeviceMethodHandler } from "@koe/koewire-client";
import { type AppContext, AppDeviceMethods } from "@koe/shell";
import { failure, positive, result, sessionOf, text } from "../common/deviceAnswers";
import { editorViewsOf } from "./EditorViews";
import { fileName } from "./FilesModel";
import { normalizePath, openSessionFile } from "./openSessionFile";

// The Mac's protocol texts (`MacDeviceActionError`), English, never on screen.
export const MISSING_SESSION = "missing session_id";
export const MISSING_PATH = "missing path";

/** `path` relative to `root`; its name when it is outside (the Mac's). */
export function relativePath(root: string, path: string): string {
  const base = normalizePath(root);
  const prefix = base === "/" ? "/" : `${base}/`;
  return path.startsWith(prefix) ? path.slice(prefix.length) : fileName(path);
}

export class EditorCalls {
  private readonly device = new AppDeviceMethods();

  /** The handlers, for `Feature.deviceMethods`. */
  readonly handlers: readonly DeviceMethodHandler[] = [
    this.device.handler("editor.open_file", (app, call) => this.openFile(app, call)),
    this.device.handler("editor.state", (app, call) => this.state(app, call)),
  ];

  /** {@link AppDeviceMethods.bind}. */
  bind(app: AppContext): () => void {
    return this.device.bind(app);
  }

  private async openFile(app: AppContext, call: DeviceCall): Promise<DeviceAnswer> {
    const ref = sessionOf(call);
    if (ref === undefined) return failure("invalid_params", MISSING_SESSION);
    const path = text(call.params, "path");
    if (path === undefined) return failure("invalid_params", MISSING_PATH);
    const line = positive(call.params, "line");
    const range =
      line === undefined
        ? undefined
        : { line, column: positive(call.params, "column"), endLine: positive(call.params, "end_line"), endColumn: positive(call.params, "end_column") };
    const opened = await openSessionFile(app, ref, path, range);
    return opened.kind === "opened" ? result({ resolved_path: opened.resolvedPath }) : failure(opened.code, opened.message);
  }

  private async state(app: AppContext, call: DeviceCall): Promise<DeviceAnswer> {
    const ref = sessionOf(call);
    if (ref === undefined) return failure("invalid_params", MISSING_SESSION);
    const view = editorViewsOf(app.client).view(ref);
    const shown = await view?.shown();
    if (view === undefined || shown === undefined) return result({ open: false });
    const base = { open: true, path: shown.path, relative_path: relativePath(view.root, shown.path) };
    const state = shown.state;
    if (state === undefined) return result({ ...base, language: shown.language });
    const start = { line: state.selectionStartLine, column: state.selectionStartColumn };
    const end = { line: state.selectionEndLine, column: state.selectionEndColumn };
    return result({
      ...base,
      language: state.language,
      cursor: { line: state.line, column: state.column },
      selection: { start, end, is_empty: start.line === end.line && start.column === end.column, text: state.selectedText },
    });
  }
}
