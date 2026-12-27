/*
 * CPACE-X25519-SHA512 of draft-irtf-cfrg-cpace-21: the pieces the PIN exchange needs (PinExchange.ts), as the
 * engine's `internal/cpace/cpace.go` and Android's `CPace.kt`. The scalar multiplication and the field arithmetic
 * are @noble/curves', the hashes and the HMAC @noble/hashes': nothing here is a curve or a field written by hand.
 * The shared vectors (`protocol/schema/koewire/vectors/pairing-pin.json`) check it.
 */
import { x25519 } from "@noble/curves/ed25519.js";
import { Field, FpIsSquare } from "@noble/curves/abstract/modular.js";
import { bytesToNumberLE, equalBytes } from "@noble/curves/utils.js";
import { hmac } from "@noble/hashes/hmac.js";
import { sha256 as nobleSha256, sha512 as nobleSha512 } from "@noble/hashes/sha2.js";
import { concatBytes } from "@noble/hashes/utils.js";

/** The size of a field element, a scalar and a share. */
export const FIELD_SIZE = 32;
/** `s_in_bytes` of SHA-512: the generator string is padded to one hash block. */
const HASH_BLOCK_SIZE = 128;

const ascii = (text: string): Uint8Array => Uint8Array.from(text, (c) => c.charCodeAt(0));

export const DSI = ascii("CPace255");
const DSI_ISK = ascii("CPace255_ISK");
const MAC_LABEL = ascii("CPaceMac");

/** The field of Curve25519, little-endian as RFC 7748 encodes it. */
const Fp = Field(2n ** 255n - 19n, { isLE: true });
/** The Montgomery coefficient A = 486662 of Curve25519. */
const CURVE_A = 486662n;

/** `prepend_len`: `data` after its length in LEB128. */
export function prependLen(data: Uint8Array): Uint8Array {
  const length: number[] = [];
  let n = data.length;
  do {
    length.push(n < 128 ? n : (n & 0x7f) | 0x80);
    n >>>= 7;
  } while (n !== 0);
  return concatBytes(Uint8Array.from(length), data);
}

/** `lv_cat`: each part after its length. */
export function lvCat(...parts: Uint8Array[]): Uint8Array {
  return concatBytes(...parts.map(prependLen));
}

/** `generator_string(DSI, PRS, CI, sid, s_in_bytes)`, with its zero padding. */
export function generatorString(dsi: Uint8Array, prs: Uint8Array, ci: Uint8Array, sid: Uint8Array, sInBytes = HASH_BLOCK_SIZE): Uint8Array {
  const zpad = Math.max(0, sInBytes - 1 - prependLen(prs).length - prependLen(dsi).length);
  return lvCat(dsi, prs, new Uint8Array(zpad), ci, sid);
}

/** The first 32 bytes of SHA-512 of the generator string: the field element Elligator2 maps. */
export function hashGeneratorString(prs: Uint8Array, ci: Uint8Array, sid: Uint8Array): Uint8Array {
  return sha512(generatorString(DSI, prs, ci, sid)).slice(0, FIELD_SIZE);
}

/** `decodeUCoordinate` of RFC 7748 (bit 255 masked, reduced modulo p). */
function decodeU(u: Uint8Array): bigint {
  const masked = Uint8Array.from(u);
  masked[FIELD_SIZE - 1]! &= 0x7f;
  return Fp.create(bytesToNumberLE(masked));
}

/** `decodeUCoordinate` and back, canonical: the draft's «decoded field element». */
export function decodeEncode(u: Uint8Array): Uint8Array {
  return Fp.toBytes(decodeU(u));
}

/**
 * `map_to_curve_elligator2_curve25519`, the u coordinate only (RFC 9380 §6.7.1, as the engine's):
 * v = −A / (1 + 2r²); v when v³ + Av² + v is a square, −v − A otherwise.
 */
function elligator2(r: bigint): bigint {
  const v = Fp.neg(Fp.div(CURVE_A, Fp.add(Fp.ONE, Fp.mul(2n, Fp.sqr(r)))));
  const gx = Fp.mul(v, Fp.add(Fp.add(Fp.sqr(v), Fp.mul(CURVE_A, v)), Fp.ONE));
  const other = Fp.sub(Fp.neg(v), CURVE_A);
  return Fp.cmov(other, v, FpIsSquare(Fp, gx));
}

/** `calculate_generator`: Elligator2 of the hashed generator string. */
export function calculateGenerator(prs: Uint8Array, ci: Uint8Array, sid: Uint8Array): Uint8Array {
  return Fp.toBytes(elligator2(decodeU(hashGeneratorString(prs, ci, sid))));
}

/**
 * `scalar_mult_vfy`: X25519(`y`, `point`) (RFC 7748, `y` clamped), or null when the result is the neutral element,
 * on which a party aborts. @noble/curves refuses the low-order points before the ladder, which is the same set.
 */
export function scalarMultVfy(y: Uint8Array, point: Uint8Array): Uint8Array | null {
  if (y.length !== FIELD_SIZE || point.length !== FIELD_SIZE) return null;
  try {
    const k = x25519.scalarMult(y, point);
    return k.some((b) => b !== 0) ? k : null;
  } catch {
    return null;
  }
}

/** `ISK = SHA-512(lv_cat(DSI‖"_ISK", sid, K) ‖ transcript_ir(Ya, ADa, Yb, ADb))`. */
export function isk(sid: Uint8Array, k: Uint8Array, ya: Uint8Array, ada: Uint8Array, yb: Uint8Array, adb: Uint8Array): Uint8Array {
  return sha512(concatBytes(lvCat(DSI_ISK, sid, k), lvCat(ya, ada), lvCat(yb, adb)));
}

/** `mac_key = SHA-512("CPaceMac" ‖ sid ‖ ISK)` (§10.4). */
export function macKey(sid: Uint8Array, iskBytes: Uint8Array): Uint8Array {
  return sha512(concatBytes(MAC_LABEL, sid, iskBytes));
}

/** A confirmation tag: `HMAC-SHA-512(mac_key, lv_cat(Y, AD))`. */
export function tag(key: Uint8Array, y: Uint8Array, ad: Uint8Array = new Uint8Array(0)): Uint8Array {
  return hmac(nobleSha512, key, lvCat(y, ad));
}

/** Whether two byte strings are equal, in a time that depends only on their length. */
export function constantTimeEqual(a: Uint8Array, b: Uint8Array): boolean {
  return equalBytes(a, b);
}

export function sha512(data: Uint8Array): Uint8Array {
  return nobleSha512(data);
}

export function sha256(data: Uint8Array): Uint8Array {
  return nobleSha256(data);
}
