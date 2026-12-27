/** Direct controls and the pairing window follow the same engine. */
import { EngineConnections, EngineRegistry, InMemoryEngineStore, OWN_ENGINE_ID, TransportDialer, reconnectPolicy } from "@koe/koewire-client";
import { App, AppProvider, FeatureStores, MemoryFiles, Window, composeApp, coreFeature } from "@koe/shell";
import { ClientDispatcher, ClientStore } from "@koe/state";
import { FakeEngine, FakeRpcError, FramePipe } from "@koe/testing";
import { createTexts } from "@koe/texts";
import { act, cleanup, fireEvent, render, within } from "@testing-library/react";
import { afterEach, describe, expect, it } from "vitest";
import { bindEngines, closeLinkDevice, enginesFeature, linkDeviceFor, openLinkDevice } from "../src/index";
import { FakeDevices, FakeRemoteAccess, FakeLocalNetwork, type FakeLocalNetworkOptions } from "../src/testing";

const SOCKET = "/tmp/koe-local-network-test/koecode.sock";

let stops: (() => void)[] = [];

afterEach(() => {
  cleanup();
  for (const stop of stops.splice(0)) stop();
  closeLinkDevice();
});

async function mount(o: { language?: "es" | "en"; localNetwork?: FakeLocalNetworkOptions; os?: "linux" | "windows" } = {}) {
  const transport = new FramePipe();
  const localNetwork = new FakeLocalNetwork(o.localNetwork ?? {});
  const remote = new FakeRemoteAccess();
  const devices = new FakeDevices({ localNetwork, remote });
  const own = new FakeEngine({ name: "laptop", domains: [devices, localNetwork, remote] });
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
  const os = o.os ?? "linux";
  const client = () => composition.protocol.describe({ deviceName: "dev-laptop", appVersion: "0.0.0-test" });
  const policy = reconnectPolicy({ initialDelayMs: 60_000, maxDelayMs: 600_000 });
  const connections = EngineConnections.create({ registry, dialer, client, policy, logger: () => {} });
  const state = ClientStore.following(connections, registry, { os, logger: () => {} });
  const dispatcher = new ClientDispatcher(state, { logger: () => {} });
  const stores = await FeatureStores.open(new MemoryFiles(), ["shell", ...composition.features.map((feature) => feature.id)]);
  const app = new App({ composition, client: state, dispatcher, stores, texts, logger: () => {}, windowChrome: { os, effect: "none", buttons: null } });
  const unbind = bindEngines({
    registry,
    connections,
    dialer,
    client,
    logger: () => {},
    identity: async () => ({ storage: "keyring", state: "ready" }),
  });
  linkDeviceFor(app, { pollIntervalMs: 100, copy: async () => {} });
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
  const click = async (element: HTMLElement) => {
    fireEvent.click(element);
    await settle();
  };
  /** The own engine's page in Settings › Engines. */
  const openOwnPage = async () => {
    await act(async () => {
      app.navigate({ kind: "settings", category: "engines" });
      app.navigation.openEnginePage(OWN_ENGINE_ID);
    });
    await settle();
  };
  const part = () => view.container.querySelector<HTMLElement>('[data-group="local-network"]');
  const toggle = () => within(part()!).getByRole("switch");
  /** The dialog that explains Windows' question, or null. */
  const windowsNotice = () => document.body.querySelector<HTMLElement>('[data-confirm="local-network-windows"]');
  const sheet = () => within(document.body).getByRole("dialog", { name: (label) => [t("engine_card_window_title"), t("engine_card_window_off")].includes(label) });
  const ownCalls = (method: { name: string }) => own.calls.filter((call) => call.rpc.method === method.name).length;
  return { remote, localNetwork, devices, app, view, t, settle, click, openOwnPage, part, toggle, windowsNotice, sheet, ownCalls };
}

describe("«Red local» on the own engine's page", () => {
  it("hides direct addresses while off and restores saved values on enabling", async () => {
    const m = await mount({ localNetwork: { addresses: [
      { kind: "local_name", host: "lab.local", port: 8765 },
      { kind: "ip", host: "fd00::2", port: 8989 },
    ] } });
    await m.openOwnPage();
    expect(within(m.part()!).queryByRole("textbox")).toBeNull();
    await m.click(m.toggle());
    const input = () => within(m.part()!).getByRole("textbox") as HTMLInputElement;
    const save = async (value: string) => {
      const edit = m.part()!.querySelector<HTMLElement>('[data-action="edit-address"]');
      if (edit) await m.click(edit);
      fireEvent.change(input(), { target: { value } });
      await m.click(m.part()!.querySelector<HTMLElement>('[data-action="save-address"]')!);
    };
    await m.click(m.part()!.querySelector<HTMLElement>('[data-action="edit-address"]')!);
    fireEvent.change(input(), { target: { value: "temporary.example" } });
    await m.click(within(m.part()!).getByRole("button", { name: m.t("cancel") }));
    expect(within(m.part()!).queryByRole("textbox")).toBeNull();
    expect(m.localNetwork.additionalAddress).toBe("");
    await save("studio.example");
    expect(m.localNetwork.additionalAddress).toBe("studio.example");
    expect([...m.part()!.querySelectorAll("code")].map(e => e.textContent)).toEqual(["lab.local:8765", "[fd00::2]:8989"]);
    await save("office.example:4567");
    expect(m.localNetwork.additionalAddress).toBe("office.example:4567");
    await m.click(m.toggle());
    expect(m.part()!.querySelector("code")).toBeNull();
    await m.click(m.toggle());
    expect(m.part()!.textContent).toContain("office.example:4567");
    m.localNetwork.setError = new FakeRpcError("invalid_params");
    await save("bad address");
    expect(m.view.container.textContent).toContain(m.t("local_network_address_invalid"));
    expect(m.part()!.textContent).toContain("office.example:4567");
    m.localNetwork.setError = null;
    await save("");
    expect(m.localNetwork.additionalAddress).toBe("");
    m.localNetwork.additionalAddress = "elsewhere.example";
    m.localNetwork.setFromElsewhere(true);
    await m.settle();
    expect(m.part()!.textContent).toContain("elsewhere.example");
  });

  it("shows the engine's setting, off by default, with its explanation; turning it on and off asks the engine", async () => {
    const m = await mount();
    await m.openOwnPage();
    const part = m.part()!;
    expect(m.toggle().getAttribute("aria-checked"), "off, as the engine said").toBe("false");
    expect(part.dataset["tcp"]).toBe("off");

    await m.click(m.toggle());
    expect(m.windowsNotice(), "no explanation off Windows").toBeNull();
    expect(m.localNetwork.sets).toEqual([true]);
    expect(m.toggle().getAttribute("aria-checked")).toBe("true");
    expect(m.part()!.dataset["tcp"]).toBe("listening");

    await m.click(m.toggle());
    expect(m.localNetwork.sets).toEqual([true, false]);
    expect(m.toggle().getAttribute("aria-checked")).toBe("false");
  });

  it("on Windows, turning it on first says what Windows will ask: cancelled, nothing changes; accepted, the engine turns it on", async () => {
    const m = await mount({ os: "windows" });
    await m.openOwnPage();
    await m.click(m.toggle());
    const notice = m.windowsNotice()!;
    expect(notice, "the explanation before Windows asks").not.toBeNull();
    expect(notice.textContent).toContain(m.t("local_network_windows_message"));
    expect(m.t("local_network_windows_message")).toContain("Permitir acceso");
    expect(m.localNetwork.sets).toEqual([]);
    await m.click(within(notice).getByRole("button", { name: m.t("cancel") }));
    expect(m.windowsNotice()).toBeNull();
    expect(m.localNetwork.sets).toEqual([]);
    expect(m.toggle().getAttribute("aria-checked")).toBe("false");

    await m.click(m.toggle());
    await m.click(within(m.windowsNotice()!).getByRole("button", { name: m.t("local_network_turn_on") }));
    expect(m.localNetwork.sets).toEqual([true]);
    expect(m.toggle().getAttribute("aria-checked")).toBe("true");
    // Turning it off asks nothing.
    await m.click(m.toggle());
    expect(m.windowsNotice()).toBeNull();
    expect(m.localNetwork.sets).toEqual([true, false]);
  });

  it("says why the port does not listen while it is on, follows a change made elsewhere, and says when the engine did not change it", async () => {
    const m = await mount({ localNetwork: { enabled: true, portTaken: true, address: ":8765" } });
    await m.openOwnPage();
    expect(m.toggle().getAttribute("aria-checked")).toBe("true");
    expect(m.part()!.textContent).toContain(m.t("local_network_port_taken", ":8765"));

    await act(async () => m.localNetwork.setFromElsewhere(false));
    await m.settle();
    expect(m.toggle().getAttribute("aria-checked"), "local_network.changed").toBe("false");
    expect(m.part()!.textContent).not.toContain(m.t("local_network_port_taken", ":8765"));

    m.localNetwork.setError = new FakeRpcError("internal", "cannot save");
    await m.click(m.toggle());
    expect(m.view.container.querySelector('[data-failure="set"]')?.textContent).toContain(m.t("local_network_set_failed"));
    expect(m.toggle().getAttribute("aria-checked"), "what the engine says").toBe("false");
  });
});

describe("pairing follows the listener", () => {
  it.each(["en", "es"] as const)("offers QR and copy alone until direct is listening (%s)", async language => {
    const m = await mount({ language, os: "windows" });
    await act(async () => openLinkDevice());
    await m.settle();
    const sheet = m.sheet();
    const tunnelOnly = () => {
      const query = new URL(m.devices.window!.link).searchParams;
      expect(query.get("h")).toBe("");
      expect(query.get("tc")).toBe(m.remote.address);
      expect(within(sheet).getByRole("img", { name: m.t("engine_card_window_qr") })).toBeTruthy();
      expect(within(sheet).getByRole("button", { name: m.t("edit_copy") })).toBeTruthy();
      expect(sheet.textContent).not.toMatch(/pin|wi-?fi|remote access|acceso remoto/i);
      expect(sheet.querySelector(".koe-link-device-pin")).toBeNull();
      expect(m.localNetwork.sets).toEqual([]);
    };
    tunnelOnly();
    m.localNetwork.setFromElsewhere(true);
    await m.settle();
    expect(sheet.querySelector(".koe-link-device-pin")?.textContent).toMatch(/^\d{6}$/);
    m.localNetwork.setFromElsewhere(false);
    await m.settle();
    tunnelOnly();
    expect(m.localNetwork.statusCalls).toBe(1);
  });

  it("retires the QR when neither route works and recovers when the tunnel comes back", async () => {
    const m = await mount();
    await act(async () => openLinkDevice());
    await m.settle();
    const sheet = m.sheet();
    const first = m.devices.window!.link;
    m.remote.setEnabledElsewhere(false);
    await m.settle();
    expect(sheet.querySelector(".koe-link-device-qr")).toBeNull();
    expect(sheet.querySelector('[data-action="copy-code"]')).toBeNull();
    expect(sheet.querySelector('.koe-link-device-pin')).toBeNull();
    m.remote.setEnabledElsewhere(true);
    await m.settle();
    expect(sheet.querySelector(".koe-link-device-qr")).toBeTruthy();
    expect(m.devices.window!.link).not.toBe(first);
  });

  it("a busy port does not provide a PIN", async () => {
    const m = await mount({ localNetwork: { enabled: true, portTaken: true } });
    await act(async () => openLinkDevice());
    await m.settle();
    expect(m.sheet().querySelector('.koe-link-device-pin')).toBeNull();
  });
});
