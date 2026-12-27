/*
 * Pairing by PIN on an open, not yet authenticated session (the PIN part of Android's `PairingClaim`): the PIN never
 * travels. `pairing.pin_exchange {sid, share, device_name, client}` and `pairing.pin_confirm {confirmation}` run
 * CPace bound to the connection's two certificates (PinExchange), and the engine's `Tb` and its `engine_certificate`
 * (which must be the one seen in TLS) are checked before anything is returned. The token claim is the client's
 * (`PairingClaim` of @koe/koewire-client); both end in the same PairingOutcome and the same errors.
 */
import {
  CallError,
  type ClientDescription,
  ConnectionError,
  type ConnectionLogger,
  NO_LOGGER,
  type PairingOutcome,
  PairingClaim,
  type PeerCertificates,
  type ProtocolSession,
  Spki,
  call,
  toClientInfo,
  toHex,
} from "@koe/koewire-client";
import { RpcMethods, bytesEqual } from "@koecode/koewire";
import { InvalidShareError, PinInitiator } from "./PinExchange";

/** Makes the exchange of one claim; the tests give one that keeps it, to see it wiped. */
export type PinExchangeFactory = (pin: string, serverCertificateDer: Uint8Array, clientCertificateDer: Uint8Array) => PinInitiator;

const newExchange: PinExchangeFactory = (pin, server, client) => PinInitiator.create(pin, server, client);

export interface PinClaimOptions {
  readonly logger?: ConnectionLogger;
  /** Makes the exchange (PinInitiator.create unless said). */
  readonly exchangeOf?: PinExchangeFactory;
  /**
   * Hears whether the engine holds an exchange of this connection that no `pairing.pin_confirm` has used: true once
   * it answers `pairing.pin_exchange`, false once it answers `pairing.pin_confirm` (whatever it answers). Only while
   * it is false may the same connection start another exchange: the engine answers a second one `invalid_params` and
   * abandons both.
   */
  readonly onPending?: (pending: boolean) => void;
}

export const PinClaim = {
  /**
   * Claims with `pin` on `session`, whose TLS showed `certificates`, and checks the engine's certificate against
   * `expectedSpkiSha256` (the one the user compared). Rejects with a {@link ConnectionError}: `invalid_credentials` (a wrong PIN, or a machine in the middle that relays to the engine), `pairing_not_verified`
   * (the engine's confirmation or certificate does not check, or its share is unusable), `pairing_closed`,
   * `too_many_attempts`, `pairing_refused`, `pin_rejected`, `handshake_failed` (no certificates: nothing is sent) or
   * the connection's error. The exchange is wiped whatever happens. The PIN is never logged nor sent.
   */
  async claim(
    session: ProtocolSession,
    pin: string,
    client: ClientDescription,
    certificates: PeerCertificates | null,
    expectedSpkiSha256: Uint8Array,
    options: PinClaimOptions = {},
  ): Promise<PairingOutcome> {
    const logger = options.logger ?? NO_LOGGER;
    const onPending = options.onPending ?? (() => {});
    if (certificates === null) throw ConnectionError.handshakeFailed("No TLS certificates for the PIN exchange");
    const fail = (error: ConnectionError): ConnectionError => {
      logger("pairing_failed", { error: error.kind });
      return error;
    };
    const exchange = (options.exchangeOf ?? newExchange)(pin, certificates.server, certificates.client);
    let claimed: { deviceId: string; engineCertificate: Uint8Array; engine: PairingOutcome["engine"] };
    let confirming = false;
    try {
      logger("pairing_pin_exchange", {});
      const answer = await call(session, RpcMethods.PairingPinExchange, {
        sid: exchange.sessionId,
        share: exchange.share,
        deviceName: client.deviceName,
        client: toClientInfo(client),
      });
      onPending(true);
      let ta: Uint8Array;
      try {
        ta = exchange.confirm(answer.share);
      } catch (e) {
        if (!(e instanceof InvalidShareError)) throw e;
        // Without pairing.pin_confirm: the engine keeps the exchange (and counts it failed when the connection ends).
        throw fail(ConnectionError.pairingNotVerified(`pairing.pin_exchange: unusable engine share (${e.message})`));
      }
      confirming = true;
      const result = await call(session, RpcMethods.PairingPinConfirm, { confirmation: ta });
      onPending(false);
      if (!exchange.verify(result.confirmation)) {
        throw fail(ConnectionError.pairingNotVerified("pairing.pin_confirm: the engine's confirmation does not match"));
      }
      if (!bytesEqual(result.engineCertificate, certificates.server)) {
        throw fail(ConnectionError.pairingNotVerified("pairing.pin_confirm: engine_certificate is not the certificate of the TLS handshake"));
      }
      claimed = result;
    } catch (e) {
      if (!(e instanceof CallError)) throw e;
      // Any answer to pairing.pin_confirm uses the exchange; a timeout or a cut leaves it to the connection's end.
      if (confirming && (e.kind === "remote" || e.kind === "malformed")) onPending(false);
      throw fail(PairingClaim.errorOf(e));
    } finally {
      exchange.abandon();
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
} as const;
