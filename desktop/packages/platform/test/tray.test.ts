// The system tray: its menu over the app as the entry composes it, with the
// double of the system's tray, and the core's commands the Tauri tray uses.
import { OWN_ENGINE_ID } from "@koe/koewire-client";
import { type App, TRAY_NEEDS_YOU, TRAY_OPEN, TRAY_QUIT, type TrayEntry, installTray, trayNeedsYouId } from "@koe/shell";
import { WAITING_LIST, sessionRef } from "@koe/state";
import { KoeWire, KoeWireFixtures, settle } from "@koe/testing";
import { createTexts } from "@koe/texts";
import { afterEach, describe, expect, it } from "vitest";
import { P_WEB, REMOTE, SHARED, S_WEB, buildApp, twoEngines } from "../../shell/test/support";
import { FakeTray, TauriTray } from "../src/index";
import { FakePlatformIpc } from "./fakeIpc";

const es = createTexts("es").t;

const stops: (() => void)[] = [];
afterEach(() => {
  for (const stop of stops.splice(0)) stop();
});

/** The own engine lists «app main» in «Lo que te espera» (`waiting.list`), as its engine says. */
const APP_MAIN_WAITS = KoeWireFixtures.alert("QXBwTWFpbg", { reason: "question", sessionId: SHARED, title: "app main" });

async function rig(hasTray = true, o: { connectRemote?: boolean; showFails?: Error } = {}) {
  const engines = await twoEngines({ ...o });
  engines.own.host.waiting = [APP_MAIN_WAITS];
  const built = await buildApp({ engines });
  await engines.dispatcher.loadList(OWN_ENGINE_ID, WAITING_LIST, null);
  if (o.connectRemote !== false) await engines.dispatcher.loadList(REMOTE, WAITING_LIST, null);
  await settle();
  const tray = new FakeTray(hasTray);
  tray.showFails = o.showFails ?? null;
  stops.push(await installTray(built.app, tray));
  return { ...built, tray };
}

/** The texts of the entries of the «Lo que te espera» submenu. */
function needsYou(tray: FakeTray): { text: string; enabled: boolean }[] {
  const submenu = tray.entry(TRAY_NEEDS_YOU);
  if (submenu?.kind !== "submenu") throw new Error("no «Lo que te espera» submenu");
  return submenu.items.map((item: TrayEntry) => ({ text: item.kind === "separator" ? "-" : item.text, enabled: item.kind !== "item" || item.enabled }));
}

function quitAsked(app: App, exits: { count: number }): boolean {
  return app.quitPrompt.value !== null || exits.count === 1;
}

describe("the system tray", () => {
  it("with a tray, the icon shows a menu to open the window, go to what waits and quit; closing the window hides it", async () => {
    const r = await rig();
    expect(r.tray.keepsInTray).toBe(true);
    expect(r.tray.menu?.tooltip).toBe("KoeCode");
    expect(r.tray.menu?.items.map((entry) => entry.id)).toEqual([TRAY_OPEN, TRAY_NEEDS_YOU, "tray.separator", TRAY_QUIT]);
    expect(r.tray.entry(TRAY_OPEN)).toMatchObject({ text: es("tray_open", "KoeCode") });
    expect(r.tray.entry(TRAY_QUIT)).toMatchObject({ text: es("quit_confirm_quit") });
    // The own engine lists «app main» in «Lo que te espera»; with two engines, each says its engine.
    expect(r.tray.entry(TRAY_NEEDS_YOU)).toMatchObject({ text: es("tray_needs_you_count", es("waiting_list"), 1) });
    expect(needsYou(r.tray)).toEqual([{ text: es("tray_session_on_engine", "app main", es("engines_this_computer")), enabled: true }]);
  });

  it("names no engine while only one counts: a second one that never connected; once it connects, each entry says its engine", async () => {
    const r = await rig(true, { connectRemote: false });
    expect(needsYou(r.tray)).toEqual([{ text: "app main", enabled: true }]);
    r.engines.remote.link.connect({ transport: "tcp" });
    await settle();
    expect(needsYou(r.tray)).toEqual([{ text: es("tray_session_on_engine", "app main", es("engines_this_computer")), enabled: true }]);
    r.engines.entries.set(r.engines.entries.value.filter((entry) => entry.engineId === OWN_ENGINE_ID));
    await settle();
    expect(needsYou(r.tray)).toEqual([{ text: "app main", enabled: true }]);
  });

  it("«Abrir» brings the window up", async () => {
    const r = await rig();
    r.tray.pick(TRAY_OPEN);
    await settle();
    expect(r.tray.focused).toBe(1);
  });

  it("an entry of «Lo que te espera» brings the window up on that session of its engine", async () => {
    const r = await rig();
    const ref = sessionRef(OWN_ENGINE_ID, SHARED);
    r.tray.pick(trayNeedsYouId({ ref }));
    await settle();
    expect(r.tray.focused).toBe(1);
    expect(r.app.navigation.state.value.selected).toEqual(ref);
  });

  it("«Salir» is the app menu's: it brings the window up for its question, or quits", async () => {
    const r = await rig();
    r.tray.pick(TRAY_QUIT);
    await settle();
    expect(r.tray.focused).toBe(1);
    expect(quitAsked(r.app, r.exits)).toBe(true);
  });

  it("«Lo que te espera» follows the engines' lists: a session the engine lists comes in, one it drops goes", async () => {
    const r = await rig();
    const shownBefore = r.tray.menus.length;
    // A session the app would reckon as waiting, but its engine does not list: not in the menu.
    r.engines.remote.link.current.emit(
      KoeWire.upsert(KoeWireFixtures.session(SHARED, { rev: 5, name: "remote api", activity: "waiting_permission", pending: KoeWireFixtures.permission("Bash", "toolu_1", "ls", true) })),
    );
    await settle();
    expect(needsYou(r.tray).map((item) => item.text)).not.toContain(es("tray_session_on_engine", "remote api", "Servidor"));
    const remoteWaits = KoeWireFixtures.alert("UmVtb3Rl", { sessionId: SHARED, title: "remote api", since: 5_000 });
    r.engines.remote.host.waiting = [remoteWaits];
    r.engines.remote.link.current.emit(KoeWire.waitingChanged([remoteWaits]));
    await settle();
    expect(r.tray.menus.length).toBeGreaterThan(shownBefore);
    // The engines' list's order: the newest first.
    expect(needsYou(r.tray).map((item) => item.text)).toEqual([es("tray_session_on_engine", "remote api", "Servidor"), es("tray_session_on_engine", "app main", es("engines_this_computer"))]);
    r.tray.pick(trayNeedsYouId({ ref: sessionRef(REMOTE, SHARED) }));
    expect(r.app.navigation.state.value.selected).toEqual(sessionRef(REMOTE, SHARED));

    // Nothing waits any more: one disabled line says so.
    r.engines.remote.link.current.emit(KoeWire.waitingChanged([]));
    r.engines.own.link.current.emit(KoeWire.waitingChanged([]));
    await settle();
    expect(r.tray.entry(TRAY_NEEDS_YOU)).toMatchObject({ text: es("waiting_list") });
    expect(needsYou(r.tray)).toEqual([{ text: es("waiting_empty_title"), enabled: false }]);

    // A change that is not in the menu (another session's activity) does not rebuild it.
    const menus = r.tray.menus.length;
    r.engines.own.link.current.emit(KoeWire.upsert(KoeWireFixtures.session(S_WEB, { rev: 9, name: "web main", projectId: P_WEB, activity: "working" })));
    await settle();
    expect(r.tray.menus.length).toBe(menus);
  });

  it("stopped, the icon goes and closing the window quits again", async () => {
    const r = await rig();
    stops.pop()?.();
    await settle();
    expect(r.tray.menu).toBeNull();
    expect(r.tray.keepsInTray).toBe(false);
  });
});

describe("without a tray", () => {
  it("the app works the same but for the icon, and closing the window quits", async () => {
    const r = await rig(false);
    expect(r.tray.menu).toBeNull();
    expect(r.tray.keepsInTray).toBe(false);
    expect(r.log.map((entry) => entry.event)).toContain("tray_unavailable");
    // The window's own ways stay: the app navigates and quits from its menu.
    expect(r.app.navigate({ kind: "session", ref: sessionRef(OWN_ENGINE_ID, SHARED) })).toBe(true);
    void r.app.requestQuit();
    await settle();
    expect(quitAsked(r.app, r.exits)).toBe(true);
  });
});

describe("a tray whose icon does not show", () => {
  it("leaves no icon to come back from, so closing the window quits as without a tray, and the menu is not tried again", async () => {
    // As on GNOME when the page could not make the icon: the desktop has a tray, the icon never comes.
    const r = await rig(true, { showFails: new Error("app.default_window_icon not allowed") });
    expect(r.tray.menu).toBeNull();
    expect(r.tray.keepsInTray).toBe(false);
    expect(r.log).toContainEqual({ event: "tray_not_shown", fields: { error: "Error: app.default_window_icon not allowed" } });
    // What waits changes: no icon is made for it.
    r.tray.showFails = null;
    r.engines.own.link.current.emit(KoeWire.waitingChanged([]));
    await settle();
    expect(r.tray.menus).toHaveLength(0);
    expect(r.tray.keepsInTray).toBe(false);
  });
});

describe("TauriTray's commands", () => {
  it("asks the core whether the desktop has a tray, and tells it what closing the window does", async () => {
    const ipc = new FakePlatformIpc();
    const tray = new TauriTray(ipc);
    expect(await tray.available()).toBe(true);
    ipc.hasTray = false;
    expect(await tray.available()).toBe(false);
    await tray.keepInTray(true);
    expect(ipc.keepsInTray).toBe(true);
    await tray.focus();
    expect(ipc.calls.map((call) => call.command)).toEqual([
      "plugin:koe-platform|tray_available",
      "plugin:koe-platform|tray_available",
      "plugin:koe-platform|keep_in_tray",
      "plugin:koe-platform|focus",
    ]);
  });
});
