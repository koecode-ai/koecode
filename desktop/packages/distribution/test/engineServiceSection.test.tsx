/*
 * «Cómo funciona el motor» in Settings › Advanced, right after «Motor de este equipo», by the registry: the unit
 * that restarts the engine by itself, or the separate process with the localized notice that nobody restarts it,
 * and what changed in the unit on this start. And the feature's start: an older engine restarts when idle.
 */
import { OWN_ENGINE_ID } from "@koe/koewire-client";
import { quitAndStopSessions, quitChoices } from "@koe/shell";
import { FakeEngine, FakeHost, resultFields, settle, storeRig } from "@koe/testing";
import { type Language, TextsProvider, createTexts } from "@koe/texts";
import { RpcMethods } from "@koecode/koewire";
import { act, cleanup, render } from "@testing-library/react";
import { afterEach, describe, expect, it } from "vitest";
import {
  Distribution,
  type DistributionApi,
  EngineServiceSection,
  type EngineService,
  type Linger,
  Updates,
  distributionFeature,
  updateFlow,
} from "../src/index";

/** The crate's double: how the engine runs now, and a way to change it as the crate's event would. */
function fakeApi(initial: EngineService, bundle: string | null = "1.3.0", linger: Linger = { enabled: false }): DistributionApi & { change(next: EngineService): void } {
  const listeners = new Set<(service: EngineService) => void>();
  return {
    engineService: () => Promise.resolve(initial),
    onEngineService: (listener) => {
      listeners.add(listener);
      return () => listeners.delete(listener);
    },
    bundledEngineVersion: () => Promise.resolve(bundle ? { version: bundle } : null),
    linger: () => Promise.resolve(linger),
    setLinger: (enabled) => Promise.resolve({ state: { enabled } }),
    autostart: () => Promise.resolve({ enabled: false, available: true }),
    setAutostart: (enabled) => Promise.resolve({ state: { enabled, available: true } }),
    change: (next) => {
      for (const listener of listeners) listener(next);
    },
  };
}

async function show(service: EngineService, language: Language = "es", linger?: Linger): Promise<{ container: HTMLElement; api: ReturnType<typeof fakeApi> }> {
  const api = fakeApi(service, "1.3.0", linger);
  const { container } = render(
    <TextsProvider texts={createTexts(language)}>
      <EngineServiceSection api={api} />
    </TextsProvider>,
  );
  await act(async () => {
    await settle();
  });
  return { container, api };
}

afterEach(() => cleanup());

describe("the local engine card", () => {
  it("only exposes the logout setting on supported systems", async () => {
    const linux = await show({ mode: "service", manager: "systemd" });
    expect(linux.container.querySelector("[data-setting=keep-engine]")).not.toBeNull();
    expect(linux.container.textContent).not.toMatch(/systemd|linger/i);
    const windows = await show({ mode: "service", manager: "scheduled_task" }, "es", { enabled: false, unavailable: "unsupported_system" });
    expect(windows.container.innerHTML).toBe("");
  });
});

describe("the feature's start", () => {
  it("restarts an older engine of this computer when idle, with the version the crate says the app carries", async () => {
    const host = new FakeHost(OWN_ENGINE_ID);
    host.handlers.set(RpcMethods.EngineInfo.name, () =>
      resultFields(RpcMethods.EngineInfo, { engine: { ...FakeEngine.defaultEngineInfo("own"), engineVersion: "1.2.0" }, capabilities: [] }),
    );
    host.handlers.set(RpcMethods.EngineRestartWhenIdle.name, () => resultFields(RpcMethods.EngineRestartWhenIdle, { outcome: "scheduled" }));
    const rig = await storeRig(host);
    const real = Distribution.current;
    const realUpdates = Updates.current;
    Distribution.current = fakeApi({ mode: "service" }, "1.3.0");
    // The updates of a build without a key: the start looks for nothing.
    let checks = 0;
    Updates.current = {
      status: () => Promise.resolve({ enabled: false, off: "no_key", version: "1.3.0", test: false, installed: "deb" }),
      check: () => (checks++, Promise.resolve({ outcome: "up_to_date" })),
      download: () => Promise.resolve({ outcome: "nothing_to_install" }),
      install: () => Promise.resolve({ outcome: "nothing_to_install" }),
      onProgress: () => () => {},
    };
    Updates.flow = undefined;
    try {
      const store = { get: () => undefined, set: () => {}, delete: () => {} };
      const stop = distributionFeature.start?.({ client: rig.client, dispatcher: rig.dispatcher, canCall: (e: string, m: string) => rig.client.canCall(e, m), store: () => store } as never);
      await settle();
      expect(host.callsOf(RpcMethods.EngineRestartWhenIdle)).toHaveLength(1);
      expect(updateFlow().state.value).toEqual({ kind: "off", reason: "no_key" });
      expect(checks).toBe(0);
      if (typeof stop === "function") stop();
    } finally {
      Distribution.current = real;
      Updates.current = realUpdates;
      Updates.flow = undefined;
    }
  });
});

describe("«Salir y detener las sesiones» with the engine in its unit", () => {
  it("is engine.shutdown over the own socket, whose role on Linux is desktop_app", async () => {
    const host = new FakeHost(OWN_ENGINE_ID);
    host.handlers.set(RpcMethods.EngineShutdown.name, () => new Map());
    const rig = await storeRig(host, { store: { os: "linux" } });
    expect(rig.store.state.value.role).toBe("desktop_app");
    expect(quitChoices(rig.client)).toEqual(["quit", "quit_and_stop_sessions"]);
    let exits = 0;
    const quitting = quitAndStopSessions({ client: rig.client, dispatcher: rig.dispatcher, exit: () => void exits++ });
    await settle();
    // The engine exits with 0: its unit (Restart=on-failure) stays stopped; the connection closes.
    rig.link.drop();
    expect(await quitting).toEqual({ kind: "quit", engineStopped: true });
    expect(host.callsOf(RpcMethods.EngineShutdown)).toHaveLength(1);
    expect(exits).toBe(1);
  });
});
