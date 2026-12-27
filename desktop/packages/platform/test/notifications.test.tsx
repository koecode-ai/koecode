// The notifications service and its double, over the app as the entry composes it.
import { OWN_ENGINE_ID } from "@koe/koewire-client";
import { type NotificationTarget, inSettings } from "@koe/shell";
import { sessionRef } from "@koe/state";
import { describe, expect, it } from "vitest";
import { REMOTE, SHARED, buildApp, feature } from "../../shell/test/support";
import { FakeNotificationSystem, NotificationService, TauriNotificationSystem } from "../src/index";
import { FakePlatformIpc } from "./fakeIpc";

async function rig(targets: NotificationTarget[] = []) {
  const system = new FakeNotificationSystem();
  const service = new NotificationService(system);
  const built = await buildApp({ notifications: service, features: [feature("test", { notificationTargets: targets })] });
  service.attach((target) => built.app.navigate(target));
  return { system, service, ...built };
}

describe("the notifications service", () => {
  it("a click on a notification of SessionRef(B, b-1) brings the window to the front and selects that session", async () => {
    const r = await rig();
    const ref = sessionRef(REMOTE, SHARED);
    r.app.context.notifications.show({ id: "n1", title: "remote api", body: "Te necesita", target: { kind: "session", ref } });
    await Promise.resolve();
    expect(r.system.shown).toEqual([{ id: "n1", title: "remote api", body: "Te necesita" }]);
    expect(r.app.navigation.state.value.selected).toBeNull();

    r.system.click("n1");
    expect(r.system.focused).toBe(1);
    expect(r.app.navigation.state.value.selected).toEqual(ref);
    expect(inSettings(r.app.navigation.state.value)).toBe(false);
  });

  it("withdrawn by its id, the double has it as withdrawn and a late click goes nowhere", async () => {
    const r = await rig();
    r.app.context.notifications.show({ id: "n1", title: "t", body: "b", target: { kind: "session", ref: sessionRef(OWN_ENGINE_ID, SHARED) } });
    r.app.context.notifications.withdraw("n1");
    await Promise.resolve();
    expect(r.system.withdrawn).toEqual(["n1"]);
    expect(r.system.shown).toEqual([]);
    r.system.click("n1");
    expect(r.app.navigation.state.value.selected).toBeNull();
  });

  it("a notification of a session that is no longer there only brings the window to the front", async () => {
    const r = await rig();
    r.app.context.notifications.show({ id: "gone", title: "t", body: "b", target: { kind: "session", ref: sessionRef(REMOTE, "ffffffff-ffff-4fff-8fff-ffffffffffff") } });
    r.system.click("gone");
    expect(r.system.focused).toBe(1);
    expect(r.app.navigation.state.value.selected).toBeNull();
  });
});

describe("the registry of targets", () => {
  it("a click on a notification with a registered target calls its handler with its data", async () => {
    const opened: unknown[] = [];
    const r = await rig([{ id: "test.plan", open: (data) => (opened.push(data), true) }]);
    r.app.context.notifications.show({ id: "plan-7", title: "Plan 7", body: "b", target: { kind: "target", targetId: "test.plan", data: { plan: 7, engineId: REMOTE } } });
    r.system.click("plan-7");
    expect(opened).toEqual([{ plan: 7, engineId: REMOTE }]);
    expect(r.system.focused).toBe(1);
  });

  it("a target nobody registered: only to the front", async () => {
    const r = await rig();
    r.app.context.notifications.show({ id: "x", title: "t", body: "b", target: { kind: "target", targetId: "nobody", data: null } });
    r.system.click("x");
    expect(r.system.focused).toBe(1);
    expect(r.app.navigation.state.value.selected).toBeNull();
  });
});

describe("TauriNotificationSystem", () => {
  it("speaks koe-platform: notify, withdraw, focus, and the click event", async () => {
    const ipc = new FakePlatformIpc();
    const system = new TauriNotificationSystem(ipc);
    const clicks: string[] = [];
    const stop = system.onClick((id) => clicks.push(id));
    await system.show({ id: "n1", title: "T", body: "B" });
    await system.withdraw("n1");
    await system.focus();
    expect(ipc.calls.map((c) => [c.command, c.args])).toEqual([
      ["plugin:koe-platform|notify", { id: "n1", title: "T", body: "B" }],
      ["plugin:koe-platform|withdraw", { id: "n1" }],
      ["plugin:koe-platform|focus", undefined],
    ]);
    await Promise.resolve();
    ipc.emit("koe-platform:notification-clicked", { id: "n1" });
    ipc.emit("koe-platform:notification-clicked", { nope: 1 });
    expect(clicks).toEqual(["n1"]);
    stop();
    await Promise.resolve();
    ipc.emit("koe-platform:notification-clicked", { id: "n2" });
    expect(clicks).toEqual(["n1"]);
  });
});

describe("the sound and the permission", () => {
  it("TauriNotificationSystem sends the sound with notify, and none without one", async () => {
    const ipc = new FakePlatformIpc();
    const system = new TauriNotificationSystem(ipc);
    await system.show({ id: "n1", title: "T", body: "B", sound: "bell" });
    await system.show({ id: "n2", title: "T", body: "B" });
    expect(ipc.calls.map((c) => c.args)).toEqual([
      { id: "n1", title: "T", body: "B", sound: "bell" },
      { id: "n2", title: "T", body: "B" },
    ]);
  });

  it("reads system permission and opens settings explicitly", async () => {
    const ipc = new FakePlatformIpc();
    const system = new TauriNotificationSystem(ipc);
    expect(await system.permission()).toBe("allowed");
    ipc.notificationPermission = "denied";
    expect(await system.permission()).toBe("denied");
    await system.openSettings();
    expect(ipc.calls.map((c) => c.command)).toContain("plugin:koe-platform|open_notification_settings");

    ipc.notificationPermission = "whatever";
    expect(await system.permission()).toBe("allowed");
  });

  it("the service plays the sound the app gives when it attaches, read as each notification is shown", async () => {
    const system = new FakeNotificationSystem();
    const service = new NotificationService(system);
    let sound = "system";
    service.attach(() => true, { sound: () => sound });
    service.show({ id: "a", title: "t", body: "b", target: { kind: "needs_you" } });
    sound = "none";
    service.show({ id: "b", title: "t", body: "b", target: { kind: "needs_you" } });
    expect(system.history.map((n) => n.sound)).toEqual(["system", "none"]);
    expect(await service.permission()).toBe("allowed");
  });
});


describe("the buttons of a notification", () => {
  const buttons = (pressed: string[]) => [
    { id: "allow", label: "Permitir", run: () => pressed.push("allow") },
    { id: "deny", label: "Denegar", run: () => pressed.push("deny") },
  ];

  it("TauriNotificationSystem sends the buttons with notify and hears a press with its button's id", async () => {
    const ipc = new FakePlatformIpc();
    const system = new TauriNotificationSystem(ipc);
    const heard: [string, string | undefined][] = [];
    system.onClick((id, action) => heard.push([id, action]));
    await system.show({ id: "n1", title: "T", body: "B", actions: [{ id: "allow", label: "Permitir" }] });
    await system.show({ id: "n2", title: "T", body: "B", actions: [] });
    expect(ipc.calls.map((c) => c.args)).toEqual([
      { id: "n1", title: "T", body: "B", actions: [{ id: "allow", label: "Permitir" }] },
      { id: "n2", title: "T", body: "B" },
    ]);
    await Promise.resolve();
    ipc.emit("koe-platform:notification-clicked", { id: "n1", action: "allow" });
    ipc.emit("koe-platform:notification-clicked", { id: "n2" });
    ipc.emit("koe-platform:notification-clicked", { id: "n3", action: 7 });
    expect(heard).toEqual([
      ["n1", "allow"],
      ["n2", undefined],
      ["n3", undefined],
    ]);
  });

  it("pressing a button runs it, without bringing the window up nor going anywhere", async () => {
    const r = await rig();
    const pressed: string[] = [];
    const ref = sessionRef(REMOTE, SHARED);
    r.app.context.notifications.show({ id: "n1", title: "api", body: "Permiso", target: { kind: "session", ref }, actions: buttons(pressed) });
    await Promise.resolve();
    expect(r.system.shown).toEqual([
      {
        id: "n1",
        title: "api",
        body: "Permiso",
        actions: [
          { id: "allow", label: "Permitir" },
          { id: "deny", label: "Denegar" },
        ],
      },
    ]);
    r.system.press("n1", "deny");
    expect(pressed).toEqual(["deny"]);
    expect(r.system.focused).toBe(0);
    expect(r.app.navigation.state.value.selected).toBeNull();
    expect(r.system.shown).toEqual([]);
  });

  it("a click on a notification with buttons still opens what it names, and runs none of them", async () => {
    const r = await rig();
    const pressed: string[] = [];
    const ref = sessionRef(REMOTE, SHARED);
    r.app.context.notifications.show({ id: "n1", title: "api", body: "Permiso", target: { kind: "session", ref }, actions: buttons(pressed) });
    r.system.click("n1");
    expect(pressed).toEqual([]);
    expect(r.system.focused).toBe(1);
    expect(r.app.navigation.state.value.selected).toEqual(ref);
  });

  it("without buttons on the server the notification only opens", async () => {
    const r = await rig();
    r.system.actionsSupported = false;
    const pressed: string[] = [];
    r.app.context.notifications.show({ id: "n1", title: "api", body: "Permiso", target: { kind: "session", ref: sessionRef(REMOTE, SHARED) }, actions: buttons(pressed) });
    await Promise.resolve();
    expect(r.system.shown).toEqual([{ id: "n1", title: "api", body: "Permiso" }]);
    expect(() => r.system.press("n1", "allow")).toThrow();
    r.system.click("n1");
    expect(pressed).toEqual([]);
    expect(r.system.focused).toBe(1);
  });

  it("a withdrawn notification's button does nothing, and one shown again without buttons drops the old ones", async () => {
    const r = await rig();
    const pressed: string[] = [];
    const target = { kind: "session", ref: sessionRef(REMOTE, SHARED) } as const;
    r.app.context.notifications.show({ id: "n1", title: "t", body: "b", target, actions: buttons(pressed) });
    r.app.context.notifications.show({ id: "n1", title: "t", body: "b", target });
    await Promise.resolve();
    expect(r.system.shown[0]?.actions).toBeUndefined();
    r.app.context.notifications.show({ id: "n2", title: "t", body: "b", target, actions: buttons(pressed) });
    r.app.context.notifications.withdraw("n2");
    await Promise.resolve();
    expect(pressed).toEqual([]);
  });
});
