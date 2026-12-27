/*
 * «Dispositivos vinculados» and the sidebar's devices indicator in the window, against fake engines: the own one on its
 * socket with this package's devices domain, and a paired remote one, which is never asked for its devices. The app is
 * composed as the real entry composes it, with the engines' services bound as the boot binds them. Other clients
 * (a phone connecting, `koecode devices revoke`) are the fake domain's `setConnected` and `forget`.
 */
import { EngineConnections, EngineRegistry, InMemoryEngineStore, OWN_ENGINE_ID, type PairedEngineInput, TransportDialer, reconnectPolicy } from "@koe/koewire-client";
import { App, AppProvider, FeatureStores, MemoryFiles, Window, composeApp, coreFeature, inSettings } from "@koe/shell";
import { ClientDispatcher, ClientStore } from "@koe/state";
import { FakeEngine, FakeRpcError, FramePipe } from "@koe/testing";
import { type TextKey, createTexts } from "@koe/texts";
import { type PairedDevice, RpcMethods } from "@koecode/koewire";
import { act, cleanup, fireEvent, render, within } from "@testing-library/react";
import { afterEach, describe, expect, it } from "vitest";
import { DeviceIndicatorRow, bindEngines, closeLinkDevice, enginesFeature, linkDeviceFor, linkDeviceOpen, pairedDevicesFor } from "../src/index";
import { FakeDevices, type FakeDevicesOptions } from "../src/testing";

const SOCKET = "/tmp/koe-engines-test/koecode.sock";
const STUDIO: PairedEngineInput = { id: "engine-studio", name: "studio", hosts: ["10.0.0.7"], port: 8767, spkiPin: "40".repeat(32), addedAt: 0 };
const POLL_MS = 100;
const DAY = 86_400_000;

const PIXEL: PairedDevice = {
  deviceId: "7c1e0a52-0000-4000-8000-000000000001",
  name: "Pixel 9",
  pairedAt: Date.UTC(2026, 10, 2, 9, 30),
  connected: true,
  client: { kind: "android", deviceName: "Pixel 9", appVersion: "1.0.0" },
};
const IPAD: PairedDevice = { deviceId: "7c1e0a52-0000-4000-8000-000000000002", name: "iPad de Ana", pairedAt: Date.UTC(2026, 9, 20, 18, 0), lastSeenAt: Date.UTC(2026, 10, 4), connected: false };

let stops: (() => void)[] = [];

afterEach(() => {
  cleanup();
  for (const stop of stops.splice(0)) stop();
  closeLinkDevice();
});

async function mount(o: { devices?: FakeDevicesOptions; ownConnected?: boolean; view?: "settings" | "sessions" } = {}) {
  const transport = new FramePipe();
  const devices = new FakeDevices(o.devices);
  const own = new FakeEngine({ name: "laptop", domains: [devices] });
  const studio = new FakeEngine({ name: "studio", engineId: STUDIO.id });
  transport.listen({ kind: "unix", path: SOCKET }, own);
  transport.listen({ kind: "tcp", hosts: [STUDIO.hosts[0]!], port: STUDIO.port, spkiSha256: STUDIO.spkiPin }, studio);
  const registry = await EngineRegistry.load(new InMemoryEngineStore([STUDIO]));
  // Several engines at once: these tests are about an account with Pro.
  registry.allowSeveral(true);
  const dialer = new TransportDialer(transport);
  const composition = composeApp([coreFeature, enginesFeature]);
  // A key the window uses and no package has fails the test.
  const texts = createTexts("es", {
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
  // The app's models with a quick poll, set before anything mounts.
  linkDeviceFor(app, { pollIntervalMs: POLL_MS, copy: async () => {} });
  const model = pairedDevicesFor(app, { pollIntervalMs: POLL_MS });
  const stopFeatures = app.start();
  connections.start();
  if (o.ownConnected !== false) registry.setOwnSocket(SOCKET);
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
        await new Promise((resolve) => setTimeout(resolve, 0));
      }
    });
  /** Lets the polls run for `ms` of real time. */
  const wait = async (ms: number) => {
    await act(async () => {
      await new Promise((resolve) => setTimeout(resolve, ms));
    });
    await settle();
  };
  const view = render(
    <AppProvider app={app}>
      <Window />
    </AppProvider>,
  );
  await settle();
  const t = texts.t;
  if (o.view !== "sessions") {
    await act(async () => {
      app.navigate({ kind: "settings", category: "engines", engineId: "own" });
    });
    await settle();
  }
  const container = view.container;
  const section = () => container.querySelector<HTMLElement>(".koe-devices")!;
  const rows = () => [...container.querySelectorAll<HTMLElement>(".koe-device-row")];
  const row = (name: string) => rows().find((r) => r.getAttribute("aria-label") === name)!;
  const message = () => container.querySelector<HTMLElement>(".koe-devices-message");
  const dialog = () => within(document.body).queryByRole("alertdialog", { name: (name) => name === t("unpair_device") || name === t("unpair_all") });
  const confirmUnpair = () => within(dialog()!).getByRole("button", { name: (name) => name === t("unpair") || name === t("unpair_all") });
  const indicator = () => container.querySelector<HTMLElement>(".koe-device-indicator");
  const click = async (element: HTMLElement) => {
    fireEvent.click(element);
    await settle();
  };
  const button = (parent: HTMLElement, name: string) => within(parent).getByRole("button", { name });
  /** Waits, a poll at a time, until `done` holds (or 3 s went by). */
  const until = async (done: () => boolean) => {
    for (let i = 0; i < 30 && !done(); i++) await wait(POLL_MS);
  };
  const ownCalls = (method: { name: string }) => own.calls.filter((call) => call.rpc.method === method.name).length;
  return { transport, own, studio, devices, registry, app, model, view, t, settle, wait, until, section, rows, row, message, dialog, confirmUnpair, indicator, click, button, ownCalls };
}

describe("«Dispositivos vinculados»", () => {
  it("lists the own engine's devices: name, client kind when known, last connection and which is connected", async () => {
    const m = await mount({ devices: { devices: [PIXEL, IPAD] } });
    expect(m.rows().map((r) => r.getAttribute("aria-label"))).toEqual(["Pixel 9", "iPad de Ana"]);

    const pixel = m.row("Pixel 9");
    expect(pixel.querySelector(".koe-device-kind")?.textContent).toBe(m.t("account_platform_android"));
    const date = new Intl.DateTimeFormat("es", { dateStyle: "medium", timeStyle: "short" }).format(IPAD.lastSeenAt!);
    expect(pixel.dataset["connected"]).toBe("true");
    expect(pixel.querySelector(".koe-device-state")?.textContent).toBe(m.t("connected"));

    const ipad = m.row("iPad de Ana");
    expect(ipad.querySelector(".koe-device-kind"), "the engine did not say what it is").toBeNull();
    expect(ipad.querySelector(".koe-device-state")?.textContent).toBe(date);

    expect(m.ownCalls(RpcMethods.DeviceList)).toBeGreaterThan(0);
  });

  it("refreshes while shown: a device connecting, a new one and one revoked elsewhere are seen in under 5 s", async () => {
    const m = await mount({ devices: { devices: [PIXEL, IPAD] } });
    const started = performance.now();
    m.devices.setConnected(IPAD.deviceId, true);
    await m.until(() => m.row(IPAD.name).dataset["connected"] === "true");
    m.devices.forget(PIXEL.deviceId);
    m.devices.devices = [...m.devices.devices, { deviceId: "new", name: "iPhone", pairedAt: Date.now(), connected: false, client: { kind: "ios", deviceName: "iPhone", appVersion: "1.0.0" } }];
    await m.until(() => m.rows().length === 2 && m.row("iPhone") !== undefined);
    expect(m.rows().map((r) => r.getAttribute("aria-label"))).toEqual(["iPad de Ana", "iPhone"]);
    expect(m.row("iPhone").querySelector(".koe-device-kind")?.textContent).toBe("iPhone");
    expect(performance.now() - started).toBeLessThan(5_000);
  });

  it("stops asking once no view shows it", async () => {
    const m = await mount({ devices: { devices: [PIXEL] } });
    // The window goes: neither the section nor the sidebar's indicator holds the list.
    m.view.unmount();
    await m.settle();
    const asked = m.ownCalls(RpcMethods.DeviceList);
    await m.wait(POLL_MS * 4);
    expect(m.ownCalls(RpcMethods.DeviceList)).toBe(asked);
  });

  it("unpairs one device after confirming: one device.revoke, and it leaves the list; cancelling sends nothing", async () => {
    const m = await mount({ devices: { devices: [PIXEL, IPAD] } });
    await m.click(m.button(m.row("Pixel 9"), m.t("unpair") + "…"));
    expect(m.dialog()?.textContent).toContain(m.t("devices_unpair_message", "Pixel 9"));
    await m.click(m.button(m.dialog()!, m.t("cancel")));
    expect(m.dialog()).toBeNull();
    expect(m.devices.revokes).toEqual([]);

    await m.click(m.button(m.row("Pixel 9"), m.t("unpair") + "…"));
    await m.click(m.confirmUnpair());
    expect(m.devices.revokes).toEqual([PIXEL.deviceId]);
    expect(m.rows().map((r) => r.getAttribute("aria-label"))).toEqual(["iPad de Ana"]);
    expect(within(m.section()).queryByRole("alert")).toBeNull();
  });

  it("the unpair confirmation is the shared dialog: the destructive Unpair has the focus, Escape cancels and Enter confirms", async () => {
    const m = await mount({ devices: { devices: [PIXEL, IPAD] } });
    await m.click(m.button(m.row("Pixel 9"), m.t("unpair") + "…"));
    const dialog = m.dialog()!;
    expect(dialog.querySelector(".koe-ui-dialog-title")?.textContent).toBe(m.t("unpair_device"));
    expect(document.activeElement, "the default action has the focus").toBe(m.confirmUnpair());
    expect(m.confirmUnpair().dataset["variant"]).toBe("destructive");
    const footer = [...dialog.querySelectorAll(".koe-ui-dialog-footer button")].map((b) => b.textContent);
    expect(footer, "Cancel left of the default action").toEqual([m.t("cancel"), m.t("unpair")]);

    fireEvent.keyDown(document.activeElement ?? document.body, { key: "Escape" });
    await m.settle();
    expect(m.dialog()).toBeNull();
    expect(m.devices.revokes).toEqual([]);

    await m.click(m.button(m.row("Pixel 9"), m.t("unpair") + "…"));
    fireEvent.keyDown(m.dialog()!, { key: "Enter" });
    await m.settle();
    expect(m.dialog()).toBeNull();
    expect(m.devices.revokes).toEqual([PIXEL.deviceId]);
  });

  it("a revoke the engine refuses shows its localized error, keeps the device, and the notice can be closed", async () => {
    const m = await mount({ devices: { devices: [PIXEL] } });
    m.devices.revokeError = new FakeRpcError("internal", "disk full");
    await m.click(m.button(m.row("Pixel 9"), m.t("unpair") + "…"));
    await m.click(m.confirmUnpair());
    const alert = within(m.section()).getByRole("alert");
    expect(alert.textContent).toContain(m.t("engine_device_revoke_failed_title"));
    expect(alert.textContent).toContain(m.t("devices_revoke_error_generic"));
    expect(alert.textContent, "the engine's English message is for logs").not.toContain("disk full");
    expect(m.rows()).toHaveLength(1);
    await m.click(m.button(alert, m.t("close")));
    expect(within(m.section()).queryByRole("alert")).toBeNull();
  });

  it("a device another client revoked first (not_found) just leaves the list, with no error left behind", async () => {
    const m = await mount({ devices: { devices: [PIXEL, IPAD] } });
    await m.click(m.button(m.row("Pixel 9"), m.t("unpair") + "…"));
    // `koecode devices revoke` gets there before the confirmation; the poll has not seen it yet.
    m.devices.forget(PIXEL.deviceId);
    await m.click(m.confirmUnpair());
    expect(m.devices.revokes).toEqual([PIXEL.deviceId]);
    expect(m.rows().map((r) => r.getAttribute("aria-label"))).toEqual(["iPad de Ana"]);
    expect(within(m.section()).queryByRole("alert")).toBeNull();
  });

  it("«Desvincular todos» after confirming: one device.revoke per device, then «No hay dispositivos vinculados»", async () => {
    const third: PairedDevice = { deviceId: "7c1e0a52-0000-4000-8000-000000000003", name: "Galaxy", pairedAt: Date.now() - DAY, connected: true };
    const m = await mount({ devices: { devices: [PIXEL, IPAD, third] } });
    await m.click(m.button(m.section(), m.t("unpair_all") + "…"));
    expect(m.dialog()?.textContent).toContain(m.t("devices_unpair_all_message", 3));
    await m.click(m.confirmUnpair());
    expect([...m.devices.revokes].sort()).toEqual([PIXEL.deviceId, IPAD.deviceId, third.deviceId].sort());
    expect(m.rows()).toHaveLength(0);
    expect(m.message()?.textContent).toBe("No hay dispositivos vinculados");
    expect(within(m.section()).queryByRole("button", { name: m.t("unpair_all") + "…" }), "nothing left to unpair").toBeNull();
  });

  it("without the own engine connected it says the engine is not available, never the last list", async () => {
    const m = await mount({ devices: { devices: [PIXEL] }, ownConnected: false });
    expect(m.message()?.dataset["load"]).toBe("no_engine");
    expect(m.message()?.textContent).toBe(m.t("devices_no_engine"));

    m.registry.setOwnSocket(SOCKET);
    await m.until(() => m.rows().length === 1);
    expect(m.rows()).toHaveLength(1);

    m.transport.cut(OWN_ENGINE_ID);
    await m.until(() => m.rows().length === 0);
    expect(m.rows(), "the old list goes with the engine").toHaveLength(0);
    expect(m.message()?.textContent).toBe(m.t("devices_no_engine"));
  });

  it("only the own engine is asked: the remote engine never gets device.list or device.revoke", async () => {
    const m = await mount({ devices: { devices: [PIXEL, IPAD] } });
    await m.click(m.button(m.section(), m.t("unpair_all") + "…"));
    await m.click(m.confirmUnpair());
    await m.wait(POLL_MS * 2);
    const asked = m.studio.calls.map((call) => call.rpc.method);
    expect(asked).not.toContain(RpcMethods.DeviceList.name);
    expect(asked).not.toContain(RpcMethods.DeviceRevoke.name);
    expect(m.app.context.canCall(STUDIO.id, RpcMethods.DeviceRevoke.name), "the app is a device there").toBe(false);
    expect(m.app.context.canCall(OWN_ENGINE_ID, RpcMethods.DeviceRevoke.name)).toBe(true);
  });

  it("«Vincular dispositivo» from the section opens one sheet, and a device linked with it shows in the list at once", async () => {
    const m = await mount({ devices: { devices: [IPAD] } });
    await m.click(m.button(m.section(), m.t("pair_device")));
    // The shared dialog renders in the overlay layer, under document.body.
    const sheets = within(document.body).getAllByRole("dialog", { name: m.t("engine_card_window_title") });
    expect(sheets, "Motores and this section share one sheet").toHaveLength(1);
    await m.until(() => m.devices.window !== null);
    m.devices.pairDevice("Pixel 9", { pin: m.devices.window!.pin });
    await m.until(() => m.rows().length === 2);
    expect(m.rows().map((r) => r.getAttribute("aria-label"))).toEqual(["iPad de Ana", "Pixel 9"]);
  });
});

describe("The way each device reaches the engine, under «Detalles»", () => {
  const LAN: PairedDevice = { deviceId: "7c1e0a52-0000-4000-8000-000000000011", name: "iPhone en casa", pairedAt: Date.UTC(2026, 10, 1, 8, 0), connected: true, route: "tcp" };
  const DIRECT: PairedDevice = { deviceId: "7c1e0a52-0000-4000-8000-000000000012", name: "iPhone de viaje", pairedAt: Date.UTC(2026, 10, 3, 8, 0), connected: true, route: "tailcat_direct" };
  const RELAY: PairedDevice = { ...PIXEL, route: "tailcat_relay" };
  const ALL = [LAN, DIRECT, RELAY, IPAD];
  const details = (row: HTMLElement) => row.querySelector<HTMLButtonElement>('[data-action="details"]');
  const route = (row: HTMLElement) => row.querySelector<HTMLElement>('[data-fact="route"]');
  /** What a row shows: the text the user sees, ignoring what is folded away. */
  const shown = (row: HTMLElement) => {
    const clone = row.cloneNode(true) as HTMLElement;
    for (const hidden of clone.querySelectorAll("[hidden]")) hidden.remove();
    return clone.textContent;
  };

  it("unfolded, says «Conexión directa · red local», «Desde cualquier red · directo» or «Desde cualquier red · por relé»", async () => {
    const m = await mount({ devices: { devices: ALL } });
    const expected: [PairedDevice, TextKey][] = [
      [LAN, "connection_path_lan"],
      [DIRECT, "connection_path_tailcat_direct"],
      [RELAY, "connection_path_tailcat_relay"],
    ];
    for (const [device, key] of expected) {
      const row = m.row(device.name);
      expect(details(row)?.textContent).toBe(m.t("remote_access_details"));
      expect(details(row)?.getAttribute("aria-expanded")).toBe("false");
      await m.click(details(m.row(device.name))!);
      expect(details(m.row(device.name))?.getAttribute("aria-expanded")).toBe("true");
      expect(route(m.row(device.name))?.closest("[hidden]")).toBeNull();
      expect(route(m.row(device.name))?.textContent).toBe(m.t(key));
    }
    expect(m.t("connection_path_tailcat_relay")).toBe("Desde cualquier red · por relé");
    expect(m.t("connection_path_tailcat_direct")).toBe("Desde cualquier red · directo");
    expect(m.t("connection_path_lan")).toBe("Conexión directa · red local");
  });

  it("folded, the rows show what they showed before and nothing of the way", async () => {
    const m = await mount({ devices: { devices: ALL } });
    for (const device of [LAN, DIRECT, RELAY]) {
      const row = m.row(device.name);
      expect(route(row)?.closest("[hidden]")).not.toBeNull();
      const text = shown(row);
      for (const key of ["connection_path_lan", "connection_path_tailcat_direct", "connection_path_tailcat_relay"] as const) expect(text).not.toContain(m.t(key));
      expect(text).toContain(device.name);
      expect(text).toContain(m.t("connected"));
    }
    expect(m.row(RELAY.name).querySelector(".koe-device-kind")?.textContent).toBe(m.t("account_platform_android"));
  });

  it("a device not connected, or an engine that does not say the way, has no «Detalles»", async () => {
    const m = await mount({ devices: { devices: [IPAD, PIXEL] } });
    expect(details(m.row(IPAD.name))).toBeNull();
    // PIXEL is connected, but this engine gives no route (one without remote access).
    expect(details(m.row(PIXEL.name))).toBeNull();
    expect(route(m.row(PIXEL.name))).toBeNull();
  });

  it("follows the engine: a device that goes loses its «Detalles», and one coming back by relay gets it", async () => {
    const m = await mount({ devices: { devices: [LAN, IPAD] } });
    expect(details(m.row(LAN.name))).not.toBeNull();
    m.devices.setConnected(LAN.deviceId, false);
    await m.until(() => details(m.row(LAN.name)) === null);
    expect(details(m.row(LAN.name))).toBeNull();

    m.devices.setConnected(IPAD.deviceId, true, "tailcat_relay");
    await m.until(() => details(m.row(IPAD.name)) !== null);
    await m.click(details(m.row(IPAD.name))!);
    expect(route(m.row(IPAD.name))?.textContent).toBe(m.t("connection_path_tailcat_relay"));
  });

  it("unpairing a device connected through remote access takes it off the list, as one on the local network", async () => {
    const m = await mount({ devices: { devices: [RELAY, LAN] } });
    await m.click(m.button(m.row(RELAY.name), m.t("unpair") + "…"));
    await m.click(m.confirmUnpair());
    expect(m.devices.revokes).toEqual([RELAY.deviceId]);
    expect(m.rows().map((r) => r.getAttribute("aria-label"))).toEqual([LAN.name]);

    await m.click(m.button(m.row(LAN.name), m.t("unpair") + "…"));
    await m.click(m.confirmUnpair());
    expect(m.devices.revokes).toEqual([RELAY.deviceId, LAN.deviceId]);
    expect(m.message()?.dataset["load"]).toBe("empty");
    expect(within(m.section()).queryByRole("alert")).toBeNull();
  });
});

describe("The sidebar's devices indicator", () => {
  it("with no device paired it says «Vincular dispositivo» and opens the sheet", async () => {
    const m = await mount({ view: "sessions" });
    await m.until(() => m.indicator()?.dataset["state"] === "not_paired");
    expect(m.indicator()?.dataset["state"]).toBe("not_paired");
    expect(m.indicator()?.textContent).toContain(m.t("pair_device"));
    // The Mac's ⊕ at the end, no dot.
    expect(m.indicator()?.querySelector(".koe-device-indicator-plus [data-icon='plus.circle'], [data-icon='plus.circle']")).not.toBeNull();
    expect(m.indicator()?.querySelector(".koe-device-indicator-dot")).toBeNull();
    await m.click(m.indicator()!);
    expect(linkDeviceOpen.value).toBe(true);
    expect(within(document.body).getAllByRole("dialog", { name: m.t("engine_card_window_title") })).toHaveLength(1);
    expect(inSettings(m.app.navigation.state.value)).toBe(false);
  });

  it("with devices but none connected it says «Sin conexión» and takes to Settings › Devices", async () => {
    const m = await mount({ view: "sessions", devices: { devices: [IPAD] } });
    await m.until(() => m.indicator()?.dataset["state"] === "disconnected" && m.model.view.value.load === "loaded");
    expect(m.indicator()?.textContent).toContain(m.t("no_device_connected"));
    expect(m.indicator()?.querySelector(".koe-device-indicator-dot"), "a dim dot at the end").not.toBeNull();
    await m.click(m.indicator()!);
    expect(linkDeviceOpen.value).toBe(false);
    expect(m.app.navigation.state.value.settings).toEqual([{ kind: "engine", id: "own" }]);
    expect(m.rows().map((r) => r.getAttribute("aria-label"))).toEqual(["iPad de Ana"]);
  });

  it("names the one connected device, and counts several", async () => {
    const m = await mount({ view: "sessions", devices: { devices: [PIXEL, IPAD] } });
    await m.until(() => m.indicator()?.dataset["state"] === "connected");
    expect(m.indicator()?.textContent).toContain("Pixel 9");
    m.devices.setConnected(IPAD.deviceId, true);
    await m.until(() => m.indicator()?.dataset["state"] === "connected_multiple");
    expect(m.indicator()?.textContent).toContain(m.t("devices_connected", 2));
    m.devices.setConnected(IPAD.deviceId, false);
    m.devices.setConnected(PIXEL.deviceId, false);
    await m.until(() => m.indicator()?.dataset["state"] === "disconnected");
    expect(m.indicator()?.dataset["state"]).toBe("disconnected");
  });

  it("without the own engine it says «Sin conexión», not «Vincular dispositivo»", async () => {
    const m = await mount({ view: "sessions", ownConnected: false });
    await m.wait(POLL_MS * 2);
    expect(m.indicator()?.dataset["state"]).toBe("disconnected");
  });

  it("is a full row of the sidebar's foot, over «Ajustes», with nothing beside it", async () => {
    const m = await mount({ view: "sessions", devices: { devices: [PIXEL] } });
    await m.until(() => m.indicator()?.dataset["state"] === "connected");
    const footer = m.view.container.querySelector<HTMLElement>(".koe-sidebar-footer")!;
    expect(footer.contains(m.indicator())).toBe(true);
    // Only the devices row and «Ajustes»: no «Añadir motor», no loose gear.
    const buttons = [...footer.querySelectorAll<HTMLElement>("button")];
    expect(buttons.map((button) => button.className.split(" ")[0])).toEqual(["koe-device-indicator", "koe-sidebar-settings"]);
    expect(m.indicator()?.querySelector(".koe-device-indicator-dot"), "a green dot at the end").not.toBeNull();
  });

  it("draws the Mac's connecting state: orange text and a spinner at the end", async () => {
    const m = await mount({ view: "sessions" });
    const clicks: string[] = [];
    const row = render(
      <AppProvider app={m.app}>
        <DeviceIndicatorRow state={{ kind: "connecting" }} onClick={() => clicks.push("connecting")} />
      </AppProvider>,
    );
    const button = row.container.querySelector<HTMLElement>(".koe-device-indicator")!;
    expect(button.dataset["state"]).toBe("connecting");
    expect(button.textContent).toContain(m.t("connecting"));
    expect(button.querySelector(".koe-device-indicator-spinner.koe-ui-spinner")).not.toBeNull();
    expect(button.querySelector(".koe-device-indicator-dot, .koe-device-indicator-plus")).toBeNull();
    fireEvent.click(button);
    expect(clicks).toEqual(["connecting"]);
  });
});
