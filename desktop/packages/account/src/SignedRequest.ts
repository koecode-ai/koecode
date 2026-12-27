/*
 * A signed request to the accounts service: the string the installation key signs and the
 * four headers that carry the signature. The key itself is the Rust core's (koe-account), which signs the string's
 * bytes; this builds what it signs. The strings are checked against assets/pro/request-cases.json.
 */
import { sha256 } from "@noble/hashes/sha2.js";
import { bytesToHex } from "@noble/hashes/utils.js";
import { toBase64 } from "./ProProof";

const encoder = new TextEncoder();

/** What a request is signed over. */
export interface RequestParts {
  readonly audience: string;
  readonly method: string;
  /** The escaped path as sent, with `?` and the raw query when there is one. */
  readonly pathQuery: string;
  /** The exact body bytes, as text; empty when there is none. */
  readonly body: string;
  /** Unix seconds. */
  readonly timestamp: number;
  readonly nonce: string;
  /** The signing key's fingerprint, 64 lower-case hex. */
  readonly fingerprint: string;
}

/** The canonical string of a signed request (`signed.RequestString`). */
export function requestString(parts: RequestParts): string {
  return [
    "KoeCode signed request v1",
    parts.audience,
    parts.method.toUpperCase(),
    parts.pathQuery,
    bytesToHex(sha256(encoder.encode(parts.body))),
    String(parts.timestamp),
    parts.nonce,
    parts.fingerprint,
  ].join("\n");
}

/** 16 random bytes in base64url without padding: 22 characters of `[A-Za-z0-9_-]`. */
export function newNonce(): string {
  return toBase64(crypto.getRandomValues(new Uint8Array(16))).replace(/\+/g, "-").replace(/\//g, "_").replace(/=+$/, "");
}

/** The headers of a signed request: the key's SPKI (DER), the time, the nonce and the DER signature, all as `assets/signed` reads them. */
export function signatureHeaders(spki: Uint8Array, timestamp: number, nonce: string, signature: Uint8Array): Record<string, string> {
  return {
    "KoeCode-Identity": toBase64(spki),
    "KoeCode-Timestamp": String(timestamp),
    "KoeCode-Nonce": nonce,
    "KoeCode-Signature": toBase64(signature),
  };
}
