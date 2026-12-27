import { CallError, type ConnectionLogger, NO_LOGGER, type ProtocolSession, call } from "@koe/koewire-client";
import type { EngineStore } from "@koe/state";
import { type Frame, RpcMethods, type TerminalClosedReason, type TerminalSubscribeResult } from "@koecode/koewire";
import type { TerminalDriverFields, TerminalDriverInfo, TerminalFeed, TerminalFrame, TerminalKey } from "./TerminalFeed";
import { TerminalSlot, terminalDriverInfo, terminalKeyText } from "./TerminalFeed";

/** What a terminal may hold of output its screen has not painted before it is subscribed again (8 MiB, as Android). */
export const MAX_QUEUED_TERMINAL_BYTES = 8 * 1024 * 1024;

/** The most a `terminal.in` carries: a longer paste goes in pieces of this size, in order. */
export const MAX_INPUT_CHUNK_BYTES = 16 * 1024;

export interface TerminalRegistryOptions {
  /** Past this many bytes of output waiting for the screen, the terminal is emptied and subscribed again. */
  readonly maxQueuedBytes?: number;
  readonly logger?: ConnectionLogger;
  /** The engine says a terminal followed here is open on another device. */
  readonly onElsewhere?: (key: TerminalKey) => void;
}

export interface OpenTerminalOptions {
  /**
   * The user's gesture that brings the terminal to this device (the Terminal button, «Abrir aquí»): its first
   * subscription has `drive`, only on the session served now. A take dies with its connection: opened without
   * one, or answered on the next one, it takes nothing. Every other subscription (a view that appears, a
   * reconnection, the app started again) has no `drive` and says `resume`: the engine gives the terminal back while
   * it is still this device's.
   */
  readonly take?: boolean;
}

/**
 * The terminals an engine's screens follow (Android's `TerminalRegistry`): one entry per
 * {@link TerminalKey}, each with an unlimited queue of its frames (the store's events are live only, a
 * terminal's output cannot be lost).
 *
 * Everything that reaches a queue does it inside the store's queue (`EngineStore.exclusive`), the one its
 * events are applied in: so `terminal.subscribe` is called between two events, and the buffer it returns is
 * in the queue before any `terminal.out` read after it.
 *
 * - {@link open} registers the entry, then subscribes on the session served; each session that opens
 *   subscribes every entry again (`EngineStore.beforeEvents`: a `resubscribed` frame first, then the buffer
 *   the engine replays).
 * - Each `terminal.out/driver/closed` of the session an entry is subscribed on goes to it.
 * - A queue holding more than `maxQueuedBytes` of output the screen has not taken is emptied and subscribed
 *   again: the engine's buffer replaces what was waiting, nothing is dropped silently.
 * - `terminal.unsubscribe` goes inside the store's queue too, and only while no other feed follows the
 *   terminal: the engine's subscription is per connection, so a late one would cut a new feed's off.
 *
 * Where the terminal is open (`engine/docs/protocol.md` «Terminals: open on one device»): opening a feed with
 * `take` takes it, with `drive` on its first subscription on the session served then; nothing else does: every other
 * subscription is without `drive` and says `resume`, so the engine, which keeps where each terminal is open, gives it
 * back while it is still this device's, even before it lets the old connection go (the registry keeps no memory of
 * its own of where it was open); the
 * answer and each `terminal.driver` say where it is open (`TerminalDriverInfo.openOn`), the answer at once (the
 * engine sends no `terminal.driver` when nothing changed).
 */
export class TerminalRegistry {
  readonly engineId: string;
  private readonly store: EngineStore;
  private readonly logger: ConnectionLogger;
  readonly onElsewhere: ((key: TerminalKey) => void) | undefined;
  private readonly maxQueuedBytes: number;
  private readonly entries = new Map<string, Entry>();
  private readonly stops: (() => void)[];
  private ended = false;

  constructor(store: EngineStore, options: TerminalRegistryOptions = {}) {
    this.store = store;
    this.engineId = store.engineId;
    this.logger = options.logger ?? NO_LOGGER;
    this.onElsewhere = options.onElsewhere;
    this.maxQueuedBytes = options.maxQueuedBytes ?? MAX_QUEUED_TERMINAL_BYTES;
    this.stops = [
      store.beforeEvents((session) => this.resubscribe(session)),
      store.events.subscribe((event) => {
        if (event.kind !== "stream") return;
        const session = store.served;
        if (session !== null) this.deliver(session, event.frame);
      }),
    ];
  }

  /** Registers `key` and subscribes it on the session served (or the next one), `cols`×`rows`. */
  open(key: TerminalKey, cols: number, rows: number, options: OpenTerminalOptions = {}): TerminalFeed {
    const entry = new Entry(this, key, cols, rows, options.take === true ? this.store.served : null);
    const text = terminalKeyText(key);
    // A second screen on the same terminal takes it over: the first one's frames end.
    this.entries.get(text)?.end();
    this.entries.set(text, entry);
    // The registry is closed: nothing will subscribe it.
    if (this.ended) entry.end();
    else this.subscribeLater(entry);
    return entry;
  }

  /**
   * What the user typed in `key`, in pieces of {@link MAX_INPUT_CHUNK_BYTES} at most: also when no screen follows it
   * any more (a paste that ended after its view left). Nothing, and false, without connection or while the terminal is
   * open on another device: typing would take it.
   */
  type(key: TerminalKey, bytes: Uint8Array): boolean {
    const entry = this.entries.get(terminalKeyText(key));
    const session = entry?.session ?? this.store.served;
    if (session === null || this.isElsewhere(key, entry, session)) return false;
    for (let at = 0; at < bytes.length; at += MAX_INPUT_CHUNK_BYTES) {
      const data = bytes.subarray(at, at + MAX_INPUT_CHUNK_BYTES);
      if (entry !== undefined && entry.session !== null) entry.type(data);
      else void this.send(key, session, data);
    }
    return true;
  }

  /** Whether `key` is open on another device now: what is sent to it would take it from there. */
  isOpenElsewhere(key: TerminalKey): boolean {
    const entry = this.entries.get(terminalKeyText(key));
    const session = entry?.session ?? this.store.served;
    return session !== null && this.isElsewhere(key, entry, session);
  }

  /** As its feed last said, or without one its session (the agent's terminal). */
  private isElsewhere(key: TerminalKey, entry: Entry | undefined, session: ProtocolSession): boolean {
    if (entry?.driver !== undefined) return entry.driver.openOn.kind === "elsewhere";
    if (key.slot !== TerminalSlot.AGENT) return false;
    const openOn = this.store.state.value.sessions.get(key.sessionId)?.agentTerminalOpenOn;
    return openOn !== undefined && openOn !== session.host.terminalDevice;
  }

  /** `terminal.in` on `session`; a failure is only logged (a keystroke without connection is dropped). */
  async send(key: TerminalKey, session: ProtocolSession, data: Uint8Array): Promise<void> {
    try {
      await session.send({ message: { type: "terminal.in", sessionId: key.sessionId, slot: key.slot, data } });
    } catch (e) {
      if (!(e instanceof CallError)) throw e;
      this.logSendFailed(key, e);
    }
  }

  /** The engine left the registry (or the app closes): every feed's frames end, nothing is subscribed again. */
  endAll(): void {
    this.ended = true;
    for (const stop of this.stops) stop();
    for (const entry of [...this.entries.values()]) entry.end();
    this.entries.clear();
  }

  // --- Inside the store's queue ------------------------------------------------------------------

  /** A stream frame of `session`, to the terminal it belongs to (if one follows it there). */
  private deliver(session: ProtocolSession, frame: Frame): void {
    const m = frame.message;
    switch (m.type) {
      case "terminal.out":
        this.entryOn(session, m.sessionId, m.slot)?.output(m.data);
        return;
      case "terminal.driver":
        this.entryOn(session, m.sessionId, m.slot)?.driverChanged(session, m);
        return;
      case "terminal.closed":
        this.entryOn(session, m.sessionId, m.slot)?.closed(m.reason);
        return;
      default:
        return;
    }
  }

  /**
   * When `session` opens: every terminal open subscribes again, with its last size: a reconnection takes no
   * terminal, the engine gives back the ones still open on this device (`resume`).
   */
  private async resubscribe(session: ProtocolSession): Promise<void> {
    for (const entry of [...this.entries.values()]) await this.subscribe(entry, session);
  }

  private entryOn(session: ProtocolSession, sessionId: string, slot: string): Entry | undefined {
    const entry = this.entries.get(terminalKeyText({ sessionId, slot }));
    return entry !== undefined && entry.session === session ? entry : undefined;
  }

  /**
   * `terminal.subscribe` on `session`, then `resubscribed` (when it had been subscribed before) and the buffer.
   * A dropped connection leaves it to the next session; a refusal is a `failed` frame.
   */
  private async subscribe(entry: Entry, session: ProtocolSession): Promise<void> {
    if (!entry.wantsSubscription(session)) return;
    const [cols, rows] = entry.size;
    const { sessionId, slot } = entry.key;
    let result: TerminalSubscribeResult;
    try {
      result = await call(session, RpcMethods.TerminalSubscribe, { sessionId, slot, cols, rows, ...entry.takes(session) });
    } catch (e) {
      if (!(e instanceof CallError)) throw e;
      if (e.kind === "disconnected") return;
      this.logger("terminal_subscribe_failed", { engine_id: this.engineId, session_id: sessionId, slot, error: e.kind, message: e.message });
      entry.failed(e);
      return;
    }
    entry.subscribed(session, result);
  }

  // --- Outside the store's queue -----------------------------------------------------------------

  /** Subscribes `entry` on the session served, in the store's queue (the next session does it when none is). */
  subscribeLater(entry: Entry): void {
    void this.store
      .exclusive(async (session) => {
        if (session !== null) await this.subscribe(entry, session);
      })
      .catch((e: unknown) => this.logger("terminal_subscribe_failed", { engine_id: this.engineId, error: String(e) }));
  }

  /**
   * `terminal.unsubscribe` of `key` on `session`, in the store's queue, unless a feed follows `key` again by
   * then: its `terminal.subscribe` (before or after this) keeps the connection's subscription.
   */
  unsubscribe(key: TerminalKey, session: ProtocolSession): void {
    void this.store.exclusive(async () => {
      if (this.entries.has(terminalKeyText(key))) return;
      try {
        await call(session, RpcMethods.TerminalUnsubscribe, { sessionId: key.sessionId, slot: key.slot });
      } catch (e) {
        if (!(e instanceof CallError)) throw e;
        this.logSendFailed(key, e);
      }
    });
  }

  /** The entry of `key` left: it is no longer followed. */
  forget(text: string, entry: Entry): void {
    if (this.entries.get(text) === entry) this.entries.delete(text);
  }

  get cap(): number {
    return this.maxQueuedBytes;
  }

  log(event: string, fields: Readonly<Record<string, unknown>>): void {
    this.logger(event, { engine_id: this.engineId, ...fields });
  }

  logSendFailed(key: TerminalKey, e: CallError): void {
    this.log("terminal_send_failed", { session_id: key.sessionId, slot: key.slot, error: e.kind, message: e.message });
  }
}

/** The queue of one terminal's frames: unlimited, one reader, counting the output bytes not taken yet. */
class FrameQueue implements AsyncIterable<TerminalFrame> {
  private readonly items: TerminalFrame[] = [];
  private waiting: (() => void) | null = null;
  private done = false;
  private reading = false;
  /** Bytes of output in the queue the screen has not taken yet (the buffer's included). */
  queuedBytes = 0;

  push(frame: TerminalFrame): void {
    if (this.done) return;
    this.items.push(frame);
    this.wake();
  }

  /** Empties what waits (the screen fell behind): the engine's buffer replaces it. */
  clear(): void {
    this.items.length = 0;
    this.queuedBytes = 0;
  }

  close(): void {
    if (this.done) return;
    this.done = true;
    this.wake();
  }

  async *[Symbol.asyncIterator](): AsyncGenerator<TerminalFrame, void, void> {
    if (this.reading) throw new Error("a terminal's frames have one reader only");
    this.reading = true;
    for (;;) {
      const frame = this.items.shift();
      if (frame !== undefined) {
        if (frame.kind === "output") this.queuedBytes = Math.max(0, this.queuedBytes - frame.bytes.length);
        yield frame;
        continue;
      }
      if (this.done) return;
      await new Promise<void>((resolve) => {
        this.waiting = resolve;
      });
    }
  }

  private wake(): void {
    const waiting = this.waiting;
    this.waiting = null;
    waiting?.();
  }
}

type Op =
  | { readonly kind: "type"; readonly bytes: Uint8Array }
  | { readonly kind: "resize"; readonly cols: number; readonly rows: number }
  | { readonly kind: "drive"; readonly cols: number; readonly rows: number };

/** One terminal followed: its queue of frames, its size and what it sends. */
class Entry implements TerminalFeed {
  readonly key: TerminalKey;
  private readonly registry: TerminalRegistry;
  private readonly queue = new FrameQueue();

  /** The session it is subscribed on; null before and once closed. */
  session: ProtocolSession | null = null;

  /** The view's last size: the one it subscribes with. */
  size: readonly [number, number];

  /**
   * Past its cap, subscribing again on {@link session}: the output read meanwhile is in the buffer that comes,
   * so it is skipped. Keys still go, the engine's subscription is alive.
   */
  private catchingUp = false;
  private driving = false;
  private lastDriver: TerminalDriverInfo | undefined;
  private subscribedBefore = false;
  /** The session the user's take goes through, until its first subscription there; null without one. */
  private takeOn: ProtocolSession | null;
  private isClosed = false;
  /** `terminal.closed` came: the PTY is gone, nothing to subscribe to again. */
  private ended = false;
  /** What the screen asked, sent in order: a keystroke never overtakes the resize before it. */
  private outbox: Promise<void> = Promise.resolve();

  constructor(registry: TerminalRegistry, key: TerminalKey, cols: number, rows: number, takeOn: ProtocolSession | null) {
    this.registry = registry;
    this.key = key;
    this.size = [cols, rows];
    this.takeOn = takeOn;
  }

  /** What its `terminal.subscribe` on `on` asks: `drive` for the take's first one there; else `resume`, and the engine decides. */
  takes(on: ProtocolSession): { drive?: true; resume?: true } {
    const take = this.takeOn === on;
    this.takeOn = null;
    return take ? { drive: true } : { resume: true };
  }

  get frames(): AsyncIterable<TerminalFrame> {
    return this.queue;
  }

  get driver(): TerminalDriverInfo | undefined {
    return this.lastDriver;
  }

  type(bytes: Uint8Array): void {
    if (bytes.length > 0) this.enqueue({ kind: "type", bytes });
  }

  resize(cols: number, rows: number): void {
    this.size = [cols, rows];
    this.enqueue({ kind: "resize", cols, rows });
  }

  drive(cols: number, rows: number): void {
    this.size = [cols, rows];
    this.enqueue({ kind: "drive", cols, rows });
  }

  close(): void {
    if (this.isClosed) return;
    this.isClosed = true;
    const subscribedOn = this.session;
    this.session = null;
    this.registry.forget(terminalKeyText(this.key), this);
    this.queue.close();
    if (subscribedOn !== null && !this.ended) this.registry.unsubscribe(this.key, subscribedOn);
  }

  /** Another screen opened the same terminal (or the registry ended): this one's frames end, the engine keeps the subscription. */
  end(): void {
    this.isClosed = true;
    this.session = null;
    this.queue.close();
  }

  wantsSubscription(on: ProtocolSession): boolean {
    return !this.isClosed && !this.ended && (this.session !== on || this.catchingUp);
  }

  subscribed(on: ProtocolSession, result: TerminalSubscribeResult): void {
    if (this.isClosed) {
      // Closed while the call was in flight: nobody follows it any more.
      this.registry.unsubscribe(this.key, on);
      return;
    }
    this.session = on;
    this.catchingUp = false;
    this.drivenBy(driverInfo(on, result));
    if (this.subscribedBefore) this.queue.push({ kind: "resubscribed" });
    this.subscribedBefore = true;
    this.queue.queuedBytes += result.buffer.length;
    this.queue.push({ kind: "output", bytes: result.buffer });
  }

  failed(error: CallError): void {
    this.queue.push({ kind: "failed", error });
  }

  output(bytes: Uint8Array): void {
    if (this.catchingUp) return;
    this.queue.queuedBytes += bytes.length;
    if (this.queue.queuedBytes <= this.registry.cap) {
      this.queue.push({ kind: "output", bytes });
      return;
    }
    // The screen is not keeping up (the app hidden, a chatty process): empty the queue and ask the engine for
    // its buffer again. The frames read until then are in that buffer.
    this.registry.log("terminal_overflow", { session_id: this.key.sessionId, slot: this.key.slot, max_bytes: this.registry.cap });
    this.catchingUp = true;
    this.queue.clear();
    // On the same connection the engine replaces the subscription and keeps what it had.
    this.registry.subscribeLater(this);
  }

  driverChanged(on: ProtocolSession, fields: TerminalDriverFields): void {
    const info = driverInfo(on, fields);
    this.drivenBy(info);
    this.queue.push({ kind: "driver", ...info });
  }

  private drivenBy(info: TerminalDriverInfo): void {
    this.driving = info.isMe;
    this.lastDriver = info;
    if (info.openOn.kind === "elsewhere") this.registry.onElsewhere?.(this.key);
  }

  closed(reason: TerminalClosedReason): void {
    this.ended = true;
    this.queue.push({ kind: "closed", reason });
  }

  private enqueue(op: Op): void {
    if (this.isClosed) return;
    this.outbox = this.outbox.then(() => this.run(op));
  }

  /** Sends `op` on the session it is subscribed on; a failure is only logged (a keystroke without connection is dropped). */
  private async run(op: Op): Promise<void> {
    const on = this.session;
    if (on === null) return;
    const { sessionId, slot } = this.key;
    try {
      switch (op.kind) {
        case "type":
          await this.registry.send(this.key, on, op.bytes);
          return;
        case "resize":
          if (this.driving) await call(on, RpcMethods.TerminalResize, { sessionId, slot, cols: op.cols, rows: op.rows });
          return;
        case "drive":
          await call(on, RpcMethods.TerminalDrive, { sessionId, slot, cols: op.cols, rows: op.rows });
          return;
      }
    } catch (e) {
      if (!(e instanceof CallError)) throw e;
      this.registry.logSendFailed(this.key, e);
    }
  }
}

/** The driver info of `fields` on `on`: who this device is where terminals are open comes with its `welcome`. */
function driverInfo(on: ProtocolSession, fields: TerminalDriverFields): TerminalDriverInfo {
  return terminalDriverInfo(fields, on.host.clientId, on.host.terminalDevice);
}
