import type { CallError } from "@koe/koewire-client";
import type { ClientKind, TerminalClosedReason } from "@koecode/koewire";

/** The slots of a terminal (`terminal.subscribe`'s `slot`). */
export const TerminalSlot = {
  /** A session's agent's terminal (`session_id` is the session's id). */
  AGENT: "agent",
  /** A session's shell (`session_id` is the session's id); subscribing starts it in the session's folder. */
  SHELL: "shell",
  /** A project process's terminal (`session_id` is the process's id). */
  PROCESS: "process",
} as const;

/**
 * A terminal of an engine (Android's `TerminalKey`): a session's (`agent`, `shell`) or a project process's
 * (slot `process`, its id). With its engine it names one terminal of the app.
 */
export interface TerminalKey {
  readonly sessionId: string;
  readonly slot: string;
}

/** `sessionId/slot`: the key's text, unique within an engine. */
export function terminalKeyText(key: TerminalKey): string {
  return `${key.sessionId}/${key.slot}`;
}

/** A device a terminal is open on, as the engine names it (`ClientInfo`). */
export interface TerminalDevice {
  readonly deviceName: string;
  readonly kind: ClientKind;
  readonly isTablet?: boolean | undefined;
}

/**
 * Where a terminal is open (`engine/docs/protocol.md` «Terminals: open on one device»): on this device (on this
 * connection or another of the same device), on another device (named by the engine; without a name when the engine
 * names it without one), or on none.
 */
export type TerminalOpenOn =
  | { readonly kind: "here" }
  | { readonly kind: "elsewhere"; readonly device: TerminalDevice | undefined }
  | { readonly kind: "nowhere" };

/**
 * Who sets a terminal's size, and the size (`terminal.driver`); `isMe` when this connection drives. `openOn` is
 * where the terminal is open: a view shows it only `here`.
 */
export interface TerminalDriverInfo {
  readonly clientId: string | undefined;
  readonly cols: number;
  readonly rows: number;
  readonly isMe: boolean;
  readonly openOn: TerminalOpenOn;
}

/** The fields of `terminal.driver` (or of the answer to `terminal.subscribe`) that say who drives and where the terminal is open. */
export interface TerminalDriverFields {
  readonly driverClientId?: string;
  readonly openOn?: TerminalDevice;
  readonly openOnDevice?: string;
  readonly cols: number;
  readonly rows: number;
}

/**
 * The driver info of `fields`, for the connection `clientId` of the device `terminalDevice` (`welcome.terminal_device`).
 * Where the terminal is open is `open_on_device` compared with this device: equal, here; another, elsewhere (with
 * `open_on`'s name); absent, nowhere.
 */
export function terminalDriverInfo(fields: TerminalDriverFields, clientId: string, terminalDevice: string | undefined): TerminalDriverInfo {
  const driver = fields.driverClientId;
  const isMe = driver !== undefined && driver === clientId;
  let openOn: TerminalOpenOn;
  if (fields.openOnDevice === undefined) openOn = { kind: "nowhere" };
  else if (fields.openOnDevice === terminalDevice) openOn = { kind: "here" };
  else {
    const named = fields.openOn;
    openOn = { kind: "elsewhere", device: named === undefined || named.deviceName === "" ? undefined : { deviceName: named.deviceName, kind: named.kind, isTablet: named.isTablet } };
  }
  return { clientId: driver, cols: fields.cols, rows: fields.rows, isMe, openOn };
}

/** What a screen following a terminal receives, in the order the engine sent it (Android's `TerminalFrame`). */
export type TerminalFrame =
  /** Bytes the PTY wrote: the buffer replayed on subscribing, then each `terminal.out`. */
  | { readonly kind: "output"; readonly bytes: Uint8Array }
  /** `terminal.driver`: who sets the size, and the size. */
  | ({ readonly kind: "driver" } & TerminalDriverInfo)
  /** `terminal.closed`: the PTY is gone; nothing else follows. */
  | { readonly kind: "closed"; readonly reason: TerminalClosedReason }
  /**
   * The terminal was subscribed again (a new connection, or too much output waiting for the screen): what
   * follows is the engine's buffer from scratch, so the screen resets what it painted.
   */
  | { readonly kind: "resubscribed" }
  /** `terminal.subscribe` was refused (or got no answer): the screen tells it and leaves. */
  | { readonly kind: "failed"; readonly error: CallError };

/**
 * A terminal a screen follows (Android's `TerminalFeed`): its output in order, nothing
 * dropped. Opened with `TerminalRegistry.open`, closed by the screen when it leaves.
 */
export interface TerminalFeed {
  readonly key: TerminalKey;

  /** The frames, in order. One reader only; what arrives before it reads is kept. Ends once closed. */
  readonly frames: AsyncIterable<TerminalFrame>;

  /**
   * The last driver known: from the answer to `terminal.subscribe` and each `terminal.driver`. Undefined
   * before the first answer.
   */
  readonly driver: TerminalDriverInfo | undefined;

  /** Keystrokes (`terminal.in`, which opens the terminal here); dropped while not connected. */
  type(bytes: Uint8Array): void;

  /** The view's size changed: `terminal.resize` when this connection drives, otherwise only remembered. */
  resize(cols: number, rows: number): void;

  /** Opens the terminal here, driving it with this size (`terminal.drive`). */
  drive(cols: number, rows: number): void;

  /** Stops following it (`terminal.unsubscribe`): {@link frames} ends. */
  close(): void;
}
