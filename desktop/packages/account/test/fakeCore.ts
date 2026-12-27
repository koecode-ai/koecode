// A core of the account for the unit tests: a fixed installation, answers the test gives per path, the record in
// memory, and proofs signed by the public test-only key of assets/signed/testdata, read in place.
import { readFileSync } from "node:fs";
import { resolve } from "node:path";
import { ed25519 } from "@noble/curves/ed25519.js";
import { hexToBytes } from "@noble/hashes/utils.js";
import { type AccountCore, type AccountService, CoreError, type CoreResponse } from "../src/AccountCore";
import { engineIdOf, toBase64 } from "../src/ProProof";

const SEED = hexToBytes(readFileSync(resolve(import.meta.dirname, "../../../../assets/signed/testdata/test-only-signing-key.seed"), "utf8").trim());
const TEST_KEY = `ed25519:${toBase64(ed25519.getPublicKey(SEED))}`;
export const FINGERPRINT = "8e33438d5d406e3abe4cadee6a9f195fa160bcf960ef822873ecab9ab9ac4918";

/** A proof of Pro for this installation, signed by the test-only key, from `iat` to `exp` (Unix seconds). */
export function proofFor(iat: number, exp: number, features: readonly string[] = ["multi_engine", "push"]): Record<string, unknown> {
  const fp = hexToBytes(FINGERPRINT);
  const payload = new TextEncoder().encode(
    JSON.stringify({ engine_id: engineIdOf(fp), exp, features, iat, identity: FINGERPRINT, kind: "paid", typ: "koecode.entitlement.v1", v: 1 }),
  );
  const kid = "135547a67a1c85f0";
  const signed = new Uint8Array([...new TextEncoder().encode(`KoeCode signed object v1\0koecode.entitlement.v1\0${kid}\0`), ...payload]);
  return { kid, payload: toBase64(payload), sig: toBase64(ed25519.sign(signed, SEED)) };
}

/** The account answer the service would give at `serverTime`, with or without Pro. */
export function answer(serverTime: number, pro: boolean, email = "ana@example.com"): Record<string, unknown> {
  return {
    email,
    pro,
    renews_at: pro ? serverTime + 30 * 86400 : null,
    ends_at: null,
    ...(pro ? { proof: proofFor(serverTime, serverTime + 72 * 3600) } : {}),
    devices: [{ id: FINGERPRINT, platform: "linux", label: "Test computer", last_active: serverTime, this: true }],
    server_time: serverTime,
  };
}

export type Reply = { status: number; body: unknown } | "unreachable";

export class FakeCore implements AccountCore {
  record: string | null = null;
  readonly calls: string[] = [];
  /** The body of each call, in order. */
  readonly bodies: string[] = [];
  /** What each call answers; `unreachable` throws as the door does. */
  reply: (path: string, body: string) => Reply = () => ({ status: 500, body: {} });

  service(): Promise<AccountService> {
    return Promise.resolve({ audience: "billing.test", keys: [TEST_KEY], allowTestKey: true, platform: "linux" });
  }

  installation() {
    return Promise.resolve({ spki: new Uint8Array(91), fingerprint: FINGERPRINT });
  }

  sign(): Promise<Uint8Array> {
    return Promise.resolve(new Uint8Array([48, 6, 2, 1, 1, 2, 1, 1]));
  }

  request(path: string, _headers: readonly (readonly [string, string])[], body: string): Promise<CoreResponse> {
    this.calls.push(path);
    this.bodies.push(body);
    const reply = this.reply(path, body);
    if (reply === "unreachable") return Promise.reject(new CoreError("unreachable"));
    return Promise.resolve({ status: reply.status, body: JSON.stringify(reply.body), retryAfter: null });
  }

  readRecord(): Promise<string | null> {
    return Promise.resolve(this.record);
  }

  writeRecord(record: string): Promise<void> {
    this.record = record;
    return Promise.resolve();
  }

  deleteRecord(): Promise<void> {
    this.record = null;
    return Promise.resolve();
  }
}
