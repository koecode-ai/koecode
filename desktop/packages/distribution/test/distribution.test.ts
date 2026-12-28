/*
 * The crate's commands as this package reads them: how the engine runs, linger and the autostart entry. What the
 * crate sends that cannot be read is a safe default, never an exception.
 */
import { describe, expect, it } from "vitest";
import { type DistributionIpc, TauriDistribution, autostartOf, engineServiceOf, lingerOf } from "../src/index";

function ipc(answers: Record<string, unknown>): DistributionIpc & { calls: [string, Record<string, unknown> | undefined][]; emit(event: string, payload: unknown): void } {
  const calls: [string, Record<string, unknown> | undefined][] = [];
  const handlers = new Map<string, (payload: unknown) => void>();
  return {
    calls,
    invoke: (command, args) => {
      calls.push([command, args]);
      if (!(command in answers)) return Promise.reject(new Error(`no ${command}`));
      return Promise.resolve(answers[command]);
    },
    listen: (event, handler) => {
      handlers.set(event, handler);
      return Promise.resolve(() => handlers.delete(event));
    },
    emit: (event, payload) => handlers.get(event)?.(payload),
  };
}

describe("reading the crate", () => {
  it("reads how the engine runs, and unknown what it cannot", () => {
    expect(engineServiceOf({ mode: "service", exe: "/usr/bin/koecode" })).toEqual({ mode: "service", exe: "/usr/bin/koecode" });
    expect(engineServiceOf({ mode: "service", manager: "scheduled_task" })).toEqual({ mode: "service", manager: "scheduled_task" });
    expect(engineServiceOf({ mode: "service", manager: "launchd" })).toEqual({ mode: "service" });
    expect(engineServiceOf({ mode: "process", reason: "no_systemd" })).toEqual({ mode: "process", reason: "no_systemd" });
    expect(engineServiceOf({ mode: "service", change: "switched", reason: "weird" })).toEqual({ mode: "service", change: "switched" });
    expect(engineServiceOf({ mode: "process", reason: "service_failed", detail: "error: x" })).toEqual({ mode: "process", reason: "service_failed", detail: "error: x" });
    expect(engineServiceOf(null)).toEqual({ mode: "unknown" });
    expect(engineServiceOf({ mode: 3 })).toEqual({ mode: "unknown" });
  });

  it("reads linger and the autostart entry", () => {
    expect(lingerOf({ enabled: true })).toEqual({ enabled: true });
    expect(lingerOf({ enabled: false, unavailable: "no_systemd" })).toEqual({ enabled: false, unavailable: "no_systemd" });
    expect(lingerOf("x")).toEqual({ enabled: false });
    expect(autostartOf({ enabled: true, available: true })).toEqual({ enabled: true, available: true });
    expect(autostartOf(undefined)).toEqual({ enabled: false, available: false });
  });
});

describe("TauriDistribution", () => {
  it("calls the plugin's commands with their arguments", async () => {
    const fake = ipc({
      "plugin:koe-distribution|engine_service": { mode: "service" },
      "plugin:koe-distribution|bundled_engine_version": { version: "1.3.0" },
      "plugin:koe-distribution|linger": { enabled: false },
      "plugin:koe-distribution|set_linger": { linger: { enabled: false }, error: "Access denied" },
      "plugin:koe-distribution|autostart": { enabled: false, available: true },
      "plugin:koe-distribution|set_autostart": { autostart: { enabled: true, available: true } },
    });
    const api = new TauriDistribution(fake);
    expect(await api.engineService()).toEqual({ mode: "service" });
    expect(await api.bundledEngineVersion()).toEqual({ version: "1.3.0" });
    expect(await api.linger()).toEqual({ enabled: false });
    // A refused change says why, with the state read back.
    expect(await api.setLinger(true)).toEqual({ state: { enabled: false }, error: "Access denied" });
    expect(await api.autostart()).toEqual({ enabled: false, available: true });
    expect(await api.setAutostart(true)).toEqual({ state: { enabled: true, available: true } });
    expect(fake.calls.find(([command]) => command.endsWith("set_linger"))?.[1]).toEqual({ enabled: true });
    expect(fake.calls.find(([command]) => command.endsWith("set_autostart"))?.[1]).toEqual({ enabled: true });
  });

  it("without the core, everything is unknown or unavailable, never an exception", async () => {
    const api = new TauriDistribution(ipc({}));
    expect(await api.engineService()).toEqual({ mode: "unknown" });
    expect(await api.bundledEngineVersion()).toBeNull();
    expect(await api.linger()).toEqual({ enabled: false, unavailable: "unsupported_system" });
    expect(await api.autostart()).toEqual({ enabled: false, available: false });
    const change = await api.setLinger(true);
    expect(change.state.enabled).toBe(false);
    expect(change.error).toContain("set_linger");
  });

  it("hears the engine's service changing until stopped", async () => {
    const fake = ipc({});
    const seen: unknown[] = [];
    const stop = new TauriDistribution(fake).onEngineService((service) => seen.push(service));
    await Promise.resolve();
    fake.emit("koe-distribution:engine-service", { mode: "process", reason: "no_systemd" });
    stop();
    fake.emit("koe-distribution:engine-service", { mode: "service" });
    expect(seen).toEqual([{ mode: "process", reason: "no_systemd" }]);
  });
});
