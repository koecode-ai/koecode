/*
 * How the «Añadir motor» flow reports a failure (Android's `ConnectionErrorTexts.pairing`):
 * each error has its localized text and the one action next to it. The engine's own message (English) is only logged.
 */
import { ConnectionError, PairingLinkError, TransportError } from "@koe/koewire-client";
import type { TextKey } from "@koe/texts";

/** What the user can do about a pairing failure: the button next to its text. */
export type PairingErrorAction =
  /** Try the same thing again (the engine may be back, the network may have changed). */
  | "retry"
  /** The link or PIN is no longer good: ask the other computer for a new one (`koecode pair`). */
  | "new_code"
  /** Pair with the engine's link instead of the PIN (the PIN exchange could not verify the engine). */
  | "use_link"
  /** Back to the ways to pair. */
  | "start_over"
  /** Nothing to retry (an incompatible engine): only close the message. */
  | "dismiss";

/**
 * Pairing refused because several engines at once are Pro and the account has none: {@link EnginePairing} throws it before anything is sent, when the registry does not allow pairing.
 */
export class SeveralEnginesArePro extends Error {
  constructor() {
    super("Several engines at once need Pro");
    this.name = "SeveralEnginesArePro";
  }
}

/** A failure as the flow shows it: the key of its text and its action. */
export interface PairingErrorText {
  readonly message: TextKey;
  readonly action: PairingErrorAction;
}

/** The text key of each action's button. */
export const PAIRING_ACTION_LABELS: Readonly<Record<PairingErrorAction, TextKey>> = {
  retry: "retry",
  new_code: "pairing_new_code",
  use_link: "add_engine_use_link",
  start_over: "add_engine_start_over",
  dismiss: "close",
};

/** Only a protocol signal can identify a missing certificate. */
export function isNoClientCertificate(error: unknown): boolean {
  return error instanceof ConnectionError && error.code === "no_certificate";
}

/** Whether `error` is the engine refusing the PIN (it allows another try on the same window). */
export function isWrongPin(error: unknown): boolean {
  return error instanceof ConnectionError && error.kind === "invalid_credentials" && !isNoClientCertificate(error);
}

/** How the flow reports `error`; `viaLink` when pairing with a link, false with the PIN. */
export function pairingErrorText(error: unknown, viaLink: boolean): PairingErrorText {
  if (error instanceof SeveralEnginesArePro) return { message: "pairing_error_several_engines_pro_mac", action: "dismiss" };
  if (error instanceof PairingLinkError) return { message: "pairing_error_invalid_link", action: "start_over" };
  if (error instanceof TransportError) {
    if (error.kind === "identity_lost") return { message: "engines_identity_lost", action: "retry" };
    if (error.kind === "identity") return { message: "engines_identity_unreadable", action: "retry" };
    if (error.kind === "invalid_target") return { message: "add_engine_error_unreachable", action: "start_over" };
    if (error.kind === "tls") return { message: "add_engine_error_handshake", action: "retry" };
    return { message: "add_engine_error_not_saved", action: "retry" };
  }
  if (!(error instanceof ConnectionError)) return { message: "add_engine_error_not_saved", action: "retry" };
  if (isNoClientCertificate(error)) return { message: "add_engine_error_no_client_certificate", action: "retry" };
  switch (error.kind) {
    case "invalid_credentials":
      return viaLink ? { message: "add_engine_error_invalid_token", action: "new_code" } : { message: "incorrect_pin", action: "retry" };
    case "pairing_closed":
      return { message: viaLink ? "add_engine_error_closed_link" : "add_engine_error_closed_pin", action: "new_code" };
    case "too_many_attempts":
      return { message: "pairing_error_rate_limited", action: "start_over" };
    case "pairing_refused":
      return { message: "add_engine_error_refused", action: "start_over" };
    case "pin_rejected":
      return { message: viaLink ? "add_engine_error_not_the_engine" : "add_engine_error_certificate_changed", action: "retry" };
    case "pairing_not_verified":
      // Maybe a machine in the middle: the link pins the engine's key from elsewhere than this network.
      return { message: "add_engine_error_not_verified", action: "use_link" };
    case "unreachable":
      return { message: "add_engine_error_unreachable", action: "retry" };
    case "protocol_incompatible":
    case "host_too_old":
      return { message: "add_engine_error_protocol", action: "dismiss" };
    case "handshake_failed":
      return { message: "add_engine_error_handshake", action: "retry" };
    case "unpaired":
    case "closed_by_host":
    case "connection_lost":
    case "protocol_violation":
      return { message: "add_engine_error_connection_lost", action: "retry" };
  }
}
