import { type CloseCode, MIN_PROTOCOL_VERSION } from "@koecode/koewire";
import type { CloseReason } from "./transport";

/** What a {@link ConnectionError} is. Each screen shows its own localized text for the kind. */
export type ConnectionErrorKind =
  /** The engine and the app share no protocol version (KoeWire `close protocol_incompatible`). */
  | "protocol_incompatible"
  /** The engine no longer knows this device (KoeWire `close revoked`, `auth_status`/`welcome` unauthenticated on a paired engine). */
  | "unpaired"
  /** The host speaks a protocol older than the supported KoeWire range. */
  | "host_too_old"
  /** Wrong PIN or token (`invalid_credentials`). */
  | "invalid_credentials"
  /** A PIN pairing whose other end could not be verified (the CPace exchange). */
  | "pairing_not_verified"
  /** No pairing window open on the engine (`pairing_closed`). */
  | "pairing_closed"
  /** Too many pairing attempts (`rate_limited`); try again after `retryAfterMs` when the engine says. */
  | "too_many_attempts"
  /** The engine refused the pairing with another code (`code`, an `RpcErrorCode`). */
  | "pairing_refused"
  /** The server is not the pinned one (`presentedSpkiSha256`: the pin it presented, hex, when known). */
  | "pin_rejected"
  /** The engine cannot be reached (no socket, no route, refused, timed out). */
  | "unreachable"
  /** TLS failed for a reason other than the pin. */
  | "handshake_failed"
  /** The engine closed for a reason that a later connection may not have (`slow_consumer`); `code`. */
  | "closed_by_host"
  /** The connection dropped (socket failure, closed without a reason). */
  | "connection_lost"
  /** The engine broke the protocol: a first frame that is not `auth_status`, a refused WebSocket upgrade… */
  | "protocol_violation";

const NO_RECONNECT: ReadonlySet<ConnectionErrorKind> = new Set([
  "protocol_incompatible",
  "unpaired",
  "host_too_old",
  "invalid_credentials",
  "pairing_not_verified",
  "pairing_closed",
  "too_many_attempts",
  "pairing_refused",
]);

/**
 * Why a connection to an engine failed or ended (Android's `ConnectionError`): KoeWire's `close {code}`, the
 * core's close reasons and pairing's errors all end up here, so the layers above (`HostConnection`, the
 * screens) decide on one type. `message` is English, for logs.
 *
 * - `reconnect`: whether reconnecting later can help. When false, the engine waits until the user asks.
 * - `forgetsHost`: the engine no longer knows this device: unpair that engine (only that one).
 */
export class ConnectionError extends Error {
  readonly kind: ConnectionErrorKind;
  /** Wire reason or code, or all_pins_rejected after exhausting the routes. */
  readonly code: string | undefined;
  /** `too_many_attempts`: when to try again, if the engine said. */
  readonly retryAfterMs: number | undefined;
  /** `pin_rejected`: the SPKI pin the server presented (hex), when known. */
  readonly presentedSpkiSha256: string | undefined;
  /** `host_too_old`: the protocol the host speaks. */
  readonly protocolVersion: number | undefined;

  constructor(
    kind: ConnectionErrorKind,
    message: string,
    o: { code?: string; retryAfterMs?: number | undefined; presentedSpkiSha256?: string | undefined; protocolVersion?: number; cause?: unknown } = {},
  ) {
    super(message, o.cause === undefined ? undefined : { cause: o.cause });
    this.name = "ConnectionError";
    this.kind = kind;
    this.code = o.code;
    this.retryAfterMs = o.retryAfterMs;
    this.presentedSpkiSha256 = o.presentedSpkiSha256;
    this.protocolVersion = o.protocolVersion;
  }

  get reconnect(): boolean {
    return !NO_RECONNECT.has(this.kind) && !(this.kind === "pin_rejected" && this.code === "all_pins_rejected");
  }

  get forgetsHost(): boolean {
    return this.kind === "unpaired" && this.code !== "no_certificate";
  }

  static protocolIncompatible(message: string): ConnectionError {
    return new ConnectionError("protocol_incompatible", message);
  }

  static unpaired(message: string, code?: string): ConnectionError {
    return new ConnectionError("unpaired", message, code ? { code } : {});
  }

  static hostTooOld(protocolVersion: number): ConnectionError {
    return new ConnectionError("host_too_old", `Host protocol ${protocolVersion} is older than the supported KoeWire range`, { protocolVersion });
  }

  static invalidCredentials(message: string): ConnectionError {
    return new ConnectionError("invalid_credentials", message);
  }

  static pairingNotVerified(message: string): ConnectionError {
    return new ConnectionError("pairing_not_verified", message);
  }

  static pairingClosed(message: string): ConnectionError {
    return new ConnectionError("pairing_closed", message);
  }

  static tooManyAttempts(message: string, retryAfterMs: number | undefined): ConnectionError {
    return new ConnectionError("too_many_attempts", message, { retryAfterMs });
  }

  static pairingRefused(code: string, message: string): ConnectionError {
    return new ConnectionError("pairing_refused", `pairing refused (${code}): ${message}`, { code });
  }

  static pinRejected(presentedSpkiSha256?: string | null): ConnectionError {
    return new ConnectionError("pin_rejected", "The server's certificate does not match the pinned one", {
      presentedSpkiSha256: presentedSpkiSha256 ?? undefined,
    });
  }

  static unreachable(detail?: string): ConnectionError {
    return new ConnectionError("unreachable", `Host unreachable${detail === undefined || detail === "" ? "" : `: ${detail}`}`);
  }

  static handshakeFailed(detail: string): ConnectionError {
    return new ConnectionError("handshake_failed", `TLS handshake failed: ${detail}`);
  }

  static closedByHost(code: string, message: string): ConnectionError {
    return new ConnectionError("closed_by_host", `Closed by the host (${code}): ${message}`, { code });
  }

  static connectionLost(message: string, cause?: unknown): ConnectionError {
    return new ConnectionError("connection_lost", message, { cause });
  }

  static protocolViolation(message: string): ConnectionError {
    return new ConnectionError("protocol_violation", message);
  }

  /** A pin failure ends only its route. Only a round of all pin failures needs new trust. */
  static exhausted(failures: readonly ConnectionError[]): ConnectionError {
    const terminal = failures.find(e => !e.reconnect && e.kind !== "pin_rejected");
    if (terminal) return terminal;
    const first = failures[0];
    if (first && failures.every(e => e.kind === "pin_rejected")) {
      return new ConnectionError("pin_rejected", "No destination matched the pinned certificate", {
        code: "all_pins_rejected",
        presentedSpkiSha256: first.presentedSpkiSha256,
      });
    }
    return ConnectionError.unreachable();
  }

  /** The error of a KoeWire `close {code, message}`. */
  static fromClose(code: CloseCode, message: string, engineMax?: number): ConnectionError {
    switch (code) {
      case "protocol_incompatible":
        return engineMax !== undefined && engineMax < MIN_PROTOCOL_VERSION
          ? ConnectionError.hostTooOld(engineMax)
          : ConnectionError.protocolIncompatible(message);
      case "revoked":
        return ConnectionError.unpaired(message, code);
      default:
        return ConnectionError.closedByHost(code, message);
    }
  }

  /**
   * The error of how the core says a connection ended, or could not open (Android's `fromTransport` and
   * `fromTransportClose`), when the engine gave no protocol reason (`close`) first.
   */
  static fromCloseReason(reason: CloseReason): ConnectionError {
    switch (reason.kind) {
      case "unreachable":
        return ConnectionError.unreachable(reason.message);
      case "rejected":
        return ConnectionError.protocolViolation(
          `WebSocket upgrade refused${reason.status == null ? "" : ` (${reason.status})`}: ${reason.message}`,
        );
      case "spki_mismatch":
        return ConnectionError.pinRejected(reason.presented);
      case "tls":
        return ConnectionError.handshakeFailed(reason.message);
      case "engine_closed":
        return ConnectionError.connectionLost(`Closed by the host (WebSocket ${reason.code} ${reason.reason})`);
      case "requested":
        return ConnectionError.connectionLost("Closed by the client");
      case "io":
        return ConnectionError.connectionLost(`Connection failed: ${reason.message}`);
    }
  }
}

export interface ConnectionNotice {
  readonly key: "update_app" | "update_engine" | "pair_again" | "local_start_failed" | "unreachable";
  readonly autoRetry: boolean;
}

/** A supervisor failure or a completed connection attempt. Individual route failures stay in the round. */
export function connectionNotice(signal: ConnectionError | { state: "error"; reason: { kind: string; message: string } }): ConnectionNotice {
  if ("state" in signal) return { key: "local_start_failed", autoRetry: false };
  const autoRetry = signal.reconnect;
  switch (signal.kind) {
    case "protocol_incompatible": return { key: "update_app", autoRetry };
    case "host_too_old": return { key: "update_engine", autoRetry };
    default: return { key: autoRetry ? "unreachable" : "pair_again", autoRetry };
  }
}
