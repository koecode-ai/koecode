/*
 * The chat's «Abrir en Archivos»: an edit's file, inside the session's folder, opened in the session's Files tab at its
 * line. The Files tab is the project feature's, which this package does not depend on: it goes through the registry of
 * targets (`OPEN_FILE_TARGET_ID`), which lands in the same code as the engine's `editor.open_file`. There is no other
 * way to open a file.
 */
import { type AppContext, OPEN_FILE_TARGET_ID, type OpenFileTargetData, useAppContext } from "@koe/shell";
import type { SessionRef } from "@koe/state";
import { useCallback } from "react";

/** Opens `path` (relative to the session's folder, as KoeWire gives it) of session `ref`, at `line` when given. */
export type OpenInFiles = (ref: SessionRef, path: string, line?: number) => boolean;

/** Opens the file through `app`'s navigation. False when nobody registered the destination or the session is gone. */
export function openInFiles(app: Pick<AppContext, "navigate">, ref: SessionRef, path: string, line?: number): boolean {
  const data: OpenFileTargetData = { engineId: ref.engineId, sessionId: ref.sessionId, path, ...(line === undefined ? {} : { line }) };
  return app.navigate({ kind: "target", targetId: OPEN_FILE_TARGET_ID, data });
}

/** {@link openInFiles} for a component: the thread's edit row calls it with its session, `path` and `line`. */
export function useOpenInFiles(): OpenInFiles {
  const app = useAppContext();
  return useCallback((ref, path, line) => openInFiles(app, ref, path, line), [app]);
}
