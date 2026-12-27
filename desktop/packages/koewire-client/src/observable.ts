/** A value that changes, read at any time and heard when it changes (Android's `StateFlow`). */
export interface ReadonlyState<T> {
  readonly value: T;
  /** Hears every change from now on (not the current value); the function returned stops it. */
  subscribe(listener: (value: T) => void): () => void;
  /** The current value if `predicate` holds for it, or else the first one for which it does. */
  first(predicate: (value: T) => boolean): Promise<T>;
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
    return () => this.listeners.delete(listener);
  }

  first(predicate: (value: T) => boolean): Promise<T> {
    if (predicate(this.current)) return Promise.resolve(this.current);
    return new Promise((resolve) => {
      const stop = this.subscribe((value) => {
        if (!predicate(value)) return;
        stop();
        resolve(value);
      });
    });
  }
}

/** Things that happen, heard from the moment of subscribing (Android's `SharedFlow` without replay). */
export class Emitter<T> {
  private readonly listeners = new Set<(event: T) => void>();

  subscribe(listener: (event: T) => void): () => void {
    this.listeners.add(listener);
    return () => this.listeners.delete(listener);
  }

  emit(event: T): void {
    for (const listener of [...this.listeners]) listener(event);
  }
}

/**
 * A queue with one reader: what is pushed before it reads is kept, in order; once closed, the reader
 * gets what is left and then ends (Android's unlimited `Channel` read as a `Flow`).
 */
export class EventQueue<T> implements AsyncIterable<T> {
  private readonly items: T[] = [];
  private waiting: (() => void) | null = null;
  private closed = false;

  /** Whether {@link close} was called. */
  get isClosed(): boolean {
    return this.closed;
  }

  /** Adds `item`; false once closed (the reader will not see it). */
  push(item: T): boolean {
    if (this.closed) return false;
    this.items.push(item);
    this.wake();
    return true;
  }

  close(): void {
    if (this.closed) return;
    this.closed = true;
    this.wake();
  }

  /** The next item; undefined once closed and empty. */
  async next(): Promise<T | undefined> {
    for (;;) {
      if (this.items.length > 0) return this.items.shift();
      if (this.closed) return undefined;
      await new Promise<void>((resolve) => {
        this.waiting = resolve;
      });
    }
  }

  /** Everything until the queue closes. */
  async toList(): Promise<T[]> {
    const all: T[] = [];
    for await (const item of this) all.push(item);
    return all;
  }

  async *[Symbol.asyncIterator](): AsyncGenerator<T, void, void> {
    for (;;) {
      const item = await this.next();
      if (item === undefined) return;
      yield item;
    }
  }

  private wake(): void {
    const waiting = this.waiting;
    this.waiting = null;
    waiting?.();
  }
}

/** A promise settled from outside, at most once. A rejection nobody awaits is not an unhandled one. */
export class Deferred<T> {
  readonly promise: Promise<T>;
  private settle!: { resolve: (value: T) => void; reject: (error: unknown) => void };
  private done = false;

  constructor() {
    this.promise = new Promise<T>((resolve, reject) => {
      this.settle = { resolve, reject };
    });
    this.promise.catch(() => {});
  }

  get isCompleted(): boolean {
    return this.done;
  }

  resolve(value: T): boolean {
    if (this.done) return false;
    this.done = true;
    this.settle.resolve(value);
    return true;
  }

  reject(error: unknown): boolean {
    if (this.done) return false;
    this.done = true;
    this.settle.reject(error);
    return true;
  }
}
