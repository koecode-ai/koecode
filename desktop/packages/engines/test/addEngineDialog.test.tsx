/*
 * The «Añadir motor» flow in the window, against fake engines: the own one on its socket, and a remote one that pairs
 * by link or by PIN behind the in-memory transport. The app is composed as the real entry composes it (the shell's core and
 * this feature), with the engines' services bound as the boot binds them.
 */
import { ConnectionError, EngineConnections, OWN_ENGINE_ID, Spki, hexToBytes } from "@koe/koewire-client";
import { App, AppProvider, FeatureStores, MemoryFiles, Window, composeApp, coreFeature } from "@koe/shell";
import { ClientDispatcher, ClientStore } from "@koe/state";
import { FakeEngine, FramePipe } from "@koe/testing";
import { createTexts } from "@koe/texts";
import { act, cleanup, fireEvent, render, within } from "@testing-library/react";
import { afterEach, describe, expect, it, vi } from "vitest";
import { SeveralEnginesArePro, addEngineOpen, bindEngines, closeAddEngine, enginesFeature, openAddEngine, pairingErrorText } from "../src/index";
import * as discovery from "../src/pairing/discovery";
import { FakeRemoteAccess } from "../src/testing/index";
import { ADDRESS, ENGINE_CERTIFICATE, ENGINE_SPKI, HOST, MITM_SPKI, NOWHERE, PORT, pinRig } from "./pairingSupport";

const SOCKET = "/tmp/koe-engines-test/koecode.sock";

let stops: (() => void)[] = [];

afterEach(() => {
  cleanup();
  vi.restoreAllMocks();
  vi.unstubAllGlobals();
  for (const stop of stops.splice(0)) stop();
  closeAddEngine();
});

/**
 * With `remote`, both engines have remote access: the own one gives forwards (ports 41000 and up, which reach the
 * remote engine) and the remote one answers `remote.tailcat` with its own address. This
 * client's identity is the pipe's `clientCertificate`.
 */
async function mount(o: { language?: "es" | "en"; remote?: boolean; several?: boolean } = {}) {
  const remoteAccess = new FakeRemoteAccess({ address: ADDRESS });
  const ownAccess = new FakeRemoteAccess({ firstPort: 41_000, forwardNodeKey: `nodekey:${"0c".repeat(32)}` });
  const rig = await pinRig(o.remote === true ? { remote: remoteAccess } : {});
  // The account's Pro: several engines unless said.
  rig.registry.allowSeveral(o.several ?? true);
  const own = new FakeEngine({
    name: "laptop",
    ...(o.remote === true ? { domains: [ownAccess] } : {}),
  });
  rig.transport.listen({ kind: "unix", path: SOCKET }, own);
  if (o.remote === true) {
    for (const port of [41_000, 41_001, 41_002]) rig.transport.listen(FramePipe.forwardAddress(port), rig.engine, { spkiSha256: ENGINE_SPKI });
  }
  const composition = composeApp([coreFeature, enginesFeature]);
  // A key the window uses and no package has fails the test.
  const texts = createTexts(o.language ?? "es", {
    onMissing: (key) => {
      throw new Error(`text key without a text: ${key}`);
    },
  });
  const client = () => composition.protocol.describe({ deviceName: "dev-laptop", appVersion: "0.0.0-test" });
  const connections = EngineConnections.create({ registry: rig.registry, dialer: rig.dialer, client, logger: () => {} });
  const state = ClientStore.following(connections, rig.registry, { os: "linux", logger: () => {} });
  const dispatcher = new ClientDispatcher(state, { logger: () => {} });
  const stores = await FeatureStores.open(new MemoryFiles(), ["shell", ...composition.features.map((feature) => feature.id)]);
  const app = new App({ composition, client: state, dispatcher, stores, texts, logger: () => {} });
  const probe = {
    probe: async (host: string, port: number) => {
      rig.probes.push(`${host}:${port}`);
      if (host === NOWHERE) throw ConnectionError.unreachable(host);
      return ENGINE_CERTIFICATE;
    },
  };
  const unbind = bindEngines({ registry: rig.registry, connections, dialer: rig.dialer, client, logger: rig.logger.log, probe });
  const stopFeatures = app.start();
  connections.start();
  rig.registry.setOwnSocket(SOCKET);
  stops.push(() => {
    unbind();
    stopFeatures();
    connections.stop();
    state.close();
  });

  const settle = () =>
    act(async () => {
      for (let i = 0; i < 10; i++) {
        await rig.transport.settle();
        await new Promise((resolve) => setTimeout(resolve, 0));
      }
    });
  const view = render(
    <AppProvider app={app}>
      <Window />
    </AppProvider>,
  );
  await settle();
  // «Añadir motor» lives in Settings › Motores (the sidebar's foot holds Koe, the devices and Settings, as the Mac's).
  await act(async () => app.navigation.openSettings("engines"));
  await settle();
  const t = texts.t;
  // The shared dialog renders in the overlay layer, under document.body; its name is the title of the step it is at.
  const dialog = () => view.getByRole("dialog");
  /** The focused element, where the keys go. */
  const focused = () => (document.activeElement ?? document.body) as HTMLElement;
  const press = async (key: string, target: HTMLElement = focused()) => {
    fireEvent.keyDown(target, { key });
    await settle();
  };
  const button = (name: string) => view.getByRole("button", { name });
  const field = (label: string) => view.getByLabelText(label) as HTMLInputElement;
  const type = (label: string, value: string) => fireEvent.change(field(label), { target: { value } });
  const click = async (name: string) => {
    fireEvent.click(button(name));
    await settle();
  };
  const paste = (value: string) => fireEvent.paste(dialog(), { clipboardData: { getData: () => value } });
  return { paste, ...rig, own, remoteAccess, ownAccess, app, view, t, settle, dialog, focused, press, button, field, type, click };
}

const link = (token: string, fp = ENGINE_SPKI) => `koecode://pair?h=${HOST},192.168.9.9&p=${PORT}&fp=${fp}&t=${token}&n=Studio%20box`;

describe("the «Añadir motor» dialog", () => {
  it("follows nearby engines until dismissal or selection and uses the existing PIN flow", async () => {
    const stop = vi.fn();
    const browse = vi.spyOn(discovery, "browseEngines").mockReturnValue(stop);
    const m = await mount();
    await m.click(m.t("engines_add"));
    const update = browse.mock.calls[0]![0];
    const pin = m.pins.open("482913");
    const engines = [{ name: "Studio", hosts: [NOWHERE, HOST], port: PORT }];
    act(() => update(engines));
    expect(m.button(m.t("engine_card_window_confirm"))).toBeTruthy();
    act(() => update([]));
    expect(m.dialog().textContent).not.toContain("Studio");
    await m.click(m.t("cancel"));
    expect(stop).toHaveBeenCalledTimes(1);
    await m.click(m.t("engines_add"));
    act(() => browse.mock.calls[1]![0](engines));
    await m.click(m.t("engine_card_window_confirm"));
    expect(stop).toHaveBeenCalledTimes(2);
    expect(m.probes).toEqual([`${NOWHERE}:${PORT}`, `${HOST}:${PORT}`]);
    expect(m.dialog().dataset["step"]).toBe("enter_pin");
    m.type(m.t("add_engine_pin_field"), pin);
    await m.settle();
    expect(m.registry.engines.map((engine) => engine.hosts)).toEqual([[HOST]]);
  });

  it("reads only on request, supports keyboard paste after denial and still requires confirmation", async () => {
    const m = await mount();
    const readText = vi.fn().mockRejectedValue(new Error("denied"));
    const navigator = Object.create(window.navigator);
    Object.defineProperty(navigator, "clipboard", { value: { readText } });
    vi.stubGlobal("navigator", navigator);
    await m.click(m.t("engines_add"));
    expect(readText).not.toHaveBeenCalled();
    await m.click(m.t("edit_paste"));
    expect(m.view.getByRole("alert")).toBeTruthy();
    m.paste(link(m.engine.openPairing().token));
    expect(m.dialog().dataset["step"]).toBe("confirm_link");
    expect(m.engine.connections).toHaveLength(0);
  });

  it("keeps both manual ways available when browsing fails", async () => {
    const m = await mount();
    await m.click(m.t("engines_add"));
    expect(m.dialog().textContent).toContain(m.t("pairing_discovery_off"));
    expect(m.button(m.t("edit_paste"))).toBeTruthy();
    expect(m.button(m.t("engine_card_window_address"))).toBeTruthy();
  });

  it("opens for adding and pairing again with the sidebar collapsed", async () => {
    const m = await mount();
    act(() => m.app.navigation.setSidebarCollapsed(true));
    expect(m.view.container.querySelector(".koe-sidebar-footer")).toBeNull();

    await m.click(m.t("engines_add"));
    expect(m.dialog().textContent).toContain(m.t("welcome_connect_paste"));
    await m.click(m.t("cancel"));

    act(() => openAddEngine({ host: HOST, port: PORT }));
    expect(m.field(m.t("engines_add_address")).value).toBe(HOST + ":" + PORT);
    await m.click(m.t("cancel"));
    expect(m.view.queryByRole("dialog")).toBeNull();
  });

  it("opens from its entry in Settings › Motores, not from the sidebar's foot, with the link and the address and PIN", async () => {
    const m = await mount();
    expect(m.view.container.querySelector(".koe-sidebar-footer .koe-add-engine-button"), "no entry in the sidebar's foot").toBeNull();
    expect(m.view.container.querySelector("[data-engines=list] [data-action='add-engine']"), "the entry is in the list's card").not.toBeNull();
    expect(m.view.queryByRole("dialog")).toBeNull();

    await m.click(m.t("engines_add"));

    const dialog = m.dialog();
    expect(dialog.textContent).toContain(m.t("welcome_connect_paste"));
    expect(m.button(m.t("engine_card_window_address"))).toBeTruthy();
    await m.click(m.t("cancel"));
    expect(m.view.queryByRole("dialog")).toBeNull();
  });

  it("rejects an invalid port and offers one address field", async () => {
    const m = await mount();
    await m.click(m.t("engines_add"));
    await m.click(m.t("engine_card_window_address"));
    m.type(m.t("engines_add_address"), "studio:99999");
    expect(m.field(m.t("engines_add_address")).getAttribute("aria-invalid")).toBe("true");
    expect(m.button(m.t("engine_card_window_continue")).hasAttribute("disabled")).toBe(true);
    await m.press("Enter");
    expect(m.probes).toEqual([]);
  });

  it("pasting asks for confirmation, then Enter confirms", async () => {
    const m = await mount();
    const { token } = m.engine.openPairing();
    await m.click(m.t("engines_add"));
    m.paste(link(token));
    const dialog = m.dialog();
    expect(dialog.querySelector(".koe-ui-dialog-title")?.textContent).toBe(m.t("add_engine_confirm_title", "Studio box"));
    const footer = [...dialog.querySelectorAll(".koe-ui-dialog-footer button")].map((b) => b.textContent);
    expect(footer, "Cancel left of the default action").toEqual([m.t("cancel"), m.t("engine_card_window_confirm")]);
    expect(m.focused(), "with no field, the default action has the focus").toBe(dialog.querySelector(".koe-ui-dialog-primary"));

    await m.press("Enter", dialog);
    expect(m.dialog().querySelector(".koe-ui-dialog-title")?.textContent).toBe(m.t("add_engine_paired_title", "studio"));
    expect(m.registry.engines.map((e) => e.id)).toEqual([m.engine.engine.engineId]);
  });

  it("Enter connects to the address and completing six digits submits the PIN", async () => {
    const m = await mount();
    const pin = m.pins.open("482913");
    await m.click(m.t("engines_add"));
    await m.click(m.t("engine_card_window_address"));
    m.type(m.t("engines_add_address"), HOST + ":" + String(PORT));
    await m.press("Enter", m.field(m.t("engines_add_address")));
    expect(m.probes).toEqual([`${HOST}:${PORT}`]);
    expect(m.dialog().querySelector(".koe-ui-dialog-title")?.textContent).toBe(m.t("engine_card_window_with", "studio"));
    expect(m.focused(), "the PIN field has the focus").toBe(m.field(m.t("add_engine_pin_field")));

    await m.press("Enter");
    expect(m.registry.engines).toEqual([]);
    m.type(m.t("add_engine_pin_field"), "000000");
    await m.settle();
    expect(m.view.getByRole("alert").textContent).toBe(m.t("engine_card_window_wrong"));
    expect(m.focused(), "the field is given back to type it again").toBe(m.field(m.t("add_engine_pin_field")));

    m.type(m.t("add_engine_pin_field"), pin);
    await m.settle();
    expect(m.dialog().querySelector(".koe-ui-dialog-title")?.textContent).toBe(m.t("add_engine_paired_title", "studio"));
    expect(m.registry.engines.map((e) => e.id)).toEqual([m.engine.engine.engineId]);
  });

  it("another entry (the Motores section's) opens the same dialog", async () => {
    const m = await mount();
    await act(async () => openAddEngine());
    expect(m.dialog()).toBeTruthy();
    expect(addEngineOpen.value).toBe(true);
    await m.press("Escape");
    expect(m.view.queryByRole("dialog")).toBeNull();
  });

  it("a pasted link shows who it pairs with before sending anything, then pairs and the engine joins the sidebar", async () => {
    const m = await mount();
    const { token } = m.engine.openPairing();
    await m.click(m.t("engines_add"));

    m.paste(`  ${link(token)} `);

    const dialog = m.dialog();
    expect(dialog.querySelector("h2")?.textContent).toBe(m.t("add_engine_confirm_title", "Studio box"));
    expect(dialog.querySelector(".koe-add-engine-address")?.textContent).toBe(`${HOST}:${PORT}`);
    expect(dialog.querySelector(".koe-add-engine-fingerprint")?.textContent).toBe(Spki.shortFingerprint(hexToBytes(ENGINE_SPKI)));
    expect(m.engine.connections, "nothing was sent before confirming").toHaveLength(0);

    await m.click(m.t("engine_card_window_confirm"));

    expect(m.dialog().querySelector("h2")?.textContent).toBe(m.t("add_engine_paired_title", "studio"));
    expect(m.registry.engines.map((e) => e.id)).toEqual([m.engine.engine.engineId]);
    expect(m.engine.connections[0]!.pairedAs).toBe("dev-laptop");
    expect(m.engine.connections[0]!.hello?.client.kind).toBe("desktop_app");
    const store = m.app.client.store(m.engine.engine.engineId);
    expect(store?.status.value).toBe("connected");
    expect(m.app.client.store(OWN_ENGINE_ID)?.status.value).toBe("connected");
    expect(m.logger.lines.join("\n")).not.toContain(token);

    await m.click(m.t("done"));
    expect(m.view.queryByRole("dialog")).toBeNull();
    // Back to the sessions, the engine is in the sidebar, beside the own one, connected.
    await act(async () => m.app.navigation.showSessions());
    await m.settle();
    const groups = [...m.view.container.querySelectorAll(".koe-engine-name")].map((e) => e.textContent);
    expect(groups).toContain("studio");
  });

  it("a link whose fingerprint is not the engine's says so, and the token is never sent", async () => {
    const m = await mount();
    const { token } = m.engine.openPairing();
    await m.click(m.t("engines_add"));
    m.paste(link(token, MITM_SPKI).replace(",192.168.9.9", ""));
    await m.click(m.t("engine_card_window_confirm"));

    expect(m.view.getByRole("alert").textContent).toBe(m.t("add_engine_error_not_the_engine"));
    expect(m.engine.connections).toHaveLength(0);
    expect(m.registry.engines).toEqual([]);
    // Retry tries the same link again.
    expect(m.button(m.t("retry"))).toBeTruthy();
  });

  it("a text that is not a pairing link is said so without connecting", async () => {
    const m = await mount();
    await m.click(m.t("engines_add"));
    m.paste("https://example.com/pair?t=secret");

    expect(m.view.getByRole("alert").textContent).toBe(m.t("pairing_error_invalid_link"));
    expect(m.engine.connections).toHaveLength(0);
    expect(m.logger.lines.join("\n")).not.toContain("secret");
    await m.click(m.t("add_engine_start_over"));
    expect(m.button(m.t("edit_paste"))).toBeTruthy();
  });

  it("a used link asks for a new one", async () => {
    const m = await mount();
    m.engine.openPairing();
    await m.click(m.t("engines_add"));
    m.paste(link("not-the-token"));
    await m.click(m.t("engine_card_window_confirm"));

    expect(m.view.getByRole("alert").textContent).toBe(m.t("add_engine_error_invalid_token"));
    await m.click(m.t("pairing_new_code"));
    expect(m.button(m.t("edit_paste"))).toBeTruthy();
    expect(m.registry.engines).toEqual([]);
  });

  it("by address and PIN: a wrong PIN can be retried without typing the address again", async () => {
    const m = await mount();
    const pin = m.pins.open("482913");
    await m.click(m.t("engines_add"));

    await m.click(m.t("engine_card_window_address"));
    m.type(m.t("engines_add_address"), HOST + ":" + String(PORT));
    await m.click(m.t("engine_card_window_continue"));

    expect(m.probes).toEqual([`${HOST}:${PORT}`]);
    const dialog = m.dialog();
    expect(dialog.querySelector("h2")?.textContent).toBe(m.t("engine_card_window_with", "studio"));
    expect(dialog.querySelector(".koe-add-engine-fingerprint")).toBeNull();

    m.type(m.t("add_engine_pin_field"), "000000");
    await m.settle();
    expect(m.view.getByRole("alert").textContent).toBe(m.t("engine_card_window_wrong"));
    expect(m.registry.engines).toEqual([]);
    expect(m.field(m.t("add_engine_pin_field")).getAttribute("aria-invalid")).toBe("true");

    m.type(m.t("add_engine_pin_field"), pin);
    await m.settle();

    expect(m.dialog().querySelector("h2")?.textContent).toBe(m.t("add_engine_paired_title", "studio"));
    expect(m.registry.engines).toMatchObject([{ id: m.engine.engine.engineId, hosts: [HOST], port: PORT, spkiPin: ENGINE_SPKI }]);
    expect(m.probes, "the address was not asked again").toHaveLength(1);
    expect(m.logger.lines.join("\n")).not.toContain(pin);
    expect(m.logger.lines.join("\n")).not.toContain("000000");
  });

  it("a closed window on the PIN asks for a new code on the other computer", async () => {
    const m = await mount();
    m.pins.open("482913");
    await m.click(m.t("engines_add"));
    await m.click(m.t("engine_card_window_address"));
    m.type(m.t("engines_add_address"), HOST + ":" + String(PORT));
    await m.click(m.t("engine_card_window_continue"));
    m.engine.closePairing();

    m.type(m.t("add_engine_pin_field"), "482913");
    await m.settle();

    expect(m.view.getByRole("alert").textContent).toBe(m.t("add_engine_error_closed_pin"));
    const pin = m.pins.open("777111");
    await m.click(m.t("pairing_new_code"));
    m.type(m.t("add_engine_pin_field"), pin);
    await m.settle();
    expect(m.registry.engines.map((e) => e.id)).toEqual([m.engine.engine.engineId]);
  });

  it("an engine whose confirmation does not check is not stored, and the link is offered instead", async () => {
    const m = await mount();
    const pin = m.pins.open("482913");
    m.pins.answer = "wrong_confirmation";
    await m.click(m.t("engines_add"));
    await m.click(m.t("engine_card_window_address"));
    m.type(m.t("engines_add_address"), HOST + ":" + String(PORT));
    await m.click(m.t("engine_card_window_continue"));
    m.type(m.t("add_engine_pin_field"), pin);
    await m.settle();

    expect(m.view.getByRole("alert").textContent).toBe(m.t("add_engine_error_not_verified"));
    expect(m.registry.engines).toEqual([]);
    await m.click(m.t("add_engine_use_link"));
    expect(m.button(m.t("edit_paste"))).toBeTruthy();
  });

  it("an engine already paired is not added twice, and the dialog says so", async () => {
    const m = await mount();
    const { token } = m.engine.openPairing();
    await m.click(m.t("engines_add"));
    m.paste(link(token));
    await m.click(m.t("engine_card_window_confirm"));
    await m.click(m.t("done"));

    await m.click(m.t("engines_add"));
    m.paste(link(m.engine.openPairing().token));
    expect(m.dialog().textContent).toContain(m.t("add_engine_known_hint"));
    await m.click(m.t("engine_card_window_confirm"));

    expect(m.dialog().querySelector("h2")?.textContent).toBe(m.t("add_engine_known_title", "studio"));
    expect(m.registry.engines).toHaveLength(1);
  });

  it("an unreachable address says so and retries the same address", async () => {
    const m = await mount();
    await m.click(m.t("engines_add"));
    await m.click(m.t("engine_card_window_address"));
    m.type(m.t("engines_add_address"), "10.9.9.9" + ":" + "8767");
    await m.click(m.t("engine_card_window_continue"));

    expect(m.view.getByRole("alert").textContent).toBe(m.t("add_engine_error_unreachable"));
    await m.click(m.t("retry"));
    expect(m.view.getByRole("alert").textContent).toBe(m.t("add_engine_error_unreachable"));
    expect(m.probes).toEqual(["10.9.9.9:8767", "10.9.9.9:8767"]);
  });

  it("closing the dialog while it waits for the PIN closes the pairing connection", async () => {
    const m = await mount();
    m.pins.open("482913");
    await m.click(m.t("engines_add"));
    await m.click(m.t("engine_card_window_address"));
    m.type(m.t("engines_add_address"), HOST + ":" + String(PORT));
    await m.click(m.t("engine_card_window_continue"));
    expect(m.engine.connections.at(-1)?.isOpen).toBe(true);

    await m.press("Escape");

    expect(m.view.queryByRole("dialog")).toBeNull();
    expect(m.engine.connections.every((c) => !c.isOpen), "no connection to the engine is left open").toBe(true);
    expect(m.registry.engines).toEqual([]);
  });
});

describe("«Añadir motor» and remote access", () => {
  it.each(["en", "es"] as const)("a tunnel-only link pairs through the own engine without offering PIN (%s)", async language => {
    const m = await mount({ remote: true, language });
    const { token } = m.engine.openPairing();
    await m.click(m.t("engines_add"));
    m.paste(`koecode://pair?p=${PORT}&fp=${ENGINE_SPKI}&t=${token}&tc=${ADDRESS}`);

    const dialog = m.dialog();
    expect(dialog.querySelector("h2")?.textContent).toBe(m.t("engine_card_window_unnamed"));
    const address = dialog.querySelector(".koe-add-engine-address");
    expect(address?.textContent).toBe(m.t("engines_remote_access"));
    expect(address?.getAttribute("data-remote-access")).toBe("tailcat");
    expect(dialog.textContent).not.toContain(ADDRESS);
    expect(m.engine.connections, "nothing was sent before confirming").toHaveLength(0);
    expect(m.ownAccess.forwardsOpened).toEqual([]);

    await m.click(m.t("engine_card_window_confirm"));

    expect(m.dialog().querySelector("h2")?.textContent).toBe(m.t("add_engine_paired_title", "studio"));
    expect(m.registry.engines).toEqual([expect.objectContaining({ id: m.engine.engine.engineId, hosts: [], tailcat: ADDRESS })]);
    expect(m.app.client.store(m.engine.engine.engineId)?.status.value).toBe("connected");
    // One forward for the pairing (closed), one for the engine's connection (open).
    expect(m.ownAccess.forwardsOpened.map((f) => f.address)).toEqual([ADDRESS, ADDRESS]);
    expect(m.ownAccess.openForwards.map((f) => f.port)).toEqual([41_001]);
    expect(m.logger.lines.join("\n")).not.toContain(ADDRESS);
  });

  it("a link with remote access whose host does not answer shows that host, and pairs through the forward", async () => {
    const m = await mount({ remote: true });
    m.remoteAccess.address = "tcreplacement";
    const { token } = m.engine.openPairing();
    await m.click(m.t("engines_add"));
    m.paste(`koecode://pair?h=${NOWHERE}&p=${PORT}&fp=${ENGINE_SPKI}&t=${token}&n=Studio&tc=${ADDRESS}`);
    expect(m.dialog().querySelector(".koe-add-engine-address")?.textContent).toBe(`${NOWHERE}:${PORT}`);
    await m.click(m.t("engine_card_window_confirm"));
    expect(m.registry.engines).toEqual([expect.objectContaining({ hosts: [NOWHERE], tailcat: "tcreplacement" })]);
    expect(m.ownAccess.forwardsOpened.map(f => f.address)).toEqual([ADDRESS, ADDRESS, "tcreplacement"]);
    expect(m.ownAccess.openForwards.map(f => f.port)).toEqual([41_002]);
  });

  it("an engine paired by the LAN learns this client's forward key and its address is stored; a rotation is followed", async () => {
    const m = await mount({ remote: true });
    const { token } = m.engine.openPairing();
    await m.click(m.t("engines_add"));
    m.paste(link(token));
    await m.click(m.t("engine_card_window_confirm"));
    await m.settle();

    const id = m.engine.engine.engineId;
    expect(m.app.client.store(id)?.status.value).toBe("connected");
    expect(m.remoteAccess.nodeKeys, "this client's forward key, registered on the remote one").toEqual([m.ownAccess.forwardKeys.get(m.transport.clientCertificate)]);
    expect(m.registry.get(id)).toMatchObject({ hosts: [HOST, "192.168.9.9"], tailcat: m.remoteAccess.address });
    expect(m.ownAccess.forwardsOpened, "no forward while the LAN answers").toEqual([]);

    // The remote engine changes its address while connected: it is asked again and stored.
    const before = m.remoteAccess.address;
    m.remoteAccess.rotateElsewhere();
    await m.settle();
    expect(m.remoteAccess.address).not.toBe(before);
    expect(m.registry.get(id)).toMatchObject({ tailcat: m.remoteAccess.address });
    expect(m.remoteAccess.nodeKeys).toHaveLength(2);

    // Turned off, its address goes: it is asked again once it is back on.
    m.remoteAccess.setEnabledElsewhere(false);
    await m.settle();
    expect(m.registry.get(id)).not.toHaveProperty("tailcat");

    const log = m.logger.lines.join("\n");
    expect(log).not.toContain(before);
    expect(log).not.toContain(m.remoteAccess.address);
  });

  it("the remote engine learns this client's own key, and the forwards carry its identity", async () => {
    const m = await mount({ remote: true });
    const identity = m.transport.clientCertificate;
    // Another local client of this computer asked first: it took the engine's key, and this client gets its own.
    const others = m.ownAccess.forwardKeyOf("aa".repeat(32));
    const { token } = m.engine.openPairing();
    await m.click(m.t("engines_add"));
    m.paste(link(token));
    await m.click(m.t("engine_card_window_confirm"));
    await m.settle();

    const id = m.engine.engine.engineId;
    expect(m.ownAccess.forwardKeyCalls).toEqual([identity]);
    const mine = m.ownAccess.forwardKeys.get(identity);
    expect(mine).not.toBe(others);
    expect(m.remoteAccess.nodeKeys, "this client's own key, not the engine's").toEqual([mine]);
    expect(m.registry.get(id)).toMatchObject({ tailcat: m.remoteAccess.address });

    // A rotation registers the same key again.
    m.remoteAccess.rotateElsewhere();
    await m.settle();
    expect(m.remoteAccess.nodeKeys).toEqual([mine, mine]);
  });

  it("a pairing through remote access asks for its forwards with this client's identity", async () => {
    const m = await mount({ remote: true });
    const { token } = m.engine.openPairing();
    await m.click(m.t("engines_add"));
    m.paste(`koecode://pair?p=${PORT}&fp=${ENGINE_SPKI}&t=${token}&tc=${ADDRESS}`);
    await m.click(m.t("engine_card_window_confirm"));
    await m.settle();
    expect(m.app.client.store(m.engine.engine.engineId)?.status.value).toBe("connected");
    expect(m.ownAccess.forwardsOpened.map((f) => [f.address, f.identity])).toEqual([
      [ADDRESS, m.transport.clientCertificate],
      [ADDRESS, m.transport.clientCertificate],
    ]);
  });
});

describe("pairing without Pro (point 14)", () => {
  it("says at once that several engines are Pro, both account actions open Settings › Account; nothing is sent", async () => {
    const m = await mount({ several: false });
    m.engine.openPairing();
    await m.click(m.t("engines_add"));
    const dialog = m.dialog();
    expect(dialog.dataset["step"]).toBe("needs_pro");
    expect(dialog.textContent).toContain(m.t("pairing_error_several_engines_pro_mac"));
    expect(within(dialog).queryByRole("button", { name: m.t("edit_paste") }), "no way to pair is offered").toBeNull();
    expect(m.engine.connections, "no engine was dialled").toHaveLength(0);
    expect(m.probes, "no certificate was read").toEqual([]);

    await m.click(m.t("buying_get_pro"));
    expect(m.view.queryByRole("dialog")).toBeNull();
    expect(m.app.navigation.state.value).toMatchObject({ lastSection: "account", settings: expect.arrayContaining([{ kind: "section", id: "account" }]) });

    await act(async () => m.app.navigation.openSettings("engines"));
    await m.settle();
    await m.click(m.t("engines_add"));
    await m.click(m.t("pairing_several_engines_sign_in"));
    expect(m.view.queryByRole("dialog")).toBeNull();
    expect(m.app.navigation.state.value).toMatchObject({ lastSection: "account", settings: expect.arrayContaining([{ kind: "section", id: "account" }]) });
  });

  it("offers the ways to pair as soon as the account has Pro, and refuses again when it ends, with the dialog open", async () => {
    const m = await mount({ several: false });
    await m.click(m.t("engines_add"));
    expect(m.dialog().dataset["step"]).toBe("needs_pro");
    await act(async () => m.registry.allowSeveral(true));
    expect(m.dialog().dataset["step"]).toBe("choose");
    await act(async () => m.registry.allowSeveral(false));
    expect(m.dialog().dataset["step"]).toBe("needs_pro");
  });

  it("refuses in the pairing itself, by link and by PIN, before dialling or reading a certificate", async () => {
    const rig = await pinRig();
    rig.registry.allowSeveral(false);
    const { token } = rig.engine.openPairing();
    await expect(rig.pairing.pairLink(rig.pairing.preview(link(token)).link)).rejects.toBeInstanceOf(SeveralEnginesArePro);
    await expect(rig.pairing.startPin(HOST, PORT)).rejects.toBeInstanceOf(SeveralEnginesArePro);
    expect(rig.engine.connections).toHaveLength(0);
    expect(rig.probes).toEqual([]);
    expect(rig.registry.engines).toEqual([]);
    expect(pairingErrorText(new SeveralEnginesArePro(), true)).toEqual({ message: "pairing_error_several_engines_pro_mac", action: "dismiss" });
  });
});
