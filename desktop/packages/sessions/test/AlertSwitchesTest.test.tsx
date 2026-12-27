/*
 * Settings › Notifications › «Notificaciones»: the engine's four switches. Two fake
 * engines that keep them as the engine does (`alert.settings`, `alert.update_settings` ignoring an older `at`, and
 * `alert.settings_changed` to the clients): the section shows the engines' values, a change goes to every engine and
 * nothing is kept in the app, the latest change is carried to both, and without an engine that offers them they
 * cannot be changed and a line says why.
 */
import { OWN_ENGINE_ID, type ProtocolSession } from "@koe/koewire-client";
import { KoeWire, type RpcFields, readParams, resultFields } from "@koe/testing";
import { createTexts } from "@koe/texts";
import { type AlertSettings, RpcMethods } from "@koecode/koewire";
import { act, cleanup } from "@testing-library/react";
import { afterEach, describe, expect, it } from "vitest";
import { type Mounted, REMOTE, mount, one, twoEngines } from "../../shell/test/support";
import { latestSwitch, sessionsFeature } from "../src/index";
import { click } from "./koeRig";

const es = createTexts("es").t;
const M = RpcMethods;
const DEFAULTS: AlertSettings = { needsYou: true, turnEnded: false };

const started: (() => void)[] = [];

afterEach(() => {
  for (const stop of started.splice(0)) stop();
  cleanup();
});

type Which = "own" | "remote";

interface Rig {
  readonly m: Mounted;
  /** What each engine keeps now. */
  readonly kept: Record<Which, AlertSettings>;
}

/**
 * Two engines keeping `own` and `remote` (the default when not given), the window open on Settings › Notifications.
 */
async function rig(o: { own?: AlertSettings; remote?: AlertSettings; os?: "linux" | "macos" } = {}): Promise<Rig> {
  const engines = await twoEngines({ os: o.os ?? "linux", connectRemote: false });
  const kept: Record<Which, AlertSettings> = { own: o.own ?? DEFAULTS, remote: o.remote ?? DEFAULTS };
  for (const which of ["own", "remote"] as const) {
    const engine = engines[which];
    engine.host.handlers.set(M.AlertSettings.name, () => resultFields(M.AlertSettings, { settings: kept[which] }));
    engine.host.handlers.set(M.AlertUpdateSettings.name, (params: RpcFields | undefined, _from: ProtocolSession | undefined) => {
      const change = readParams(M.AlertUpdateSettings, params);
      const at = change.at ?? Date.now();
      let settings = kept[which];
      if (change.needsYou !== undefined && at >= (settings.needsYouAt ?? -1)) settings = { ...settings, needsYou: change.needsYou, needsYouAt: at };
      if (change.planFinished !== undefined && at >= (settings.planFinishedAt ?? -1)) settings = { ...settings, planFinished: change.planFinished, planFinishedAt: at };
      if (change.koeMessage !== undefined && at >= (settings.koeMessageAt ?? -1)) settings = { ...settings, koeMessage: change.koeMessage, koeMessageAt: at };
      if (change.turnEnded !== undefined && at >= (settings.turnEndedAt ?? -1)) settings = { ...settings, turnEnded: change.turnEnded, turnEndedAt: at };
      kept[which] = settings;
      queueMicrotask(() => engine.link.current.emit(KoeWire.event({ type: "alert.settings_changed", settings })));
      return resultFields(M.AlertUpdateSettings, { settings });
    });
  }
  act(() => engines.remote.link.connect({ transport: "tcp" }));
  const m = await mount({ features: [sessionsFeature], engines, language: "es" });
  started.push(m.app.start());
  await m.settle();
  act(() => void m.app.navigate({ kind: "settings", category: "notifications" }));
  await m.settle();
  return { m, kept };
}

const section = (m: Mounted): HTMLElement => one(m.container, '[data-section="alert-switches"]');
const control = (m: Mounted, setting: "needs-you" | "turn-ended" | "plan-finished" | "koe-message"): HTMLButtonElement =>
  one(section(m), `[data-setting="notifications-${setting}"] [role="switch"]`) as HTMLButtonElement;
const isOn = (element: Element): boolean => element.getAttribute("aria-checked") === "true";
const isDisabled = (element: HTMLButtonElement): boolean => element.disabled || element.getAttribute("aria-disabled") === "true" || element.hasAttribute("data-disabled");
const updates = (m: Mounted, which: Which) => m.engines[which].host.callsOf(M.AlertUpdateSettings).map((call) => call.paramsOf(M.AlertUpdateSettings));

describe("the engine's switches in Settings › Notifications › «Notificaciones»", () => {
  it("they show the engine's values, independent of local settings", async () => {
    const { m } = await rig({ own: { needsYou: true, turnEnded: true, turnEndedAt: 100 }, remote: { needsYou: true, turnEnded: true, turnEndedAt: 100 } });
    expect(section(m).querySelectorAll('[role="switch"]')).toHaveLength(4);
    expect(isOn(control(m, "needs-you"))).toBe(true);
    expect(isOn(control(m, "turn-ended"))).toBe(true);
    expect(isDisabled(control(m, "needs-you"))).toBe(false);
    // Both engines were asked once, on connecting.
    expect(m.engines.own.host.callsOf(M.AlertSettings)).toHaveLength(1);
    expect(m.engines.remote.host.callsOf(M.AlertSettings)).toHaveLength(1);
    // Equal values: nothing to carry.
    expect(updates(m, "own")).toEqual([]);
    expect(updates(m, "remote")).toEqual([]);
  });

  it("plans and messages can be disabled independently of replies", async () => {
    const { m, kept } = await rig();
    await click(m, control(m, "plan-finished"));
    expect(isOn(control(m, "koe-message"))).toBe(true);
    await click(m, control(m, "koe-message"));
    expect(kept.own).toMatchObject({ planFinished: false, koeMessage: false, turnEnded: false });
    expect(kept.remote).toEqual(kept.own);
  });

  it("a change goes to every engine with the same `at` and the switch follows the engines, not the app", async () => {
    const { m, kept } = await rig();
    expect(isOn(control(m, "turn-ended"))).toBe(false);
    await click(m, control(m, "turn-ended"));
    const own = updates(m, "own");
    expect(own).toHaveLength(1);
    expect(own[0]?.turnEnded).toBe(true);
    expect(own[0]?.needsYou).toBeUndefined();
    expect(updates(m, "remote")).toEqual(own);
    expect(kept.own.turnEnded).toBe(true);
    expect(kept.remote.turnEnded).toBe(true);
    expect(isOn(control(m, "turn-ended"))).toBe(true);
    // The app's store has nothing of the switches.
    const stored = JSON.stringify([...m.files.files.entries()]);
    expect(stored).not.toContain("turnEnded");
    expect(stored).not.toContain("needsYou");
  });

  it("when the engines refuse the change, the switch stays as they say", async () => {
    const { m } = await rig();
    m.engines.own.host.failing.set(M.AlertUpdateSettings.name, "internal");
    m.engines.remote.host.failing.set(M.AlertUpdateSettings.name, "internal");
    await click(m, control(m, "needs-you"));
    expect(isOn(control(m, "needs-you"))).toBe(true);
    expect(section(m).querySelector('[role="alert"]')).not.toBeNull();
  });

  it("with different values, the latest change wins: it is carried to the other engine and shown", async () => {
    const { m, kept } = await rig({
      own: { needsYou: false, needsYouAt: 200, turnEnded: false },
      remote: { needsYou: true, needsYouAt: 100, turnEnded: true, turnEndedAt: 50 },
    });
    expect(updates(m, "remote")).toEqual([{ needsYou: false, at: 200 }]);
    expect(updates(m, "own")).toEqual([{ turnEnded: true, at: 50 }]);
    expect(kept.own).toEqual({ needsYou: false, needsYouAt: 200, turnEnded: true, turnEndedAt: 50 });
    expect(kept.remote).toEqual(kept.own);
    expect(isOn(control(m, "needs-you"))).toBe(false);
    expect(isOn(control(m, "turn-ended"))).toBe(true);
    // Once both agree, nothing more goes.
    await m.settle();
    expect(updates(m, "remote")).toHaveLength(1);
    expect(updates(m, "own")).toHaveLength(1);
  });

  it("a change made on another device reaches the app by the event and is carried to the other engine", async () => {
    const { m, kept } = await rig();
    kept.remote = { ...kept.remote, needsYou: false, needsYouAt: 300 };
    act(() => m.engines.remote.link.current.emit(KoeWire.event({ type: "alert.settings_changed", settings: kept.remote })));
    await m.settle();
    expect(updates(m, "own")).toEqual([{ needsYou: false, at: 300 }]);
    expect(kept.own.needsYou).toBe(false);
    expect(isOn(control(m, "needs-you"))).toBe(false);
  });

  it("with no engine connected at all, a line says to connect one", async () => {
    const { m } = await rig();
    act(() => m.engines.remote.link.drop());
    act(() => m.engines.own.link.drop());
    await m.settle();
    expect(isDisabled(control(m, "needs-you"))).toBe(true);
    expect(one(section(m), '[data-note="no-engine"]').textContent).toBe(es("notifications_switches_no_engine"));
  });

  it("engines that do not let this connection change them: the values show, disabled, and a line says why", async () => {
    const { m } = await rig({ os: "macos", own: { needsYou: true, turnEnded: true, turnEndedAt: 10 } });
    act(() => m.engines.remote.link.drop());
    await m.settle();
    expect(isOn(control(m, "turn-ended"))).toBe(true);
    expect(isDisabled(control(m, "turn-ended"))).toBe(true);
    expect(one(section(m), '[data-note="not-allowed"]').textContent).toBe(es("notifications_switches_not_allowed"));
  });

  it("the remote engine going offline leaves the own engine's values", async () => {
    const { m } = await rig({ own: { needsYou: false, needsYouAt: 5, turnEnded: false }, remote: { needsYou: false, needsYouAt: 5, turnEnded: false } });
    act(() => m.engines.remote.link.drop());
    await m.settle();
    expect(isOn(control(m, "needs-you"))).toBe(false);
    expect(m.app.client.state.value.engines.find((e) => e.engineId === REMOTE)?.isConnected).toBe(false);
    expect(m.app.client.state.value.engines.find((e) => e.engineId === OWN_ENGINE_ID)?.isConnected).toBe(true);
    expect(isDisabled(control(m, "needs-you"))).toBe(false);
  });
});

describe("latestSwitch", () => {
  it("takes the value of the latest change; one never changed loses to any changed one", () => {
    expect(latestSwitch([], "needsYou")).toBeUndefined();
    expect(latestSwitch([DEFAULTS, { ...DEFAULTS, needsYou: false, needsYouAt: 1 }], "needsYou")).toEqual({ on: false, at: 1 });
    expect(latestSwitch([{ ...DEFAULTS, turnEnded: true, turnEndedAt: 9 }, { ...DEFAULTS, turnEndedAt: 3 }], "turnEnded")).toEqual({ on: true, at: 9 });
    expect(latestSwitch([DEFAULTS], "turnEnded")).toEqual({ on: false, at: undefined });
  });
});
