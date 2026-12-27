// The desktop account client against the shared loopback simulator.
import { afterAll, beforeAll, describe, expect, it } from "vitest";
import { Account } from "../src/Account";
import { isStripePage } from "../src/StripePage";
import { type BillingLocal, NodeCore, startBillingLocal } from "./billingLocal";

let billing: BillingLocal;
let addresses = 0;

beforeAll(async () => {
  billing = await startBillingLocal();
});

afterAll(async () => {
  await billing?.stop();
});

/** A new address for each test: the service's limits count per address. */
function address(): string {
  return `person${++addresses}-${process.pid}@example.com`;
}

interface App {
  readonly core: NodeCore;
  readonly account: Account;
  readonly opened: string[];
  /** The computer's clock, moved by the test (seconds added). */
  ahead: number;
}

async function app(platform = "linux"): Promise<App> {
  const core = new NodeCore(billing, platform);
  const made: App = {
    core,
    opened: [],
    ahead: 0,
    account: undefined as unknown as Account,
  };
  (made as { account: Account }).account = new Account({
    core,
    label: "Test computer",
    locale: () => "es",
    openUrl: (url) => {
      made.opened.push(url);
      return Promise.resolve();
    },
    now: () => Date.now() + made.ahead * 1000,
  });
  await made.account.load();
  return made;
}

async function signIn(target: App, email: string): Promise<void> {
  await target.account.startSignIn(email);
  expect(target.account.view.value.step).toEqual({ kind: "code", email });
  await target.account.finishSignIn(await billing.lastCode(email));
}

async function until(check: () => boolean, ms = 60_000): Promise<void> {
  const end = Date.now() + ms;
  while (!check()) {
    if (Date.now() > end) throw new Error("timed out");
    await new Promise((r) => setTimeout(r, 100));
  }
}

describe("signing in", () => {
  it("opens the account of a new address at the right code, without Pro", async () => {
    const a = await app();
    const email = address();
    await signIn(a, email);
    expect(a.account.view.value).toMatchObject({ state: "no_pro", email, failure: null, step: { kind: "address" } });
    expect(a.account.view.value.devices?.map((d) => [d.platform, d.label, d.self])).toEqual([["linux", "Test computer", true]]);
  });

  it("signs in to an account with Pro and shows its date", async () => {
    const email = address();
    await billing.buy(email);
    const a = await app();
    await signIn(a, email);
    const view = a.account.view.value;
    expect(view.state).toBe("pro");
    expect(view.renewsAt ?? view.endsAt).toBeGreaterThan(Date.now() / 1000);
    expect(a.account.state.value).toBe("pro");
  });

  it("refuses a wrong code with the service's single error, and a new code can be asked for", async () => {
    const a = await app();
    const email = address();
    await a.account.startSignIn(email);
    const right = await billing.lastCode(email);
    await a.account.finishSignIn(right === "000000" ? "111111" : "000000");
    expect(a.account.view.value).toMatchObject({ state: "signed_out", failure: "wrong_code", step: { kind: "code", email } });
    await a.account.askCodeAgain();
    const fresh = await billing.lastCode(email);
    await a.account.finishSignIn(fresh);
    expect(a.account.view.value.state).toBe("no_pro");
  });

  it("refuses a text that is not an address before asking", async () => {
    const a = await app();
    await a.account.startSignIn("not an address");
    expect(a.account.view.value).toMatchObject({ failure: "address", step: { kind: "address" } });
  });
});

describe("the service decides Pro", () => {
  const statuses: [string, boolean][] = [
    ["active", true],
    ["trialing", true],
    ["canceled", false],
  ];

  it("follows the service's answer for active, trial and ended subscriptions, and for none", async () => {
    const email = address();
    const accountId = await billing.buy(email);
    const a = await app();
    await signIn(a, email);
    for (const [status, pro] of statuses) {
      await billing.control("/_local/subscription", { account_id: accountId, status });
      await a.account.refresh();
      expect([status, a.account.view.value.state]).toEqual([status, pro ? "pro" : "no_pro"]);
    }
    const none = await app();
    await signIn(none, address());
    expect(none.account.view.value.state).toBe("no_pro");
  });
});

describe("the sixth installation and the account's apps", () => {
  it("refuses a sixth app with the account's apps, and lets it in with the same code and a replacement", async () => {
    const email = address();
    await billing.buy(email);
    const apps: App[] = [];
    for (let i = 0; i < 5; i++) {
      const a = await app(i === 0 ? "linux" : "android");
      await signIn(a, email);
      expect(a.account.view.value.state).toBe("pro");
      apps.push(a);
    }
    const sixth = await app("windows");
    await signIn(sixth, email);
    const refused = sixth.account.view.value;
    expect(refused).toMatchObject({ state: "signed_out", failure: "installation_limit", step: { kind: "code", email } });
    expect(refused.limit?.count).toBe(5);
    expect(refused.limit?.devices).toHaveLength(5);

    const computer = apps[0] as App;
    await computer.account.refresh();
    const phone = computer.account.view.value.devices?.find((d) => d.platform === "android");
    expect(phone).toBeDefined();
    await sixth.account.finishSignIn(await billing.lastCode(email), phone!.id);
    await computer.account.refresh();
    expect(computer.account.view.value.devices).toHaveLength(5);
    expect(computer.account.view.value.devices?.some((d) => d.id === phone!.id)).toBe(false);
    expect(sixth.account.view.value).toMatchObject({ state: "pro", limit: null, failure: null });
  });

  it("signs out an app removed elsewhere at its next call, and itself when it removes itself", async () => {
    const email = address();
    const one = await app();
    const two = await app("windows");
    await signIn(one, email);
    await signIn(two, email);
    await one.account.refresh();
    const other = one.account.view.value.devices?.find((d) => !d.self);
    await one.account.removeDevice(other?.id ?? "");
    await two.account.refresh();
    expect(two.account.view.value.state).toBe("signed_out");
    expect(two.core.record).toBeNull();

    const self = one.account.view.value.devices?.find((d) => d.self);
    await one.account.removeDevice(self?.id ?? "");
    expect(one.account.view.value.state).toBe("signed_out");
    expect(one.core.record).toBeNull();
  });
});

describe("signing out", () => {
  it("forgets the account and its proof", async () => {
    const email = address();
    await billing.buy(email);
    const a = await app();
    await signIn(a, email);
    expect(a.account.state.value).toBe("pro");
    await a.account.signOut();
    expect(a.account.view.value).toMatchObject({ state: "signed_out", email: null });
    expect(a.core.record).toBeNull();
  });

  it("signs every app of the person out everywhere", async () => {
    const email = address();
    const one = await app();
    const two = await app();
    await signIn(one, email);
    await signIn(two, email);
    await one.account.signOutEverywhere();
    expect(one.account.view.value.state).toBe("signed_out");
    await two.account.refresh();
    expect(two.account.view.value.state).toBe("signed_out");
  });
});

describe("without the service", () => {
  it("keeps Pro on a valid proof, then says the service cannot be reached", async () => {
    const email = address();
    await billing.buy(email);
    const a = await app();
    await signIn(a, email);
    a.core.baseUrl = "http://127.0.0.1:9"; // nothing listens there
    await a.account.refresh();
    expect(a.account.view.value.state).toBe("pro");
    a.ahead = 4 * 24 * 3600; // past the proof's 72 hours
    await a.account.refresh();
    expect(a.account.view.value.state).toBe("unreachable");
    // Back with the service: the clock is ahead of it, and its fresh proof is already over by this clock.
    a.core.baseUrl = billing.baseUrl;
    await a.account.refresh();
    expect(a.account.view.value.state).toBe("clock_wrong");
    a.ahead = 0;
    await a.account.refresh();
    expect(a.account.view.value.state).toBe("pro");
  });

  it("decides the stored state at launch without the service", async () => {
    const email = address();
    await billing.buy(email);
    const a = await app();
    await signIn(a, email);
    const relaunched = new Account({ core: a.core, label: null, locale: () => null, openUrl: () => Promise.resolve() });
    a.core.baseUrl = "http://127.0.0.1:9";
    await relaunched.load();
    expect(relaunched.view.value).toMatchObject({ state: "pro", email });
  });
});

describe("buying", () => {
  it("signs in first, opens Checkout on Stripe's page, and unlocks once paid, with the trial counted as Pro", async () => {
    const a = await app();
    const email = address();
    await a.account.getPro("yearly");
    expect(a.opened).toEqual([]);
    await signIn(a, email);
    expect(a.opened).toEqual([]);
    expect(a.account.view.value.details?.trialAvailable).toBe(true);
    expect((await a.account.prices()).yearly.amount).toBeGreaterThan(0);
    await a.account.getPro("yearly");
    expect(a.opened).toHaveLength(1);
    const url = a.opened[0] as string;
    expect(isStripePage(url, "checkout")).toBe(true);
    expect(a.account.view.value).toMatchObject({ state: "no_pro", waitingPayment: true });
    const paid = await billing.control<{ account_id: string; status?: string }>("/_local/checkout/complete", { url, email });
    expect(paid.account_id).toMatch(/\S/);
    await until(() => a.account.view.value.state === "pro");
    await until(() => !a.account.view.value.waitingPayment);
    expect(a.account.view.value.renewsAt).not.toBeNull();
  });

  it("opens the portal of the account on Stripe's page", async () => {
    const email = address();
    await billing.buy(email);
    const a = await app();
    await signIn(a, email);
    await a.account.manage();
    expect(a.opened).toHaveLength(1);
    expect(isStripePage(a.opened[0] as string, "portal")).toBe(true);
  });

  it("is not offered to a phone, which never gets this far", async () => {
    const email = address();
    await billing.buy(email);
    const phone = await app("android");
    await signIn(phone, email);
    await phone.account.manage();
    expect(phone.opened).toEqual([]);
    expect(phone.account.view.value.failure).toBe("other");
  });
});
