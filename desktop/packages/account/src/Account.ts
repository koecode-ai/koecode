/*
 * The app's KoeCode account: signing in by address and code (a new address gets its
 * account), the Pro state, the account's apps, signing out, and buying through the service. The one holder of the
 * account in the app: every Pro lock reads only its `state === "pro"`.
 *
 * It asks the service at start, when the window comes to the front, every 12 hours while the app runs, after signing in
 * and a checkout, and when the stored proof stops counting. Nothing waits for it: the own engine connects at once. With
 * the service unreachable a valid stored proof keeps Pro until it expires; then the state is `unreachable`, never
 * `no_pro`. What it keeps (the address, the proof, the dates, what the last call learnt) is the
 * account record, in the system's secret store only; the account's apps are read fresh and never kept.
 */
import { type ConnectionLogger, NO_LOGGER, type ReadonlyState, StateValue } from "@koe/koewire-client";
import {
  type AccountAnswer,
  AccountClient,
  type AccountDevice,
  type Plan,
  type Prices,
  ServiceError,
  type SubscriptionDetails,
  subscriptionDetails,
} from "./AccountClient";
import { type AccountCore, CoreError } from "./AccountCore";
import { type ProState, checkProof, proState, proofEnd } from "./ProProof";
import { checkoutWait, isStripePage } from "./StripePage";

/** How often the app asks the service while it runs. */
export const REFRESH_INTERVAL_MS = 12 * 60 * 60 * 1000;

export type SignInStep = { readonly kind: "address" } | { readonly kind: "code"; readonly email: string };

/** What went wrong, for the screen to say; each has its own text. */
export type AccountFailure =
  | "address"
  | "wrong_code"
  | "unreachable"
  | "clock_wrong"
  | "rate_limited"
  | "installation_limit"
  | "already_entitled"
  | "unknown_plan"
  | "stripe_unavailable"
  | "untrusted_page"
  | "no_payment"
  | "no_store"
  | "other";

/** The account as the screens show it. */
export interface AccountView {
  readonly state: ProState;
  readonly email: string | null;
  /** Unix seconds. */
  readonly renewsAt: number | null;
  readonly endsAt: number | null;
  /** The account's apps, from the last answer of this run; null before one. */
  readonly devices: readonly AccountDevice[] | null;
  readonly step: SignInStep;
  readonly failure: AccountFailure | null;
  /** A sixth sign-in refused: the account's limit and its apps, to pick one to replace. */
  readonly limit: { readonly count: number; readonly devices: readonly AccountDevice[] } | null;
  readonly busy: boolean;
  /** A checkout is open in the browser and the app waits for the payment. */
  readonly waitingPayment: boolean;
  readonly details: SubscriptionDetails | null;
  /** The system has no secret store: the app cannot sign in. */
  readonly noStore: boolean;
}

const SIGNED_OUT: AccountView = {
  state: "signed_out",
  email: null,
  renewsAt: null,
  endsAt: null,
  devices: null,
  step: { kind: "address" },
  failure: null,
  limit: null,
  busy: false,
  waitingPayment: false,
  details: null,
  noStore: false,
};

/** The account record, as the secret store keeps it. */
interface StoredAccount {
  readonly details: SubscriptionDetails;
  readonly version: 1;
  readonly email: string;
  readonly renews_at: number | null;
  readonly ends_at: number | null;
  /** The proof's envelope (JSON); null without Pro. */
  readonly proof: string | null;
  /** The last call got an answer from the service. */
  readonly reached: boolean;
  /** `server_time` of the last answer. */
  readonly server_time: number | null;
}

/** The record in `text`; null when it is not one. */
export function storedAccountOf(text: string | null): StoredAccount | null {
  if (text === null) return null;
  try {
    const r = JSON.parse(text) as Record<string, unknown>;
    if (r["version"] !== 1 || typeof r["email"] !== "string") return null;
    const n = (v: unknown) => (typeof v === "number" ? v : null);
    return {
      version: 1,
      email: r["email"],
      details: subscriptionDetails(r),
      renews_at: n(r["renews_at"]),
      ends_at: n(r["ends_at"]),
      proof: typeof r["proof"] === "string" ? r["proof"] : null,
      reached: r["reached"] === true,
      server_time: n(r["server_time"]),
    };
  } catch {
    return null;
  }
}

/** A text that looks like an e-mail address. */
export function looksLikeAnAddress(text: string): boolean {
  return /^[^\s@]+@[^\s@]+\.[^\s@]+$/.test(text);
}

/** The service's codes are 6 digits; spaces and dashes typed in between are fine. */
export const CODE_DIGITS = 6;

export interface AccountOptions {
  readonly core: AccountCore;
  /** This installation's name in the account's list (the computer's name). */
  readonly label: string | null;
  /** The language of the code e-mail and of Checkout. */
  readonly locale: () => string | null;
  /** Opens a page in the system's browser. */
  readonly openUrl: (url: string) => Promise<void>;
  /** The computer's clock, milliseconds. */
  readonly now?: () => number;
  /** What the account logs: events and state names only, never the address, a code, the key or a proof. */
  readonly logger?: ConnectionLogger;
}

export class Account {
  private readonly core: AccountCore;
  private readonly client: AccountClient;
  private readonly options: AccountOptions;
  private readonly clock: () => number;
  private readonly logger: ConnectionLogger;
  private readonly current = new StateValue<AccountView>(SIGNED_OUT);
  private readonly proState = new StateValue<ProState>("signed_out");
  private stored: StoredAccount | null = null;
  private queue: Promise<unknown> = Promise.resolve();
  private timers: ReturnType<typeof setTimeout>[] = [];
  private proofTimer: ReturnType<typeof setTimeout> | null = null;
  private running = false;
  /** Bumped to end a wait for a payment (signing out, stopping). */
  private generation = 0;

  constructor(options: AccountOptions) {
    this.options = options;
    this.core = options.core;
    this.clock = options.now ?? (() => Date.now());
    this.client = new AccountClient(options.core, () => Math.floor(this.clock() / 1000));
    this.logger = options.logger ?? NO_LOGGER;
  }

  /** The account as the screens show it. */
  get view(): ReadonlyState<AccountView> {
    return this.current;
  }

  /** The Pro state alone, which changes less often: what the engine lock follows. */
  get state(): ReadonlyState<ProState> {
    return this.proState;
  }

  /** Reads the record and decides the state: the first thing the app does with the account. Never calls the service. */
  load(): Promise<void> {
    return this.serial(async () => {
      try {
        this.stored = storedAccountOf(await this.core.readRecord());
      } catch (e) {
        this.stored = null;
        if (e instanceof CoreError && e.kind === "no_store") this.update({ noStore: true });
      }
      await this.decide();
    });
  }

  /**
   * Asks the service now, every 12 hours, when `foreground` turns true and when the stored proof stops counting. The
   * function returned stops it, and any wait for a payment.
   */
  start(foreground?: ReadonlyState<boolean>): () => void {
    this.running = true;
    void this.refresh();
    const every = setInterval(() => void this.refresh(), REFRESH_INTERVAL_MS);
    const stopForeground = foreground?.subscribe((front) => {
      if (front) void this.refresh();
    });
    return () => {
      this.running = false;
      this.generation++;
      clearInterval(every);
      stopForeground?.();
      for (const timer of this.timers) clearTimeout(timer);
      this.timers = [];
      if (this.proofTimer !== null) clearTimeout(this.proofTimer);
      this.proofTimer = null;
    };
  }

  /** Asks the service for the account when signed in; a failure leaves the state as the rule says. */
  refresh(): Promise<void> {
    return this.serial(() => this.ask());
  }

  // Sign-in

  startSignIn(email: string): Promise<void> {
    return this.serial(async () => {
      const address = email.trim();
      if (!looksLikeAnAddress(address)) return this.update({ failure: "address" });
      await this.busy(async () => {
        const service = await this.client.serviceInfo();
        await this.client.startSignIn(address, service.platform, this.options.label, this.options.locale());
        this.update({ step: { kind: "code", email: address }, limit: null });
      });
    });
  }

  /** Finishes the sign-in with the code mailed to the address of the step. */
  finishSignIn(code: string, replacement?: string): Promise<void> {
    return this.serial(async () => {
      const step = this.current.value.step;
      if (step.kind !== "code") return;
      this.update({ limit: null });
      await this.busy(async () => {
        const answer = await this.client.finishSignIn(code.replace(/\D/g, ""), step.email, replacement);
        await this.adopt(answer);
        this.update({ step: { kind: "address" }, limit: null });
        this.logger("account_signed_in", { state: this.current.value.state });
      });
    });
  }

  /** A new code to the same address, after a wrong code or a refusal. */
  askCodeAgain(): Promise<void> {
    const step = this.current.value.step;
    return step.kind === "code" ? this.startSignIn(step.email) : Promise.resolve();
  }

  /** Stops waiting for a payment («Cancel» beside the wait); the browser's page stays as it is. */
  stopWaiting(): void {
    this.generation++;
    this.update({ waitingPayment: false });
  }

  /** Back to the address, to use another one. */
  restartSignIn(): void {
    this.update({ step: { kind: "address" }, failure: null, limit: null });
  }

  // The account

  signOut(): Promise<void> {
    return this.serial(async () => {
      if (this.stored === null) return;
      try {
        await this.client.signOut();
      } catch (e) {
        // Signed out here all the same: the person asked. The service frees it later by inactivity.
        this.logger("account_sign_out_not_told", { reason: reasonOf(e) });
        await this.forget();
        return this.update({ failure: failureOf(e) });
      }
      await this.forget();
    });
  }

  signOutEverywhere(): Promise<void> {
    return this.serial(() =>
      this.busy(async () => {
        await this.client.signOutEverywhere();
        await this.forget();
      }),
    );
  }

  /** Takes an app off the account; this one signs out. */
  removeDevice(id: string): Promise<void> {
    return this.serial(async () => {
      const removed = await this.busy(async () => {
        await this.client.removeDevice(id);
        return true;
      });
      if (removed !== true) return;
      if (id.toLowerCase() === (await this.client.key()).fingerprint) await this.forget();
      else await this.ask();
    });
  }

  // Buying

  prices(): Promise<Prices> {
    return this.client.prices();
  }

  private paymentUrl = "";

  reopen(): Promise<void> {
    return this.serial(() =>
      this.busy(async () => {
        if (this.current.value.waitingPayment) await this.options.openUrl(this.paymentUrl);
      }),
    );
  }
  getPro(plan: Plan): Promise<void> {
    return this.serial(async () => {
      const state = this.current.value.state;
      if (state !== "no_pro" || this.current.value.waitingPayment) return;
      await this.checkout(plan);
    });
  }

  /** «Manage subscription»: Stripe's portal of the account, in the browser. */
  manage(): Promise<void> {
    return this.serial(() =>
      this.busy(async () => {
        const url = await this.client.portal();
        if (!isStripePage(url, "portal")) return this.update({ failure: "untrusted_page" });
        await this.options.openUrl(url);
      }),
    );
  }

  private async checkout(plan: Plan): Promise<void> {
    const checkout = await this.busy(() => this.client.checkout(plan, this.options.locale()));
    if (checkout === undefined) return;
    if (!isStripePage(checkout.url, "checkout")) return this.update({ failure: "untrusted_page" });
    if (
      !(await this.busy(async () => {
        await this.options.openUrl(checkout.url);
        return true;
      }))
    )
      return;
    this.paymentUrl = checkout.url;
    this.update({ waitingPayment: true });
    const generation = this.generation;
    // The wait runs outside the queue, so that the screens stay usable; each call to the service goes through it.
    void this.waitForPayment(checkout.expiresAt, generation);
  }

  private async waitForPayment(expiresAt: number, generation: number): Promise<void> {
    for (let attempt = 0; ; attempt++) {
      await this.sleep(checkoutWait(attempt) * 1000);
      if (generation !== this.generation || this.stored === null) break;
      const lasting = await this.serial(async () => {
        try {
          await this.adopt(await this.client.account());
          return false;
        } catch (e) {
          if (e instanceof ServiceError && e.code === "not_signed_in") await this.forget();
          return !(e instanceof CoreError || (e instanceof ServiceError && e.transient));
        }
      });
      if (lasting || this.current.value.state === "pro" || generation !== this.generation) break;
      if (this.now() > expiresAt) {
        this.update({ failure: "no_payment" });
        break;
      }
    }
    if (generation === this.generation) this.update({ waitingPayment: false });
  }

  // Inside

  private async ask(): Promise<void> {
    if (this.stored === null) return;
    try {
      await this.adopt(await this.client.account());
    } catch (e) {
      if (e instanceof ServiceError && e.code === "not_signed_in") return this.forget();
      if (e instanceof CoreError && e.kind === "unreachable") {
        await this.keep({ ...this.stored, reached: false, server_time: null });
        this.logger("account_unreachable", {});
      } else {
        this.logger("account_refresh_failed", { reason: reasonOf(e) });
      }
      await this.decide();
    }
  }

  /** A fresh answer of the service: kept, and the state decided from it. */
  private async adopt(answer: AccountAnswer): Promise<void> {
    const { subscription, trialAvailable, trialEnds, ended, charge } = answer;
    await this.keep({
      version: 1,
      email: answer.email,
      details: { subscription, trialAvailable, trialEnds, ended, charge },
      renews_at: answer.renewsAt,
      ends_at: answer.endsAt,
      proof: answer.proof,
      reached: true,
      server_time: answer.serverTime,
    });
    this.update({ devices: answer.devices });
    await this.decide();
  }

  /** Decides the state from the record. */
  private async decide(): Promise<void> {
    const stored = this.stored;
    let state: ProState = "signed_out";
    if (stored !== null) {
      let verdict: "valid" | "expired" | "invalid" | "none" = "none";
      if (stored.proof !== null) {
        try {
          const [service, key] = [await this.client.serviceInfo(), await this.client.key()];
          verdict = checkProof(stored.proof, key.fingerprint, service.keys, service.allowTestKey, this.now(), "multi_engine").verdict;
        } catch (e) {
          this.logger("account_proof_unchecked", { reason: reasonOf(e) });
          verdict = "invalid";
        }
      }
      state = proState({ signedIn: true, proof: verdict, reached: stored.reached, serverTime: stored.server_time, now: this.now() });
    }
    const kept = this.stored;
    this.update({
      state,
      email: kept?.email ?? null,
      details: kept?.details ?? null,
      renewsAt: kept?.renews_at ?? null,
      endsAt: kept?.ends_at ?? null,
      ...(kept === null ? { devices: null } : {}),
    });
    if (this.proState.value !== state) {
      this.logger("account_state", { state });
      this.proState.set(state);
    }
    this.watchProof(state === "pro" ? (kept?.proof ?? null) : null);
  }

  /** When the proof stops counting, the service is asked again (and the rule decides without it). */
  private watchProof(proof: string | null): void {
    if (this.proofTimer !== null) clearTimeout(this.proofTimer);
    this.proofTimer = null;
    const end = proof === null ? null : proofEnd(proof);
    if (end === null || !this.running) return;
    this.proofTimer = setTimeout(() => void this.refresh(), Math.max(0, end - this.now()) * 1000 + 1000);
  }

  private async forget(): Promise<void> {
    this.generation++;
    this.stored = null;
    try {
      await this.core.deleteRecord();
    } catch (e) {
      this.logger("account_record_not_deleted", { reason: reasonOf(e) });
    }
    this.update({ ...SIGNED_OUT, noStore: this.current.value.noStore });
    await this.decide();
  }

  private async keep(record: StoredAccount): Promise<void> {
    this.stored = record;
    try {
      const { details, ...base } = record;
      await this.core.writeRecord(
        JSON.stringify({
          ...base,
          subscription_state: details.subscription,
          trial_ends_at: details.trialEnds,
          ended_at: details.ended,
          next_charge: details.charge,
        }),
      );
    } catch (e) {
      this.logger("account_record_not_kept", { reason: reasonOf(e) });
    }
  }

  /** Runs `work` showing the screen busy; a failure becomes the view's failure, and the result is then undefined. */
  private async busy<T>(work: () => Promise<T>): Promise<T | undefined> {
    this.update({ busy: true, failure: null });
    try {
      return await work();
    } catch (e) {
      const failure = failureOf(e);
      if (e instanceof ServiceError && e.code === "installation_limit") this.update({ limit: { count: e.limit ?? e.devices.length, devices: e.devices } });
      if (e instanceof ServiceError && e.code === "not_signed_in") await this.forget();
      if (e instanceof CoreError && e.kind === "no_store") this.update({ noStore: true });
      this.logger("account_failed", { reason: reasonOf(e) });
      this.update({ failure });
      return undefined;
    } finally {
      this.update({ busy: false });
    }
  }

  private serial<T>(work: () => Promise<T>): Promise<T> {
    const run = this.queue.then(work, work);
    this.queue = run.catch(() => {});
    return run;
  }

  private sleep(ms: number): Promise<void> {
    return new Promise((resolve) => {
      const timer = setTimeout(() => {
        this.timers = this.timers.filter((t) => t !== timer);
        resolve();
      }, ms);
      this.timers.push(timer);
    });
  }

  private now(): number {
    return Math.floor(this.clock() / 1000);
  }

  private update(change: Partial<AccountView>): void {
    this.current.set({ ...this.current.value, ...change });
  }
}

/** The failure a screen shows for `e`. */
function failureOf(e: unknown): AccountFailure {
  if (e instanceof CoreError) return e.kind === "unreachable" ? "unreachable" : e.kind === "no_store" ? "no_store" : "other";
  if (!(e instanceof ServiceError)) return "other";
  switch (e.code) {
    case "code_wrong_or_expired":
      return "wrong_code";
    case "bad_request":
      return "address";
    case "rate_limited":
      return "rate_limited";
    case "clock_skew":
      return "clock_wrong";
    case "installation_limit":
    case "already_entitled":
    case "unknown_plan":
    case "stripe_unavailable":
      return e.code;
    default:
      return e.status >= 500 ? "unreachable" : "other";
  }
}

/** What a log may say of a failure: its kind or code, never its text. */
function reasonOf(e: unknown): string {
  if (e instanceof CoreError) return e.kind;
  if (e instanceof ServiceError) return e.code;
  return "error";
}
