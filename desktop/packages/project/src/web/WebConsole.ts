import type { ConsoleLogEntry } from "@koecode/koewire";

/** A message the page wrote to its console, or an uncaught error (the wire's `ConsoleLogEntry`). */
export type ConsoleEntry = ConsoleLogEntry;

/** What `webview.console_logs` filters by. */
export interface ConsoleReadOptions {
  /** Only this level (any when absent). */
  readonly level?: string | null;
  /** Only messages where this regular expression matches somewhere (one that does not compile is ignored). */
  readonly pattern?: string | null;
  /** The newest this many (200 when absent). */
  readonly limit?: number;
  /** Empty the buffer after reading. */
  readonly clear?: boolean;
}

/** A [pattern][WebConsole.read] that did not end in time. */
export class PatternTooSlow extends Error {
  override name = "PatternTooSlow";

  constructor() {
    super("pattern too slow");
  }
}

/**
 * Runs a regular expression over the messages, away from the thread that reads, for at most `timeoutMs`: whether it
 * matches each one, or [PatternTooSlow] (the work stopped).
 */
export interface PatternMatcher {
  match(pattern: string, messages: readonly string[], timeoutMs: number): Promise<boolean[]>;
}

/** The part of a worker the matcher uses: a browser `Worker`, or Node's in the tests. */
export interface PatternWorker {
  postMessage(data: unknown): void;
  onmessage: ((data: unknown) => void) | null;
  onerror: ((error: unknown) => void) | null;
  terminate(): void;
}

/**
 * The worker's code: tests the pattern on each message. The same source runs in a browser worker and in a Node
 * worker (`eval`), so the tests run what the app runs.
 */
export const PATTERN_WORKER_SOURCE = `
var handle = function (data) {
  var regex = new RegExp(data.pattern);
  return data.messages.map(function (message) { return regex.test(message); });
};
if (typeof require === "function") {
  var port = require("node:worker_threads").parentPort;
  port.on("message", function (data) { port.postMessage(handle(data)); });
} else {
  self.onmessage = function (event) { self.postMessage(handle(event.data)); };
}
`;

/** A browser worker running [PATTERN_WORKER_SOURCE]. */
export function browserPatternWorker(source: string): PatternWorker {
  const url = URL.createObjectURL(new Blob([source], { type: "text/javascript" }));
  const worker = new Worker(url);
  const adapter: PatternWorker = {
    postMessage: (data) => worker.postMessage(data),
    onmessage: null,
    onerror: null,
    terminate: () => {
      worker.terminate();
      URL.revokeObjectURL(url);
    },
  };
  worker.onmessage = (event) => adapter.onmessage?.(event.data);
  worker.onerror = (event) => adapter.onerror?.(event);
  return adapter;
}

/**
 * A matcher that runs each pattern in a fresh worker and stops it when time is up: a JavaScript regular expression
 * cannot be interrupted, so one that backtracks without end (`(.*a){20}$`) would block the window otherwise.
 */
export function workerPatternMatcher(newWorker: (source: string) => PatternWorker = browserPatternWorker): PatternMatcher {
  return {
    match: (pattern, messages, timeoutMs) =>
      new Promise<boolean[]>((resolve, reject) => {
        const worker = newWorker(PATTERN_WORKER_SOURCE);
        const done = (finish: () => void) => {
          clearTimeout(timer);
          worker.onmessage = null;
          worker.onerror = null;
          worker.terminate();
          finish();
        };
        const timer = setTimeout(() => done(() => reject(new PatternTooSlow())), timeoutMs);
        worker.onmessage = (result) => done(() => resolve(result as boolean[]));
        worker.onerror = (error) => done(() => reject(error instanceof Error ? error : new Error(String(error))));
        worker.postMessage({ pattern, messages: [...messages] });
      }),
  };
}

/** Where there is no worker (a test without one): the pattern runs here, with no time limit. */
export const inlinePatternMatcher: PatternMatcher = {
  match: (pattern, messages) => {
    const regex = new RegExp(pattern);
    return Promise.resolve(messages.map((message) => regex.test(message)));
  },
};

function defaultMatcher(): PatternMatcher {
  return typeof Worker === "function" && typeof URL.createObjectURL === "function" ? workerPatternMatcher() : inlinePatternMatcher;
}

/**
 * The console of one session's web view, translated from Android's `WebConsole`: the newest [capacity]
 * entries, oldest first, as the iPhone's buffer, each message cut at [MAX_MESSAGE_CHARS] (a page logging its whole
 * state on each render would fill memory).
 *
 * Unlike Android, reading is asynchronous: the pattern runs in a worker, so a slow one gives up without blocking the
 * window. `clear` empties what was read (all of it, any level, as the iPhone's), not what arrives while the pattern
 * runs.
 */
export class WebConsole {
  /** The iPhone's cap, so a noisy page does not grow it without end. */
  static readonly MAX_ENTRIES = 1000;
  /** `webview.console_logs` without `limit`. */
  static readonly DEFAULT_LIMIT = 200;
  /** The longest message kept (the iPhone keeps any): 200 of them still fit a frame. */
  static readonly MAX_MESSAGE_CHARS = 8_192;
  /** How long a pattern may take over the whole buffer. */
  static readonly PATTERN_TIME_MS = 500;

  private entries: ConsoleEntry[] = [];
  private readonly capacity: number;
  private readonly matcher: PatternMatcher;

  constructor(capacity: number = WebConsole.MAX_ENTRIES, matcher: PatternMatcher = defaultMatcher()) {
    if (!(capacity > 0)) throw new RangeError(`capacity must be positive: ${capacity}`);
    this.capacity = capacity;
    this.matcher = matcher;
  }

  add(entry: ConsoleEntry): void {
    const kept =
      entry.message.length > WebConsole.MAX_MESSAGE_CHARS
        ? { ...entry, message: `${entry.message.slice(0, WebConsole.MAX_MESSAGE_CHARS)}…` }
        : { ...entry };
    if (this.entries.length >= this.capacity) this.entries.splice(0, this.entries.length - this.capacity + 1);
    this.entries.push(kept);
  }

  /**
   * The entries of `level` (any when absent) whose message matches `pattern` somewhere (a regular expression; one
   * that does not compile is ignored, as the iPhone's), the newest `limit` of them, oldest first; then, if `clear`,
   * the buffer is emptied of what was read.
   *
   * A `pattern` that takes longer than [PATTERN_TIME_MS] over the buffer rejects with [PatternTooSlow], the buffer
   * left as it was.
   */
  async read(options: ConsoleReadOptions = {}): Promise<ConsoleEntry[]> {
    const { level = null, pattern = null, limit = WebConsole.DEFAULT_LIMIT, clear = false } = options;
    const taken = [...this.entries];
    let matching = level == null ? taken : taken.filter((entry) => entry.level === level);
    if (pattern != null && compiles(pattern)) {
      const matches = await this.matcher.match(
        pattern,
        matching.map((entry) => entry.message),
        WebConsole.PATTERN_TIME_MS,
      );
      matching = matching.filter((_, index) => matches[index] === true);
    }
    if (clear) {
      const read = new Set(taken);
      this.entries = this.entries.filter((entry) => !read.has(entry));
    }
    const count = Number.isFinite(limit) ? Math.max(0, Math.floor(limit)) : WebConsole.DEFAULT_LIMIT;
    return count === 0 ? [] : matching.slice(-count).map((entry) => ({ ...entry }));
  }

  get size(): number {
    return this.entries.length;
  }
}

function compiles(pattern: string): boolean {
  try {
    new RegExp(pattern);
    return true;
  } catch {
    return false;
  }
}
