/*
 * Several engines in the window: the own engine on its socket and a paired remote behind the in-memory transport,
 * each a `FakeEngine` with one session. The app is composed as the real entry composes it (the shell's core, engines
 * and sessions) over the real connections: every paired engine connects, and the sidebar lists each engine's sessions
 * under its own group.
 */
import { EngineConnections, EngineRegistry, InMemoryEngineStore, OWN_ENGINE_ID, type PairedEngineInput, TransportDialer, reconnectPolicy } from "@koe/koewire-client";
import { sessionsFeature } from "@koe/sessions";
import { App, AppProvider, FeatureStores, MemoryFiles, Window, composeApp, coreFeature } from "@koe/shell";
import { ClientDispatcher, ClientStore } from "@koe/state";
import { FakeEngine, FramePipe, KoeWireFixtures } from "@koe/testing";
import { createTexts } from "@koe/texts";
import { act, cleanup, render } from "@testing-library/react";
import { afterEach, describe, expect, it } from "vitest";
import { bindEngines, closeAddEngine, enginesFeature } from "../src/index";

const SOCKET = "/tmp/koe-several-engines-test/koecode.sock";
const STUDIO: PairedEngineInput = { id: "engine-studio", name: "studio", hosts: ["10.0.0.7"], port: 8767, spkiPin: "40".repeat(32), addedAt: Date.UTC(2026, 10, 1, 9, 30) };

let stops: (() => void)[] = [];

afterEach(() => {
  cleanup();
  for (const stop of stops.splice(0)) stop();
  closeAddEngine();
});

async function mount(several = true) {
  const transport = new FramePipe();
  const engine = (id: string, name: string) => new FakeEngine({ name, engineId: id, sessions: [KoeWireFixtures.session(`${name}-s`, { name: `${name} session` })] });
  transport.listen({ kind: "unix", path: SOCKET }, engine(OWN_ENGINE_ID, "laptop"));
  transport.listen({ kind: "tcp", hosts: [STUDIO.hosts[0]!], port: STUDIO.port, spkiSha256: STUDIO.spkiPin }, engine(STUDIO.id, STUDIO.name));
  const registry = await EngineRegistry.load(new InMemoryEngineStore([STUDIO]));
  // Several engines at once unless said: the account's Pro.
  registry.allowSeveral(several);
  const dialer = new TransportDialer(transport);
  const composition = composeApp([coreFeature, enginesFeature, sessionsFeature]);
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
  const unbind = bindEngines({ registry, connections, dialer, client, logger: () => {}, identity: async () => ({ storage: "keyring", state: "ready" }) });
  const stopFeatures = app.start();
  connections.start();
  registry.setOwnSocket(SOCKET);
  stops.push(() => {
    unbind();
    stopFeatures();
    connections.stop();
    state.close();
  });
  const view = render(
    <AppProvider app={app}>
      <Window />
    </AppProvider>,
  );
  await act(async () => {
    for (let i = 0; i < 12; i++) {
      await transport.settle();
      await new Promise((resolve) => setTimeout(resolve, 0));
    }
  });
  const group = (id: string) => {
    const found = view.container.querySelector<HTMLElement>(`.koe-sidebar section.koe-engine-group[data-engine-id="${id}"]`);
    if (found === null) throw new Error(`no sidebar group for ${id}`);
    return found;
  };
  const sessionNames = (container: Element) => [...container.querySelectorAll(".koe-session-name")].map((name) => name.textContent);
  const settle = () =>
    act(async () => {
      for (let i = 0; i < 12; i++) {
        await transport.settle();
        await new Promise((resolve) => setTimeout(resolve, 0));
      }
    });
  return { state, view, group, sessionNames, registry, connections, settle };
}

describe("several engines in the window", () => {
  it("connects the own engine and a paired remote, and lists each one's sessions under its own group", async () => {
    const m = await mount();
    expect(m.state.state.value.engines.map((engine) => [engine.engineId, engine.isConnected])).toEqual([
      [OWN_ENGINE_ID, true],
      [STUDIO.id, true],
    ]);
    expect(m.sessionNames(m.view.container.querySelector(".koe-sidebar")!)).toEqual(["laptop session", "studio session"]);
    expect(m.sessionNames(m.group(OWN_ENGINE_ID))).toEqual(["laptop session"]);
    expect(m.sessionNames(m.group(STUDIO.id))).toEqual(["studio session"]);
    expect(m.group(STUDIO.id).querySelector(".koe-engine-name")?.textContent, "the group is headed with its name").toBe("studio");
    expect(m.group(STUDIO.id).dataset["stale"], "connected, not stale").toBeUndefined();
  });

  it("without Pro shows, connects and lists the own engine alone, and the paired one comes back with Pro (point 13)", async () => {
    const m = await mount(false);
    expect(m.state.state.value.engines.map((engine) => [engine.engineId, engine.isConnected])).toEqual([[OWN_ENGINE_ID, true]]);
    expect(m.sessionNames(m.view.container.querySelector(".koe-sidebar")!)).toEqual(["laptop session"]);
    expect(m.view.container.querySelector(`[data-engine-id="${STUDIO.id}"]`)).toBeNull();
    expect(m.registry.engines.map((e) => e.id), "kept").toEqual([STUDIO.id]);
    const own = m.connections.get(OWN_ENGINE_ID);
    await act(async () => m.registry.allowSeveral(true));
    await m.settle();
    expect(m.state.state.value.engines.map((engine) => [engine.engineId, engine.isConnected])).toEqual([
      [OWN_ENGINE_ID, true],
      [STUDIO.id, true],
    ]);
    expect(m.sessionNames(m.group(STUDIO.id))).toEqual(["studio session"]);
    await act(async () => m.registry.allowSeveral(false));
    await m.settle();
    expect(m.state.state.value.engines.map((engine) => engine.engineId)).toEqual([OWN_ENGINE_ID]);
    expect(m.connections.get(OWN_ENGINE_ID), "never replaced").toBe(own);
    expect(own?.state.value.kind, "never closed").toBe("connected");
  });
});
