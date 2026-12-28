/*
 * The engine of this computer restarts into the one the app carries when it is older: `engine.restart_when_idle`
 * without `force`, once per pair of versions while the app runs, only when `canCall` allows it.
 */
import { OWN_ENGINE_ID } from "@koe/koewire-client";
import type { CanCall } from "@koe/state";
import { FakeEngine, FakeHost, type StoreRig, resultFields, settle, storeRig } from "@koe/testing";
import { RpcMethods } from "@koecode/koewire";
import { describe, expect, it } from "vitest";
import { restartOlderOwnEngine } from "../src/index";

const RESTART = RpcMethods.EngineRestartWhenIdle.name;

/** The engine of this computer at `version`, connected over its socket on Linux (role `desktop_app`). */
async function ownEngine(version: string, o: { engineId?: string; build?: number } = {}): Promise<{ rig: StoreRig; setVersion(v: string): void }> {
  const host = new FakeHost(o.engineId ?? OWN_ENGINE_ID);
  let current = version;
  host.handlers.set(RpcMethods.EngineInfo.name, () =>
    resultFields(RpcMethods.EngineInfo, { engine: { ...FakeEngine.defaultEngineInfo("own"), engineVersion: current, ...(o.build ? { engineBuild: o.build } : {}) }, capabilities: [] }),
  );
  host.handlers.set(RESTART, () => resultFields(RpcMethods.EngineRestartWhenIdle, { outcome: "scheduled" }));
  const rig = await storeRig(host, { connect: false });
  rig.link.connect();
  await settle();
  return { rig, setVersion: (v) => (current = v) };
}

function watch(rig: StoreRig, bundle: string | null, canCall: CanCall = (e, m) => rig.client.canCall(e, m)): () => void {
  return restartOlderOwnEngine({ client: rig.client, dispatcher: rig.dispatcher, canCall }, () => Promise.resolve(bundle ? { version: bundle } : null));
}

describe("restartOlderOwnEngine", () => {
  it.each([undefined, 30004, 30005, 30006])("checks a running build of %s at the same version", async (build) => {
    const { rig } = await ownEngine("3.0.0", build ? { build } : {});
    const stop = restartOlderOwnEngine({ ...rig, canCall: (e, m) => rig.client.canCall(e, m) },
      async () => ({ version: "3.0.0", build: 30005 }));
    await settle();
    expect(rig.host.callsOf(RESTART)).toHaveLength((build ?? 0) < 30005 ? 1 : 0);
    stop();
  });

  it("asks an older engine to restart when idle, without force, once per pair of versions", async () => {
    const { rig, setVersion } = await ownEngine("1.2.0");
    const stop = watch(rig, "1.3.0");
    await settle();
    const restarts = rig.host.callsOf(RESTART);
    expect(restarts).toHaveLength(1);
    // Without force: it waits for the sessions to be free.
    expect(restarts[0]?.params?.has("force") ?? false).toBe(false);

    // It reconnects still old (the session was busy): the same pair is not asked again.
    rig.link.drop();
    await settle();
    rig.link.connect();
    await settle();
    expect(rig.host.callsOf(RESTART)).toHaveLength(1);

    // Another old version is another pair.
    rig.link.drop();
    setVersion("1.2.5");
    await settle();
    rig.link.connect();
    await settle();
    expect(rig.host.callsOf(RESTART)).toHaveLength(2);

    // Up to date: nothing.
    rig.link.drop();
    setVersion("1.3.0");
    await settle();
    rig.link.connect();
    await settle();
    expect(rig.host.callsOf(RESTART)).toHaveLength(2);
    stop();
  });

  it("leaves alone an engine as new as the app's or newer, and one whose version the app cannot read", async () => {
    for (const [engine, bundle] of [
      ["1.3.0", "1.3.0"],
      ["1.4.0", "1.3.0"],
      ["1.2.0", null],
    ] as const) {
      const { rig } = await ownEngine(engine);
      const stop = watch(rig, bundle);
      await settle();
      expect(rig.host.callsOf(RESTART)).toHaveLength(0);
      stop();
    }
  });

  it("does not ask when canCall does not allow it", async () => {
    const { rig } = await ownEngine("1.2.0");
    const stop = watch(rig, "1.3.0", (_, method) => method !== RESTART);
    await settle();
    expect(rig.host.callsOf(RESTART)).toHaveLength(0);
    stop();
  });

  it("only looks at the engine of this computer", async () => {
    const { rig } = await ownEngine("1.2.0", { engineId: "engine-remote" });
    const stop = watch(rig, "1.3.0");
    await settle();
    expect(rig.host.callsOf(RESTART)).toHaveLength(0);
    expect(rig.host.callsOf(RpcMethods.EngineInfo.name)).toHaveLength(0);
    stop();
  });

  it("asks again on the next connection when the request never reached the engine", async () => {
    const { rig } = await ownEngine("1.2.0");
    // The connection went before the answer: the dispatcher says `disconnected` once.
    let lost = true;
    const dispatcher = {
      request: (target: never, method: { name: string }, params: never) => {
        if (method.name === RESTART && lost) {
          lost = false;
          return Promise.resolve({ kind: "failed", error: { kind: "disconnected", message: "lost", reason: null } });
        }
        return rig.dispatcher.request(target, method as never, params);
      },
    } as unknown as StoreRig["dispatcher"];
    const stop = restartOlderOwnEngine({ client: rig.client, dispatcher, canCall: (e, m) => rig.client.canCall(e, m) }, () => Promise.resolve({ version: "1.3.0" }));
    await settle();
    expect(rig.host.callsOf(RESTART)).toHaveLength(0);
    rig.link.drop();
    await settle();
    rig.link.connect();
    await settle();
    expect(rig.host.callsOf(RESTART)).toHaveLength(1);
    // Reached and answered: not again.
    rig.link.drop();
    await settle();
    rig.link.connect();
    await settle();
    expect(rig.host.callsOf(RESTART)).toHaveLength(1);
    stop();
  });

  it("stops listening when stopped", async () => {
    const { rig } = await ownEngine("1.2.0");
    rig.link.drop();
    await settle();
    const stop = watch(rig, "1.3.0");
    stop();
    rig.link.connect();
    await settle();
    expect(rig.host.callsOf(RESTART)).toHaveLength(0);
  });
});
