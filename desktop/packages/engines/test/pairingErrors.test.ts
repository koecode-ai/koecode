/*
 * Every pairing failure has its localized text, in both languages, and its action.
 */
import { ConnectionError, PairingLink, PairingLinkError, TransportError } from "@koe/koewire-client";
import { createTexts } from "@koe/texts";
import { describe, expect, it } from "vitest";
import { PAIRING_ACTION_LABELS, pairingErrorText } from "../src/index";

/** The error the link parser throws for a text that is not a pairing link. */
function linkError(): unknown {
  try {
    PairingLink.parse("https://example.com/pair");
  } catch (e) {
    expect(e).toBeInstanceOf(PairingLinkError);
    return e;
  }
  throw new Error("the parser accepted it");
}

const CASES: readonly [string, unknown, boolean, string, string][] = [
  ["a bad link", linkError(), true, "pairing_error_invalid_link", "start_over"],
  ["a used or wrong token", ConnectionError.invalidCredentials("wrong token"), true, "add_engine_error_invalid_token", "new_code"],
  ["a wrong PIN", ConnectionError.invalidCredentials("no client certificate"), false, "incorrect_pin", "retry"],
  ["no client certificate", ConnectionError.unpaired("bad PIN", "no_certificate"), false, "add_engine_error_no_client_certificate", "retry"],
  ["pairing_closed by link", ConnectionError.pairingClosed("closed"), true, "add_engine_error_closed_link", "new_code"],
  ["pairing_closed by PIN", ConnectionError.pairingClosed("closed"), false, "add_engine_error_closed_pin", "new_code"],
  ["rate_limited", ConnectionError.tooManyAttempts("slow down", 60_000), false, "pairing_error_rate_limited", "start_over"],
  ["another refusal", ConnectionError.pairingRefused("forbidden", "no"), true, "add_engine_error_refused", "start_over"],
  ["a fingerprint that does not match the link", ConnectionError.pinRejected("cd".repeat(32)), true, "add_engine_error_not_the_engine", "retry"],
  ["a certificate that changed on the PIN", ConnectionError.pinRejected(null), false, "add_engine_error_certificate_changed", "retry"],
  ["a confirmation that does not check", ConnectionError.pairingNotVerified("Tb"), false, "add_engine_error_not_verified", "use_link"],
  ["unreachable", ConnectionError.unreachable("refused"), false, "add_engine_error_unreachable", "retry"],
  ["protocol mismatch", ConnectionError.protocolIncompatible("no common version"), true, "add_engine_error_protocol", "dismiss"],
  ["an engine too old", ConnectionError.hostTooOld(3), false, "add_engine_error_protocol", "dismiss"],
  ["TLS failed", ConnectionError.handshakeFailed("tls"), false, "add_engine_error_handshake", "retry"],
  ["cut while pairing", ConnectionError.connectionLost("cut"), false, "add_engine_error_connection_lost", "retry"],
  ["the keyring no longer has the identity", new TransportError("identity_lost", "gone"), false, "engines_identity_lost", "retry"],
  ["the keyring would not give the identity", new TransportError("identity", "locked"), false, "engines_identity_unreadable", "retry"],
  ["anything else", new Error("boom"), true, "add_engine_error_not_saved", "retry"],
];

describe("pairing errors", () => {
  it.each(CASES)("%s", (_name, error, viaLink, message, action) => {
    expect(pairingErrorText(error, viaLink)).toEqual({ message, action });
  });

  it("each text and each action's label is there in Spanish and in English", () => {
    for (const language of ["es", "en"] as const) {
      const texts = createTexts(language, {
        onMissing: (key) => {
          throw new Error(`no ${language} text for ${key}`);
        },
      });
      for (const [, error, viaLink] of CASES) expect(texts.t(pairingErrorText(error, viaLink).message)).not.toBe("");
      for (const label of Object.values(PAIRING_ACTION_LABELS)) expect(texts.t(label)).not.toBe("");
    }
  });
});
