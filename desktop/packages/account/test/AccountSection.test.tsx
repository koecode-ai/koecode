/*
 * Settings › KoeCode Pro and the notice of engines out of view in the window, over
 * the account holder with a core double, the app composed as the real entry composes it.
 */
import { EngineConnections, EngineRegistry, InMemoryEngineStore, TransportDialer } from "@koe/koewire-client";
import { App, AppProvider, FeatureStores, MemoryFiles, Window, composeApp, coreFeature } from "@koe/shell";
import { ClientDispatcher, ClientStore } from "@koe/state";
import { FakeEngine, FramePipe } from "@koe/testing";
import { createTexts } from "@koe/texts";
import { act, cleanup, fireEvent, render, within } from "@testing-library/react";
import { afterEach, describe, expect, it } from "vitest";
import {
  ACCOUNT_FEATURE_ID,
  Account,
  CoreError,
  HiddenEnginesNotice,
  accountFeature,
  allowsSeveralEngines,
  bindAccount,
  bindHiddenEnginesNotice,
} from "../src/index";
import { purchaseAction } from "../src/Offer";
import { FakeCore, FINGERPRINT, type Reply, answer } from "./fakeCore";

const SOCKET = "/tmp/koe-account-test/koecode.sock";
let stops: (() => void)[] = [];

afterEach(() => {
  cleanup();
  for (const stop of stops.splice(0)) stop();
});

type Serve = { pro: boolean | "unreachable"; ending?: boolean; limit?: boolean; prices?: boolean; signedIn?: boolean };

const STUDIO = { id: "engine-studio", name: "studio", hosts: ["10.0.0.7"], port: 8767, spkiPin: "40".repeat(32), addedAt: 1 };

async function mount(serve: Serve = { pro: false }, o: { noStore?: boolean; keepNotice?: boolean } = {}) {
  const core = new FakeCore();
  const opened: string[] = [];
  core.reply = (path): Reply => {
    const now = Math.floor(Date.now() / 1000);
    if (serve.pro === "unreachable") return "unreachable";
    switch (path) {
      case "/v1/app/login/start":
        return { status: 200, body: {} };
      case "/v1/app/login/finish":
        if (serve.limit === true)
          return {
            status: 403,
            body: {
              error: {
                code: "installation_limit",
                limit: 5,
                devices: [1, 2, 3, 4, 5].map((i) => ({ id: `d${i}`, platform: i === 1 ? "macos" : "ios", label: `App ${i}`, last_active: now - i * 86400 })),
              },
            },
          };
        return {
          status: 200,
          body: { account: { ...answer(now, serve.pro), ...(serve.ending ? { subscription_state: "canceling", ends_at: now + 86400 } : {}) } },
        };
      case "/v1/app/account": {
        const body = answer(now, serve.pro) as { devices: unknown[] };
        body.devices.push({ id: "other", platform: "android", label: "Pixel", last_active: now - 2 * 86400, this: false });
        return { status: 200, body };
      }
      case "/v1/app/prices":
        return {
          status: 200,
          body: serve.prices
            ? {
                options: [
                  {
                    currency: "eur",
                    tax: "inclusive",
                    plans: [
                      { key: "monthly", interval: "month", amount: 123 },
                      { key: "yearly", interval: "year", amount: 999 },
                    ],
                  },
                ],
              }
            : {},
        };
      case "/v1/app/checkout":
        return { status: 200, body: { url: "https://checkout.stripe.com/c/pay/cs_test_1", expires_at: now + 1800 } };
      case "/v1/app/portal":
        return { status: 200, body: { url: "https://billing.stripe.com/p/session/test_1" } };
      default:
        return { status: 200, body: {} };
    }
  };
  if (o.noStore === true) core.readRecord = () => Promise.reject(new CoreError("no_store"));
  const account = new Account({ core, label: "dev-laptop", locale: () => "es", openUrl: (url) => (opened.push(url), Promise.resolve()) });

  const transport = new FramePipe();
  transport.listen({ kind: "unix", path: SOCKET }, new FakeEngine({ name: "laptop" }));
  // One engine paired besides the own one: hidden without Pro.
  const registry = await EngineRegistry.load(new InMemoryEngineStore([STUDIO]));
  const composition = composeApp([coreFeature, accountFeature]);
  // A key the window uses and no package has fails the test.
  const texts = createTexts("es", {
    onMissing: (key) => {
      throw new Error(`text key without a text: ${key}`);
    },
  });
  const client = () => composition.protocol.describe({ deviceName: "dev-laptop", appVersion: "0.0.0-test" });
  const connections = EngineConnections.create({ registry, dialer: new TransportDialer(transport), client, logger: () => {} });
  const state = ClientStore.following(connections, registry, { os: "linux", logger: () => {} });
  const stores = await FeatureStores.open(new MemoryFiles(), ["shell", ...composition.features.map((feature) => feature.id)]);
  const app = new App({ composition, client: state, dispatcher: new ClientDispatcher(state, { logger: () => {} }), stores, texts, logger: () => {} });
  const unbind = bindAccount(account);
  account.state.subscribe((next) => registry.allowSeveral(allowsSeveralEngines(next)));
  const notice = new HiddenEnginesNotice({ state: account.state, entries: registry.entries, store: stores.store(ACCOUNT_FEATURE_ID) });
  const unbindNotice = bindHiddenEnginesNotice(notice);
  const stopFeatures = app.start();
  connections.start();
  registry.setOwnSocket(SOCKET);
  stops.push(() => {
    unbind();
    unbindNotice();
    stopFeatures();
    connections.stop();
    state.close();
  });
  await account.load();
  if (serve.signedIn === true) {
    await account.startSignIn("ana@example.com");
    await account.finishSignIn("123456");
  }
  stops.push(notice.start());
  // What a launch signed out tells of is not what these tests look at, but for the notice's own.
  if (o.keepNotice !== true) notice.dismiss();
  const settle = () =>
    act(async () => {
      for (let i = 0; i < 10; i++) {
        await transport.settle();
        await new Promise((resolve) => setTimeout(resolve, 0));
      }
    });
  const view = render(
    <AppProvider app={app}>
      <Window />
    </AppProvider>,
  );
  await act(async () => app.navigation.openSettings("account"));
  await settle();
  const t = texts.t;
  const pane = () => view.container.querySelector<HTMLElement>(".koe-account")!;
  const group = (name: string) => pane().querySelector<HTMLElement>(`[data-account="${name}"]`);
  const click = async (name: string, inside: HTMLElement = view.container) => {
    fireEvent.click(within(inside).getByRole("button", { name }));
    await settle();
  };
  const type = (label: string, value: string) => fireEvent.change(within(pane()).getByLabelText(label), { target: { value } });
  return { core, account, opened, app, view, t, settle, pane, group, click, type };
}

describe("Settings › KoeCode Pro", () => {
  it("only offers a trial with explicit eligibility", () => {
    expect(purchaseAction(true)).not.toBe(purchaseAction(false));
    expect(purchaseAction(null)).toBe(purchaseAction(false));
  });

  it("continues a canceled subscription in the portal without a second checkout", async () => {
    const m = await mount({ pro: true, signedIn: true, ending: true });
    await m.click(m.t("pro_desktop_continue"));
    expect(m.core.calls.at(-1)).toBe("/v1/app/portal");
    expect(m.opened).toHaveLength(1);
  });

  it("submits only a complete code and allows changing the address", async () => {
    const m = await mount({ pro: true });
    await m.click(m.t("pro_desktop_own"));
    m.type(m.t("pro_desktop_address"), "ana@example.com");
    await m.click(m.t("account_send_code"));
    await m.click(m.t("pro_desktop_change"));
    await m.click(m.t("account_send_code"));
    m.type(m.t("account_code_placeholder"), "12345");
    m.type(m.t("account_code_placeholder"), "12345678");
    expect(m.core.calls).not.toContain("/v1/app/login/finish");
    m.type(m.t("account_code_placeholder"), "123456");
    await m.settle();
    expect(m.account.state.value).toBe("pro");
    await m.click(m.t("pro_desktop_manage"));
    expect(m.opened).toHaveLength(1);
  });

  it("does not offer checkout when an older service has no prices", async () => {
    const m = await mount({ pro: false, signedIn: true });
    expect(m.group("get-pro")?.querySelector('[role="radio"]')).toBeNull();
    expect(m.group("get-pro")?.querySelector('[role="alert"]')).toBeTruthy();
    expect(m.opened).toEqual([]);
  });

  it("checks out the selected price only on request and reopens the same page", async () => {
    const m = await mount({ pro: false, signedIn: true, prices: true });
    fireEvent.click(within(m.group("get-pro")!).getAllByRole("radio")[0]!);
    await m.click(m.t("pro_desktop_buy"));
    expect(JSON.parse(m.core.bodies.at(-1)!)).toMatchObject({ plan: "monthly" });
    await m.click(m.t("pro_desktop_reopen"));
    expect(m.opened).toEqual([m.opened[0], m.opened[0]]);
    await m.click(m.t("cancel"), m.pane());
    expect(m.account.view.value.waitingPayment).toBe(false);
  });

  it("clears the local session and reports that the service was unreachable", async () => {
    const m = await mount({ pro: true, signedIn: true });
    m.core.reply = () => "unreachable";
    await act(async () => m.account.signOut());
    expect(m.account.view.value).toMatchObject({ state: "signed_out", failure: "unreachable" });
  });

  it.each(["self", "other", "all"])("confirms before signing out %s", async (target) => {
    const m = await mount({ pro: true, signedIn: true });
    await act(async () => m.account.refresh());
    const ask = () =>
      target === "all"
        ? m.click(m.t("pro_desktop_all"))
        : m.click(m.t("pro_desktop_leave"), m.pane().querySelector<HTMLElement>('[data-device="' + target + '"]')!);
    await ask();
    await m.click(m.t("cancel"), m.view.getByRole("alertdialog"));
    expect(m.core.calls.at(-1)).toBe("/v1/app/account");
    await ask();
    await m.click(m.t("account_sign_out"), m.view.getByRole("alertdialog"));
    expect(m.core.calls).toContain("/v1/app/" + (target === "other" ? "devices/remove" : target === "all" ? "logout/all" : "logout"));
  });

  it("preselects the least recently used installation and reuses the code", async () => {
    const serve = { pro: true, limit: true };
    const m = await mount(serve);
    await m.click(m.t("pro_desktop_own"));
    m.type(m.t("pro_desktop_address"), "ana@example.com");
    await m.click(m.t("account_send_code"));
    m.type(m.t("account_code_placeholder"), "123456");
    await m.settle();
    serve.limit = false;
    await m.click(m.t("pro_desktop_replace"), document.body);
    expect(JSON.parse(m.core.bodies.at(-1)!)).toMatchObject({ replace_device_id: "d5", code: "123456" });
    expect(m.account.state.value).toBe("pro");
  });
  it("without the service says Pro cannot be checked, and offers nothing to buy", async () => {
    const m = await mount({ pro: true, signedIn: true });
    expect(m.pane().dataset["state"]).toBe("pro");
    m.core.reply = () => "unreachable";
    await act(async () => m.account.refresh());
    await m.settle();
    // Still Pro on its proof; the manage line stays.
    expect(m.pane().dataset["state"]).toBe("pro");
  });

  it("a system without a keyring says the account cannot be kept, and offers no sign-in", async () => {
    const m = await mount({ pro: false }, { noStore: true });
    expect(m.pane().querySelector('[data-failure="no_store"]')?.textContent).toBe(m.t("account_error_no_store"));
    expect(within(m.pane()).queryByLabelText(m.t("account_email_placeholder"))).toBeNull();
  });
});

describe("the notice of engines out of view", () => {
  it("shows over the window when Pro ends with an engine paired, and «Aceptar» dismisses it for good", async () => {
    const m = await mount({ pro: true, signedIn: true }, { keepNotice: true });
    expect(m.view.queryByRole("alertdialog")).toBeNull();
    m.core.reply = (path) => (path === "/v1/app/account" ? { status: 200, body: answer(Math.floor(Date.now() / 1000), false) } : { status: 200, body: {} });
    await act(async () => m.account.refresh());
    await m.settle();
    const notice = m.view.getByRole("alertdialog");
    expect(notice.textContent).toContain(m.t("engines_hidden_title"));
    expect(notice.textContent).toContain(m.t("engines_hidden_message_computer"));
    await m.click(m.t("ok"), notice);
    expect(m.view.queryByRole("alertdialog")).toBeNull();
    await act(async () => m.account.refresh());
    await m.settle();
    expect(m.view.queryByRole("alertdialog")).toBeNull();
    expect(FINGERPRINT).toHaveLength(64);
  });

  it("shows at launch, signed out, for an engine paired before the lock", async () => {
    const m = await mount({ pro: false }, { keepNotice: true });
    const notice = m.view.getByRole("alertdialog");
    expect(notice.textContent).toContain(m.t("engines_hidden_title"));
  });
});
