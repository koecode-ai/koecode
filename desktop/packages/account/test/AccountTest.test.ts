// The record within the secret store's
// limit, and when the account asks the service. Point 15 is HiddenEnginesNoticeTest's.
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { StateValue } from "@koe/koewire-client";
import { Account, REFRESH_INTERVAL_MS } from "../src/Account";
import { type Reply, FakeCore, answer, proofFor } from "./fakeCore";

const T0 = 1_795_000_000;

function make(core: FakeCore): { account: Account; logs: [string, unknown][] } {
  const logs: [string, unknown][] = [];
  const account = new Account({
    core,
    label: "Test computer",
    locale: () => "en",
    openUrl: () => Promise.resolve(),
    logger: (event, fields) => logs.push([event, fields]),
  });
  return { account, logs };
}

/** A core whose account answers come from `pro()` at the fake clock's time. */
function serving(pro: () => boolean | "unreachable" | "signed_out"): FakeCore {
  const core = new FakeCore();
  core.reply = (path): Reply => {
    const now = Math.floor(Date.now() / 1000);
    const state = pro();
    if (state === "unreachable") return "unreachable";
    if (state === "signed_out") return { status: 401, body: { error: { code: "not_signed_in" } } };
    if (path === "/v1/app/account" || path === "/v1/app/login/finish") {
      const body = answer(now, state);
      return { status: 200, body: path === "/v1/app/account" ? body : { account: body } };
    }
    return { status: 200, body: { expires_at: now + 600 } };
  };
  return core;
}

async function signedIn(account: Account): Promise<void> {
  await account.load();
  await account.startSignIn("ana@example.com");
  await account.finishSignIn("123 456");
}

beforeEach(() => {
  vi.useFakeTimers({ now: T0 * 1000 });
});

afterEach(() => {
  vi.useRealTimers();
});

describe("the account record", () => {
  it("keeps the trial alongside the proof when reopening offline, without caching devices or offers", async () => {
    const core = serving(() => true);
    const { account } = make(core);
    core.reply = () => ({
      status: 200,
      body: { account: { ...answer(T0, true), subscription_state: "trialing", trial_ends_at: T0 + 86000, trial_available: false } },
    });
    await signedIn(account);
    const next = make(core).account;
    core.reply = () => "unreachable";
    await next.load();
    await next.refresh();
    expect(next.view.value).toMatchObject({
      state: "pro",
      devices: null,
      details: { subscription: "trialing", trialEnds: T0 + 86000, trialAvailable: null },
    });
  });
  it("fits the secret store's limit with the longest address and a proof", async () => {
    const core = serving(() => true);
    const { account } = make(core);
    await account.load();
    await account.startSignIn(`${"a".repeat(64)}@${"b".repeat(180)}.example.com`);
    core.reply = () => ({ status: 200, body: { account: answer(T0, true, `${"a".repeat(64)}@${"b".repeat(180)}.example.com`) } });
    await account.finishSignIn("123456");
    expect(account.view.value.state).toBe("pro");
    expect(new TextEncoder().encode(core.record ?? "").length).toBeLessThan(2_560 - 400);
    expect(core.record).not.toContain("devices");
  });
});

describe("when it asks the service", () => {
  it("asks at start, every 12 hours, when the window comes to the front and when the proof stops counting", async () => {
    let pro = true;
    const core = serving(() => pro);
    const { account } = make(core);
    await signedIn(account);
    core.calls.length = 0;
    const front = new StateValue(false);
    const stop = account.start(front);
    await vi.advanceTimersByTimeAsync(0);
    expect(core.calls).toEqual(["/v1/app/account"]);
    front.set(true);
    await vi.advanceTimersByTimeAsync(0);
    expect(core.calls).toHaveLength(2);
    front.set(false);
    await vi.advanceTimersByTimeAsync(REFRESH_INTERVAL_MS);
    expect(core.calls.length).toBeGreaterThanOrEqual(3);
    // The service now unreachable: past the proof's end (72 h + skew) the state is unreachable, never no_pro.
    core.reply = () => "unreachable";
    const before = core.calls.length;
    await vi.advanceTimersByTimeAsync(73 * 3600 * 1000);
    expect(core.calls.length).toBeGreaterThan(before);
    expect(account.view.value.state).toBe("unreachable");
    pro = false;
    stop();
    const stopped = core.calls.length;
    await vi.advanceTimersByTimeAsync(REFRESH_INTERVAL_MS * 2);
    expect(core.calls).toHaveLength(stopped);
  });

  it("never asks while signed out", async () => {
    const core = serving(() => true);
    const { account } = make(core);
    await account.load();
    const stop = account.start();
    await vi.advanceTimersByTimeAsync(REFRESH_INTERVAL_MS * 2);
    expect(core.calls).toEqual([]);
    stop();
  });
});

describe("the record at launch", () => {
  it("starts from the stored record at launch, before any answer", async () => {
    const core = serving(() => "unreachable");
    core.record = JSON.stringify({
      version: 1,
      email: "ana@example.com",
      renews_at: null,
      ends_at: null,
      proof: JSON.stringify(proofFor(T0, T0 + 3600)),
      reached: true,
      server_time: T0,
    });
    const { account } = make(core);
    await account.load();
    expect(account.view.value).toMatchObject({ state: "pro", email: "ana@example.com" });
    expect(core.calls).toEqual([]);
  });
});

describe("waiting for a payment", () => {
  function buying(after: () => Reply | null): { core: FakeCore; opened: string[]; account: Account } {
    let pro = false;
    const core = serving(() => pro);
    const base = core.reply;
    core.reply = (path, body) => {
      if (path === "/v1/app/checkout")
        return { status: 200, body: { url: "https://checkout.stripe.com/c/pay/cs_test_1", expires_at: Math.floor(Date.now() / 1000) + 1800 } };
      if (path === "/v1/app/account") {
        const special = after();
        if (special !== null) return special;
      }
      return base(path, body);
    };
    const opened: string[] = [];
    const account = new Account({ core, label: null, locale: () => "es", openUrl: (url) => (opened.push(url), Promise.resolve()) });
    void pro;
    return { core, opened, account };
  }

  it("asks at growing intervals until the page expires, then says no payment arrived", async () => {
    const { core, opened, account } = buying(() => null);
    await signedIn(account);
    await account.getPro("monthly");
    expect(opened).toEqual(["https://checkout.stripe.com/c/pay/cs_test_1"]);
    expect(account.view.value.waitingPayment).toBe(true);
    core.calls.length = 0;
    await vi.advanceTimersByTimeAsync(5_000);
    expect(core.calls).toEqual(["/v1/app/account"]);
    await vi.advanceTimersByTimeAsync(9_000);
    expect(core.calls).toHaveLength(1);
    await vi.advanceTimersByTimeAsync(1_000);
    expect(core.calls).toHaveLength(2);
    await vi.advanceTimersByTimeAsync(31 * 60 * 1000);
    expect(account.view.value).toMatchObject({ waitingPayment: false, failure: "no_payment", state: "no_pro" });
    const after = core.calls.length;
    await vi.advanceTimersByTimeAsync(10 * 60 * 1000);
    expect(core.calls, "no more asking").toHaveLength(after);
  });

  it("stops on a lasting error, and when the person cancels", async () => {
    let lasting = false;
    const { core, account } = buying(() => (lasting ? { status: 400, body: { error: { code: "bad_request" } } } : null));
    await signedIn(account);
    await account.getPro("yearly");
    lasting = true;
    core.calls.length = 0;
    await vi.advanceTimersByTimeAsync(5_000);
    expect(core.calls).toEqual(["/v1/app/account"]);
    expect(account.view.value.waitingPayment).toBe(false);
    await vi.advanceTimersByTimeAsync(10 * 60 * 1000);
    expect(core.calls).toHaveLength(1);

    lasting = false;
    await account.getPro("yearly");
    expect(account.view.value.waitingPayment).toBe(true);
    account.stopWaiting();
    expect(account.view.value.waitingPayment).toBe(false);
    core.calls.length = 0;
    await vi.advanceTimersByTimeAsync(10 * 60 * 1000);
    expect(core.calls).toEqual([]);
  });

  it("opens no page that is not Stripe's checkout", async () => {
    const { core, opened, account } = buying(() => null);
    const base = core.reply;
    core.reply = (path, body) =>
      path === "/v1/app/checkout" ? { status: 200, body: { url: "https://evil.example/pay", expires_at: T0 + 1800 } } : base(path, body);
    await signedIn(account);
    await account.getPro("monthly");
    expect(opened).toEqual([]);
    expect(account.view.value).toMatchObject({ failure: "untrusted_page", waitingPayment: false });
  });
});
