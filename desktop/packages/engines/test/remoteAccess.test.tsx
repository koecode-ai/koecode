/*
 * Settings › Engines › «Desde cualquier red» in the window, against a fake own engine with remote access (`remote.status`,
 * `remote.set`, `remote.rotate` and `remote.changed`). The app is composed as the real entry composes it, with the engines' services bound as the boot binds them.
 */
import { cutsRoute } from "../src/engine/Connections";
import { EngineConnections, EngineRegistry, InMemoryEngineStore, TransportDialer, reconnectPolicy } from "@koe/koewire-client";
import { App, AppProvider, FeatureStores, MemoryFiles, Window, composeApp, coreFeature } from "@koe/shell";
import { pickOption } from "../../shell/test/selects";
import { textOf } from "@koe/sessions";
import { ClientDispatcher, ClientStore } from "@koe/state";
import { FakeEngine, FakeRpcError, FramePipe, NO_ANSWER } from "@koe/testing";
import { createTexts } from "@koe/texts";
import { RpcMethods } from "@koecode/koewire";
import { act, cleanup, fireEvent, render, within } from "@testing-library/react";
import { afterEach, describe, expect, it, vi } from "vitest";
import { bindEngines, closeLinkDevice, enginesFeature, remoteStateText } from "../src/index";
import { FakeDevices, FakeLocalNetwork, FakeRemoteAccess, type FakeRemoteAccessOptions } from "../src/testing";

const SOCKET = "/tmp/koe-remote-access-test/koecode.sock";

let stops: (() => void)[] = [];

afterEach(() => {
  vi.useRealTimers();
  cleanup();
  for (const stop of stops.splice(0)) stop();
  closeLinkDevice();
});

async function mount(o: { remote?: FakeRemoteAccessOptions; direct?: boolean; failedRead?: boolean; language?: "es" | "en" } = {}) {
  const transport = new FramePipe();
  const remote = new FakeRemoteAccess(o.remote ?? {});
  const devices = new FakeDevices({ remote });
  const local = new FakeLocalNetwork({ enabled: o.direct ?? true });
  const own = new FakeEngine({ name: "laptop", domains: [devices, remote, local] });
  if (o.failedRead) own.handle(RpcMethods.RemoteStatus, () => { throw new FakeRpcError("internal"); });
  transport.listen({ kind: "unix", path: SOCKET }, own);
  const registry = await EngineRegistry.load(new InMemoryEngineStore([]));
  const dialer = new TransportDialer(transport);
  const composition = composeApp([coreFeature, enginesFeature]);
  // A key the window uses and no package has fails the test.
  const texts = createTexts(o.language ?? "es", {
    onMissing: (key) => {
      throw new Error(`text key without a text: ${key}`);
    },
  });
  const client = () => composition.protocol.describe({ deviceName: "dev-laptop", appVersion: "0.0.0-test" });
  const policy = reconnectPolicy({ initialDelayMs: 60_000, maxDelayMs: 600_000 });
  const connections = EngineConnections.create({ registry, dialer, client, policy, logger: () => {} });
  const state = ClientStore.following(connections, registry, { os: "linux", logger: () => {} });
  const dispatcher = new ClientDispatcher(state, { logger: () => {} });
  const stores = await FeatureStores.open(new MemoryFiles(), ["shell", ...composition.features.map((feature) => feature.id)]);
  const app = new App({ composition, client: state, dispatcher, stores, texts, logger: () => {} });
  const unbind = bindEngines({
    registry,
    connections,
    dialer,
    client,
    logger: () => {},
    identity: async () => ({ storage: "keyring", state: "ready" }),
  });
  const stopFeatures = app.start();
  connections.start();
  registry.setOwnSocket(SOCKET);
  stops.push(() => {
    unbind();
    stopFeatures();
    connections.stop();
    state.close();
  });

  const settle = () =>
    act(async () => {
      for (let i = 0; i < 10; i++) {
        await transport.settle();
        await Promise.resolve();
        await new Promise((resolve) => setTimeout(resolve, 0));
      }
    });
  const view = render(
    <AppProvider app={app}>
      <Window />
    </AppProvider>,
  );
  await settle();
  const t = texts.t;
  await act(async () => {
    app.navigate({ kind: "settings", category: "engines" });
    app.navigation.openEnginePage("own");
  });
  await settle();
  const section = () => view.container.querySelector<HTMLElement>('[data-part="connections"]')!;
  const remoteAccess = () => section().querySelector<HTMLElement>(".koe-remote-access");
  const toggle = () => within(remoteAccess()!).getByRole("switch");
  const click = async (element: HTMLElement) => {
    fireEvent.click(element);
    await settle();
  };
  const action = (name: string, root: HTMLElement = section()) => root.querySelector<HTMLElement>(`[data-action="${name}"]`);
  const details = () => remoteAccess()!;
  const ownCalls = (method: { name: string }) => own.calls.filter((call) => call.rpc.method === method.name).length;
  const picker = () => within(section()).getByRole("combobox");
  const pick = async (choice: string) => {
    pickOption(picker(), choice);
    await settle();
  };
  const dialog = () => within(document.body).getByRole("dialog");
  const accept = async (name: string) => click(within(dialog()).getByRole("button", { name }));
  const url = async (value: string) => {
    fireEvent.change(within(dialog()).getByRole("textbox"), { target: { value } });
    await accept(t("save"));
  };
  return { picker, pick, dialog, accept, url, local, own, remote: remote!, app, view, t, settle, section, remoteAccess, toggle, click, action, details, ownCalls };
}

describe("Settings › Engines › «Desde cualquier red»", () => {
  it.each(["es", "en"] as const)("keeps confirmed choices separate from drafts, switch and running state (%s)", async language => {
    const m = await mount({ language });

    expect(m.picker().textContent).toContain(m.t("app_name"));

    await m.pick("own");
    await m.url("http://relay.example");
    expect(m.dialog().textContent).toContain(m.t("remote_access_url_invalid"));
    expect(m.ownCalls(RpcMethods.RemoteSet)).toBe(0);
    await m.url("https://relay.example");
    await m.accept(m.t("cancel"));
    expect(m.ownCalls(RpcMethods.RemoteSet)).toBe(0);
    expect(m.remote.relay.kind).toBe("koecode");
    await m.pick("own");
    await m.url("https://relay.example");
    await m.accept(m.t("engine_card_change"));
    expect(m.picker().textContent).toContain(m.t("remote_access_own"));
    expect(m.section().textContent).toContain("https://relay.example");

    await m.click(within(m.section()).getByRole("button", { name: m.t("edit") }));
    m.remote.setError = new FakeRpcError("unavailable", "opaque");
    await m.url("https://rejected.example");
    await m.accept(m.t("engine_card_change"));
    expect(m.section().textContent).toContain(m.t("remote_access_relay_failed"));
    expect(m.section().textContent).toContain("https://relay.example");
    expect(m.section().textContent).not.toContain("rejected.example");
    m.remote.setError = null;
    await m.pick("koecode");
    await m.accept(m.t("cancel"));
    expect(m.remote.relay.kind).toBe("own");
    await m.pick("koecode");
    await m.accept(m.t("engine_card_change"));
    expect(m.remote.relay.kind).toBe("koecode");
  });

  it("treats a saved none relay as off and restores a usable relay on enabling", async () => {
    const m = await mount({ remote: { relay: { kind: "none" } } });
    expect(m.toggle().getAttribute("aria-checked")).toBe("false");
    expect(m.action("rotate")).toBeNull();
    await m.click(m.toggle());
    expect(m.remote.relay.kind).toBe("koecode");
    expect(m.remote.enabled).toBe(true);
  });

  it("asks before closing the last path locally", async () => {
    const m = await mount({ direct: false });
    await m.click(m.toggle());
    await m.accept(m.t("cancel"));
    expect(m.remote.sets).toEqual([]);
    await m.click(m.toggle());
    await m.accept(m.t("engine_card_disable"));
    expect(m.remote.enabled).toBe(false);
  });

  it.each(["unix","tcp","forward"] as const)("checks both switches against %s", route => {
    expect(cutsRoute(route, {kind:"direct", enabled:false})).toBe(route === "tcp");
    expect(cutsRoute(route, {kind:"remote", enabled:false})).toBe(route === "forward");
  });

  it("waits for both reads before allowing the last path to close and offers retry", async () => {
    const m = await mount({ failedRead: true });
    expect(m.section().textContent).toContain(m.t("connection_settings_read_failed"));
    const direct = within(m.section()).getByRole("switch");
    expect(direct.matches(":disabled, [aria-disabled=true]")).toBe(true);
    m.own.handle(RpcMethods.RemoteStatus, () => ({ status: m.remote.status }));
    await m.click(within(m.section()).getByRole("button", { name: m.t("retry") }));
    expect(direct.matches(":disabled, [aria-disabled=true]")).toBe(false);
    expect(m.toggle().getAttribute("aria-checked")).toBe("true");
  });

  it("shows a fixed relay and a waiting reason and reports a refused change", async () => {
    const m = await mount({ remote: { relayFixed: true, state: "off", reason: textOf("remote_waiting_for_device", undefined, "Waiting") } });
    expect(m.section().textContent).toContain(m.t("remote_access_fixed"));
    expect(m.picker().matches(":disabled, [aria-disabled=true]")).toBe(true);
    expect(m.remoteAccess()?.querySelector('[data-fact="reason"]')?.textContent).toBeTruthy();
    m.remote.setError = new FakeRpcError("unavailable", "opaque");
    await m.click(m.toggle());
    expect(m.toggle().getAttribute("aria-checked")).toBe("true");
    expect(m.section().textContent).toContain(m.t("remote_access_set_failed"));
    expect(m.section().textContent).not.toContain("opaque");
  });

  it("renders the accepted change even when the response closes the connection", async () => {
    const m = await mount();
    const peer = m.own.connection;
    const send = peer.send.bind(peer);
    m.own.handle(RpcMethods.RemoteSet, () => ({ status: { ...m.remote.status, enabled: false, state: "off" as const } }));
    peer.send = frame => {
      send(frame);
      if (frame.message.type === "rpc_result") peer.drop();
    };
    await m.click(m.toggle());
    expect(m.toggle().getAttribute("aria-checked")).toBe("false");
    expect(m.toggle().matches(":disabled, [aria-disabled=true]")).toBe(true);
    expect(m.section().querySelector("[data-failure]")).toBeNull();
  });

  it("shows the engine's setting in one switch with the line on what the relays see and its actual state", async () => {
    const m = await mount();
    expect(m.ownCalls(RpcMethods.RemoteStatus)).toBeGreaterThanOrEqual(1);
    const toggle = m.toggle();
    expect(toggle.getAttribute("aria-checked"), "on, as the engine said").toBe("true");
    expect(m.section().textContent).toContain(m.t("engines_remote_access"));
    expect(m.action("rotate")).not.toBeNull();

    // The address is never shown.
    expect(m.section().textContent).not.toContain(m.remote.address);
  });

  it("an engine that says it is off shows the switch off: the app does not assume it", async () => {
    const m = await mount({ remote: { enabled: false } });
    expect(m.toggle().getAttribute("aria-checked")).toBe("false");
    expect(m.action("rotate")).toBeNull();
  });

  it("turning it off calls remote.set and shows the engine's answer; turning it on again keeps the same address", async () => {
    const m = await mount();
    const address = m.remote.address;
    await m.click(m.toggle());
    expect(m.remote.sets).toEqual([false]);
    expect(m.toggle().getAttribute("aria-checked")).toBe("false");
    expect(m.remoteAccess()!.dataset["remoteAccessState"]).toBe("off");
    await m.click(m.toggle());
    expect(m.remote.sets).toEqual([false, true]);
    expect(m.toggle().getAttribute("aria-checked")).toBe("true");
    expect(m.remote.status.address).toBe(address);
  });

  it("while remote.set is on its way the switch waits for the engine; when it fails, it shows what the engine says and a localized notice", async () => {
    const m = await mount();
    m.remote.setError = new FakeRpcError("internal", "could not save");
    await m.click(m.toggle());
    expect(m.remote.sets).toEqual([false]);
    expect(m.toggle().getAttribute("aria-checked"), "back to the engine's state").toBe("true");
    const notice = m.section().querySelector<HTMLElement>('[data-failure="set"]')!;
    expect(notice.textContent).toContain(m.t("remote_access_set_failed"));
    await m.click(m.action("dismiss-failure")!);
    expect(m.section().querySelector('[data-failure="set"]')).toBeNull();
  });

  it("a remote.set that never answers ends at the app's timeout with the engine's state and the notice", async () => {
    const m = await mount();
    vi.useFakeTimers({ toFake: ["setTimeout", "clearTimeout"] });
    m.own.onRpc(RpcMethods.RemoteSet.name, () => NO_ANSWER);
    fireEvent.click(m.toggle());
    await act(async () => {
      await vi.advanceTimersByTimeAsync(5);
    });
    expect(m.toggle().hasAttribute("disabled") || m.toggle().getAttribute("aria-disabled") === "true", "disabled while it waits").toBe(true);
    expect(m.toggle().getAttribute("aria-checked"), "nothing the engine did not say").toBe("true");
    await act(async () => {
      await vi.advanceTimersByTimeAsync(120_000);
    });
    expect(m.toggle().getAttribute("aria-checked")).toBe("true");
    expect(m.section().querySelector('[data-failure="set"]')?.textContent).toContain(m.t("connection_settings_lost"));
  });

  it("the card says where it stands, with the engine's reason in the app's language", async () => {
    const m = await mount({ remote: { state: "starting" } });
    expect(m.details().querySelector('[data-fact="state"]')?.textContent).toBe(m.t("remote_access_state_starting"));

    m.remote.setState("failed", textOf("remote_relay_unreachable", undefined, "No relay server answers. The engine keeps trying."));
    await m.settle();
    expect(m.details().querySelector('[data-fact="state"]')?.textContent).toBe(m.t("remote_access_state_failed"));
    expect(m.details().querySelector('[data-fact="reason"]')?.textContent).toBe("Ningún relé responde. El motor sigue intentándolo.");
    // On and failing: the section says so, without blocking anything else.
    expect(m.toggle().hasAttribute("disabled")).toBe(false);

    m.remote.setState("failed", textOf("remote_start_failed", { error: "bind: address in use" }, "“From any network” could not start: bind: address in use. The engine keeps trying."));
    await m.settle();
    expect(m.details().querySelector('[data-fact="reason"]')?.textContent).toBe("«Desde cualquier red» no ha podido arrancar: bind: address in use. El motor sigue intentándolo.");

    m.remote.setState("running");
    await m.settle();
    expect(m.details().querySelector('[data-fact="state"]')).toBeNull();
    expect(m.details().querySelector('[data-fact="reason"]')).toBeNull();
  });

  it("«Cambiar la dirección remota» asks first, and rotates only when confirmed", async () => {
    const m = await mount();
    const before = m.remote.address;
    await m.click(m.action("rotate")!);
    let dialog = within(document.body).getByRole("dialog", { name: m.t("remote_access_rotate_confirm_title") });
    expect(dialog.textContent).toContain(m.t("remote_access_rotate_confirm_message"));
    await m.click(within(dialog).getByRole("button", { name: m.t("cancel") }));
    expect(m.remote.rotations).toBe(0);
    expect(within(document.body).queryByRole("dialog", { name: m.t("remote_access_rotate_confirm_title") })).toBeNull();

    await m.click(m.action("rotate")!);
    dialog = within(document.body).getByRole("dialog", { name: m.t("remote_access_rotate_confirm_title") });
    await m.click(within(dialog).getByRole("button", { name: m.t("remote_access_rotate_confirm") }));
    expect(m.remote.rotations).toBe(1);
    expect(m.remote.address).not.toBe(before);
    expect(m.section().querySelector("[data-failure]")).toBeNull();
  });

  it("follows remote.changed from another client without reloading", async () => {
    const m = await mount();
    expect(m.toggle().getAttribute("aria-checked")).toBe("true");
    m.remote.setEnabledElsewhere(false);
    await m.settle();
    expect(m.toggle().getAttribute("aria-checked")).toBe("false");
    m.remote.setEnabledElsewhere(true);
    await m.settle();
    expect(m.toggle().getAttribute("aria-checked")).toBe("true");
    const reads = m.remote.statusCalls;
    m.remote.rotateElsewhere();
    await m.settle();
    expect(m.remote.statusCalls).toBe(reads);
  });
});

describe("remoteStateText", () => {
  it("takes a state the app does not know as «No disponible»", () => {
    expect(remoteStateText("off")).toBe("remote_access_state_off");
    expect(remoteStateText("starting")).toBe("remote_access_state_starting");
    expect(remoteStateText("running")).toBe("remote_access_state_running");
    expect(remoteStateText("failed")).toBe("remote_access_state_failed");
    expect(remoteStateText("paused" as never)).toBe("remote_access_state_failed");
  });
});
