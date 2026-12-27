import type { EngineId } from "@koe/koewire-client";

/**
 * A session is always named together with its engine: several engines are connected at once.
 * `engineId` is `own` for the engine of this computer, or a remote engine's `engine_id`.
 */
export interface SessionRef {
  readonly engineId: EngineId;
  readonly sessionId: string;
}

export function sessionRef(engineId: EngineId, sessionId: string): SessionRef {
  return { engineId, sessionId };
}

/** `engineId/sessionId`: a ref as the key of a map, a React key or a stored selection. */
export function refKey(ref: SessionRef): string {
  return `${ref.engineId}/${ref.sessionId}`;
}

/** The ref a {@link refKey} names (a session id has no `/`); null when it is not one. */
export function parseRefKey(key: string): SessionRef | null {
  const at = key.lastIndexOf("/");
  if (at <= 0 || at === key.length - 1) return null;
  return { engineId: key.slice(0, at), sessionId: key.slice(at + 1) };
}

/** The same session of the same engine. */
export function sameRef(a: SessionRef | null | undefined, b: SessionRef | null | undefined): boolean {
  if (a == null || b == null) return a == null && b == null;
  return a.engineId === b.engineId && a.sessionId === b.sessionId;
}
