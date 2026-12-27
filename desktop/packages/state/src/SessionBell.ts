/*
 * The bell of the sidebar's rows, one rule for every row: a session has it while it is itself stopped waiting for the
 * user, or while its agent finished unseen; a project and a folded engine, while any of their sessions has it. What
 * Koe asks and a stopped plan are in «Lo que te espera» alone, also when they name a session.
 */
import { type ReadonlyState, StateValue } from "@koe/koewire-client";
import type { AlertReason, Session } from "@koecode/koewire";
import type { ClientState } from "./ClientState";
import { type SessionRef, refKey } from "./SessionRef";
import { waitingItems } from "./WaitingList";

/** Why a row has the bell; `waiting` wins. */
export type SessionBellReason =
  /** The session is stopped waiting for the user. */
  | "waiting"
  /** Its agent finished and the user has not opened it since. */
  | "finished";

/** The reasons of an engine's alert that are a session's own wait. */
const STOPPED: ReadonlySet<AlertReason> = new Set<AlertReason>(["permission", "question", "blocked"]);

/** The bell of the row that stands for `sessions` (one, a project's or a folded engine's); null without it. */
export function sessionBell(state: ClientState, finished: ReadonlySet<string>, sessions: readonly SessionRef[]): SessionBellReason | null {
  const keys = new Set(sessions.map(refKey));
  const waits = waitingItems(state).some(
    ({ engineId, alert }) => STOPPED.has(alert.reason) && alert.sessionId !== undefined && keys.has(refKey({ engineId, sessionId: alert.sessionId })),
  );
  if (waits) return "waiting";
  return [...keys].some((key) => finished.has(key)) ? "finished" : null;
}

/** The agent does something or waits for an answer: what ends when it finishes (the Mac's `EngineSessionTranslator`). */
function isBusy(session: Session): boolean {
  return session.status === "running" && session.activity !== "idle";
}

/**
 * The sessions (`refKey`) whose agent finished while the user was looking at another one, until they are opened. The
 * engine has no such state, so each app keeps its own from the change it sees; it starts empty.
 */
export class UnseenFinishes {
  private readonly keys = new StateValue<ReadonlySet<string>>(new Set());
  private last: ClientState;
  private readonly selected: ReadonlyState<{ readonly selected: SessionRef | null }>;

  constructor(client: ReadonlyState<ClientState>, selected: ReadonlyState<{ readonly selected: SessionRef | null }>) {
    this.last = client.value;
    this.selected = selected;
    client.subscribe((state) => this.follow(state));
    selected.subscribe(() => this.follow(client.value));
  }

  get state(): ReadonlyState<ReadonlySet<string>> {
    return this.keys;
  }

  private follow(state: ClientState): void {
    const before = this.keys.value;
    const { selected } = this.selected.value;
    const seen = selected === null ? null : refKey(selected);
    const after = new Set<string>();
    for (const { engineId, state: engine } of state.engines) {
      const old = this.last.engine(engineId)?.state.sessions;
      for (const session of engine.sessions.values()) {
        const key = refKey({ engineId, sessionId: session.id });
        if (key === seen) continue;
        const was = old?.get(session.id);
        if (before.has(key) || (was !== undefined && isBusy(was) && !isBusy(session))) after.add(key);
      }
    }
    this.last = state;
    if (after.size !== before.size || [...after].some((key) => !before.has(key))) this.keys.set(after);
  }
}
