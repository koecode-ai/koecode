/*
 * The pipe between the KoeWire client and the engines. The Rust core
 * (`koe-connections`) opens and closes connections when asked, passes each frame as it is and in order,
 * and tells how each connection ended; it never retries and never reads KoeWire. Everything above
 * (`KoeWireSession`, `HostConnection`) talks to this interface only, so the same client runs over the Tauri
 * plugin (`TauriTransport`), over the test bridge (`BridgeTransport` of `@koe/testing/bridge`) and over
 * the in-memory pipe of the tests (`FramePipe` of `@koe/testing`).
 *
 * The shapes are the JSON of `koe-connections` (crates/koe-connections/src/connection.rs).
 */

import { base64Decode } from "@koecode/koewire";

/** The id of an engine: `own` for the engine of this computer, otherwise its `engine_id`. */
export type EngineId = string;

/** The id of the engine of this computer. */
export const OWN_ENGINE_ID = "own";

/** One command key per remote attempt, including while its IPC open is pending. */
export type CandidateHandle = `candidate-${string}`;

export type CandidateRoute =
  | { readonly kind: "direct"; readonly host: string; readonly port: number }
  | { readonly kind: "forward"; readonly port: number };

export interface CandidateTarget {
  readonly kind: "candidate";
  readonly engineId: EngineId;
  readonly route: CandidateRoute;
  readonly spkiSha256: string;
}

export type TransportTarget = EngineTarget | CandidateTarget;

/** The own engine's socket or pipe. Remote connections require a candidate handle. */
export type EngineTarget = { readonly kind: "unix"; readonly path: string };

/**
 * How a connection is carried: the local socket, TCP to one of the hosts, or TCP (the same TLS and pin) to
 * the own engine's local forward to the engine's remote access address.
 */
export type TransportKind = "unix" | "tcp" | "forward";

/** Why a connection closed, or could not open. `HostConnection` decides from it whether to open again. */
export type CloseReason =
  /** No host could be reached (no socket, connection refused, no route, timeout). */
  | { readonly kind: "unreachable"; readonly message: string }
  /** Something answered but refused the WebSocket (`status`: the HTTP status, when there was one). */
  | { readonly kind: "rejected"; readonly status?: number | null; readonly message: string }
  /** Every host presented a certificate whose SPKI is not the pin; `presented` is the last one's (hex). */
  | { readonly kind: "spki_mismatch"; readonly presented?: string | null }
  /** The TLS handshake failed for another reason. */
  | { readonly kind: "tls"; readonly message: string }
  /** The engine closed the WebSocket, with its close code (1005 when it gave none) and reason. */
  | { readonly kind: "engine_closed"; readonly code: number; readonly reason: string }
  /** The client asked for it (`close`, or `open` again with the same engine id). */
  | { readonly kind: "requested" }
  /** The open connection broke without a close from the engine. */
  | { readonly kind: "io"; readonly message: string };

/** Every `kind` of {@link CloseReason}. */
export const closeReasonKinds = [
  "unreachable",
  "rejected",
  "spki_mismatch",
  "tls",
  "engine_closed",
  "requested",
  "io",
] as const satisfies readonly CloseReason["kind"][];

/**
 * What a connection tells, in order: at most one `opened`, then its frames, then exactly one `closed`
 * (which comes alone when the connection could not open). Nothing comes after `closed`.
 */
export type TransportEvent =
  | { readonly type: "opened"; readonly transport: TransportKind; readonly host?: string }
  /**
   * The forward's local port refused the connection: nothing listens there any more (the own engine closed that
   * forward). At most once per connection, before its `closed`; whoever
   * gave the port forgets that forward, so the next connection asks for another.
   */
  | { readonly type: "forward_refused" }
  | { readonly type: "frame"; readonly data: Uint8Array }
  | { readonly type: "closed"; readonly reason: CloseReason };

export interface OpenOptions {
  /** Extra headers of the WebSocket upgrade (the `desktop_app` mark on the local socket). */
  readonly headers?: Readonly<Record<string, string>>;
  /** Hears this connection's events, in order, until its `closed`. */
  readonly onEvent: (event: TransportEvent) => void;
}

/** The certificates of a TCP connection's TLS, as DER (the PIN pairing binds to them). */
export interface PeerCertificates {
  readonly server: Uint8Array;
  readonly client: Uint8Array;
}

/**
 * An error of a transport's command (not of a connection: those come as `closed`). `kind` is one of
 * `invalid_target`, `bad_header`, `identity`, `tls`, `not_open`, `not_tcp`, `bad_request`, or `transport`
 * when the transport itself failed (the bridge died, the IPC broke).
 */
export class TransportError extends Error {
  readonly kind: string;

  constructor(kind: string, message: string) {
    super(`${kind}: ${message}`);
    this.name = "TransportError";
    this.kind = kind;
  }

  /** The error of a command's answer `{ kind, message }`, or of anything else thrown. */
  static from(e: unknown): TransportError {
    if (e instanceof TransportError) return e;
    if (typeof e === "object" && e !== null) {
      const { kind, message } = e as { kind?: unknown; message?: unknown };
      if (typeof kind === "string") return new TransportError(kind, typeof message === "string" ? message : kind);
      if (typeof message === "string") return new TransportError("transport", message);
    }
    return new TransportError("transport", String(e));
  }
}

/**
 * The connections to the engines, by command key. For candidate targets the wire field
 * `engineId` is the handle throughout (also for raw frames). Only `tunnelForward` takes
 * the logical engine id with its selected handle.
 *
 * `open` only asks: it resolves once the request is accepted and rejects ({@link TransportError}) when
 * the target or the headers are wrong; whether the connection opened comes to `onEvent`. Opening an id
 * that has a connection closes that one first (its handler gets `closed requested`). `send` rejects with
 * `not_open` when the id has no open connection.
 */
export interface EngineTransport {
  open(engineId: EngineId, target: TransportTarget, options: OpenOptions): Promise<void>;
  /** Sends one frame as it is. */
  send(engineId: EngineId, frame: Uint8Array): Promise<void>;
  /** Closes the connection of `engineId`; whether there was one. */
  close(engineId: EngineId): Promise<boolean>;
  /** The certificates of the TLS of `engineId`'s connection (`not_open`, or `not_tcp` on a Unix socket). */
  directNetwork?(handle: EngineId): Promise<string | null>;
  peerCertificates(engineId: EngineId): Promise<PeerCertificates>;
  /** The SPKI pin (SHA-256, hex) of this client's certificate. */
  clientIdentitySpki(): Promise<string>;
  /** The SHA-256 (hex) of this client's whole certificate: what the own engine's forwards know it by. */
  clientCertificateSha256(): Promise<string>;
  /**
   * The local port of `engineId`'s tunnels forward (`remote.forward` with `tunnels`, apart from its KoeWire connection's
   * forward), or null for none: while its connection goes through the own engine's forward, the core's loopback
   * tunnels to it go there, and with none they have no route. Bound to the selected handle.
   */
  tunnelForward(engineId: EngineId, port: number | null, handle?: CandidateHandle): Promise<void>;
}

/** Reads the answer of `peer_certificates` (`{ server, client }`, base64 of each DER). */
export function peerCertificatesFromJson(json: unknown): PeerCertificates {
  const { server, client } = (json ?? {}) as { server?: unknown; client?: unknown };
  const der = (text: unknown): Uint8Array => {
    const bytes = typeof text === "string" ? base64Decode(text) : undefined;
    if (bytes === undefined) throw new TransportError("transport", "peer_certificates: not base64");
    return bytes;
  };
  return { server: der(server), client: der(client) };
}

/** Reads a notice of the core (`{type:'opened'|'forward_refused'|'closed', …}`) as an event; null when it is not one. */
export function noticeEvent(notice: unknown): TransportEvent | null {
  if (typeof notice !== "object" || notice === null) return null;
  const n = notice as { type?: unknown; transport?: unknown; host?: unknown; reason?: unknown };
  if (n.type === "forward_refused") return { type: "forward_refused" };
  if (n.type === "opened" && (n.transport === "unix" || n.transport === "tcp" || n.transport === "forward")) {
    return typeof n.host === "string"
      ? { type: "opened", transport: n.transport, host: n.host }
      : { type: "opened", transport: n.transport };
  }
  if (n.type === "closed") return { type: "closed", reason: closeReason(n.reason) };
  return null;
}

/** Reads a `reason` of the core; one this version does not know is an `io` with what came. */
export function closeReason(reason: unknown): CloseReason {
  if (typeof reason === "object" && reason !== null) {
    const kind = (reason as { kind?: unknown }).kind;
    if (typeof kind === "string" && (closeReasonKinds as readonly string[]).includes(kind)) {
      return reason as CloseReason;
    }
  }
  return { kind: "io", message: `unknown close reason: ${JSON.stringify(reason)}` };
}
