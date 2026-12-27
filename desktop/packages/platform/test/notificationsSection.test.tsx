import { NOTIFICATIONS_SECTION_ID, NOTIFICATIONS_STORE_ID, NotificationPreferences, TEST_NOTIFICATION_ID, notificationPreferencesOf } from "@koe/shell";
import { act, cleanup, fireEvent, within } from "@testing-library/react";
import { afterEach, describe, expect, it, vi } from "vitest";
import { mount } from "../../shell/test/support";
import { pickOption } from "../../shell/test/selects";
import { FakeNotificationSystem, NotificationService } from "../src/index";

afterEach(() => {
  cleanup();
});

async function open(o: { os?: "windows" | "linux"; permission?: FakeNotificationSystem["permissionState"]; language?: "es" | "en" } = {}) {
  const system = new FakeNotificationSystem();
  if (o.permission !== undefined) system.permissionState = o.permission;
  const preview = vi.fn(async (_sound: string) => {});
  Object.assign(system, { previewSound: preview });
  const service = new NotificationService(system);
  const m = await mount({ notifications: service, windowChrome: { os: o.os ?? "windows", effect: "none", buttons: { left: [], right: [] } }, ...(o.language === undefined ? {} : { language: o.language }) });
  // As the app's entry attaches it (app/src/boot.ts).
  const preferences = notificationPreferencesOf(m.app.context);
  service.attach((target) => m.app.navigate(target), { sound: (other) => other ? preferences.value.otherSound : preferences.value.sound });
  act(() => void m.app.navigate({ kind: "settings", category: "notifications" }));
  await m.settle();
  const element = m.container.querySelector<HTMLElement>(`[data-section="${NOTIFICATIONS_SECTION_ID}"]`);
  if (element === null) throw new Error("no section «Notificaciones»");
  const row = (setting: string): HTMLElement => {
    const found = element.querySelector<HTMLElement>(`[data-setting="${setting}"]`);
    if (found === null) throw new Error(`no row ${setting}`);
    return found;
  };
  const control = (setting: string, role: string): HTMLElement => within(row(setting)).getByRole(role);
  const test = () => fireEvent.click(control("notifications-test", "button"));
  return { m, system, service, element, row, control, test, preferences, preview };
}

describe("Settings › Notifications", () => {
  it("Windows opens system settings without asking and refreshes on return", async () => {
    const r = await open({ permission: "denied" });
    expect(r.control("notifications-test", "button").hasAttribute("disabled")).toBe(true);
    fireEvent.click(r.control("notifications-permission", "button"));
    expect(r.system.settingsOpened).toBe(1);
    r.system.permissionState = "allowed";
    fireEvent.focus(window);
    await r.m.settle();
    expect(r.row("notifications-permission").dataset["permission"]).toBe("allowed");
    r.test();
    expect(r.system.shown[0]?.id).toBe(TEST_NOTIFICATION_ID);
  });

  it("Linux has no permission step", async () => {
    const r = await open({ os: "linux", permission: "denied" });
    expect(r.element.querySelector('[data-setting="notifications-permission"]')).toBeNull();
    r.test();
    expect(r.system.shown).toHaveLength(1);
  });

  it("previews, persists and routes each sound independently, respecting silence", async () => {
    const r = await open();
    const store = r.m.app.context.store(NOTIFICATIONS_STORE_ID);
    expect(r.preferences.value).toMatchObject({ sound: "bell", otherSound: "complete" });
    pickOption(r.control("notifications-sound", "combobox"), "message");
    pickOption(r.control("notifications-other-sound", "combobox"), "system");
    await r.m.settle();
    expect(r.preview.mock.calls).toEqual([["message"], ["system"]]);
    expect(new NotificationPreferences(store).value).toMatchObject({ sound: "message", otherSound: "system" });
    r.test();
    const info = { id: "n", title: "", body: "", target: { kind: "settings", category: "notifications" } as const, informational: true };
    await r.service.send(info);
    await r.service.send({ ...info, silent: true });
    expect(r.system.history.map(n => n.sound)).toEqual(["message", "system", "none"]);
  });

  it("keeps the previous sound only for waiting alerts", async () => {
    const r = await open();
    const store = r.m.app.context.store(NOTIFICATIONS_STORE_ID);
    store.set("sound", "none");
    expect(new NotificationPreferences(store).value).toMatchObject({ sound: "none", otherSound: "complete" });
  });

  it("reports failed tests", async () => {
    const r = await open();
    r.system.show = () => Promise.reject(new Error("no server"));
    r.test();
    await r.m.settle();
    expect(within(r.row("notifications-test")).getByRole("alert").title).toContain("no server");
  });
});
