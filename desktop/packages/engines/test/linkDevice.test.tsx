/*
 * «Vincular dispositivo» in the window, against fake engines: the own one on its socket with this package's pairing
 * window and devices domain, and a paired remote one, which is never asked to link anything. The app is composed as
 * the real entry composes it, with the engines' services bound as the boot binds them. The phone is the fake domain's
 * `pairDevice` (what `koecode client pair` does against a real engine, in the real-engine tests).
 */
import { EngineConnections, EngineRegistry, InMemoryEngineStore, OWN_ENGINE_ID, type PairedEngineInput, TransportDialer, reconnectPolicy } from "@koe/koewire-client";
import { App, AppProvider, FeatureStores, HomeView, MemoryFiles, Window, composeApp, coreFeature } from "@koe/shell";
import { ClientDispatcher, ClientStore } from "@koe/state";
import { FakeEngine, FakeRpcError, FramePipe } from "@koe/testing";
import { createTexts } from "@koe/texts";
import { RpcMethods } from "@koecode/koewire";
import { act, cleanup, fireEvent, render, within } from "@testing-library/react";
import jsQR from "jsqr";
import pairingLinks from "../../../../protocol/schema/koewire/vectors/pairing-link.json";
import { afterEach, describe, expect, it } from "vitest";
import { LinkDeviceSheet, bindEngines, closeLinkDevice, countdownText, enginesFeature, linkDeviceFor, linkDeviceOpen, openLinkDevice } from "../src/index";
import { FakeDevices, type FakeDevicesOptions, FakeRemoteAccess, type FakeRemoteAccessOptions } from "../src/testing";

const SOCKET = "/tmp/koe-engines-test/koecode.sock";
const STUDIO: PairedEngineInput = { id: "engine-studio", name: "studio", hosts: ["10.0.0.7"], port: 8767, spkiPin: "40".repeat(32), addedAt: 0 };
const POLL_MS = 100;

let stops: (() => void)[] = [];

afterEach(() => {
  cleanup();
  for (const stop of stops.splice(0)) stop();
  closeLinkDevice();
});

async function mount(
  o: { devices?: FakeDevicesOptions; ownConnected?: boolean; remote?: FakeRemoteAccessOptions } = {},
) {
  const transport = new FramePipe();
  // The own engine with remote access (when said): its link carries `tc` while it runs, and it tells its changes.
  const remote = o.remote === undefined ? undefined : new FakeRemoteAccess(o.remote);
  const devices = new FakeDevices({ ...o.devices, ...(remote === undefined ? {} : { remote }) });
  const own =
    remote === undefined
      ? new FakeEngine({ name: "laptop", domains: [devices] })
      : new FakeEngine({ name: "Studio MacBook Pro Development", domains: [devices, remote] });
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
  const copied: string[] = [];
  // The app's one pairing window, with a quick poll and a clipboard the test reads.
  const linkDevice = linkDeviceFor(app, {
    pollIntervalMs: POLL_MS,
    copy: async (text) => {
      copied.push(text);
    },
  });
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
  /** Lets the model's poll run for `ms` of real time. */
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
  await act(async () => {
    app.navigate({ kind: "settings", category: "engines", engineId: "own" });
  });
  await settle();
  // The sheets open, oldest first: the shared dialog renders in the overlay layer, under document.body (a test may
  // render another sheet beside the window's, which comes after it).
  const sheets = () => within(document.body).queryAllByRole("dialog", { name: t("engine_card_window_title") });
  const sheet = () => {
    const [first] = sheets();
    if (first === undefined) throw new Error("no «Vincular dispositivo» sheet is open");
    return first;
  };
  const click = async (element: HTMLElement) => {
    fireEvent.click(element);
    await settle();
  };
  const button = (container: HTMLElement, name: string) => within(container).getByRole("button", { name });
  /** Settings › Devices' card, whose last row has «Vincular dispositivo». */
  const devicesCard = () => view.container.querySelector<HTMLElement>('[data-devices="list"]')!;
  const openFromSettings = async () => {
    await click(button(devicesCard(), t("pair_device")));
  };
  /** The calls of `method` the own engine received. */
  const ownCalls = (method: { name: string }) => own.calls.filter((call) => call.rpc.method === method.name).length;
  return { transport, own, studio, devices, remote, registry, app, view, t, settle, wait, sheets, sheet, click, button, devicesCard, openFromSettings, ownCalls, copied, linkDevice };
}

/** What the sheet's QR says, read back from its squares as a camera would. */
function readQr(svg: SVGElement): string | null {
  const size = Number(svg.getAttribute("data-size"));
  const dark = new Set<string>();
  for (const match of (svg.querySelector("path")?.getAttribute("d") ?? "").matchAll(/M(\d+) (\d+)h1v1h-1z/g)) dark.add(`${match[1]},${match[2]}`);
  const width = 250;
  const scale = width / size;
  const coordinates = [...dark].flatMap(point => point.split(",").map(Number));
  expect(Math.min(...coordinates)).toBe(4);
  expect(Math.max(...coordinates)).toBe(size - 5);
  const pixels = new Uint8ClampedArray(width * width * 4);
  for (let y = 0; y < width; y++) {
    for (let x = 0; x < width; x++) {
      const value = dark.has(`${Math.floor((x + 0.5) / scale)},${Math.floor((y + 0.5) / scale)}`) ? 0 : 255;
      pixels.set([value, value, value, 255], (y * width + x) * 4);
    }
  }
  return jsQR(pixels, width, width)?.data ?? null;
}

describe("«Vincular dispositivo»", () => {
  it("opens a window on the own engine: the QR of exactly its link, what to do and the time left; the PIN and «Copiar el enlace» behind «Usar un PIN»; no addresses, port or Tailscale (639e2b11)", async () => {
    const m = await mount({ devices: { hosts: ["192.168.1.20", "laptop.tailnet.ts.net"], port: 8765 } });
    await m.openFromSettings();
    const sheet = m.sheet();
    const window = m.devices.window!;
    expect(m.ownCalls(RpcMethods.PairingOpen)).toBe(1);
    expect(sheet.dataset["phase"]).toBe("open");

    const qr = within(sheet).getByRole("img", { name: m.t("engine_card_window_qr") }) as unknown as SVGElement;
    expect(readQr(qr), "the QR is the engine's link, as it came").toBe(window.link);
    expect(within(sheet).getByText(m.t("engine_card_window_qr"))).toBeTruthy();
    expect(sheet.querySelector(".koe-link-device-countdown")?.textContent).toMatch(/^Caduca en [45]:\d\d$/);
    expect(countdownText(299_001)).toBe("5:00");
    expect(countdownText(59_000)).toBe("0:59");
    expect(m.button(sheet, m.t("pairing_new_code"))).toBeTruthy();

    // Nothing of addresses, ports, Tailscale or remote access, and no symbol on top.
    expect(sheet.querySelector("[data-host], [data-port], [data-remote-access], [data-warning]")).toBeNull();
    expect(within(sheet).queryByRole("button", { name: m.t("remote_access_details") })).toBeNull();
    expect(sheet.textContent).not.toContain("192.168.1.20");
    expect(sheet.textContent).not.toContain("Tailscale");
    expect(sheet.querySelector('[data-icon="iphone.and.arrow.forward"]')).toBeNull();

    const pin = within(sheet).getByRole("group", { name: m.t("link_device_pin_label", window.pin) });
    expect(sheet.querySelector(".koe-link-device-pin")?.textContent).toBe(window.pin);
    expect(window.pin).toMatch(/^\d{6}$/);
    expect(within(sheet).getByText(m.t("engine_card_window_pin_help"))).toBeTruthy();
    expect(within(sheet).queryByRole("button", { name: m.t("pairing_use_pin") }), "unfolded, the link goes").toBeNull();
    // The QR, the time left, «Copiar el enlace» and the PIN, in this order.
    const order = [qr as unknown as Element, sheet.querySelector(".koe-link-device-countdown")!, m.button(sheet, m.t("edit_copy")), pin];
    for (let i = 1; i < order.length; i++) expect(order[i - 1]!.compareDocumentPosition(order[i]!) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy();

    // «Copiar el enlace» puts the pairing link on the clipboard and says so.
    await m.click(m.button(sheet, m.t("edit_copy")));
    expect(m.copied).toEqual([window.link]);
    expect(within(sheet).getByRole("button", { name: m.t("pairing_link_copied") })).toBeTruthy();
  });

  it("an engine that gives no PIN: the QR, the time left and «Copiar el enlace», with no «Usar un PIN»", async () => {
    const m = await mount({ devices: { noPin: true } });
    await m.openFromSettings();
    const sheet = m.sheet();
    expect(sheet.dataset["phase"]).toBe("open");
    expect(readQr(within(sheet).getByRole("img") as unknown as SVGElement)).toBe(m.devices.window!.link);
    expect(sheet.querySelector(".koe-link-device-pin"), "no PIN box").toBeNull();
    expect(within(sheet).queryByRole("button", { name: m.t("pairing_use_pin") })).toBeNull();
    expect(m.button(sheet, m.t("edit_copy"))).toBeTruthy();
  });

  it("«Nuevo código» changes the QR and the PIN together, without a separate reveal step", async () => {
    const m = await mount({ devices: { hosts: ["192.168.1.20"], port: 8765 } });
    await m.openFromSettings();
    const first = m.devices.window!;
    await m.click(m.button(m.sheet(), m.t("pairing_new_code")));
    const next = m.devices.window!;
    expect(next.pin).not.toBe(first.pin);
    expect(next.link).not.toBe(first.link);
    const sheet = m.sheet();
    expect(within(sheet).getByRole("group", { name: m.t("link_device_pin_label", next.pin) })).toBeTruthy();
    expect(readQr(within(sheet).getByRole("img") as unknown as SVGElement), "the QR is the new link").toBe(next.link);
  });

  it("a phone that pairs with the link is seen in under 3 s: «<name> vinculado», the sheet closes, and no pairing.close is sent", async () => {
    const m = await mount();
    await m.openFromSettings();
    const window = m.devices.window!;
    const started = performance.now();
    m.devices.pairDevice("Pixel 9", { token: window.token });
    for (let i = 0; i < 30 && m.sheet().dataset["phase"] !== "paired"; i++) await m.wait(POLL_MS);
    const seenAfter = performance.now() - started;
    expect(m.sheet().dataset["phase"]).toBe("paired");
    expect(seenAfter).toBeLessThan(3_000);
    expect(within(m.sheet()).getByRole("status").textContent).toContain(m.t("link_device_paired", "Pixel 9"));
    expect(m.devices.devices.map((d) => d.name), "it is in the engine's devices").toContain("Pixel 9");

    expect(m.button(m.sheet(), m.t("done"))).toBeTruthy();
    fireEvent.keyDown(document.activeElement ?? document.body, { key: "Enter" });
    await m.wait(10);
    expect(m.sheets(), "Enter accepts the confirmation").toHaveLength(0);
    expect(linkDeviceOpen.value).toBe(false);
    expect(m.ownCalls(RpcMethods.PairingClose), "the engine closed its window with the device").toBe(0);
  });

  it("a phone that pairs with the PIN is seen too, and the baseline keeps older devices out", async () => {
    const m = await mount({ devices: { devices: [{ deviceId: "old", name: "iPad", pairedAt: Date.now() - 86_400_000, connected: true }] } });
    await m.openFromSettings();
    await m.wait(POLL_MS * 3);
    expect(m.sheet().dataset["phase"], "the device paired before is not this window's").toBe("open");
    m.devices.pairDevice("Galaxy", { pin: m.devices.window!.pin });
    for (let i = 0; i < 30 && m.sheet().dataset["phase"] !== "paired"; i++) await m.wait(POLL_MS);
    expect(within(m.sheet()).getByRole("status").textContent).toContain(m.t("link_device_paired", "Galaxy"));
  });

  it("is the shared dialog: titled, the focus inside with no default action, Enter asks for nothing, Escape closes as Cancel does", async () => {
    const m = await mount({ devices: { hosts: ["192.168.1.20"], port: 8765 } });
    await m.openFromSettings();
    const sheet = m.sheet();
    expect(sheet.querySelector(".koe-ui-dialog-title")?.textContent).toBe(m.t("engine_card_window_title"));
    expect(sheet.querySelector('[data-icon="iphone.and.arrow.forward"]'), "no symbol on top: the QR heads it").toBeNull();
    expect(sheet.contains(document.activeElement), "the focus is in the sheet").toBe(true);
    expect(sheet.querySelector(".koe-ui-dialog-primary"), "no default action").toBeNull();
    const footer = [...sheet.querySelectorAll(".koe-ui-dialog-footer button")].map((b) => b.textContent);
    expect(footer).toEqual([m.t("cancel")]);

    fireEvent.keyDown(document.activeElement ?? document.body, { key: "Enter" });
    await m.settle();
    expect(m.ownCalls(RpcMethods.PairingOpen), "Enter does not ask for another code").toBe(1);

    await m.click(m.button(sheet, m.t("edit_copy")));
    expect(within(m.sheet()).getByRole("button", { name: m.t("pairing_link_copied") }).querySelector('[data-icon="checkmark"]')).not.toBeNull();

    fireEvent.keyDown(document.activeElement ?? document.body, { key: "Escape" });
    await m.settle();
    expect(m.sheets()).toHaveLength(0);
    expect(linkDeviceOpen.value).toBe(false);
    await m.wait(POLL_MS * 2);
    expect(m.ownCalls(RpcMethods.PairingClose)).toBe(1);
  });

  it("closed without pairing sends one pairing.close, and a later claim with that link fails pairing_closed", async () => {
    const m = await mount();
    await m.openFromSettings();
    const window = m.devices.window!;
    await m.click(m.button(m.sheet(), m.t("cancel")));
    expect(m.sheets()).toHaveLength(0);
    await m.wait(POLL_MS * 2);
    expect(m.ownCalls(RpcMethods.PairingClose)).toBe(1);
    expect(() => m.devices.pairDevice("late phone", { token: window.token })).toThrow(FakeRpcError);
    try {
      m.devices.pairDevice("late phone", { token: window.token });
    } catch (e) {
      expect((e as FakeRpcError).code).toBe("pairing_closed");
    }
  });

  it("two sheets at once share the engine's window and its PIN; pairing.close goes only when the last one closes", async () => {
    const m = await mount();
    await m.openFromSettings();
    const pin = m.devices.window!.pin;
    // A second sheet (the welcome's, or the sidebar indicator's) over the same app.
    const second = render(
      <AppProvider app={m.app}>
        <LinkDeviceSheet onClose={() => {}} />
      </AppProvider>,
    );
    await m.settle();
    expect(m.ownCalls(RpcMethods.PairingOpen), "no second window").toBe(1);
    // The second opened over the window's, which stays rendered under it, inert and hidden.
    const sheets = within(document.body).queryAllByRole("dialog", { name: m.t("engine_card_window_title"), hidden: true });
    expect(sheets).toHaveLength(2);
    expect(new Set(sheets.map((sheet) => readQr(sheet.querySelector("svg") as unknown as SVGElement)))).toEqual(new Set([m.devices.window!.link]));

    // The window's sheet closes (its Cancel is under the second, so it is closed as its host closes it).
    await act(async () => closeLinkDevice());
    await m.settle();
    expect(within(document.body).queryAllByRole("dialog", { name: m.t("engine_card_window_title"), hidden: true })).toHaveLength(1);
    await m.wait(POLL_MS * 2);
    expect(m.ownCalls(RpcMethods.PairingClose), "the other sheet still shows it").toBe(0);
    expect(m.devices.window?.pin).toBe(pin);

    second.unmount();
    await m.wait(POLL_MS * 2);
    expect(m.ownCalls(RpcMethods.PairingClose)).toBe(1);
    expect(m.devices.window).toBeNull();
  });

  it("at expires_at the QR and the PIN go, it says the code expired, and «Nuevo código» opens another with another PIN and link", async () => {
    const m = await mount({ devices: { ttlMs: 400 } });
    await m.openFromSettings();
    const first = m.devices.window!;
    for (let i = 0; i < 20 && m.sheet().dataset["phase"] !== "expired"; i++) await m.wait(POLL_MS);
    const sheet = m.sheet();
    expect(sheet.dataset["phase"]).toBe("expired");
    expect(sheet.textContent).toContain(m.t("pairing_code_expired"));
    expect(within(sheet).queryByRole("img"), "no QR").toBeNull();
    expect(sheet.querySelector(".koe-link-device-pin"), "no PIN").toBeNull();

    m.devices.ttlMs = 300_000;
    await m.click(m.button(sheet, m.t("pairing_new_code")));
    expect(m.ownCalls(RpcMethods.PairingOpen)).toBe(2);
    const next = m.devices.window!;
    expect(m.sheet().dataset["phase"]).toBe("open");
    expect(next.link).not.toBe(first.link);
    expect(m.sheet().querySelector(".koe-link-device-pin")?.textContent).toBe(next.pin);
    expect(readQr(within(m.sheet()).getByRole("img") as unknown as SVGElement)).toBe(next.link);
  });

  it("without the own engine connected there is no PIN, and the window is asked for by itself once it connects", async () => {
    const m = await mount({ ownConnected: false });
    await act(async () => openLinkDevice());
    await m.wait(POLL_MS * 2);
    const sheet = m.sheet();
    expect(sheet.dataset["phase"]).toBe("no_engine");
    expect(within(sheet).getByRole("status").textContent).toBe(m.t("link_device_no_engine"));
    expect(sheet.querySelector(".koe-link-device-pin")).toBeNull();
    expect(m.ownCalls(RpcMethods.PairingOpen)).toBe(0);

    await act(async () => m.registry.setOwnSocket(SOCKET));
    for (let i = 0; i < 20 && m.sheet().dataset["phase"] !== "open"; i++) await m.wait(POLL_MS);
    expect(m.sheet().dataset["phase"]).toBe("open");
    expect(m.sheet().querySelector(".koe-link-device-pin")?.textContent).toBe(m.devices.window!.pin);
  });

  it("a failed pairing.open shows its error and «Reintentar», which asks again", async () => {
    const m = await mount();
    m.devices.openError = new FakeRpcError("internal", "could not open");
    await m.openFromSettings();
    const sheet = m.sheet();
    expect(sheet.dataset["phase"]).toBe("failed");
    const alert = within(sheet).getByRole("alert");
    expect(alert.textContent).toContain(m.t("engine_pairing_failed_title"));
    expect(alert.textContent).toContain(m.t("link_device_error_generic"));
    expect(sheet.querySelector(".koe-link-device-pin")).toBeNull();

    m.devices.openError = null;
    await m.click(m.button(sheet, m.t("retry")));
    expect(m.sheet().dataset["phase"]).toBe("open");
    expect(m.ownCalls(RpcMethods.PairingOpen)).toBe(2);
  });

  it("links devices to the own engine only: the remote engine is never asked to open a window or list devices", async () => {
    const m = await mount();
    await m.openFromSettings();
    await m.wait(POLL_MS * 3);
    const asked = m.studio.calls.map((call) => call.rpc.method);
    for (const method of [RpcMethods.PairingOpen, RpcMethods.PairingClose, RpcMethods.DeviceList]) expect(asked).not.toContain(method.name);
    // Devices are linked from Settings › Devices only: neither Engines' list nor a remote engine's page has the entry.
    await act(async () => {
      m.app.navigate({ kind: "settings", category: "engines" });
    });
    await m.settle();
    expect(within(m.view.container).queryByRole("button", { name: m.t("pair_device") }), "none in Engines' list").toBeNull();
    await act(async () => {
      m.app.navigation.openEnginePage(STUDIO.id);
    });
    await m.settle();
    expect(m.view.container.querySelector(`.koe-engine-page[data-engine-id="${STUDIO.id}"]`)).not.toBeNull();
    expect(within(m.view.container).queryByRole("button", { name: m.t("pair_device") }), "none on a remote engine's page").toBeNull();
    expect(m.app.context.canCall(STUDIO.id, RpcMethods.PairingOpen.name), "the app is a device there").toBe(false);
    expect(m.app.context.canCall(OWN_ENGINE_ID, RpcMethods.PairingOpen.name)).toBe(true);
  });
});

describe("«Vincular dispositivo» with the engine's remote access", () => {
  it("the QR and «Copiar el enlace» are exactly the engine's link with its tc, and nothing says remote access or shows its address", async () => {
    const relay = pairingLinks.links.find(vector => (vector.expect?.tc?.length ?? 0) >= 150);
    const m = await mount({
      devices: { hosts: ["192.0.2.41", "198.51.100.22", "studio.local"], port: 8765 },
      remote: { address: relay!.expect!.tc! },
    });
    await m.openFromSettings();
    const sheet = m.sheet();
    const window = m.devices.window!;
    const address = m.remote!.address;
    expect(new URL(window.link).searchParams.get("tc"), "the engine's link carries its address").toBe(address);
    expect(readQr(within(sheet).getByRole("img") as unknown as SVGElement), "the QR is the link, untouched").toBe(window.link);
    await m.click(m.button(sheet, m.t("edit_copy")));
    expect(m.copied).toEqual([window.link]);
    // Remote access simply works: no row, no box, no address.
    expect(sheet.querySelector("[data-remote-access]")).toBeNull();
    expect(document.body.innerHTML.replace(/<svg[\s\S]*?<\/svg>/g, "")).not.toContain(address);
  });

  it("only local-only links warn about leaving the network", async () => {
    const plain = await mount({ devices: { hosts: ["192.168.1.20"], port: 8765 } });
    await plain.openFromSettings();
    expect(plain.sheet().textContent).toContain(plain.t("engine_card_window_local"));
    cleanup();
    for (const stop of stops.splice(0)) stop();
    closeLinkDevice();
    const m = await mount({ devices: { hosts: ["192.168.1.20"], port: 8765 }, remote: {} });
    await m.openFromSettings();
    expect(new URL(m.devices.window!.link).searchParams.has("tc")).toBe(true);
    expect(m.sheet().textContent).not.toContain(m.t("engine_card_window_local"));
  });

  it("a rotation while the sheet is open renews its code: the new QR carries the new address", async () => {
    const m = await mount({ devices: { hosts: ["192.168.1.20"] }, remote: {} });
    await m.openFromSettings();
    const first = m.devices.window!;
    const old = m.remote!.address;
    m.remote!.rotateElsewhere();
    for (let i = 0; i < 20 && m.ownCalls(RpcMethods.PairingOpen) < 2; i++) await m.wait(POLL_MS);
    expect(m.ownCalls(RpcMethods.PairingOpen)).toBe(2);
    const next = m.devices.window!;
    expect(next.pin).not.toBe(first.pin);
    expect(new URL(next.link).searchParams.get("tc")).toBe(m.remote!.address);
    expect(m.remote!.address).not.toBe(old);
    expect(m.sheet().dataset["phase"]).toBe("open");
    expect(readQr(within(m.sheet()).getByRole("img") as unknown as SVGElement)).toBe(next.link);
  });

  it("«Nuevo código» after a rotation carries the new address", async () => {
    const m = await mount({ devices: { hosts: ["192.168.1.20"] }, remote: {} });
    await m.openFromSettings();
    m.remote!.rotateElsewhere();
    await m.settle();
    await m.click(m.button(m.sheet(), m.t("pairing_new_code")));
    expect(new URL(m.devices.window!.link).searchParams.get("tc")).toBe(m.remote!.address);
    expect(readQr(within(m.sheet()).getByRole("img") as unknown as SVGElement)).toBe(m.devices.window!.link);
  });

  it("remote access coming up renews the code; a stable address keeps it and disabling removes tc", async () => {
    const m = await mount({ devices: { hosts: ["192.168.1.20"] }, remote: { enabled: false } });
    await m.openFromSettings();
    expect(new URL(m.devices.window!.link).searchParams.has("tc")).toBe(false);
    m.remote!.setEnabledElsewhere(true);
    for (let i = 0; i < 20 && m.ownCalls(RpcMethods.PairingOpen) < 2; i++) await m.wait(POLL_MS);
    expect(m.ownCalls(RpcMethods.PairingOpen)).toBe(2);
    expect(new URL(m.devices.window!.link).searchParams.get("tc")).toBe(m.remote!.address);

    // The relay fails and comes back with the same address: the code stays.
    m.remote!.setState("failed", { code: "remote_relay_unreachable", text: "relay unreachable" });
    m.remote!.setState("running");
    await m.wait(POLL_MS * 3);
    expect(m.ownCalls(RpcMethods.PairingOpen), "same address, same code").toBe(2);
    // The new code advertises only the remaining route.
    m.remote!.setEnabledElsewhere(false);
    await m.wait(POLL_MS * 3);
    expect(m.ownCalls(RpcMethods.PairingOpen)).toBe(3);
    expect(new URL(m.devices.window!.link).searchParams.has("tc")).toBe(false);
    expect(m.remote!.statusCalls, "remote.status asked after each change").toBeGreaterThanOrEqual(3);
  });

  it("with the sheet closed, a rotation opens no window", async () => {
    const m = await mount({ devices: { hosts: ["192.168.1.20"] }, remote: {} });
    await m.openFromSettings();
    await m.click(m.button(m.sheet(), m.t("cancel")));
    const asked = m.remote!.statusCalls;
    m.remote!.rotateElsewhere();
    await m.wait(POLL_MS * 2);
    // Devices has no separate connection controls requesting the private address.
    expect(m.remote!.statusCalls).toBe(asked);
    expect(m.ownCalls(RpcMethods.PairingOpen)).toBe(1);
  });
});

describe("the empty home's «Pair your phone»", () => {
  /** The empty home painted beside the window, over the same app. */
  const home = (m: Awaited<ReturnType<typeof mount>>) => {
    const view = render(
      <AppProvider app={m.app}>
        <HomeView />
      </AppProvider>,
    );
    // By its selector: under the open sheet the rest of the page is hidden from the accessibility tree.
    return () => view.container.querySelector<HTMLElement>('.koe-home-card[data-card="phone"]')!;
  };

  it("with no device: «Pair your phone», «Show QR code», which opens «Vincular dispositivo» with its QR", async () => {
    const m = await mount();
    const card = home(m);
    await m.settle();
    expect(card().getAttribute("role")).toBe("group");
    expect(card().querySelector("h2")?.textContent).toBe(m.t("home_phone_title"));
    expect(card().querySelector(".koe-home-card-done")).toBeNull();
    expect(card().querySelector(".koe-home-card-line")?.textContent).toBe(m.t("home_phone_text"));
    await m.click(m.button(card(), m.t("home_phone_action")));
    expect(m.sheet().dataset["phase"]).toBe("open");
    expect(m.ownCalls(RpcMethods.PairingOpen)).toBe(1);
  });

  it("follows the engine's devices: one by name, done, «… and 1 more», and «Pair another device» opens the same QR", async () => {
    const m = await mount({ devices: { devices: [{ deviceId: "old", name: "iPad", pairedAt: Date.now() - 86_400_000, connected: false }] } });
    const card = home(m);
    const title = () => card().querySelector("h2")?.getAttribute("aria-label");
    await m.settle();
    expect(title()).toBe("iPad");
    expect(card().querySelector("h2 .koe-home-card-done")).not.toBeNull();
    expect(card().querySelector(".koe-home-card-line")?.textContent).toBe(m.t("home_phone_linked_text"));

    await m.click(m.button(card(), m.t("home_phone_link_another")));
    expect(m.sheet().dataset["phase"]).toBe("open");
    // The new phone, connected, is the one named, as the sidebar's indicator does; only its name is cut short.
    const pixel = m.devices.pairDevice("Pixel 9", { token: m.devices.window!.token });
    for (let i = 0; i < 30 && title() === "iPad"; i++) await m.wait(POLL_MS);
    expect(title()).toBe(m.t("home_phone_linked_more", "Pixel 9", 1));
    expect(card().querySelector(".koe-home-card-title-name")?.textContent).toBe("Pixel 9");

    // The connected one is named though another was paired later; none connected, the one paired last.
    m.devices.setConnected(pixel.deviceId, false);
    m.devices.setConnected("old", true);
    for (let i = 0; i < 30 && title() !== m.t("home_phone_linked_more", "iPad", 1); i++) await m.wait(POLL_MS);
    expect(title()).toBe(m.t("home_phone_linked_more", "iPad", 1));
    m.devices.setConnected("old", false);
    for (let i = 0; i < 30 && title() !== m.t("home_phone_linked_more", "Pixel 9", 1); i++) await m.wait(POLL_MS);
    expect(title()).toBe(m.t("home_phone_linked_more", "Pixel 9", 1));
  });
});
