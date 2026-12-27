/*
 * appsim for the tests (billingLocalProcess.ts), and a core of the account for Node: an installation key of its
 * own (P-256, in memory) and the network, in place of the Rust core's keyring and door.
 */
import { generateKeyPairSync, sign } from "node:crypto";
import { type AccountCore, type AccountService, CoreError } from "../src/AccountCore";
import type { BillingLocal } from "./billingLocalProcess";

export { type BillingLocal, startBillingLocal } from "./billingLocalProcess";

/** A core for Node, as the Rust core answers, over `service` (which the test may point elsewhere: `service.baseUrl`). */
export class NodeCore implements AccountCore {
  readonly key = generateKeyPairSync("ec", { namedCurve: "prime256v1" });
  /** The account record, as the secret store would keep it. */
  record: string | null = null;
  /** Every record written. */
  readonly written: string[] = [];
  baseUrl: string;
  private readonly facts: AccountService;

  constructor(service: BillingLocal, platform = "linux") {
    this.baseUrl = service.baseUrl;
    this.facts = { audience: service.audience, keys: service.keys, allowTestKey: true, platform };
  }

  service(): Promise<AccountService> {
    return Promise.resolve(this.facts);
  }

  async installation() {
    const spki = new Uint8Array(this.key.publicKey.export({ type: "spki", format: "der" }));
    const digest = new Uint8Array(await crypto.subtle.digest("SHA-256", spki));
    return { spki, fingerprint: Buffer.from(digest).toString("hex") };
  }

  sign(message: string): Promise<Uint8Array> {
    return Promise.resolve(new Uint8Array(sign("sha256", Buffer.from(message, "utf8"), { key: this.key.privateKey, dsaEncoding: "der" })));
  }

  async request(path: string, headers: readonly (readonly [string, string])[], body: string) {
    let response: Response;
    try {
      response = await fetch(`${this.baseUrl}${path}`, {
        method: "POST",
        headers: Object.fromEntries([...headers, ...(body === "" ? [] : [["Content-Type", "application/json"] as const])]),
        body,
      });
    } catch {
      throw new CoreError("unreachable");
    }
    const retry = response.headers.get("Retry-After");
    return { status: response.status, body: await response.text(), retryAfter: retry === null ? null : Number(retry) };
  }

  readRecord(): Promise<string | null> {
    return Promise.resolve(this.record);
  }

  writeRecord(record: string): Promise<void> {
    this.record = record;
    this.written.push(record);
    return Promise.resolve();
  }

  deleteRecord(): Promise<void> {
    this.record = null;
    return Promise.resolve();
  }
}
