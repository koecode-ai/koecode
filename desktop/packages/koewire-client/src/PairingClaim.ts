import { type EngineInfo, RpcMethods, bytesEqual } from "@koecode/koewire";
import { ConnectionError } from "./ConnectionError";
import { type ConnectionLogger, NO_LOGGER } from "./ConnectionLogger";
import { CallError, type ProtocolSession, call } from "./ProtocolSession";
import { type ClientDescription, toClientInfo } from "./SessionContext";
import { Spki, toHex } from "./Spki";

/**
 * What proves the user may pair here: the token `t` of a pairing link. Pairing by the PIN the engine shows
 * (CPace) is `PinClaim` of @koe/engines.
 */
export type PairingCredential = { readonly kind: "token"; readonly token: string };

/** A successful pairing: what the app pins and stores for the engine. */
export interface PairingOutcome {
  /** This client's id on the engine. */
  readonly deviceId: string;
  /** The engine's certificate (DER), from `pairing.claim`'s `engine_certificate`. */
  readonly certificate: Uint8Array;
  /** The SHA-256 of its SPKI: the pin of every later connection. */
  readonly spkiSha256: Uint8Array;
  /** The engine's identity. */
  readonly engine: EngineInfo;
}

/**
 * Pairing on an open, not yet authenticated session (Android's `PairingClaim`, its token part):
 * `pairing.claim {token, device_name, client}`. The certificate the engine returns must then have the
 * SPKI the app expects (the `fp` of the link). Then the caller stores the engine and connects.
 */
export const PairingClaim = {
  /**
   * Claims with `credential` and checks the engine's certificate against `expectedSpkiSha256`. Rejects
   * with a {@link ConnectionError}: `invalid_credentials` (a wrong or used token), `pairing_closed` (no
   * window open), `too_many_attempts`, `pairing_refused`, `pin_rejected` (another certificate), or the
   * connection's error.
   */
  async claim(
    session: ProtocolSession,
    credential: PairingCredential,
    client: ClientDescription,
    expectedSpkiSha256: Uint8Array,
    logger: ConnectionLogger = NO_LOGGER,
  ): Promise<PairingOutcome> {
    let claimed: { deviceId: string; engineCertificate: Uint8Array; engine: EngineInfo };
    try {
      claimed = await call(session, RpcMethods.PairingClaim, {
        token: credential.token,
        deviceName: client.deviceName,
        client: toClientInfo(client),
      });
    } catch (e) {
      if (!(e instanceof CallError)) throw e;
      const error = PairingClaim.errorOf(e);
      logger("pairing_failed", { error: error.kind });
      throw error;
    }
    let spki: Uint8Array;
    try {
      spki = await Spki.sha256(claimed.engineCertificate);
    } catch (e) {
      throw ConnectionError.protocolViolation(`pairing: unreadable engine_certificate (${e instanceof Error ? e.message : String(e)})`);
    }
    if (!bytesEqual(spki, expectedSpkiSha256)) {
      logger("pairing_certificate_mismatch");
      throw ConnectionError.pinRejected(toHex(spki));
    }
    logger("paired", { engine_id: claimed.engine.engineId, device_id: claimed.deviceId });
    return { deviceId: claimed.deviceId, certificate: claimed.engineCertificate, spkiSha256: spki, engine: claimed.engine };
  },

  /** The common error of a failed pairing call. */
  errorOf(e: CallError): ConnectionError {
    switch (e.kind) {
      case "remote": {
        const error = e.error!;
        switch (error.code) {
          case "invalid_credentials":
            return ConnectionError.invalidCredentials(error.message);
          case "pairing_closed":
            return ConnectionError.pairingClosed(error.message);
          case "rate_limited":
            return ConnectionError.tooManyAttempts(error.message, error.retryAfterMs);
          default:
            return ConnectionError.pairingRefused(error.code, error.message);
        }
      }
      case "timeout":
        return ConnectionError.connectionLost(`pairing: no answer in ${e.timeoutMs} ms`, e);
      case "disconnected":
        return e.reason ?? ConnectionError.connectionLost("pairing: disconnected", e);
      case "expired":
        return ConnectionError.connectionLost(e.message, e);
      case "malformed":
        return ConnectionError.protocolViolation(e.message);
    }
  },
} as const;
