import { base64Decode } from "@koecode/koewire";

/**
 * The SHA-256 of a certificate's SubjectPublicKeyInfo: the pin of a paired engine (from the pairing
 * link's `fp`, or from the certificate received while pairing). The engines' certificates are
 * self-signed and their names change between LAN and Tailscale, so the pin is the whole check. The
 * connection itself is pinned by the Rust core; this is for what TypeScript reads (links, `pairing.claim`).
 */
export const Spki = {
  /** Length of a pin, in bytes. */
  PIN_BYTES: 32,

  /**
   * Reads a pin written as 64 hex digits (how the registry stores it) or as base64 / base64url of 32
   * bytes, with or without padding (the link's `fp`); null when it is neither.
   */
  parsePin(text: string): Uint8Array | null {
    const s = text.trim();
    if (s.length === Spki.PIN_BYTES * 2 && /^[0-9a-fA-F]+$/.test(s)) return hexToBytes(s);
    const standard = s.replaceAll("-", "+").replaceAll("_", "/").replace(/=+$/, "");
    const bytes = base64Decode(standard + "=".repeat((4 - (standard.length % 4)) % 4));
    return bytes !== undefined && bytes.length === Spki.PIN_BYTES ? bytes : null;
  },

  /**
   * The short fingerprint shown to the user to compare with the engine's while pairing by PIN: the first
   * 8 bytes of the pin, upper-case hex in groups of four (`1A2B 3C4D 5E6F 7A8B`).
   */
  shortFingerprint(pin: Uint8Array): string {
    return (toHex(pin.slice(0, 8)).toUpperCase().match(/.{1,4}/g) ?? []).join(" ");
  },

  /** The SubjectPublicKeyInfo of an X.509 certificate in DER, as its DER bytes; throws when it is not one. */
  ofCertificate(der: Uint8Array): Uint8Array {
    const certificate = tlv(der, 0, 0x30);
    const tbs = tlv(der, certificate.start, 0x30);
    let at = tbs.start;
    // [0] version, when present.
    if (der[at] === 0xa0) at = tlv(der, at, 0xa0).end;
    // serialNumber, signature, issuer, validity, subject.
    for (const tag of [0x02, 0x30, 0x30, 0x30, 0x30]) at = tlv(der, at, tag).end;
    const spki = tlv(der, at, 0x30);
    if (spki.end > tbs.end) throw new Error("certificate: SubjectPublicKeyInfo out of bounds");
    return der.slice(at, spki.end);
  },

  /** The pin of an X.509 certificate in DER: the SHA-256 of its SubjectPublicKeyInfo. */
  async sha256(certificateDer: Uint8Array): Promise<Uint8Array> {
    // A copy over its own buffer: what `digest` takes.
    const spki = new Uint8Array(Spki.ofCertificate(certificateDer));
    return new Uint8Array(await crypto.subtle.digest("SHA-256", spki));
  },
} as const;

/** One DER element at `at` with tag `tag`: where its content starts and where it ends. */
function tlv(der: Uint8Array, at: number, tag: number): { start: number; end: number } {
  if (der[at] !== tag) throw new Error(`certificate: tag 0x${tag.toString(16)} expected at ${at}`);
  const first = der[at + 1];
  if (first === undefined) throw new Error("certificate: truncated");
  let length = first;
  let start = at + 2;
  if (first >= 0x80) {
    const count = first & 0x7f;
    if (count === 0 || count > 4) throw new Error("certificate: bad length");
    length = 0;
    for (let i = 0; i < count; i++) {
      const byte = der[start + i];
      if (byte === undefined) throw new Error("certificate: truncated");
      length = length * 256 + byte;
    }
    start += count;
  }
  const end = start + length;
  if (end > der.length) throw new Error("certificate: truncated");
  return { start, end };
}

export function toHex(bytes: Uint8Array): string {
  let hex = "";
  for (const byte of bytes) hex += byte.toString(16).padStart(2, "0");
  return hex;
}

/** Hex digits to bytes; throws when `hex` is not hex. */
export function hexToBytes(hex: string): Uint8Array {
  if (hex.length % 2 !== 0 || !/^[0-9a-fA-F]*$/.test(hex)) throw new Error("Not hex");
  const bytes = new Uint8Array(hex.length / 2);
  for (let i = 0; i < bytes.length; i++) bytes[i] = Number.parseInt(hex.slice(i * 2, i * 2 + 2), 16);
  return bytes;
}
