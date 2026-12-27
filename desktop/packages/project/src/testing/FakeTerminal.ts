/*
 * A fake PTY as its subscribers see it (Android's `testing/terminal/FakeTerminal.kt`), for the tests only. The
 * fake engine's `terminal.*` (`FakeTerminals`) routes each call to one of these.
 */
import type { ClientInfo, Message, TerminalSubscribeResult } from "@koecode/koewire";

/**
 * Who watches a {@link FakeTerminal}: a client's connection (told in KoeWire frames), or another device of the engine
 * that has no wire ({@link OtherDevice}).
 */
export interface TerminalViewer {
  /** The id the engine gives it (`driver_client_id`); undefined for a client the engine does not name. */
  readonly clientId: string | undefined;
  /** What its device is (`open_on`), when the terminal is open there. */
  readonly device?: ClientInfo | undefined;
  /**
   * Its device as the engine names it where terminals are open (`welcome.terminal_device`, `open_on_device`): the
   * same on every connection of the device. Without one, its connection alone ({@link deviceOf}).
   */
  readonly terminalDevice?: string | undefined;
  /** False once its connection is gone: it is then forgotten. */
  readonly isOpen: boolean;
  /** Sends it a stream frame: `terminal.out`, `terminal.driver`, `terminal.closed`. */
  stream(message: Message): void;
}

/** The `driver_client_id` of an {@link OtherDevice} unless told otherwise. */
export const OTHER_DEVICE_CLIENT_ID = "other-device";

/** The device of an {@link OtherDevice} unless told otherwise: an iPad. */
export const OTHER_DEVICE: ClientInfo = Object.freeze({ kind: "ipad", isTablet: true, deviceName: "iPad de Ana", appVersion: "1.0" });

/**
 * Another device of the engine watching a terminal (the iPhone, another desktop): a viewer with no wire, always
 * open, that only counts as a subscriber and a driver. The tests play «someone else drives» with it.
 */
export class OtherDevice implements TerminalViewer {
  readonly clientId: string;
  readonly device: ClientInfo;
  readonly terminalDevice: string;
  readonly isOpen = true;

  constructor(clientId: string = OTHER_DEVICE_CLIENT_ID, device: ClientInfo = OTHER_DEVICE, terminalDevice = `device:${clientId}`) {
    this.clientId = clientId;
    this.device = device;
    this.terminalDevice = terminalDevice;
  }

  stream(): void {}
}

/** A new terminal's size until someone drives it. */
export const DEFAULT_TERMINAL_COLS = 80;
export const DEFAULT_TERMINAL_ROWS = 24;

/** What a terminal keeps for a new subscriber. */
export const TERMINAL_BUFFER_BYTES = 64 * 1024;

/** A subscriber: its view's size, and whether it already got the answer (only then its output flows). */
interface Viewer {
  cols: number | undefined;
  rows: number | undefined;
  ready: boolean;
}

/** A {@link FakeTerminal} as it is at one moment. */
export interface FakeTerminalSnapshot {
  readonly sessionId: string;
  readonly slot: string;
  readonly subscribers: readonly string[];
  readonly driverClientId: string | undefined;
  /** The `client_id` of the viewer where it is open, if any. */
  readonly openOnClientId: string | undefined;
  /** The device it is open on (`open_on_device`), connected or away, if any. */
  readonly openOnDevice: string | undefined;
  readonly cols: number;
  readonly rows: number;
  readonly typed: string;
  readonly screen: string;
  readonly ended: boolean;
}

/**
 * A fake PTY (a session's agent or shell, a project process): what it wrote ({@link screen}, the last
 * {@link TERMINAL_BUFFER_BYTES}), its size, who drives it and what was typed into it ({@link typed}).
 *
 * The semantics are the schema's (`protocol/schema/koewire/rpc/terminal.*.json`, `messages/terminal.*.json`) and
 * `engine/docs/protocol.md` «Terminals: open on one device»:
 * - a subscriber gets the screen so far (`buffer`) in the answer, then what was written meanwhile, then
 *   `terminal.driver`, and only then the live output;
 * - it opens the terminal on its device (and drives) when it subscribes with `drive`, calls `terminal.drive` or
 *   types; otherwise it only drives when it already did, when nobody drives and it is open on no device (and its view
 *   has a size), or when it subscribes with `resume` from the device it is open on;
 * - it stays open on its device until another takes it or that device lets it go (`terminal.release`): unsubscribing
 *   there or a connection that goes leaves it open on that device, away; ending
 *   leaves it where it was (a terminal that starts again is open on the same device);
 * - `terminal.resize` applies while it drives and is only kept while another one does;
 * - typing echoes what was typed (Enter as a new line, Ctrl+C as `^C`) and opens it on the typist;
 * - once {@link end}ed, its subscribers get `terminal.closed {exited}` and leave; a late subscriber gets the
 *   last screen and `terminal.closed` at once.
 */
export class FakeTerminal {
  readonly sessionId: string;
  readonly slot: string;
  private width: number;
  private height: number;
  private buffer: Uint8Array;
  private written = 0;
  private readonly viewers = new Map<TerminalViewer, Viewer>();
  private driver: TerminalViewer | undefined;
  /** The connection of the device it is open on that has it now (it also drives); none while that device is away. */
  private open: TerminalViewer | undefined;
  /** The device it is open on, connected or away. */
  private owner: { readonly id: string; readonly device: ClientInfo | undefined } | undefined;
  /** Told whenever the device it is open on changes (`open_on_device`; undefined: none). */
  onOwnerChanged: ((terminalDevice: string | undefined) => void) | undefined;
  private readonly input: Uint8Array[] = [];
  private isEnded = false;
  /** Every size the PTY took, in order (the tests count its changes). */
  readonly sizes: (readonly [number, number])[] = [];

  constructor(sessionId: string, slot: string, initial: Uint8Array | string = new Uint8Array(), cols = DEFAULT_TERMINAL_COLS, rows = DEFAULT_TERMINAL_ROWS) {
    this.sessionId = sessionId;
    this.slot = slot;
    this.buffer = takeLast(bytesOf(initial), TERMINAL_BUFFER_BYTES);
    this.width = cols;
    this.height = rows;
  }

  get cols(): number {
    return this.width;
  }

  get rows(): number {
    return this.height;
  }

  /** Whether it ended ({@link end}): no more typing, and its subscribers left. */
  get ended(): boolean {
    return this.isEnded;
  }

  /** What a new subscriber gets as `buffer`. */
  screen(): Uint8Array {
    return this.buffer;
  }

  /** Everything typed into it (`terminal.in`), in order, as the engine got it. */
  typed(): Uint8Array {
    return concat(this.input);
  }

  /** The `driver_client_id` now, if someone drives. */
  get driverClientId(): string | undefined {
    this.live();
    return this.driver?.clientId;
  }

  /** The `client_id` of the viewer where it is open now, if any. */
  get openOnClientId(): string | undefined {
    this.live();
    return this.open?.clientId;
  }

  /** The device it is open on now (`open_on_device`), connected or away, if any. */
  get openOnDevice(): string | undefined {
    return this.owner?.id;
  }

  /** Places it on the device `terminalDevice` (named `device`), away until one of its viewers comes; undefined: on none. */
  placeOn(terminalDevice: string | undefined, device?: ClientInfo): void {
    if (this.open !== undefined && deviceOf(this.open) !== terminalDevice) this.open = undefined;
    this.setOwner(terminalDevice === undefined ? undefined : { id: terminalDevice, device });
    this.tellDriver();
  }

  /** `terminal.release` from `viewer`: open on its device, it is open on none now; nothing is resized. */
  release(viewer: TerminalViewer): void {
    this.live();
    if (this.owner === undefined || this.owner.id !== deviceOf(viewer)) return;
    this.open = undefined;
    this.setOwner(undefined);
    this.tellDriver();
  }

  /** The ids of its subscribers now (the unnamed ones left out). */
  subscribers(): string[] {
    return this.live().flatMap(([viewer]) => (viewer.clientId === undefined ? [] : [viewer.clientId]));
  }

  /** Whether `viewer` is subscribed. */
  watches(viewer: TerminalViewer): boolean {
    return this.viewers.has(viewer);
  }

  /** The PTY writes `bytes`: kept for new subscribers, streamed to the ready ones. */
  write(bytes: Uint8Array | string): void {
    const data = bytesOf(bytes);
    if (data.length === 0) return;
    this.buffer = takeLast(concat([this.buffer, data]), TERMINAL_BUFFER_BYTES);
    this.written += data.length;
    for (const [viewer, state] of this.live()) {
      if (state.ready) viewer.stream({ type: "terminal.out", sessionId: this.sessionId, slot: this.slot, data });
    }
  }

  /**
   * Subscribes `viewer` (again: its old subscription ends quietly). It drives when it asks or nobody does.
   * Returns the answer and what follows it once it is on the wire: what was written meanwhile,
   * `terminal.driver`, and `terminal.closed` when the terminal already ended.
   */
  subscribe(viewer: TerminalViewer, cols: number | undefined, rows: number | undefined, drive: boolean, resume = false): [TerminalSubscribeResult, () => void] {
    const state: Viewer = { cols, rows, ready: false };
    this.viewers.set(viewer, state);
    const sized = cols !== undefined && rows !== undefined;
    this.live();
    const returns = resume && this.owner !== undefined && this.owner.id === deviceOf(viewer);
    const free = (this.driver === undefined || !this.viewers.has(this.driver)) && this.owner === undefined;
    const drives = !this.isEnded && sized && (drive || returns || free || this.driver === viewer);
    if (drives) {
      this.driver = viewer;
      this.setSize(cols, rows);
    }
    if ((drive || returns) && !this.isEnded) {
      this.open = viewer;
      if (drive) this.setOwner({ id: deviceOf(viewer), device: viewer.device });
    }
    const at = this.written;
    const result: TerminalSubscribeResult = { buffer: this.buffer, ...this.driverFields() };
    const then = (): void => {
      if (this.viewers.get(viewer) !== state) return;
      const missed = Math.min(this.written - at, this.buffer.length);
      if (missed > 0) viewer.stream({ type: "terminal.out", sessionId: this.sessionId, slot: this.slot, data: takeLast(this.buffer, missed) });
      state.ready = true;
      if (drives) this.tellDriver();
      else viewer.stream(this.driverMessage());
      if (this.isEnded) {
        viewer.stream(this.closedMessage());
        this.viewers.delete(viewer);
      }
    };
    return [result, then];
  }

  /** {@link subscribe} for a viewer with no wire ({@link OtherDevice}): it is ready at once. */
  subscribeNow(viewer: TerminalViewer, cols: number | undefined, rows: number | undefined, drive: boolean, resume = false): TerminalSubscribeResult {
    const [result, then] = this.subscribe(viewer, cols, rows, drive, resume);
    then();
    return result;
  }

  unsubscribe(viewer: TerminalViewer): void {
    if (!this.viewers.delete(viewer)) return;
    const drove = this.driver === viewer;
    const opened = this.open === viewer;
    if (drove) this.driver = undefined;
    if (opened) this.open = undefined;
    if (drove || opened) this.tellDriver();
  }

  /** The view of `viewer` changed size: applied when it drives, else remembered for when it does. */
  resize(viewer: TerminalViewer, cols: number, rows: number): void {
    const state = this.viewers.get(viewer);
    if (state === undefined) return;
    state.cols = cols;
    state.rows = rows;
    if (this.driver === viewer && (cols !== this.width || rows !== this.height)) {
      this.setSize(cols, rows);
      this.tellDriver();
    }
  }

  /** `viewer` drives at this size; false when it is not subscribed. */
  drive(viewer: TerminalViewer, cols: number, rows: number): boolean {
    const state = this.viewers.get(viewer);
    if (state === undefined) return false;
    state.cols = cols;
    state.rows = rows;
    this.takeDriving(viewer, cols, rows);
    return true;
  }

  /** Keystrokes: kept in {@link typed}; the PTY echoes them (Enter as a new line, Ctrl+C as `^C`) and the typist drives. */
  type(viewer: TerminalViewer, data: Uint8Array): void {
    if (this.isEnded || data.length === 0) return;
    this.input.push(data);
    const state = this.viewers.get(viewer);
    if (state !== undefined) this.takeDriving(viewer, state.cols ?? this.width, state.rows ?? this.height);
    const echo = new TextDecoder().decode(data).replaceAll("\r", "\r\n").replaceAll("\u0003", "^C");
    this.write(echo);
  }

  /** Its process ended: the subscribers get `terminal.closed {exited}` and leave. */
  end(): void {
    if (this.isEnded) return;
    this.isEnded = true;
    for (const [viewer, state] of this.live()) {
      if (!state.ready) continue;
      viewer.stream(this.closedMessage());
      this.viewers.delete(viewer);
    }
    this.driver = undefined;
    this.open = undefined;
  }

  /** What the tests read of it. */
  snapshot(): FakeTerminalSnapshot {
    const decoder = new TextDecoder();
    return {
      sessionId: this.sessionId,
      slot: this.slot,
      subscribers: this.subscribers(),
      driverClientId: this.driverClientId,
      openOnClientId: this.openOnClientId,
      openOnDevice: this.openOnDevice,
      cols: this.width,
      rows: this.height,
      typed: decoder.decode(this.typed()),
      screen: decoder.decode(this.buffer),
      ended: this.isEnded,
    };
  }

  private setSize(cols: number, rows: number): void {
    if (cols === this.width && rows === this.height) return;
    this.width = cols;
    this.height = rows;
    this.sizes.push([cols, rows]);
  }

  /** `viewer` opens it, driving at this size. */
  private takeDriving(viewer: TerminalViewer, cols: number, rows: number): void {
    if (this.open === viewer && this.driver === viewer && cols === this.width && rows === this.height) return;
    this.driver = viewer;
    this.open = viewer;
    this.setOwner({ id: deviceOf(viewer), device: viewer.device });
    this.setSize(cols, rows);
    this.tellDriver();
  }

  private setOwner(owner: { readonly id: string; readonly device: ClientInfo | undefined } | undefined): void {
    const before = this.owner?.id;
    this.owner = owner;
    if (owner?.id !== before) this.onOwnerChanged?.(owner?.id);
  }

  private tellDriver(): void {
    const message = this.driverMessage();
    for (const [viewer, state] of this.live()) if (state.ready) viewer.stream(message);
  }

  private driverMessage(): Message {
    return { type: "terminal.driver", sessionId: this.sessionId, slot: this.slot, ...this.driverFields() };
  }

  /** Who drives, the size and where it is open, as `terminal.driver` and the answer to `terminal.subscribe` say them. */
  private driverFields(): { cols: number; rows: number; driverClientId?: string; openOn?: ClientInfo; openOnClientId?: string; openOnDevice?: string } {
    const open = this.open;
    const owner = this.owner;
    return {
      cols: this.width,
      rows: this.height,
      ...(this.driver?.clientId === undefined ? {} : { driverClientId: this.driver.clientId }),
      ...(owner?.device === undefined ? {} : { openOn: owner.device }),
      ...(open?.clientId === undefined ? {} : { openOnClientId: open.clientId }),
      ...(owner === undefined ? {} : { openOnDevice: owner.id }),
    };
  }

  private closedMessage(): Message {
    return { type: "terminal.closed", sessionId: this.sessionId, slot: this.slot, reason: "exited" };
  }

  /** The subscribers whose connection is still open; the others are forgotten. */
  private live(): [TerminalViewer, Viewer][] {
    for (const viewer of [...this.viewers.keys()]) if (!viewer.isOpen) this.viewers.delete(viewer);
    if (this.driver !== undefined && !this.driver.isOpen) this.driver = undefined;
    if (this.open !== undefined && !this.open.isOpen) this.open = undefined;
    return [...this.viewers.entries()];
  }
}

/** `viewer`'s device as the engine names it where terminals are open: its own, or else its connection. */
export function deviceOf(viewer: TerminalViewer): string {
  return viewer.terminalDevice ?? `client:${viewer.clientId ?? ""}`;
}

function bytesOf(data: Uint8Array | string): Uint8Array {
  return typeof data === "string" ? new TextEncoder().encode(data) : data;
}

function takeLast(bytes: Uint8Array, n: number): Uint8Array {
  return bytes.length <= n ? bytes : bytes.slice(bytes.length - n);
}

function concat(parts: readonly Uint8Array[]): Uint8Array {
  const out = new Uint8Array(parts.reduce((n, part) => n + part.length, 0));
  let at = 0;
  for (const part of parts) {
    out.set(part, at);
    at += part.length;
  }
  return out;
}
