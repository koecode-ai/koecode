/*
 * Renaming an engine from Settings › Engines, against fake engines: the own one on its socket
 * and a paired remote one. «Rename…» sends `engine.rename`, a blank name cannot be sent, and the
 * engine's refusal shows localized; `engine.changed` renames the engine in the sidebar and Settings without
 * reconnecting. Its colour the same way:
 * «Color» sends `engine.set_color`, and the colour the engine says tints its tag in the sidebar.
 */
import { EngineConnections, EngineRegistry, InMemoryEngineStore, OWN_ENGINE_ID, type PairedEngineInput, TransportDialer, reconnectPolicy } from "@koe/koewire-client";
import { App, AppProvider, FeatureStores, MemoryFiles, Window, composeApp, coreFeature } from "@koe/shell";
import { ClientDispatcher, ClientStore } from "@koe/state";
import { FakeEngine, FakeRpcError, FramePipe } from "@koe/testing";
import { createTexts } from "@koe/texts";
import { type EngineInfo, type EngineRenameParams, type EngineSetColorParams, KoeValue, RpcMethods } from "@koecode/koewire";
import { act, cleanup, fireEvent, render, within } from "@testing-library/react";
import { afterEach, describe, expect, it } from "vitest";
import { bindEngines, closeLinkDevice, enginesFeature, linkDeviceFor } from "../src/index";
import { FakeDevices } from "../src/testing";

const SOCKET = "/tmp/koe-engines-test/koecode.sock";
const STUDIO: PairedEngineInput = { id: "engine-studio", name: "studio", hosts: ["10.0.0.7"], port: 8767, spkiPin: "40".repeat(32), addedAt: 0 };
const OWN_INFO: EngineInfo = { engineId: "6f1c0000-0000-4000-8000-000000000001", engineName: "laptop", kind: "linux", os: "linux", arch: "amd64", engineVersion: "0.4.2" };
const STUDIO_INFO: EngineInfo = { engineId: STUDIO.id, engineName: "studio", kind: "linux", os: "darwin", arch: "arm64", engineVersion: "0.4.1" };

let stops: (() => void)[] = [];

afterEach(() => {
  cleanup();
  for (const stop of stops.splice(0)) stop();
  closeLinkDevice();
});

/** `engine.rename` as the engine does it: trimmed, 1 to 64 characters, else `engine_name_invalid`; then `engine.changed`. */
function renames(engine: FakeEngine, calls: EngineRenameParams[]): void {
  engine.handle(RpcMethods.EngineRename, (params) => {
    calls.push(params);
    const name = (params.name ?? "").trim();
    if (name.length > 64 || name === "x".repeat(10)) {
      throw new FakeRpcError("invalid_params", "the engine's name must have 1 to 64 characters", {
        detail: { code: "engine_name_invalid", args: new Map([["max", KoeValue.of(64)]]), text: "The engine's name must have 1 to 64 characters and no control characters" },
      });
    }
    const renamed: EngineInfo = { ...engine.engine, engineName: name };
    queueMicrotask(() => engine.emit({ type: "engine.changed", engine: renamed }));
    return { engine: renamed };
  });
}

/** `engine.set_color` as the engine does it: the colour in `EngineInfo`, then `engine.changed`. */
function colours(engine: FakeEngine, calls: EngineSetColorParams[]): void {
  engine.handle(RpcMethods.EngineSetColor, (params) => {
    calls.push(params);
    const recoloured: EngineInfo = { ...engine.engine, engineColor: params.color ?? "blue" };
    queueMicrotask(() => engine.emit({ type: "engine.changed", engine: recoloured }));
    return { engine: recoloured };
  });
}

async function mount(o: { language?: "es" | "en"; ownInfo?: EngineInfo } = {}) {
  const transport = new FramePipe();
  const own = new FakeEngine({ engine: o.ownInfo ?? OWN_INFO, domains: [new FakeDevices()] });
  const studio = new FakeEngine({ engine: STUDIO_INFO });
  const ownCalls: EngineRenameParams[] = [];
  const studioCalls: EngineRenameParams[] = [];
  renames(own, ownCalls);
  renames(studio, studioCalls);
  const ownColours: EngineSetColorParams[] = [];
  colours(own, ownColours);
  transport.listen({ kind: "unix", path: SOCKET }, own);
  transport.listen({ kind: "tcp", hosts: [STUDIO.hosts[0]!], port: STUDIO.port, spkiSha256: STUDIO.spkiPin }, studio);
  const registry = await EngineRegistry.load(new InMemoryEngineStore([STUDIO]));
  // Several engines at once: these tests are about an account with Pro.
  registry.allowSeveral(true);
  const dialer = new TransportDialer(transport);
  const composition = composeApp([coreFeature, enginesFeature]);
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
  const unbind = bindEngines({ registry, connections, dialer, client, logger: () => {}, identity: async () => ({ storage: "keyring", state: "ready" }) });
  linkDeviceFor(app, { pollIntervalMs: 50, copy: async () => {} });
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
  await act(async () => {
    app.navigate({ kind: "settings", category: "engines" });
  });
  await settle();
  const t = texts.t;
  const section = () => view.getByRole("region", { name: t("settings_engines") });
  /** Opens the engine's page in Settings › Engines, where «Rename…» is among its actions. */
  const page = async (id: string) => {
    await act(async () => {
      app.navigation.openEnginePage(id);
    });
    await settle();
    return section().querySelector<HTMLElement>(`.koe-engine-page[data-engine-id="${id}"]`)!;
  };
  /** The name in the open page's header. */
  const pageName = () => view.container.querySelector<HTMLElement>("[data-crumb][aria-current=page]")?.textContent;
  /** The names the app's screens read (the sidebar's groups, the tray, the session headers): the engine views'. */
  const viewNames = () => app.client.state.value.engines.map((engine) => engine.name);
  const field = () => section().querySelector<HTMLInputElement>("[data-field=engine-name]")!;
  const key = async (key: string) => {
    fireEvent.keyDown(field(), { key });
    await settle();
  };
  const type = async (text: string) => {
    fireEvent.change(field(), { target: { value: text } });
    await settle();
  };
  const click = async (element: HTMLElement) => {
    fireEvent.click(element);
    await settle();
  };
  return { own, studio, ownCalls, studioCalls, ownColours, registry, connections, app, view, t, settle, section, page, pageName, viewNames, field, key, type, click };
}

describe("renaming an engine", () => {
  it("renames the own engine from its page and the new name shows everywhere without reconnecting", async () => {
    const m = await mount();
    const connectionsBefore = m.own.connections.length;
    await m.page(OWN_ENGINE_ID);
    await m.type("Discard");
    await m.key("Escape");
    expect(m.ownCalls).toEqual([]);
    expect(m.field().value).toBe("laptop");
    await m.type("  Workbench  ");
    await m.key("Enter");
    expect(m.ownCalls).toEqual([{ name: "Workbench" }]);
    expect(m.field().value).toBe("Workbench");
    expect(m.registry.own.name).toBe("Workbench");
    expect(m.pageName()).toBe("Workbench");
    expect(m.viewNames()).toContain("Workbench");
    expect(m.viewNames()).not.toContain("laptop");
    expect(m.own.connections.length, "no new connection").toBe(connectionsBefore);
  });

  it("renames a paired remote engine too", async () => {
    const m = await mount();
    await m.page(STUDIO.id);
    await m.type("Studio Mac");
    await m.key("Enter");
    expect(m.studioCalls).toEqual([{ name: "Studio Mac" }]);
    expect(m.registry.get(STUDIO.id)?.name).toBe("Studio Mac");
    expect(m.viewNames()).toContain("Studio Mac");
  });

  it("does not send a blank name", async () => {
    const m = await mount();
    await m.page(OWN_ENGINE_ID);
    await m.type("   ");

    expect(m.field().getAttribute("aria-invalid")).toBe("true");
    expect(m.section().textContent).toContain(m.t("engine_rename_blank"));
    fireEvent.keyDown(m.field(), { key: "Enter" });
    await m.settle();
    expect(m.ownCalls).toEqual([]);
    expect(m.registry.own.name).toBe("laptop");
  });

  it("shows the engine's refusal in the app's language and restores the saved name", async () => {
    const m = await mount();
    await m.page(OWN_ENGINE_ID);
    await m.type("x".repeat(10));
    await m.key("Enter");
    expect(m.field().value).toBe("laptop");
    const failed = m.section().querySelector("[data-rename=failed]");
    expect(failed?.textContent).toBe("El nombre del motor debe tener entre 1 y 64 caracteres y ningún carácter de control");
    expect(m.registry.own.name).toBe("laptop");
    await m.type("ok");
    expect(m.section().querySelector("[data-rename=failed]"), "typing clears the refusal").toBeNull();
  });

  it("follows engine.changed sent by another client: every screen shows the current name", async () => {
    const m = await mount();
    await m.settle();
    expect(m.viewNames()).toContain("laptop");
    await act(async () => {
      m.own.emit({ type: "engine.changed", engine: { ...OWN_INFO, engineName: "Desk" } });
    });
    await m.settle();
    expect(m.viewNames()).toContain("Desk");
    expect(m.registry.own.name).toBe("Desk");
  });
});

describe("an engine's colour", () => {
  /** The own engine's tag in the sidebar, with the colour it shows (`data-color`). */
  const ownTag = (m: Awaited<ReturnType<typeof mount>>) =>
    m.view.container.querySelector<HTMLElement>(`.koe-engine-group[data-engine-id="${OWN_ENGINE_ID}"] .koe-engine-tag`);

  it("the sidebar's tag takes the colour the engine says, and none from an engine without colours", async () => {
    const m = await mount({ ownInfo: { ...OWN_INFO, engineColor: "teal" } });
    expect(m.app.client.state.value.engines.find((engine) => engine.engineId === OWN_ENGINE_ID)?.color).toBe("teal");
    expect(m.registry.own.color).toBe("teal");
    const tag = ownTag(m);
    if (tag !== null) expect(tag.dataset["color"]).toBe("teal");
    const plain = await mount();
    expect(plain.app.client.state.value.engines.find((engine) => engine.engineId === OWN_ENGINE_ID)?.color).toBeUndefined();
  });

  it("«Color» sends engine.set_color and the new colour shows everywhere without reconnecting", async () => {
    const m = await mount({ ownInfo: { ...OWN_INFO, engineColor: "blue" } });
    const connectionsBefore = m.own.connections.length;
    const page = await m.page(OWN_ENGINE_ID);
    const swatches = within(page).getByRole("radiogroup", { name: m.t("engine_color") });
    expect(within(swatches).getAllByRole("radio")).toHaveLength(8);
    const radios = within(swatches).getAllByRole("radio") as HTMLInputElement[];
    expect(radios.map((radio) => radio.dataset["color"])).toEqual(["blue", "teal", "purple", "orange", "pink", "indigo", "mint", "brown"]);
    expect(radios.every((radio) => radio.type === "radio" && radio.name !== "" && radio.name === radios[0]?.name)).toBe(true);
    expect(within(swatches).getByRole("radio", { name: m.t("engine_color_blue"), checked: true })).toBeTruthy();
    await m.click(within(swatches).getByRole("radio", { name: m.t("engine_color_mint") }));
    expect(m.ownColours).toEqual([{ color: "mint" }]);
    expect(m.registry.own.color).toBe("mint");
    expect(m.app.client.state.value.engines.find((engine) => engine.engineId === OWN_ENGINE_ID)?.color).toBe("mint");
    expect(within(swatches).getByRole("radio", { name: m.t("engine_color_mint"), checked: true })).toBeTruthy();
    expect(m.own.connections.length, "no new connection").toBe(connectionsBefore);
  });

  it("follows a colour chosen on another device (engine.changed)", async () => {
    const m = await mount({ ownInfo: { ...OWN_INFO, engineColor: "blue" } });
    await act(async () => {
      m.own.emit({ type: "engine.changed", engine: { ...OWN_INFO, engineColor: "brown" } });
    });
    await m.settle();
    expect(m.registry.own.color).toBe("brown");
  });
});
