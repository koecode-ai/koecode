/*
 * The signed client of the accounts service's app calls: every call is a signed request by the installation key, built here and sent by the core.
 * It turns the service's answers and errors into values; what they mean for the app is the holder's (Account).
 */
import type { AccountCore, AccountService, Installation } from "./AccountCore";
import { newNonce, requestString, signatureHeaders } from "./SignedRequest";

/** One of the account's app installations. */
export interface AccountDevice {
  /** Its key's fingerprint. */
  readonly id: string;
  readonly platform: string;
  readonly label: string | null;
  /** Unix seconds. */
  readonly lastActive: number | null;
  /** This installation. */
  readonly self: boolean;
}

/** The account answer. */
export interface SubscriptionDetails {
  readonly subscription: string | null;
  readonly trialAvailable: boolean | null;
  readonly trialEnds: number | null;
  readonly ended: number | null;
  readonly charge: Money | null;
}

export interface AccountAnswer extends SubscriptionDetails {
  readonly email: string;
  readonly pro: boolean;
  /** Unix seconds; one of the two with Pro, neither without. */
  readonly renewsAt: number | null;
  readonly endsAt: number | null;
  /** The proof of Pro (the envelope's JSON); only with Pro. */
  readonly proof: string | null;
  readonly devices: readonly AccountDevice[];
  /** The service's clock, Unix seconds. */
  readonly serverTime: number;
}

/** The service refused: its error code, and what came with it. */
export class ServiceError extends Error {
  readonly code: string;
  readonly status: number;
  readonly retryAfter: number | null;
  /** `installation_limit`: the account's limit and its installations. */
  readonly limit: number | null;
  readonly devices: readonly AccountDevice[];

  constructor(status: number, code: string, fields: { retryAfter?: number | null; limit?: number | null; devices?: readonly AccountDevice[] } = {}) {
    super(`accounts service: ${code}`);
    this.status = status;
    this.code = code;
    this.retryAfter = fields.retryAfter ?? null;
    this.limit = fields.limit ?? null;
    this.devices = fields.devices ?? [];
  }

  /** Worth asking again later: the service had a problem, or a limit holds for a while. */
  get transient(): boolean {
    return this.status >= 500 || this.code === "rate_limited";
  }
}

/** The checkout the service made: Stripe's URL and when the session expires (Unix seconds). */
export interface Checkout {
  readonly url: string;
  readonly expiresAt: number;
}

export type Plan = "monthly" | "yearly";

const num = (value: unknown): number | null => (typeof value === "number" && Number.isFinite(value) ? value : null);
const text = (value: unknown): string | null => (typeof value === "string" ? value : null);

function devicesOf(raw: unknown): AccountDevice[] {
  if (!Array.isArray(raw)) return [];
  return raw.flatMap((item: unknown) => {
    const d = (typeof item === "object" && item !== null ? item : {}) as Record<string, unknown>;
    const id = text(d["id"]);
    const platform = text(d["platform"]);
    if (id === null || platform === null) return [];
    return [{ id, platform, label: text(d["label"]), lastActive: num(d["last_active"]), self: d["this"] === true }];
  });
}

/** The account answer in `raw`; throws when it is not one. */
export function accountAnswerOf(raw: unknown): AccountAnswer {
  const a = (typeof raw === "object" && raw !== null ? raw : {}) as Record<string, unknown>;
  const email = text(a["email"]);
  const serverTime = num(a["server_time"]);
  if (email === null || serverTime === null || typeof a["pro"] !== "boolean") throw new Error("not an account answer");
  const proof = a["proof"];
  return {
    email,
    pro: a["pro"],
    ...subscriptionDetails(a),
    renewsAt: num(a["renews_at"]),
    endsAt: num(a["ends_at"]),
    proof: typeof proof === "object" && proof !== null ? JSON.stringify(proof) : null,
    devices: devicesOf(a["devices"]),
    serverTime,
  };
}

export class AccountClient {
  private readonly core: AccountCore;
  private readonly now: () => number;
  /** The service's clock minus this computer's, learnt from a `clock_skew` answer. */
  private offset = 0;
  private service: AccountService | null = null;
  private installation: Installation | null = null;

  /** `now`: this computer's clock, Unix seconds. */
  constructor(core: AccountCore, now: () => number = () => Math.floor(Date.now() / 1000)) {
    this.core = core;
    this.now = now;
  }

  /** The build's service (asked once). */
  async serviceInfo(): Promise<AccountService> {
    this.service ??= await this.core.service();
    return this.service;
  }

  /** The installation key's public part, made on first use (asked once). */
  async key(): Promise<Installation> {
    this.installation ??= await this.core.installation();
    return this.installation;
  }

  async startSignIn(email: string, platform: string, label: string | null, locale: string | null): Promise<void> {
    await this.call("/v1/app/login/start", {
      email,
      platform,
      ...(label === null ? {} : { label: label.slice(0, 64) }),
      ...(locale === null ? {} : { locale }),
    });
  }

  /** `email`: the address signed in with, which opens its account on a computer when it has none. */
  async finishSignIn(code: string, email: string, replacement?: string): Promise<AccountAnswer> {
    const answer = (await this.call("/v1/app/login/finish", { code, email, replace_device_id: replacement })) as { account?: unknown };
    return accountAnswerOf(answer.account);
  }

  async account(): Promise<AccountAnswer> {
    return accountAnswerOf(await this.call("/v1/app/account"));
  }

  async removeDevice(id: string): Promise<void> {
    await this.call("/v1/app/devices/remove", { device_id: id });
  }

  async signOut(): Promise<void> {
    await this.call("/v1/app/logout");
  }

  async signOutEverywhere(): Promise<void> {
    await this.call("/v1/app/logout/all");
  }

  async prices(): Promise<Prices> {
    return readPrices(await this.call("/v1/app/prices"));
  }

  async checkout(plan: Plan, locale: string | null): Promise<Checkout> {
    const answer = (await this.call("/v1/app/checkout", { plan, ...(locale === null ? {} : { locale }) })) as Record<string, unknown>;
    const url = text(answer["url"]);
    const expiresAt = num(answer["expires_at"]);
    if (url === null || expiresAt === null) throw new ServiceError(200, "malformed");
    return { url, expiresAt };
  }

  async portal(): Promise<string> {
    const url = text(((await this.call("/v1/app/portal")) as Record<string, unknown>)["url"]);
    if (url === null) throw new ServiceError(200, "malformed");
    return url;
  }

  /** One signed call; on `clock_skew`, once more with the service's time. */
  private async call(path: string, body?: Record<string, unknown>): Promise<unknown> {
    try {
      return await this.send(path, body);
    } catch (e) {
      if (!(e instanceof SkewError)) throw e;
      this.offset = e.serverTime - this.now();
      return this.send(path, body);
    }
  }

  private async send(path: string, body: Record<string, unknown> | undefined): Promise<unknown> {
    const service = await this.serviceInfo();
    const key = await this.key();
    const bodyText = body === undefined ? "" : JSON.stringify(body);
    const timestamp = this.now() + this.offset;
    const nonce = newNonce();
    const signature = await this.core.sign(
      requestString({ audience: service.audience, method: "POST", pathQuery: path, body: bodyText, timestamp, nonce, fingerprint: key.fingerprint }),
    );
    const response = await this.core.request(path, Object.entries(signatureHeaders(key.spki, timestamp, nonce, signature)), bodyText);
    let json: unknown = null;
    if (response.body.trim() !== "") {
      try {
        json = JSON.parse(response.body);
      } catch {
        throw new ServiceError(response.status, response.status >= 500 ? "internal" : "malformed");
      }
    }
    if (response.status >= 200 && response.status < 300) return json ?? {};
    const error = ((json as { error?: unknown } | null)?.error ?? {}) as Record<string, unknown>;
    const code = text(error["code"]) ?? (response.status >= 500 ? "internal" : "unknown");
    const serverTime = num(error["server_time"]);
    if (code === "clock_skew" && serverTime !== null) throw new SkewError(serverTime);
    throw new ServiceError(response.status, code, {
      retryAfter: num(error["retry_after"]) ?? response.retryAfter,
      limit: num(error["limit"]),
      devices: devicesOf(error["devices"]),
    });
  }
}

class SkewError extends Error {
  readonly serverTime: number;
  constructor(serverTime: number) {
    super("clock_skew");
    this.serverTime = serverTime;
  }
}

export interface Money {
  amount: number;
  currency: string;
}
export interface Prices {
  monthly: Money;
  yearly: Money;
  tax: "inclusive" | "exclusive";
}

function money(raw: unknown): Money | null {
  const value = raw as Partial<Money> | null;
  const amount = num(value?.amount);
  const currency = text(value?.currency);
  return amount !== null && Number.isSafeInteger(amount) && amount >= 0 && currency && /^[a-z]{3}$/i.test(currency) ? { amount, currency } : null;
}

function readPrices(raw: unknown): Prices {
  const option = (raw as { options?: { currency?: string; tax?: string; plans?: { key: string; interval: string; amount: number }[] }[] })?.options?.[0];
  const price = (key: Plan, interval: string) =>
    money({
      currency: option?.currency,
      amount: option?.plans?.find((p) => p.key === key && p.interval === interval)?.amount,
    });
  const monthly = price("monthly", "month");
  const yearly = price("yearly", "year");
  const tax = option?.tax;
  if (!monthly || !yearly || (tax !== "inclusive" && tax !== "exclusive")) throw new ServiceError(200, "malformed");
  return { monthly, yearly, tax };
}

export function subscriptionDetails(a: Record<string, unknown>): SubscriptionDetails {
  return {
    subscription: text(a["subscription_state"]),
    trialAvailable: typeof a["trial_available"] === "boolean" ? a["trial_available"] : null,
    trialEnds: num(a["trial_ends_at"]),
    ended: num(a["ended_at"]),
    charge: money(a["next_charge"]),
  };
}
