/*
 * The account of the screenshot harness, in place of the core's koe-account:
 * the installation key is a WebCrypto P-256 key of the page and the record lives in memory.
 *
 * - `pro` (the sample world's): the person has Pro and the service is not asked. The record holds a proof the page
 *   signs with an Ed25519 key of its own, which is the only key this core's service trusts; the app decides Pro from it
 *   at once, so the screens with several engines show them.
 * - `signed_out`: no account; nothing is asked either.
 * - `billing`: the account simulator, appsim, which the runner starts with `--account` and
 *   puts behind {@link BILLING_ORIGIN} (the page cannot reach it across origins). Its facts come from the runner in
 *   `window.koeBillingLocal`.
 */
import { type AccountCore, type AccountService, CoreError, type CoreResponse, type Installation, engineIdOf } from "@koe/account";
import { ed25519 } from "@noble/curves/ed25519.js";

export type HarnessAccount = "pro" | "signed_out" | "billing";

/** The made-up origin the runner routes to appsim. */
export const BILLING_ORIGIN = "http://appsim.invalid";

/** What the runner tells the page of appsim: its audience and keys (the ready file's). */
export interface BillingLocalFacts {
  readonly audience: string;
  readonly keys: readonly string[];
}

declare global {
  interface Window {
    /** appsim's facts, set by the runner with `--account`. */
    koeBillingLocal?: BillingLocalFacts;
  }
}

const SIGNED_OBJECT = "KoeCode signed object v1\0";
const ENTITLEMENT = "koecode.entitlement.v1";

function base64(bytes: Uint8Array): string {
  let text = "";
  for (const byte of bytes) text += String.fromCharCode(byte);
  return btoa(text);
}

function hex(bytes: Uint8Array): string {
  return [...bytes].map((b) => b.toString(16).padStart(2, "0")).join("");
}

async function sha256(bytes: Uint8Array): Promise<Uint8Array> {
  return new Uint8Array(await crypto.subtle.digest("SHA-256", new Uint8Array(bytes)));
}

/** WebCrypto's ECDSA signature (r ‖ s) as DER, as the service reads it. */
function derOf(raw: Uint8Array): Uint8Array {
  const integer = (part: Uint8Array): number[] => {
    let start = 0;
    while (start < part.length - 1 && part[start] === 0) start++;
    const bytes = [...part.slice(start)];
    if ((bytes[0] ?? 0) & 0x80) bytes.unshift(0);
    return [0x02, bytes.length, ...bytes];
  };
  const body = [...integer(raw.slice(0, 32)), ...integer(raw.slice(32))];
  return new Uint8Array([0x30, body.length, ...body]);
}

export class HarnessAccountCore implements AccountCore {
  private readonly kind: HarnessAccount;
  private readonly platform: string;
  private readonly key: Promise<CryptoKeyPair>;
  private readonly proofKey = ed25519.utils.randomSecretKey();
  private record: string | null = null;
  private seeded = false;

  /** `platform`: what this installation declares (another app of the account, on a screen: `android`). */
  constructor(kind: HarnessAccount, platform = "linux") {
    this.kind = kind;
    this.platform = platform;
    this.key = crypto.subtle.generateKey({ name: "ECDSA", namedCurve: "P-256" }, false, ["sign", "verify"]) as Promise<CryptoKeyPair>;
  }

  service(): Promise<AccountService> {
    if (this.kind === "billing") {
      const facts = window.koeBillingLocal;
      if (facts === undefined) return Promise.reject(new Error("appsim is not running: npm run screenshots -- --account"));
      return Promise.resolve({ audience: facts.audience, keys: facts.keys, allowTestKey: true, platform: this.platform });
    }
    return Promise.resolve({
      audience: "accounts.harness.invalid",
      keys: [`ed25519:${base64(ed25519.getPublicKey(this.proofKey))}`],
      allowTestKey: false,
      platform: this.platform,
    });
  }

  async installation(): Promise<Installation> {
    const spki = new Uint8Array(await crypto.subtle.exportKey("spki", (await this.key).publicKey));
    return { spki, fingerprint: hex(await sha256(spki)) };
  }

  async sign(message: string): Promise<Uint8Array> {
    const raw = await crypto.subtle.sign({ name: "ECDSA", hash: "SHA-256" }, (await this.key).privateKey, new TextEncoder().encode(message));
    return derOf(new Uint8Array(raw));
  }

  async request(path: string, headers: readonly (readonly [string, string])[], body: string): Promise<CoreResponse> {
    const screen = new URLSearchParams(location.search).get("screen");
    if (screen === "account-offline" && path === "/v1/app/account") throw new CoreError("unreachable");
    if (this.kind !== "billing") throw new CoreError("unreachable");
    let response: Response;
    try {
      response = await fetch(`${BILLING_ORIGIN}${path}`, {
        method: "POST",
        headers: [
          ...headers.map(([name, value]) => [name, value] as [string, string]),
          ...(body === "" ? [] : [["Content-Type", "application/json"] as [string, string]]),
        ],
        body: body === "" ? null : body,
      });
    } catch {
      throw new CoreError("unreachable");
    }
    const retry = response.headers.get("Retry-After");
    // Supply invoice and calendar fixtures missing from the local Stripe simulator.
    if (response.ok && path === "/v1/app/login/finish") {
      const result = await response.json();
      const now = result.account.server_time;
      if (screen === "account-trial") Object.assign(result.account, { trial_ends_at: now + 11 * 86400, next_charge: { amount: 2876, currency: "usd" } });
      if (screen === "account-ending") Object.assign(result.account, { subscription_state: "canceling", ends_at: now + 20 * 86400, renews_at: null });
      if (screen === "account-ended") result.account.ended_at = now - 86400;
      return { status: response.status, body: JSON.stringify(result), retryAfter: null };
    }
    return { status: response.status, body: await response.text(), retryAfter: retry === null ? null : Number(retry) };
  }

  async readRecord(): Promise<string | null> {
    if (this.kind === "pro" && !this.seeded) {
      this.seeded = true;
      this.record = await this.proRecord();
    }
    return this.record;
  }

  writeRecord(record: string): Promise<void> {
    this.record = record;
    return Promise.resolve();
  }

  deleteRecord(): Promise<void> {
    this.record = null;
    return Promise.resolve();
  }

  /** The record of the sample world's account with Pro: a proof of 72 hours from now, signed by the page's key. */
  private async proRecord(): Promise<string> {
    const now = Math.floor(Date.now() / 1000);
    const { fingerprint } = await this.installation();
    const fp = new Uint8Array(fingerprint.match(/../g)!.map((pair) => Number.parseInt(pair, 16)));
    const payload = new TextEncoder().encode(
      JSON.stringify({
        engine_id: engineIdOf(fp),
        exp: now + 72 * 3600,
        features: ["multi_engine", "push"],
        iat: now,
        identity: fingerprint,
        kind: "paid",
        typ: ENTITLEMENT,
        v: 1,
      }),
    );
    const kid = hex((await sha256(ed25519.getPublicKey(this.proofKey))).slice(0, 8));
    const signed = new Uint8Array([...new TextEncoder().encode(`${SIGNED_OBJECT}${ENTITLEMENT}\0${kid}\0`), ...payload]);
    const proof = { kid, payload: base64(payload), sig: base64(ed25519.sign(signed, this.proofKey)) };
    return JSON.stringify({
      version: 1,
      email: "sam@example.com",
      renews_at: now + 30 * 86400,
      ends_at: null,
      proof: JSON.stringify(proof),
      reached: true,
      server_time: now,
    });
  }
}
