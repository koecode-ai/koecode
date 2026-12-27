/*
 * An engine's page in Settings › Engines in the window, against fake engines with fixed answers: the own one on its socket and a
 * paired remote one, each with this package's engine-settings domain. The app is composed as the real entry composes
 * it. The own engine is `desktop_app` to the app (Linux), the remote one `device`, so `alert.*` only on the own one.
 */
import { EngineConnections, EngineRegistry, InMemoryEngineStore, OWN_ENGINE_ID, type PairedEngineInput, TransportDialer, reconnectPolicy } from "@koe/koewire-client";
import { App, AppProvider, FeatureStores, MemoryFiles, Window, composeApp, coreFeature } from "@koe/shell";
import { ClientDispatcher, ClientStore } from "@koe/state";
import { FakeEngine, FakeRpcError, FramePipe } from "@koe/testing";
import { type TextKey, createTexts } from "@koe/texts";
import type { AlertStatusResult, EngineInfo, EngineUpdateStatusResult } from "@koecode/koewire";
import { act, cleanup, fireEvent, render, within } from "@testing-library/react";
import { afterEach, describe, expect, it } from "vitest";
import { bindEngines, enginesFeature } from "../src/index";
import { FakeEngineSettings, type FakeEngineSettingsOptions } from "../src/testing";

const SOCKET = "/tmp/koe-engines-test/koecode.sock";
const STUDIO: PairedEngineInput = { id: "engine-studio", name: "studio", hosts: ["10.0.0.7"], port: 8767, spkiPin: "40".repeat(32), addedAt: 0 };
const OWN_INFO: EngineInfo = { engineId: "6f1c0000-0000-4000-8000-000000000001", engineName: "laptop", kind: "linux", os: "linux", arch: "amd64", engineVersion: "0.4.2" };
const STUDIO_INFO: EngineInfo = { engineId: STUDIO.id, engineName: "studio", kind: "linux", os: "darwin", arch: "arm64", engineVersion: "0.4.1" };
const CHECKED_AT = Date.UTC(2026, 10, 16, 8, 0);
const FAILED_AT = Date.UTC(2026, 10, 15, 22, 10);
const ROLLED_BACK_AT = Date.UTC(2026, 10, 14, 7, 45);
const REGISTERED_AT = Date.UTC(2026, 10, 26, 18, 2);
const PHONE = "d0000000-0000-4000-8000-000000000001";
const TABLET = "d0000000-0000-4000-8000-000000000002";
const PIXEL = "d0000000-0000-4000-8000-000000000003";
const LAPTOP = "d0000000-0000-4000-8000-000000000004";
/** The own engine's paired devices: an iPhone, a tablet with a development build, an Android phone and one not registered. */
const DEVICES: AlertStatusResult = {
  relay: true,
  devices: [
    { deviceId: PHONE, name: "iPhone", provider: "apns", environment: "production", registeredAt: REGISTERED_AT },
    { deviceId: TABLET, name: "iPad", provider: "apns", environment: "development", registeredAt: REGISTERED_AT },
    { deviceId: PIXEL, name: "Pixel", provider: "fcm", registeredAt: REGISTERED_AT },
    { deviceId: LAPTOP, name: "Portátil" },
  ],
};

const AVAILABLE: EngineUpdateStatusResult = {
  installed: "0.4.1",
  channel: "beta",
  available: "0.5.0",
  lastCheckAt: CHECKED_AT,
  supervised: true,
  lastError: { kind: "hash", message: "sha256 mismatch", at: FAILED_AT },
  lastRollback: { version: "0.4.9", restoredTo: "0.4.1", reason: "deadline", attempts: 3, at: ROLLED_BACK_AT },
};

let stops: (() => void)[] = [];

afterEach(() => {
  cleanup();
  for (const stop of stops.splice(0)) stop();
});

interface MountOptions {
  own?: FakeEngineSettingsOptions;
  studio?: FakeEngineSettingsOptions;
  ownInfo?: EngineInfo;
  ownConnected?: boolean;
  pick?: "own" | "studio";
  alertsPage?: boolean;
}

const mount = mountPage;
async function mountPage(o: MountOptions = {}) {
  const transport = new FramePipe();
  const ownSettings = new FakeEngineSettings(o.own);
  const studioSettings = new FakeEngineSettings(o.studio);
  const own = new FakeEngine({ engine: o.ownInfo ?? OWN_INFO, domains: [ownSettings] });
  const studio = new FakeEngine({ engine: STUDIO_INFO, domains: [studioSettings] });
  transport.listen({ kind: "unix", path: SOCKET }, own);
  transport.listen({ kind: "tcp", hosts: [STUDIO.hosts[0]!], port: STUDIO.port, spkiSha256: STUDIO.spkiPin }, studio);
  const registry = await EngineRegistry.load(new InMemoryEngineStore([STUDIO]));
  // Several engines at once: these tests are about an account with Pro.
  registry.allowSeveral(true);
  const dialer = new TransportDialer(transport);
  const composition = composeApp([coreFeature, enginesFeature]);
  const texts = createTexts("es", {
    onMissing: (key) => {
      throw new Error(`text key without a text: ${key}`);
    },
  });
  const logger = () => {};
  const client = () => composition.protocol.describe({ deviceName: "dev-laptop", appVersion: "0.0.0-test" });
  const policy = reconnectPolicy({ initialDelayMs: 60_000, maxDelayMs: 600_000 });
  const connections = EngineConnections.create({ registry, dialer, client, policy, logger });
  const state = ClientStore.following(connections, registry, { os: "linux", logger });
  const dispatcher = new ClientDispatcher(state, { logger });
  const stores = await FeatureStores.open(new MemoryFiles(), ["shell", ...composition.features.map((feature) => feature.id)]);
  const app = new App({ composition, client: state, dispatcher, stores, texts, logger });
  const unbind = bindEngines({ registry, connections, dialer, client, logger, identity: async () => ({ storage: "keyring", state: "ready" }) });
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
  const view = render(
    <AppProvider app={app}>
      <Window />
    </AppProvider>,
  );
  await settle();
  // The engine's page in Settings › Engines.
  await act(async () => {
    app.navigate(o.alertsPage ? { kind: "settings", category: "notifications" } : { kind: "settings", category: "engines", engineId: o.pick === "studio" ? STUDIO.id : OWN_ENGINE_ID });
  });
  await settle();
  const t = texts.t;
  const container = view.container;
  const section = () => container.querySelector<HTMLElement>(o.alertsPage ? "main" : ".koe-engine-page")!;
  const fact = (name: string) => section().querySelector<HTMLElement>(`[data-fact="${name}"]`);
  /** Its name, in the field that changes it. */
  const name = () => section().querySelector<HTMLInputElement>('[data-field="engine-name"]')?.value;
  const group = (name: string) => section().querySelector<HTMLElement>(`[data-group="${name}"], [data-part="${name}"]`);
  const action = (name: string) => section().querySelector<HTMLButtonElement>(`[data-action="${name}"]`);
  const dialog = () => within(document.body).queryByRole("alertdialog", { name: t("engine_restart_confirm_title") });
  const click = async (element: HTMLElement) => {
    fireEvent.click(element);
    await settle();
  };
  const date = (ms: number) => new Intl.DateTimeFormat("es", { dateStyle: "medium", timeStyle: "short" }).format(ms);
  return { transport, own, studio, ownSettings, studioSettings, registry, connections, app, t, settle, section, fact, name, group, action, dialog, click, date, container };
}

describe("«Motor» card", () => {
  it("shows the own engine's name, version, system, protocol and state, on its page in Settings › Engines", async () => {
    const m = await mount();
    const settings = m.container.querySelector<HTMLElement>("main[data-category]")!;
    expect(settings.dataset["category"]).toBe("engines");
    expect(settings.querySelector("[data-settings-engine]"), "no engine picker: the page is the engine's").toBeNull();
    expect(m.section().getAttribute("data-engine-id")).toBe(OWN_ENGINE_ID);

    expect(m.name()).toBe("laptop");
    expect(m.fact("version")?.textContent).toBe("0.4.2");
    expect(m.fact("system")?.textContent).toBe("Linux (amd64)");
    // Only the engine's own facts: its agents are in Settings › Agents, even with a catalogue.
    expect(m.fact("agents")).toBeNull();
    expect(m.fact("claude")).toBeNull();
    expect(m.group("updates")).toBeNull();
    expect(m.section().querySelector(".koe-devices")).not.toBeNull();
  });

  it("shows the picked remote engine's card, without the alerts when not connected (the app is a device there)", async () => {
    const m = await mount({ pick: "studio" });
    expect(m.section().getAttribute("data-engine-id")).toBe(STUDIO.id);
    expect(m.name()).toBe("studio");
    expect(m.fact("version")?.textContent).toBe("0.4.1");
    expect(m.fact("system")?.textContent).toBe("macOS (arm64)");
    expect(m.section().querySelector(".koe-devices")).toBeNull();
    expect(m.group("push-alerts")).toBeNull();
    expect(m.studioSettings.alertsStatusCalls).toHaveLength(0);
    expect(m.studioSettings.updateStatusCalls).toHaveLength(1);
  });

  it("with the engine not connected: its state, no facts nor updates, and no «Reiniciar»", async () => {
    const m = await mount({ ownConnected: false });
    expect(m.fact("state")?.getAttribute("data-state")).not.toBe("connected");
    expect(m.fact("version")).toBeNull();
    expect(m.fact("protocol")).toBeNull();
    expect(m.section().textContent).toContain(m.t("engine_settings_offline"));
    expect(m.group("updates")).toBeNull();
    expect(m.action("restart")).toBeNull();
    expect(m.ownSettings.updateStatusCalls).toHaveLength(0);
  });
});

describe("«Motor» updates", () => {
  const cases: [string, TextKey][] = [
    ["managed_by_app", "engine_update_disabled_managed_by_app"],
    ["dev_build", "engine_update_disabled_dev_build"],
    ["not_configured", "engine_update_disabled_not_configured"],
    ["switched_off_by_admin", "engine_update_disabled_unknown"],
  ];
  for (const [disabled, key] of cases) {
    it(`updates off with disabled=${disabled}: its text, and no «Actualizar ahora»`, async () => {
      const status = { installed: "0.4.2", channel: "stable", disabled } as EngineUpdateStatusResult;
      const m = await mount({ pick: "studio", studio: { updateStatus: status } });
      const message = m.group("updates")!.querySelector<HTMLElement>('[data-update="disabled"]')!;
      expect(message.textContent).toBe(m.t(key));
      expect(m.action("update-now")).toBeNull();
    });
  }

  it("the text comes from the value, not from the engine being the own one: a remote engine managed by its app says the same", async () => {
    const m = await mount({ pick: "studio", studio: { updateStatus: { installed: "0.4.1", channel: "stable", disabled: "managed_by_app" } } });
    expect(m.group("updates")!.querySelector('[data-update="disabled"]')?.textContent).toBe(m.t("engine_update_disabled_managed_by_app"));
  });

  it("a newer version: installed, channel, available, last check, last failure and rollback; «Actualizar ahora» shows its outcome", async () => {
    const m = await mount({ pick: "studio", studio: { updateStatus: AVAILABLE } });
    const updates = m.group("updates")!;
    expect(updates.querySelector('[data-fact="available"]')?.textContent).toBe(m.t("update_available", "0.5.0"));
    expect(updates.querySelector('[data-update="last-error"]')?.textContent).toBe(m.t("engine_update_last_error", m.date(FAILED_AT), m.t("engine_update_error_verify")));
    expect(updates.querySelector('[data-update="rollback"]')?.textContent).toBe(
      m.t("engine_update_rollback", "0.4.9", "0.4.1", m.date(ROLLED_BACK_AT), m.t("engine_update_rollback_deadline")),
    );

    await m.click(m.action("update-now")!);
    expect(m.studioSettings.applies).toEqual([{}]);
    const outcome = updates.querySelector<HTMLElement>("[data-outcome]")!;
    expect(outcome.getAttribute("data-outcome")).toBe("scheduled");
    expect(outcome.textContent).toBe(m.t("engine_update_outcome_scheduled", "0.5.0"));
    // The status is asked again after the update.
    expect(m.studioSettings.updateStatusCalls).toHaveLength(2);
  });

  it("an up-to-date engine: «Al día», no failure, no «Actualizar ahora»", async () => {
    const m = await mount({ pick: "studio", studio: { updateStatus: { installed: "0.4.2", channel: "stable", lastCheckAt: CHECKED_AT } } });
    const updates = m.group("updates")!;
    expect(updates.querySelector('[data-fact="available"]')).toBeNull();
    expect(updates.querySelector('[data-update="last-error"]')).toBeNull();
    expect(m.action("update-now")).toBeNull();
  });

  it("«Actualizar ahora» refused by the engine (an update already being applied): its localized error", async () => {
    const m = await mount({ pick: "studio", studio: { updateStatus: AVAILABLE, updateApply: new FakeRpcError("conflict", "an update is being applied") } });
    await m.click(m.action("update-now")!);
    const error = m.group("updates")!.querySelector<HTMLElement>('[data-outcome="failed"]')!;
    expect(error.textContent).toBe(m.t("engine_update_failed", m.t("engine_update_error_conflict")));
  });

  it("an engine whose updates are not available (`unavailable`) says so", async () => {
    const m = await mount({ pick: "studio", studio: { updateStatus: new FakeRpcError("unavailable", "the engine's updates are not available") } });
    expect(m.group("updates")!.querySelector('[data-update="failed"]')?.textContent).toBe(m.t("engine_update_error_updater_off"));
  });
});

describe("«Reiniciar el motor»", () => {
  it("asks for confirmation, then calls engine.restart_when_idle {force: true}; cancelling calls nothing", async () => {
    const m = await mount();
    const restart = m.action("restart")!;
    expect(restart.textContent).toBe(m.t("engine_card_restart"));
    expect(restart.disabled).toBe(false);

    await m.click(restart);
    expect(m.dialog()).not.toBeNull();
    expect(m.dialog()!.textContent).toContain(m.t("engine_restart_confirm_message"));
    await m.click(within(m.dialog()!).getByRole("button", { name: m.t("cancel") }));
    expect(m.dialog()).toBeNull();
    expect(m.ownSettings.restarts).toHaveLength(0);

    await m.click(restart);
    await m.click(within(m.dialog()!).getByRole("button", { name: m.t("engine_restart_confirm_button") }));
    expect(m.dialog()).toBeNull();
    expect(m.ownSettings.restarts).toEqual([{ force: true }]);
    expect(m.group("facts")!.querySelector('[data-restart="done"]')?.textContent).toBe(m.t("engine_restart_outcome_now"));
  });

  it("restarts the picked remote engine, not the own one", async () => {
    const m = await mount({ pick: "studio" });
    await m.click(m.action("restart")!);
    await m.click(within(m.dialog()!).getByRole("button", { name: m.t("engine_restart_confirm_button") }));
    expect(m.studioSettings.restarts).toEqual([{ force: true }]);
    expect(m.ownSettings.restarts).toHaveLength(0);
  });

  it("an engine that refuses it: the error, and the button stays to try again", async () => {
    const m = await mount();
    m.own.onRpc("engine.restart_when_idle", () => new FakeRpcError("unauthorized", "not from here"));
    await m.click(m.action("restart")!);
    await m.click(within(m.dialog()!).getByRole("button", { name: m.t("engine_restart_confirm_button") }));
    expect(m.group("facts")!.querySelector('[data-restart="failed"]')?.textContent).toBe(m.t("engine_restart_failed", m.t("engine_settings_error_unavailable")));
    expect(m.action("restart")?.disabled).toBe(false);
  });
});

describe("«Avisos en tus dispositivos»", () => {
  const mount = (options: MountOptions = {}) => mountPage({ ...options, alertsPage: true });
  it("hides the device test without linked devices or delivery support", async () => {
    const m = await mount();
    expect(m.action("test-alert")).toBeNull();
    const old = await mount({ own: { alerts: { relay: false, devices: DEVICES.devices } } });
    expect(old.action("test-alert")).toBeNull();
  });

  it("matches deliveries by device, including a device that has not enabled notifications", async () => {
    const m = await mount({ own: { alerts: DEVICES, alertsTest: { pushDeliveries: [
      { deviceId: TABLET, result: "no_permit" },
      { deviceId: PHONE, result: "sent" },
      { deviceId: PIXEL, result: "quota" },
    ] } } });
    expect(m.group("push-alerts")!.querySelector(".koe-push-delivery")).toBeNull();
    await m.click(m.action("test-alert")!);
    expect(m.ownSettings.tests).toBe(1);
    const rows = [...m.group("push-alerts")!.querySelectorAll(".koe-push-delivery")];
    expect(rows.map((row) => row.getAttribute("data-sent"))).toEqual(["true", "false", "false", "false"]);
    expect(rows[0]?.textContent).toContain("iPhone");
    expect(rows[1]?.textContent).toContain(m.t("push_alerts_result_no_permit"));
    expect(rows[2]?.textContent).toContain(m.t("push_alerts_result_other"));
    expect(rows[3]?.textContent).toContain(m.t("push_alerts_test_no_devices"));
  });
});
