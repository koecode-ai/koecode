/*
 * The KoeWire PIN exchange (`koecode-p4-pin/1`, engine/docs/protocol.md «Pairing by PIN»), as Android's `PinExchange.kt`:
 * CPace with `PRS` = the PIN's six ASCII digits, `CI` = the SHA-256 of the two TLS certificates as each side sees them
 * (channelId), empty `ADa`/`ADb`, then key confirmation with HMAC-SHA-512. A machine in the middle sees other
 * certificates than each end, so the two sides derive different generators and the confirmation fails, even with
 * the right PIN.
 *
 * - PinInitiator, the app (A): `pairing.pin_exchange {sid, share}` → confirm() with the engine's share gives `Ta` for
 *   `pairing.pin_confirm`; verify() checks the engine's `Tb`.
 * - PinResponder, the engine (B), for the fake engines and the tests: built from the client's `sid` and share;
 *   verify() checks `Ta` and gives `Tb`.
 *
 * Nothing secret (the PIN, the scalars, `K`, `ISK`, `mac_key`) leaves these classes: they live in private fields,
 * which neither toString, JSON nor the console show. Each party is used once and wiped after.
 */
import { randomBytes } from "@noble/hashes/utils.js";
import * as CPace from "./CPace";

/** The protocol label at the start of the channel id. */
export const PIN_PROTOCOL = "koecode-p4-pin/1";
export const SID_SIZE = 16;
export const SHARE_SIZE = CPace.FIELD_SIZE;
export const CONFIRMATION_SIZE = 64;

/** Where a party's random bytes come from: the system's, unless a test fixes them. */
export type RandomBytes = (length: number) => Uint8Array;

const EMPTY = new Uint8Array(0);
const ascii = (text: string): Uint8Array => Uint8Array.from(text, (c) => c.charCodeAt(0));

/** `CI = lv_cat("koecode-p4-pin/1", SHA-256(server certificate DER), SHA-256(client certificate DER))`. */
export function channelId(serverCertificateDer: Uint8Array, clientCertificateDer: Uint8Array): Uint8Array {
  return CPace.lvCat(ascii(PIN_PROTOCOL), CPace.sha256(serverCertificateDer), CPace.sha256(clientCertificateDer));
}

/** A share the other side cannot use: wrong length, or of low order (`K` would be the neutral element). */
export class InvalidShareError extends Error {
  constructor(message: string) {
    super(message);
    this.name = "InvalidShareError";
  }
}

/** A party asked for something twice, or out of order. */
export class PinExchangeUsedError extends Error {
  constructor(message: string) {
    super(message);
    this.name = "PinExchangeUsedError";
  }
}

/** The secrets a party holds once derived; for the vectors only (not exported by the package). */
export type ExchangeSecrets = { k: Uint8Array | null; isk: Uint8Array | null; macKey: Uint8Array | null };

let readSecrets: (party: PinParty) => ExchangeSecrets;

/** What both parties keep: once derived, the secrets of the confirmation. */
abstract class PinParty {
  readonly #sid: Uint8Array;
  #y: Uint8Array | null;
  #g: Uint8Array | null;
  #k: Uint8Array | null = null;
  #isk: Uint8Array | null = null;
  #macKey: Uint8Array | null = null;
  #own: Uint8Array | null = null;
  #peer: Uint8Array | null = null;
  #used = false;

  /** This party's share, `Ya` or `Yb`. */
  readonly share: Uint8Array;

  static {
    readSecrets = (party) => ({ k: party.#k, isk: party.#isk, macKey: party.#macKey });
  }

  protected constructor(pin: string, ci: Uint8Array, sid: Uint8Array, y: Uint8Array) {
    this.#sid = sid;
    this.#y = y;
    this.#g = CPace.calculateGenerator(ascii(pin), ci, sid);
    const share = CPace.scalarMultVfy(y, this.#g);
    if (share === null) {
      this.wipe();
      throw new InvalidShareError("own share is the neutral element");
    }
    this.share = share;
  }

  /** Whether the party was used (confirmed and checked, or abandoned): it is then wiped. */
  get used(): boolean {
    return this.#used;
  }

  protected get sid(): Uint8Array {
    return this.#sid;
  }

  protected get derived(): boolean {
    return this.#own !== null;
  }

  protected derive(ya: Uint8Array, yb: Uint8Array, peerShare: Uint8Array): void {
    const k = this.#y === null ? null : CPace.scalarMultVfy(this.#y, peerShare);
    if (k === null) throw new InvalidShareError("low-order share");
    this.#k = k;
    this.#isk = CPace.isk(this.#sid, k, ya, EMPTY, yb, EMPTY);
    this.#macKey = CPace.macKey(this.#sid, this.#isk);
    this.#own = CPace.tag(this.#macKey, this.share);
    this.#peer = CPace.tag(this.#macKey, peerShare);
  }

  /** A copy of this party's own confirmation tag. */
  protected ownTag(): Uint8Array {
    if (this.#own === null) throw new PinExchangeUsedError("PIN exchange not derived");
    return Uint8Array.from(this.#own);
  }

  /** Checks `received` against the tag expected from the other side, in constant time. */
  protected matchesPeer(received: Uint8Array): boolean {
    return this.#peer !== null && CPace.constantTimeEqual(this.#peer, received);
  }

  protected wipe(): void {
    for (const secret of [this.#y, this.#g, this.#k, this.#isk, this.#macKey, this.#own, this.#peer]) secret?.fill(0);
    this.#y = null;
    this.#g = null;
    this.#k = null;
    this.#isk = null;
    this.#macKey = null;
    this.#own = null;
    this.#peer = null;
    this.#used = true;
  }

  toString(): string {
    return `${this.constructor.name}(…)`;
  }

  toJSON(): string {
    return this.toString();
  }
}

/** The app's side (A). */
export class PinInitiator extends PinParty {
  /** With a given `CI`, `sid` and scalar: the shared vectors. */
  static of(pin: string, ci: Uint8Array, sid: Uint8Array, y: Uint8Array): PinInitiator {
    return new PinInitiator(pin, ci, sid, y);
  }

  /** A fresh exchange for `pin` on the connection whose certificates are these (DER, as seen in TLS). */
  static create(pin: string, serverCertificateDer: Uint8Array, clientCertificateDer: Uint8Array, random: RandomBytes = randomBytes): PinInitiator {
    return new PinInitiator(pin, channelId(serverCertificateDer, clientCertificateDer), random(SID_SIZE), random(CPace.FIELD_SIZE));
  }

  /** The session id this side chose: `pairing.pin_exchange.sid`. */
  get sessionId(): Uint8Array {
    return Uint8Array.from(this.sid);
  }

  /**
   * The confirmation `Ta` for the engine's share `Yb` (`pairing.pin_exchange`'s result). Throws InvalidShareError
   * for an unusable share (the exchange is then abandoned), and PinExchangeUsedError when called twice.
   */
  confirm(engineShare: Uint8Array): Uint8Array {
    if (this.used || this.derived) throw new PinExchangeUsedError("PIN exchange already used");
    try {
      if (engineShare.length !== SHARE_SIZE) throw new InvalidShareError(`share of ${engineShare.length} bytes`);
      this.derive(this.share, engineShare, engineShare);
    } catch (error) {
      this.wipe();
      throw error;
    }
    return this.ownTag();
  }

  /** Whether `engineConfirmation` is the `Tb` this exchange expects. Once only: the party is wiped after. */
  verify(engineConfirmation: Uint8Array): boolean {
    if (this.used || !this.derived) throw new PinExchangeUsedError("PIN exchange not confirmed, or already used");
    const ok = this.matchesPeer(engineConfirmation);
    this.wipe();
    return ok;
  }

  /** Abandons the exchange (a call failed, or was cancelled): its secrets are wiped. */
  abandon(): void {
    if (!this.used) this.wipe();
  }
}

/** The engine's side (B), for the fake engines and the tests. */
export class PinResponder extends PinParty {
  /** With a given `CI` and scalar: the shared vectors. */
  static of(pin: string, ci: Uint8Array, sid: Uint8Array, clientShare: Uint8Array, y: Uint8Array): PinResponder {
    return new PinResponder(pin, ci, checkedSid(sid), checkedShare(clientShare), y);
  }

  /**
   * The engine's answer to `pairing.pin_exchange {sid, share}` for `pin`, on the connection whose certificates are
   * these (DER, as the engine sees them). Throws InvalidShareError for a wrong `sid` or an unusable share.
   */
  static create(
    pin: string,
    serverCertificateDer: Uint8Array,
    clientCertificateDer: Uint8Array,
    sid: Uint8Array,
    clientShare: Uint8Array,
    random: RandomBytes = randomBytes,
  ): PinResponder {
    return PinResponder.of(pin, channelId(serverCertificateDer, clientCertificateDer), sid, clientShare, random(CPace.FIELD_SIZE));
  }

  private constructor(pin: string, ci: Uint8Array, sid: Uint8Array, clientShare: Uint8Array, y: Uint8Array) {
    super(pin, ci, sid, y);
    try {
      this.derive(clientShare, this.share, clientShare);
    } catch (error) {
      this.wipe();
      throw error;
    }
  }

  /** `Tb` when `clientConfirmation` is the `Ta` expected; null otherwise (`invalid_credentials`). Once only. */
  verify(clientConfirmation: Uint8Array): Uint8Array | null {
    if (this.used) throw new PinExchangeUsedError("PIN exchange already used");
    const ok = this.matchesPeer(clientConfirmation);
    const tb = this.ownTag();
    this.wipe();
    return ok ? tb : null;
  }
}

/** The secrets a party holds now (null once wiped). For the shared vectors only. */
export function exchangeSecrets(party: PinInitiator | PinResponder): ExchangeSecrets {
  return readSecrets(party);
}

export type { PinParty };

function checkedSid(sid: Uint8Array): Uint8Array {
  if (sid.length !== SID_SIZE) throw new InvalidShareError(`sid of ${sid.length} bytes`);
  return sid;
}

/** `CheckShare`: a share of the right length whose product with a scalar is not the neutral element. */
function checkedShare(share: Uint8Array): Uint8Array {
  if (share.length !== SHARE_SIZE) throw new InvalidShareError(`share of ${share.length} bytes`);
  const probe = new Uint8Array(CPace.FIELD_SIZE);
  probe[0] = 1;
  if (CPace.scalarMultVfy(probe, share) === null) throw new InvalidShareError("low-order share");
  return share;
}
