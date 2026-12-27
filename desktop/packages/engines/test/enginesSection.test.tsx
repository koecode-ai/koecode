/*
 * Settings › Engines in the window, the list of engines and the page of each, against fake engines: the own one on its socket and two paired remote
 * ones behind the in-memory transport. The app is composed as the real entry composes it (the shell's core and this
 * feature), with the engines' services bound as the boot binds them.
 */
import { EngineConnections, EngineRegistry, InMemoryEngineStore, OWN_ENGINE_ID, type PairedEngineInput, TransportDialer, reconnectPolicy } from "@koe/koewire-client";
import { App, AppProvider, FeatureStores, MemoryFiles, Window, composeApp, coreFeature, enginePage } from "@koe/shell";
import { ClientDispatcher, ClientStore } from "@koe/state";
import { FakeEngine, FramePipe } from "@koe/testing";
import { createTexts } from "@koe/texts";
import { RpcMethods } from "@koecode/koewire";
import { act, cleanup, fireEvent, render, within } from "@testing-library/react";
import { afterEach, describe, expect, it } from "vitest";
import { FakeLocalNetwork, FakeRemoteAccess } from "../src/testing";
import { FORGOTTEN_KEY, ForgottenEngines, type IdentityStatus, addEngineOpen, bindEngines, closeAddEngine, enginesFeature, shortFingerprint } from "../src/index";

const SOCKET = "/tmp/koe-engines-test/koecode.sock";
const ADDED_AT = Date.UTC(2026, 10, 1, 9, 30);
const CONNECTED_AT = Date.UTC(2026, 10, 16, 18, 5);

const STUDIO: PairedEngineInput = {
  id: "engine-studio",
  name: "studio",
  hosts: ["10.0.0.7", "studio.tailnet.ts.net"],
  port: 8767,
  spkiPin: "40".repeat(32),
  addedAt: ADDED_AT,
};
const LAB: PairedEngineInput = { id: "engine-lab", name: "lab", hosts: ["10.0.0.9"], port: 8765, spkiPin: "9f".repeat(32), addedAt: ADDED_AT };
/** An engine in another network: its host does not answer, and it has a remote access address. */
const FAR: PairedEngineInput = { id: "engine-far", name: "far", hosts: ["192.0.2.10"], port: 8765, spkiPin: "7c".repeat(32), addedAt: ADDED_AT, tailcat: "tcomRhc2VydmVyX3B1YmxpYw" };
/** An engine with no host of its own (`--listen none`): only remote access. */
const HEADLESS: PairedEngineInput = { id: "engine-headless", name: "headless", hosts: [], port: 8765, spkiPin: "6d".repeat(32), addedAt: ADDED_AT, tailcat: "tcaGVhZGxlc3M" };

let stops: (() => void)[] = [];

afterEach(() => {
  cleanup();
  for (const stop of stops.splice(0)) stop();
  closeAddEngine();
});

/** The connections of a paired engine: the direct addresses it was paired by, and remote access off. */
const connectionsOf = ({ hosts, port }: PairedEngineInput) => [
  new FakeRemoteAccess({ enabled: false }),
  new FakeLocalNetwork({ enabled: true, addresses: hosts.map((host) => ({ kind: "ip", host, port })) }),
];

async function mount(o: { identity?: IdentityStatus | null; retryAfterMs?: number; remote?: boolean; several?: boolean } = {}) {
  const transport = new FramePipe();
  const remoteAccess = new FakeRemoteAccess({ firstPort: 41_000 });
  const own = new FakeEngine({ name: "laptop", ...(o.remote === true ? { domains: [remoteAccess] } : {}) });
  const studio = new FakeEngine({ name: "studio", engineId: STUDIO.id, domains: connectionsOf(STUDIO) });
  const lab = new FakeEngine({ name: "lab", engineId: LAB.id, domains: connectionsOf(LAB) });
  transport.listen({ kind: "unix", path: SOCKET }, own);
  transport.listen({ kind: "tcp", hosts: [STUDIO.hosts[0]!], port: STUDIO.port, spkiSha256: STUDIO.spkiPin }, studio);
  transport.listen({ kind: "tcp", hosts: [LAB.hosts[0]!], port: LAB.port, spkiSha256: LAB.spkiPin }, lab);
  if (o.remote === true) {
    // The own engine's forwards, in the order they are asked for, each to its engine.
    transport.listen(FramePipe.forwardAddress(41_000), new FakeEngine({ name: "far", engineId: FAR.id }), { spkiSha256: FAR.spkiPin });
    transport.listen(FramePipe.forwardAddress(41_001), new FakeEngine({ name: "headless", engineId: HEADLESS.id }), { spkiSha256: HEADLESS.spkiPin });
  }
  const registry = await EngineRegistry.load(new InMemoryEngineStore(o.remote === true ? [FAR] : [STUDIO, LAB]));
  // Several engines at once unless said: these tests are about an account with Pro.
  registry.allowSeveral(o.several ?? true);
  const dialer = new TransportDialer(transport);
  const composition = composeApp([coreFeature, enginesFeature]);
  // A key the window uses and no package has fails the test.
  const texts = createTexts("es", {
    onMissing: (key) => {
      throw new Error(`text key without a text: ${key}`);
    },
  });
  const client = () => composition.protocol.describe({ deviceName: "dev-laptop", appVersion: "0.0.0-test" });
  // Waits long enough that only «Reconectar» brings an engine back within a test.
  const policy = reconnectPolicy({ initialDelayMs: o.retryAfterMs ?? 60_000, maxDelayMs: 600_000 });
  const connections = EngineConnections.create({ registry, dialer, client, policy, logger: () => {}, wallClock: () => CONNECTED_AT });
  const state = ClientStore.following(connections, registry, { os: "linux", logger: () => {} });
  const dispatcher = new ClientDispatcher(state, { logger: () => {} });
  const files = new MemoryFiles();
  const stores = await FeatureStores.open(files, ["shell", ...composition.features.map((feature) => feature.id)]);
  const app = new App({ composition, client: state, dispatcher, stores, texts, logger: () => {} });
  const identityReads: number[] = [];
  let identity = o.identity === undefined ? { storage: "keyring", state: "ready" } : o.identity;
  const unbind = bindEngines({
    registry,
    connections,
    dialer,
    client,
    logger: () => {},
    identity: async () => {
      identityReads.push(identityReads.length);
      return identity as IdentityStatus | null;
    },
    replaceLostIdentity: async () => {
      identity = { storage: "keyring", state: "ready" };
    },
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
  const openSection = async () => {
    await act(async () => {
      app.navigate({ kind: "settings", category: "engines" });
    });
    await settle();
  };
  const section = () => view.getByRole("region", { name: t("settings_engines") });
  /** The list's rows, each an engine that opens its page. */
  const rows = () => [...section().querySelectorAll<HTMLElement>("[data-navigates][data-engine-id]")];
  const row = (name: string) => within(section()).getByRole("button", { name });
  const click = async (element: HTMLElement) => {
    fireEvent.click(element);
    await settle();
  };
  /** Opens the page of the engine named `name` from its row, and gives it. */
  const openPage = async (name: string) => {
    await click(row(name));
    return page();
  };
  const page = () => {
    const open = section().querySelector<HTMLElement>(".koe-engine-page");
    if (open === null) throw new Error("no engine page is open");
    return open;
  };
  /** The window's way back, in the island of Settings. */
  const backButton = () => {
    const button = view.container.querySelector<HTMLElement>('.koe-window-strip [data-action="back"]');
    if (button === null) throw new Error("no way back");
    return button;
  };
  const back = async () => click(backButton());
  const crumbs = () => [...view.container.querySelectorAll(".koe-window-strip [data-crumb]")].map((crumb) => crumb.textContent);
  const part = (container: HTMLElement, name: string) => within(container).getByRole("group", { name });
  const action = (container: HTMLElement, name: string) => within(container).getByRole("button", { name });
  return { remoteAccess, transport, own, studio, lab, registry, connections, app, files, view, t, settle, openSection, section, rows, row, openPage, page, back, backButton, crumbs, part, click, action, identityReads };
}

describe("Settings › Engines", () => {
  it("refreshes the winning socket on entry, reflects a live change and retains it through loss", async () => {
    const m = await mount();
    const handles: string[] = [];
    let network = "Tailscale";
    Object.assign(m.transport, { directNetwork: async (handle: string) => {
      handles.push(handle);
      return network;
    } });
    await m.openSection();
    const page = await m.openPage("lab");
    await m.settle();
    expect(handles).toHaveLength(1);
    expect(handles[0]).toMatch(/^candidate-/);
    const path = () => page.querySelector("[data-path]")?.textContent;
    expect(page.textContent).toContain(m.t("engine_card_direct"));
    network = "lan";
    await act(async () => m.app.client.store(LAB.id)!.refreshPath());
    expect(page.textContent).toContain(m.t("engine_card_direct"));
    expect(handles[1]).toBe(handles[0]);
    m.lab.stop();
    await m.settle();
    expect(path()).toContain(m.t("connection_path_lan"));
    expect(page.textContent).toContain(m.t("engine_page_last_connected"));
    expect(page.textContent).not.toContain(m.t("connection_path"));
  });

  it("uses effective ports and avoids claiming remote access after all destinations disappear", async () => {
    const m = await mount();
    await m.openSection();
    await act(async () => {
      await m.registry.replaceAddresses(STUDIO.id, STUDIO.spkiPin, [{ host: "studio.example", port: 9001, kind: "additional" }]);
      await m.registry.setAppEndpoint(STUDIO.id, { host: "2001:db8::1", port: 9002 });
    });
    expect(m.row("studio").querySelector("[data-route=host]")?.textContent).toBe("studio.example:9001");
    const page = await m.openPage("studio");
    expect(page.querySelector("[data-action=save-address]")).toBeNull();
    m.studio.stop();
    await m.settle();
    const field = () => within(page).getByRole<HTMLInputElement>("textbox", { name: m.t("engine_page_other_address") });
    expect(field().value).toBe("2001:db8::1");
    for (const host of ["bad host", "new.example", ""]) {
      fireEvent.change(field(), { target: { value: host } });
      await m.click(m.action(page, m.t("save")));
      expect(field().value).toBe(host);

      expect(!!within(page).queryByRole("alert")).toBe(host === "bad host");
      const entry = m.registry.get(STUDIO.id);
      expect(entry?.kind === "remote" && entry.routes.app?.host).toBe(host === "bad host" ? "2001:db8::1" : host || undefined);
    }
    await m.back();
    await act(async () => {
      await m.registry.replaceAddresses(STUDIO.id, STUDIO.spkiPin, []);
      await m.registry.setAppEndpoint(STUDIO.id, null);
    });
    expect(m.row("studio").querySelector("[data-route]")).toBeNull();
  });

  it("shows an engine reached through remote access as «Desde cualquier red», never the forward's local address or port", async () => {
    const m = await mount({ remote: true });
    await m.openSection();
    const leaks = (element: HTMLElement) => {
      expect(element.textContent).not.toContain("127.0.0.1");
      expect(element.textContent).not.toContain("41000");
      expect(element.textContent).not.toContain("41001");
      expect(element.textContent).not.toContain(FAR.tailcat);
    };
    const farRow = m.row("far");
    expect(farRow.textContent).not.toContain(m.t("remote_access"));
    expect(m.t("engines_remote_access")).toBe("Desde cualquier red");
    leaks(farRow);
    expect(m.remoteAccess.openForwards).toHaveLength(1);

    const far = await m.openPage("far");
    expect(far.textContent).toContain(m.t("engines_remote_access"));
    leaks(far);
    await m.back();

    // One with no address of its own says so in its line and in place of its addresses, with no port.
    await act(async () => {
      m.registry.upsert(HEADLESS);
    });
    await m.settle();
    expect(m.row("headless").querySelector("[data-route]")).toBeNull();
    leaks(m.row("headless"));
    const headless = await m.openPage("headless");
    expect(headless.querySelector(".koe-engine-addresses")).toBeNull();

    leaks(headless);
  });

  it("an engine reached by its host shows its first address and port, and no remote access row", async () => {
    const m = await mount();
    await m.openSection();
    expect(m.row("studio").querySelector("[data-route=host]")?.textContent).toBe("10.0.0.7:8767");
    const studio = await m.openPage("studio");
    expect(studio.querySelector("[data-route=remote-access]")).toBeNull();
  });

  it("lists the own engine first, then each remote in the registry's order, one row each and no «Quitar» in the list", async () => {
    const m = await mount();
    await m.openSection();
    const rows = m.rows();
    expect(rows.map((r) => r.dataset["engineId"]), "own first, then the remotes in the registry's order").toEqual([OWN_ENGINE_ID, STUDIO.id, LAB.id]);
    expect(rows[0]!.dataset["kind"]).toBe("own");
    expect(rows[0]!.querySelector("[data-route=own]")?.textContent, "this computer and its version").toBe(m.t("engine_of_this_computer"));
    expect(rows[0]!.querySelector(".koe-engine-state")?.textContent).toBe(m.t("connected"));
    expect(m.row("studio").querySelector(".koe-engine-state")?.textContent, "its state in words").toBe(m.t("connected"));
    expect(within(m.section()).queryByRole("button", { name: m.t("engine_card_unlink") }), "removing is on the engine's page").toBeNull();
    expect(m.row("studio").querySelector("[data-old-engine]")).toBeNull();
    expect(within(m.section()).queryByRole("alert"), "the identity is in the keyring: nothing to warn").toBeNull();
  });

  it("without Pro lists the paired engines after the own one as «Needs Pro», never connected; they come back with Pro, with no restart (point 13)", async () => {
    const m = await mount({ several: false });
    await m.openSection();
    expect(m.rows().map((r) => r.dataset["engineId"])).toEqual([OWN_ENGINE_ID, STUDIO.id, LAB.id]);
    expect(m.rows().map((r) => r.dataset["kind"])).toEqual(["own", "hidden", "hidden"]);
    expect(m.row("studio").querySelector(".koe-engine-state")?.textContent).toBe(m.t("engines_state_needs_pro"));
    expect(m.registry.engines.map((e) => e.id), "kept, not removed").toEqual([STUDIO.id, LAB.id]);
    expect(m.connections.get(STUDIO.id), "not connected").toBeUndefined();
    const own = m.connections.get(OWN_ENGINE_ID);
    await act(async () => m.registry.allowSeveral(true));
    await m.settle();
    expect(m.rows().map((r) => r.dataset["engineId"])).toEqual([OWN_ENGINE_ID, STUDIO.id, LAB.id]);
    expect(m.rows().map((r) => r.dataset["kind"])).toEqual(["own", "remote", "remote"]);
    expect(m.row("studio").querySelector(".koe-engine-state")?.textContent).toBe(m.t("connected"));
    expect(m.connections.get(OWN_ENGINE_ID), "the own engine's connection is the same one").toBe(own);
    await act(async () => m.registry.allowSeveral(false));
    await m.settle();
    expect(m.rows().map((r) => r.dataset["kind"])).toEqual(["own", "hidden", "hidden"]);
    expect(m.connections.get(STUDIO.id), "closed again").toBeUndefined();
    expect(m.connections.get(OWN_ENGINE_ID)?.state.value.kind).toBe("connected");
  });

  it("the page of an engine hidden without Pro says why, «Iniciar sesión» opens Settings › Cuenta, and «Quitar» removes it", async () => {
    const m = await mount({ several: false });
    await m.openSection();
    const page = await m.openPage("studio");
    expect(page.dataset["kind"]).toBe("hidden");
    expect(page.textContent).toContain(`${STUDIO.hosts[0]}:${STUDIO.port}`);
    expect(page.textContent).toContain(m.t("engines_never_connected"));
    expect(page.textContent).toContain(m.t("engines_needs_pro_hint"));
    expect(page.querySelector(".koe-devices")).toBeNull();
    await m.click(m.action(page, m.t("engines_needs_pro_sign_in")));
    const { settings } = m.app.navigation.state.value;
    expect(settings).toEqual([{ kind: "section", id: "engines" }, { kind: "engine", id: STUDIO.id }, { kind: "section", id: "account" }]);

    // The engine is not in the app's state, and the way back names it all the same.
    expect(m.backButton().getAttribute("aria-label")).toBe(m.t("back_to", "studio"));
    await m.back();
    expect(m.page().dataset["engineId"]).toBe(STUDIO.id);
    expect(m.crumbs()).toEqual([m.t("settings"), m.t("settings_engines"), "studio"]);
    await m.back();
    await m.openPage("lab");
    await m.click(m.action(m.page(), m.t("engine_card_unlink")));
    await m.click(within(m.view.getByRole("alertdialog")).getByRole("button", { name: m.t("unpair") }));
    expect(m.registry.get(LAB.id)).toBeUndefined();
    expect(m.rows().map((r) => r.dataset["engineId"])).toEqual([OWN_ENGINE_ID, STUDIO.id]);
    expect(m.lab.openConnections, "never dialled").toHaveLength(0);
  });

  it("shows the local fingerprint returned by engine.info", async () => {
    const m = await mount();
    const fingerprint = "ab".repeat(32);
    m.own.handle(RpcMethods.EngineInfo, () => ({ engine: m.own.engine, capabilities: m.own.capabilities, fingerprint }));
    await m.openSection();
    const own = await m.openPage(m.rows()[0]!.getAttribute("aria-label")!);
    expect(own.querySelector(".koe-engine-fingerprint")?.textContent).toBe(shortFingerprint(fingerprint));
  });

  it("the own engine's page: its information, what other features know of it, and no «Quitar»", async () => {
    const m = await mount();
    await m.openSection();
    const own = await m.openPage(m.rows()[0]!.getAttribute("aria-label")!);
    expect(own.querySelector(".koe-engine-fingerprint")).toBeNull();
    expect(own.dataset["kind"]).toBe("own");
    expect(m.part(own, m.t("engine")).querySelector('[data-fact="version"]')?.textContent).toBe("0.4.0-fake");
    expect(own.querySelector(".koe-devices")).not.toBeNull();
    expect(within(own).queryByRole("button", { name: m.t("engine_card_unlink") }), "the own engine cannot be removed").toBeNull();
    expect(within(own).getByRole("button", { name: m.t("engine_card_restart") })).toBeTruthy();
  });

  it("a remote engine's page: its information, how it is reached with its facts, and «Quitar»; back to the list", async () => {
    const m = await mount();
    await m.openSection();
    const studio = await m.openPage("studio");
    expect(studio.dataset["kind"]).toBe("remote");
    expect(m.crumbs().at(-1)).toBe("studio");
    expect(m.part(studio, m.t("engine"))).toBeTruthy();
    const connection = studio;
    expect(connection.querySelector(".koe-engine-fingerprint")?.textContent).toBe(shortFingerprint(STUDIO.spkiPin));
    expect(shortFingerprint(STUDIO.spkiPin)).toBe("4040 4040 4040 4040");
    expect(studio.querySelector(".koe-devices")).toBeNull();
    expect(within(studio).getByRole("button", { name: m.t("engine_card_unlink") })).toBeTruthy();
    expect(within(studio).queryByRole("button", { name: m.t("retry") }), "nothing to reconnect while connected").toBeNull();
    expect(enginePage(m.app.navigation.state.value)).toBe(STUDIO.id);

    await m.back();
    expect(enginePage(m.app.navigation.state.value)).toBeUndefined();
    expect(m.rows()).toHaveLength(3);
    const lab = await m.openPage("lab");
    expect(lab.querySelector(".koe-engine-fingerprint")?.textContent).toBe(shortFingerprint(LAB.spkiPin));
  });

  it("a remote engine that is not connected: how it is reached and its actions, and one line in place of the rest", async () => {
    const m = await mount();
    m.lab.stop();
    await m.settle();
    await m.openSection();
    const lab = await m.openPage("lab");
    expect(lab.dataset["connected"]).toBe("false");
    expect(lab.querySelector('[data-group="facts"]'), "no information without the engine").toBeNull();
    expect(lab.querySelector('[data-group="updates"]')).toBeNull();
    expect(within(lab).getByRole("textbox", { name: m.t("engine_page_other_address") })).toBeTruthy();
    expect(within(lab).queryByRole("button", { name: m.t("engine_card_restart") }), "nothing to restart").toBeNull();
    expect(lab.querySelector("[data-path]")?.textContent).toContain(m.t("local_network_title"));
    expect(within(lab).getByRole("button", { name: m.t("engine_card_unlink") })).toBeTruthy();
  });

  it("opening an engine's page leaves the engine of the picker of Agents and Koe as it was", async () => {
    const m = await mount();
    await act(async () => {
      m.app.navigate({ kind: "settings", category: "agent", engineId: LAB.id });
    });
    await m.openSection();
    await m.openPage("studio");
    expect(m.app.navigation.state.value).toMatchObject({ settings: expect.arrayContaining([{ kind: "engine", id: STUDIO.id }]), settingsEngineId: LAB.id });
    // Another category, and back: the list.
    await act(async () => {
      m.app.navigate({ kind: "settings", category: "agent" });
    });
    expect(m.app.navigation.state.value.settingsEngineId).toBe(LAB.id);
    await m.openSection();
    expect(enginePage(m.app.navigation.state.value)).toBeUndefined();
    expect(m.rows()).toHaveLength(3);
  });

  it("says when the identity is not in the keyring because the system has none", async () => {
    const m = await mount({ identity: { storage: "file", state: "ready" } });
    await m.openSection();
    const alert = within(m.section()).getByRole("alert");
    expect(alert.textContent).toContain(m.t("engines_identity_in_file"));
    expect(within(alert).queryByRole("button"), "nothing to retry: it works").toBeNull();
  });

  it("says when the keyring does not let the identity be read, and «Reintentar» reads it again and retries every remote now", async () => {
    const m = await mount({ identity: { storage: "keyring", state: "unreadable" } });
    m.studio.stop();
    await m.settle();
    await m.openSection();
    expect(m.row("studio").querySelector(".koe-engine-state")?.textContent).toBe(m.t("reconnecting"));
    const alert = within(m.section()).getByRole("alert");
    expect(alert.textContent).toContain(m.t("engines_identity_unreadable"));
    expect(m.rows()[0]!.textContent, "the own engine keeps working").toContain(m.t("connected"));

    m.studio.start();
    const reads = m.identityReads.length;
    await m.click(m.action(alert, m.t("retry")));
    expect(m.identityReads.length).toBe(reads + 1);
    expect(m.row("studio").querySelector(".koe-engine-state")?.textContent, "retried at once, not after the backoff").toBe(m.t("connected"));
  });

  it("says when the keyring no longer has the identity, and makes another only when the user asks for it", async () => {
    const m = await mount({ identity: { storage: "keyring", state: "lost" } });
    m.studio.stop();
    await m.settle();
    await m.openSection();
    const alert = () => within(m.section()).queryByRole("alert");
    expect(alert()!.textContent).toContain(m.t("engines_identity_lost"));
    m.studio.start();
    await m.click(m.action(alert()!, m.t("retry")));
    expect(alert(), "still lost").not.toBeNull();
    await m.click(m.action(alert()!, m.t("engines_identity_replace")));
    expect(alert()).toBeNull();
    expect(m.row("studio").querySelector(".koe-engine-state")?.textContent).toBe(m.t("connected"));
  });

  it("«Quitar» asks first; confirmed, the connected engine is told (device.unpair), closed and removed, the list comes back and the other engines stay", async () => {
    const m = await mount();
    let unpairs = 0;
    m.studio.handle(RpcMethods.DeviceUnpair, () => {
      unpairs++;
      // The engine answers, then revokes the device (its answer goes out first).
      setTimeout(() => m.studio.closeConnections("revoked", "device revoked"), 0);
      return {};
    });
    await m.openSection();
    const labConnection = m.connections.get(LAB.id);

    await m.openPage("studio");
    await m.click(m.action(m.page(), m.t("engine_card_unlink")));
    const dialog = m.view.getByRole("alertdialog", { name: m.t("engine_card_unlink_title", "studio") });
    await m.click(within(dialog).getByRole("button", { name: m.t("cancel") }));
    expect(m.view.queryByRole("alertdialog"), "cancelled: nothing happens").toBeNull();
    expect(m.registry.get(STUDIO.id)).toBeDefined();
    expect(unpairs).toBe(0);

    await m.click(m.action(m.page(), m.t("engine_card_unlink")));
    await m.click(within(m.view.getByRole("alertdialog")).getByRole("button", { name: m.t("unpair") }));

    expect(unpairs, "the engine was told").toBe(1);
    expect(m.registry.get(STUDIO.id), "gone from the registry").toBeUndefined();
    expect(m.connections.get(STUDIO.id), "its connection closed").toBeUndefined();
    expect(m.studio.openConnections).toHaveLength(0);
    expect(m.app.navigation.state.value.settings, "its page went with it, back to the list").toEqual([{ kind: "section", id: "engines" }]);
    expect(m.rows().map((r) => r.dataset["engineId"])).toEqual([OWN_ENGINE_ID, LAB.id]);
    expect(within(m.section()).queryByRole("status"), "it was told: no notice").toBeNull();
    expect(m.view.container.querySelector(`[data-kind="forgotten"]`), "its revocation is not taken for it forgetting this computer").toBeNull();
    // The others are untouched: the same connection, still connected.
    expect(m.connections.get(LAB.id)).toBe(labConnection);
    expect(m.row("lab").querySelector(".koe-engine-state")?.textContent).toBe(m.t("connected"));
    expect(m.rows()[0]!.textContent).toContain(m.t("connected"));
    expect(m.lab.calls.map((c) => c.rpc.method)).not.toContain(RpcMethods.DeviceUnpair.name);
  });

  it("an engine that cannot be reached is removed all the same, with the notice that it still has this computer as a device", async () => {
    const m = await mount();
    m.lab.stop();
    await m.settle();
    await m.openSection();
    expect(m.row("lab").querySelector(".koe-engine-state")?.textContent).toBe(m.t("reconnecting"));

    // A prompt waits in its outbox for the engine to come back.
    const labConnection = m.connections.get(LAB.id)!;
    void labConnection.continuity
      .sendPrompt({ sessionId: "6f9619ff-8b86-d011-b42d-00c04fc964ff", messageId: "0b0e2c9a-1111-4222-8333-944455556666", text: "hola" }, null)
      .catch(() => {});
    expect(labConnection.continuity.outbox.size()).toBe(1);
    const callsBefore = m.lab.calls.length;
    await m.openPage("lab");
    await m.click(m.action(m.page(), m.t("engine_card_unlink")));
    await m.click(within(m.view.getByRole("alertdialog")).getByRole("button", { name: m.t("unpair") }));

    expect(m.registry.get(LAB.id)).toBeUndefined();
    expect(within(m.section()).getByRole("status").textContent).toContain(m.t("engines_removed_still_paired", "lab"));
    expect(m.row("studio").querySelector(".koe-engine-state")?.textContent, "the other remote stays").toBe(m.t("connected"));

    // Back on: nothing connects to it any more, and what it had queued went with it.
    m.lab.start();
    await m.settle();
    expect(m.lab.openConnections).toHaveLength(0);
    expect(m.lab.calls, "nothing more reached it, not even the prompt it had queued").toHaveLength(callsBefore);
    expect(labConnection.isRunning).toBe(false);

    await m.click(within(within(m.section()).getByRole("status")).getByRole("button", { name: m.t("close") }));
    expect(within(m.section()).queryByRole("status")).toBeNull();
  });

  it("«Reintentar» on its page tries an unreachable engine now, without waiting for the backoff", async () => {
    const m = await mount();
    m.lab.stop();
    await m.settle();
    await m.openSection();
    const state = m.connections.get(LAB.id)!.state.value;
    expect(state.kind).toBe("unreachable");
    expect(state.kind === "unreachable" && state.retryInMs, "the next try is a minute away").toBe(60_000);

    await act(async () => m.connections.get(LAB.id)!.connect());
    await m.settle();
    m.lab.start();
    await m.settle();
    expect(m.row("lab").querySelector(".koe-engine-state")?.textContent, "still waiting").toBe(m.t("engine_offline"));
    await m.openPage("lab");
    await m.click(m.action(m.page(), m.t("retry")));
    expect(m.page().querySelector("[data-group=facts]")).not.toBeNull();
    expect(within(m.page()).queryByRole("button", { name: m.t("retry") })).toBeNull();
  });

  it("an engine that revoked this computer says it no longer recognizes it, here and in the sidebar, offers «Volver a emparejar» and «Quitar», and is not retried", async () => {
    const m = await mount({ retryAfterMs: 1 });
    m.studio.closeConnections("revoked", "device revoked");
    await m.settle();

    // In the sidebar, where its group was.
    const group = m.view.container.querySelector<HTMLElement>(`.koe-sidebar .koe-engine-forgotten[data-engine-id="${STUDIO.id}"]`);
    expect(group, "its group says so").not.toBeNull();
    expect(group!.textContent).toContain(m.t("host_status_revoked"));
    expect(group!.querySelector('[data-action="engine-details"]')).not.toBeNull();
    // Its name in the heading the other engines' headers have (their type, no margins), not a bare <h2>; how it shares
    // the line with the state takes a layout, so the screenshots check it (`sidebar-engine-forgotten`).
    expect(group!.querySelector(".koe-engine-header > .koe-engine-heading > .koe-engine-name")?.textContent, "its name, as the other headers'").toBe("studio");
    expect(within(group!).getByRole("button", { name: m.t("host_repair_action") })).toBeTruthy();
    expect(within(group!).getByRole("button", { name: m.t("engine_page_forget_confirm") })).toBeTruthy();

    await m.openSection();
    const listed = m.row("studio");
    expect(listed.dataset["kind"]).toBe("forgotten");
    expect(listed.querySelector(".koe-engine-state")?.textContent).toBe(m.t("engines_state_forgotten"));
    const page = await m.openPage("studio");
    expect(page.dataset["kind"]).toBe("forgotten");
    expect(page.querySelector("[data-path]")?.textContent).toContain(m.t("local_network_title"));
    expect(page.querySelector("[data-action=engine-details]")).toBeNull();
    expect(page.querySelector("[data-action=pair-again]")).not.toBeNull();
    expect(page.textContent).toContain(m.t("engines_forgotten_hint"));
    expect(within(page).queryByRole("button", { name: m.t("retry") })).toBeNull();

    // Not retried, however short the backoff.
    await act(async () => new Promise((resolve) => setTimeout(resolve, 30)));
    await m.settle();
    expect(m.studio.openConnections).toHaveLength(0);
    expect(m.registry.get(STUDIO.id)).toBeUndefined();

    // «Volver a emparejar»: the same dialog as «Añadir motor», on the engine's address and port.
    await m.click(m.action(m.page(), m.t("host_repair_action")));
    const dialog = m.view.getByRole("dialog", { name: m.t("engine_card_window_address") });
    expect((within(dialog).getByLabelText(m.t("engines_add_address")) as HTMLInputElement).value).toBe("10.0.0.7:8767");
    await m.click(within(dialog).getByRole("button", { name: m.t("cancel") }));

    // «Quitar», confirmed: gone from here and from the sidebar, back on the list.
    await m.click(m.action(m.page(), m.t("engine_card_unlink")));
    const remove = m.view.getByRole("alertdialog", { name: m.t("engine_card_unlink_title", "studio") });
    expect(remove.textContent).toContain(m.t("engine_card_again"));
    await m.click(within(remove).getByRole("button", { name: m.t("unpair") }));
    expect(m.rows().map((r) => r.dataset["engineId"])).toEqual([OWN_ENGINE_ID, LAB.id]);
    expect(m.row("lab").querySelector(".koe-engine-state")?.textContent, "the other remote is untouched").toBe(m.t("connected"));
    expect(m.studio.calls.map((c) => c.rpc.method)).not.toContain(RpcMethods.DeviceUnpair.name);
  });

  it("an engine whose welcome is no longer authenticated (the identity was lost) is shown the same way", async () => {
    const m = await mount({ retryAfterMs: 1 });
    m.lab.paired = false;
    m.lab.dropConnections();
    await m.settle();
    await act(async () => new Promise((resolve) => setTimeout(resolve, 20)));
    await m.settle();
    await m.openSection();
    expect(m.row("lab").dataset["kind"]).toBe("forgotten");
    expect(m.registry.get(LAB.id)).toBeUndefined();
    expect(m.row("studio").dataset["kind"]).toBe("remote");
  });

  it("pairing a forgotten engine again takes it off the list of forgotten ones, and its open page becomes a remote's", async () => {
    const m = await mount();
    m.studio.closeConnections("revoked", "device revoked");
    await m.settle();
    await m.openSection();
    expect(m.row("studio").dataset["kind"]).toBe("forgotten");
    await m.openPage("studio");
    await act(async () => {
      m.registry.upsert(STUDIO);
    });
    await m.settle();
    expect(m.page().dataset["kind"]).toBe("remote");
    await m.back();
    expect(m.view.container.querySelectorAll(`[data-engine-id="${STUDIO.id}"][data-kind="forgotten"]`)).toHaveLength(0);
    expect(m.row("studio").dataset["kind"]).toBe("remote");
  });

  it("«Añadir motor» in the list opens the same dialog as the sidebar's", async () => {
    const m = await mount();
    await m.openSection();
    expect(m.view.container.querySelector(".koe-sidebar-footer .koe-add-engine-button"), "the sidebar's entry is not in sight in Settings").toBeNull();
    await m.click(within(m.section()).getByRole("button", { name: m.t("engines_add") }));
    expect(addEngineOpen.value).toBe(true);
    const dialog = m.view.getByRole("dialog", { name: m.t("add_mac") });
    expect(dialog.textContent).toContain(m.t("welcome_connect_paste"));
    expect(within(dialog).getByRole("button", { name: m.t("engine_card_window_address") })).toBeTruthy();
    expect(m.view.getAllByRole("dialog"), "one dialog").toHaveLength(1);
  });
});

describe("ForgottenEngines", () => {
  it("is kept between launches, but for the engines paired again meanwhile", async () => {
    const registry = await EngineRegistry.load(new InMemoryEngineStore([STUDIO, LAB]));
    // Several engines at once: these tests are about an account with Pro.
    registry.allowSeveral(true);
    const forgotten = new ForgottenEngines(registry);
    const stored = new Map<string, unknown>();
    const store = {
      get: <T,>(key: string) => stored.get(key) as T | undefined,
      set: (key: string, value: unknown) => void stored.set(key, value),
      delete: (key: string) => void stored.delete(key),
    };
    forgotten.keepIn(store);
    const { ConnectionError } = await import("@koe/koewire-client");
    await registry.setAppEndpoint(STUDIO.id, { host: "studio.example", port: 9002 });
    registry.remove(STUDIO.id, ConnectionError.unpaired("opaque", "revoked"));
    registry.remove(LAB.id);
    expect(forgotten.engines.value.map((e) => e.id), "only the one that forgot this computer; the user's removal is not kept").toEqual([STUDIO.id]);
    expect((stored.get(FORGOTTEN_KEY) as { id: string }[]).map((e) => e.id)).toEqual([STUDIO.id]);

    // Another launch, with the same store.
    const next = await EngineRegistry.load(new InMemoryEngineStore([LAB]));
    // Several engines at once: these tests are about an account with Pro.
    next.allowSeveral(true);
    const again = new ForgottenEngines(next);
    again.keepIn(store);
    expect(again.engines.value.map((e) => e.name)).toEqual(["studio"]);
    expect(again.engines.value[0]!.failure).toMatchObject({ key: "pair_again", detail: "revoked" });
    expect(again.engines.value[0]!.hosts).toEqual(STUDIO.hosts);
    expect(again.engines.value[0]!.routes.app).toEqual({ host: "studio.example", port: 9002 });
    again.dismiss(STUDIO.id);

    // Its remote access address is kept too, to pair it again from anywhere.
    const remote = await EngineRegistry.load(new InMemoryEngineStore([{ ...LAB, tailcat: "tclab" }]));
    // Several engines at once: these tests are about an account with Pro.
    remote.allowSeveral(true);
    const withAddress = new ForgottenEngines(remote);
    withAddress.keepIn(store);
    remote.remove(LAB.id, ConnectionError.unpaired("revoked"));
    expect((stored.get(FORGOTTEN_KEY) as { tailcat?: string }[]).map((e) => e.tailcat)).toEqual(["tclab"]);
    const relaunched = new ForgottenEngines(await EngineRegistry.load(new InMemoryEngineStore([])));
    relaunched.keepIn(store);
    expect(relaunched.engines.value.map((e) => e.tailcat)).toEqual(["tclab"]);
    relaunched.dismiss(LAB.id);
    expect(stored.get(FORGOTTEN_KEY)).toEqual([]);

    // One paired again before the store is read is not brought back.
    stored.set(FORGOTTEN_KEY, [{ ...STUDIO, kind: "remote" }]);
    const third = new ForgottenEngines(await EngineRegistry.load(new InMemoryEngineStore([STUDIO])));
    third.keepIn(store);
    expect(third.engines.value).toEqual([]);
  });
});
