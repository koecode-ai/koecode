import { type ConnectionError, type ConnectionNotice, type HostState, connectionNotice } from "@koe/koewire-client";

export type PairingDetail = "revoked" | "notPaired" | "certificateRejected";
export type Failure = ConnectionNotice & { readonly state: "failed"; readonly detail?: PairingDetail };
export type Presentation = { readonly state: "connected" | "connecting" | "reconnecting" } | Failure;

// No addresses or tunnel credentials. A forward alone says nothing about the peer path.
export type EnginePath =
  | { readonly transport: "unix" }
  | { readonly transport: "tcp"; readonly network?: "lan" | { readonly vpn: string } }
  | { readonly transport: "forward"; readonly peer?: "direct" | "relay" };
export type PathHistory = { readonly path: EnginePath; readonly lostAt?: number };

export interface ConnectionSnapshot {
  readonly presentation: Presentation;
  readonly history?: PathHistory;
}

export type StartupFailure = { state: "error"; reason: { kind: string; message: string } };

export function failureOf(error: ConnectionError | StartupFailure): Failure {
  const notice = connectionNotice(error);
  if (notice.key !== "pair_again" || "state" in error) return { state: "failed", ...notice };
  const detail = error.code === "revoked" ? "revoked"
    : error.kind === "pin_rejected" || error.code === "no_certificate" ? "certificateRejected" : "notPaired";
  return { state: "failed", ...notice, detail };
}

const initial: Presentation = { state: "connecting" };
const returning: Presentation = { state: "reconnecting" };
const connected: Presentation = { state: "connected" };
const unreachable: Failure = { state: "failed", key: "unreachable", autoRetry: true };

/** A stable reference per semantic change, including through retries and background stops. */
export function projectConnection(previous: ConnectionSnapshot | undefined, signal: HostState | StartupFailure, now: number): ConnectionSnapshot {
  const before = previous?.presentation;
  let history = previous?.history;
  if ("kind" in signal && signal.kind === "connected") {
    return { presentation: connected, history: { path: { transport: signal.transport } } };
  }
  if (history && history.lostAt === undefined) history = { ...history, lostAt: now };
  let presentation = before?.state === "failed" ? before : history ? returning : initial;
  if ("state" in signal) presentation = failureOf(signal);
  else if (signal.kind === "disconnected") {
    if (signal.error) presentation = failureOf(signal.error);
    else if (signal.abandoned) presentation = unreachable;
    else presentation = before ?? initial;
  } else if (signal.kind === "incompatible" || (signal.kind === "unreachable" && !signal.dropped)) {
    presentation = failureOf(signal.error);
  }
  if (before?.state === "failed" && presentation.state === "failed" &&
      before.key === presentation.key && before.detail === presentation.detail) presentation = before;
  if (previous && before === presentation && history === previous.history) return previous;
  return history ? { presentation, history } : { presentation };
}
