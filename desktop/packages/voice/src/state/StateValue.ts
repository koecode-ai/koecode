/**
 * A value that changes, read at any time and heard when it changes (Android's `StateFlow`, which the controllers expose
 * as `state` and `context`).
 *
 * The same shape as `@koe/koewire-client`'s `ReadonlyState`, written again here because the machines must not depend on
 * KoeWire, Tauri nor audio.
 */
export interface ReadonlyState<T> {
  readonly value: T;
  /** Hears every change from now on (not the current value); the function returned stops it. */
  subscribe(listener: (value: T) => void): () => void;
}

/** A {@link ReadonlyState} that its owner sets. Setting the same value (`Object.is`) tells nobody. */
export class StateValue<T> implements ReadonlyState<T> {
  private current: T;
  private readonly listeners = new Set<(value: T) => void>();

  constructor(initial: T) {
    this.current = initial;
  }

  get value(): T {
    return this.current;
  }

  set(value: T): void {
    if (Object.is(value, this.current)) return;
    this.current = value;
    for (const listener of [...this.listeners]) listener(value);
  }

  subscribe(listener: (value: T) => void): () => void {
    this.listeners.add(listener);
    return () => {
      this.listeners.delete(listener);
    };
  }
}
