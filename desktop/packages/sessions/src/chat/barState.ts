/*
 * What the chat bar reads of the rest of the window, kept per app (per dispatcher) as sets of sessions that the
 * views and voice add themselves to while they hold: the chats a panel shows (the bar's field takes the focus for
 * them), the agent terminals a panel shows (the bar has no field for them), the sessions whose bar voice mode holds (the bar shows voice's controls) and the sessions whose bar has voice's
 * wave at its right.
 */
import { type ClientDispatcher, type SessionRef, refKey } from "@koe/state";
import { useCallback, useSyncExternalStore } from "react";

/** A set of sessions, each held by a count of holders, that tells its listeners when it changes. */
export class HeldSessions<T = void> {
  private readonly held = new Map<string, { readonly ref: SessionRef; count: number; value: T }>();
  private readonly listeners = new Set<() => void>();

  /** `ref` is held; the function returned lets it go (once). */
  hold(ref: SessionRef, value: T): () => void {
    const key = refKey(ref);
    const entry = this.held.get(key);
    if (entry === undefined) this.held.set(key, { ref, count: 1, value });
    else entry.count++;
    this.changed();
    let done = false;
    return () => {
      if (done) return;
      done = true;
      const held = this.held.get(key);
      if (held === undefined) return;
      if (--held.count === 0) this.held.delete(key);
      this.changed();
    };
  }

  /** All holders of a session share its value, such as the active voice mode's prompt settings. */
  value(ref: SessionRef): T | undefined {
    return this.held.get(refKey(ref))?.value;
  }

  has(ref: SessionRef): boolean {
    return this.held.has(refKey(ref));
  }

  /** The sessions held now, each once. */
  get refs(): SessionRef[] {
    return [...this.held.values()].map((entry) => entry.ref);
  }

  subscribe(listener: () => void): () => void {
    this.listeners.add(listener);
    return () => this.listeners.delete(listener);
  }

  private changed(): void {
    for (const listener of [...this.listeners]) listener();
  }
}

/** One `T` per app, made by `make` the first time its dispatcher asks, kept while the app runs. */
export function perDispatcher<T>(make: () => T): (dispatcher: ClientDispatcher) => T {
  const values = new WeakMap<ClientDispatcher, T>();
  return (dispatcher) => {
    let value = values.get(dispatcher);
    if (value === undefined) {
      value = make();
      values.set(dispatcher, value);
    }
    return value;
  };
}

/** The sessions whose chat a panel shows now: their bar's field may take the focus. */
export const shownChats = perDispatcher(() => new HeldSessions());

/** The sessions whose agent's terminal a panel shows now: their bar has no field, since the terminal has its own input. */
export const shownAgentTerminals = perDispatcher(() => new HeldSessions());

/** The sessions whose bar voice mode holds (voice on and past its start in them): their bar is voice's row. */
type VoicePrompt = () => { language: string; sent: () => void };
export const barVoice = perDispatcher(() => new HeldSessions<VoicePrompt>());

/** The sessions whose bar has voice's wave now: without it, the field's send stays, disabled. */
export const barWave = perDispatcher(() => new HeldSessions());

/** Whether `set` has `ref` now, painting again when that changes. */
export function useHeld<T>(set: HeldSessions<T>, ref: SessionRef): boolean {
  const subscribe = useCallback((listener: () => void) => set.subscribe(listener), [set]);
  return useSyncExternalStore(subscribe, () => set.has(ref));
}
