// The string an installation key signs, for every row of
// assets/pro/request-cases.json, in place. The signature itself is the core's (koe-account, signs_the_request_cases).
import { sha256 } from "@noble/hashes/sha2.js";
import { bytesToHex } from "@noble/hashes/utils.js";
import { describe, expect, it } from "vitest";
import { fromBase64 } from "../src/ProProof";
import { newNonce, requestString, signatureHeaders } from "../src/SignedRequest";
import { requestCases } from "./assets";

interface RequestCase {
  name: string;
  audience: string;
  method: string;
  path_query: string;
  body: string;
  timestamp: number;
  nonce: string;
  string_to_sign: string;
  string_to_sign_sha256: string;
}

const table = requestCases<{ identity: { spki: string; fingerprint: string }; headers: string[]; cases: RequestCase[] }>();

describe("signed requests", () => {
  it.each(table.cases.map((row) => [row.name, row] as const))("%s", (_name, row) => {
    const text = requestString({
      audience: row.audience,
      method: row.method,
      pathQuery: row.path_query,
      body: row.body,
      timestamp: row.timestamp,
      nonce: row.nonce,
      fingerprint: table.identity.fingerprint,
    });
    expect(text).toBe(row.string_to_sign);
    expect(bytesToHex(sha256(new TextEncoder().encode(text)))).toBe(row.string_to_sign_sha256);
  });

  it("carries the four headers the contract names", () => {
    const headers = signatureHeaders(fromBase64(table.identity.spki), 1795000000, "AAAAAAAAAAAAAAAAAAAAAA", new Uint8Array([48, 6, 2, 1, 1, 2, 1, 1]));
    expect(Object.keys(headers)).toEqual(table.headers);
    expect(headers["KoeCode-Identity"]).toBe(table.identity.spki);
    expect(bytesToHex(sha256(fromBase64(table.identity.spki)))).toBe(table.identity.fingerprint);
  });

  it("makes nonces of 16 random bytes in base64url", () => {
    const nonce = newNonce();
    expect(nonce).toMatch(/^[A-Za-z0-9_-]{22}$/);
    expect(newNonce()).not.toBe(nonce);
  });
});
