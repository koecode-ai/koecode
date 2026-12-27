/*
 * Koe's band: every engine's pinned at the foot of the session list, the foot engine's first, its Koe's state or the
 * offer to create it; the computer and the name of its engine under «Koe», with one engine as with several; pressing it calls `koe.ensure` on that engine only (the same Koe the second time,
 * a refusal said in the app's language in the band) or opens the Koe it has without starting it; its menu with «Pausar
 * a Koe» or «Reanudar a Koe» as `decision.paused` says (`decision.pause`), «Sobre Koe» (the folder of its memory), «Lo que hizo Koe»,
 * close and clear, the first with its question, never delete; no mode. Over the app's
 * window with two fake engines and the double of `src/testing/`.
 */
import { OWN_ENGINE_ID } from "@koe/koewire-client";
import { type SessionRef, isRunning, sessionRef } from "@koe/state";
import { FakeRpcError, KoeWire } from "@koe/testing";
import { TEXT_TABLES, createTexts } from "@koe/texts";
import { type MachineKind, RpcMethods, type Session } from "@koecode/koewire";
import { act, cleanup, fireEvent } from "@testing-library/react";
import { afterEach, describe, expect, it } from "vitest";
import { type FakeContextMenu } from "../../shell/src/index";
import { type Mounted, REMOTE, all, mount, one, textsOf, twoEngines } from "../../shell/test/support";
import { sessionStatus, sessionsFeature } from "../src/index";
import { type KoeEngineDouble, koeSession } from "../src/testing";
import { OWN_KOE, REMOTE_KOE, addKoe, installKoe } from "./koeRig";

/** The apps started by the tests (their features' `start`, as the real entry does), stopped after each. */
const started: (() => void)[] = [];

afterEach(() => {
  for (const stop of started.splice(0)) stop();
  cleanup();
});

const es = createTexts("es").t;
const M = RpcMethods;

interface Rig {
  readonly m: Mounted;
  readonly own: KoeEngineDouble;
  readonly remote: KoeEngineDouble;
}

/** Two engines; the own one has Koe (`koe` as it is, unless none). */
async function rig(
  o: { koe?: Session | null; machines?: { readonly own?: MachineKind; readonly remote?: MachineKind } } = {},
): Promise<Rig> {
  const engines = await twoEngines({ connectRemote: false, ...(o.machines === undefined ? {} : { machines: o.machines }) });
  engines.remote.link.connect({ transport: "tcp" });
  const own = installKoe(engines.own, { newKoeId: OWN_KOE });
  const remote = installKoe(engines.remote, { newKoeId: REMOTE_KOE });
  const m = await mount({ features: [sessionsFeature], engines });
  started.push(m.app.start());
  await m.settle();
  const koe = o.koe === undefined ? koeSession(OWN_KOE) : o.koe;
  if (koe !== null) await addKoe(m, own, koe);
  return { m, own, remote };
}

const band = (m: Mounted, engineId: string): HTMLElement => one(m.container, `.koe-band[data-engine="${engineId}"]`);
const bands = (m: Mounted): string[] => all(m.container, ".koe-band").map((element) => element.dataset.engine ?? "");
const selected = (m: Mounted): SessionRef | null => m.app.navigation.state.value.selected;

async function press(m: Mounted, engineId: string): Promise<void> {
  fireEvent.click(band(m, engineId));
  await m.settle();
}

/** The menu's items: plain, or with a check (`menuitemcheckbox`, «Pausar a Koe»). */
const ITEMS = ':is([role="menuitem"], [role="menuitemcheckbox"])';

// The band's menu and dialogs are the shell's Menu and Dialog, drawn in the overlay layer at the end of the document.
const menu = (engineId: string): HTMLElement => document.body.querySelector<HTMLElement>(`.koe-band-actions[data-engine="${engineId}"]`) ?? document.createElement("div");

async function openMenu(m: Mounted, engineId: string): Promise<string[]> {
  // The keyboard's way to its menu is Shift+F10 (or the context-menu key); its «⋯» opens the same one.
  fireEvent.keyDown(band(m, engineId), { key: "F10", shiftKey: true });
  await m.settle();
  return all(menu(engineId), ITEMS).map((item) => item.dataset.action ?? "");
}

async function choose(m: Mounted, engineId: string, action: string): Promise<void> {
  if (all(menu(engineId), ITEMS).length === 0) await openMenu(m, engineId);
  fireEvent.click(one(menu(engineId), `:is([role="menuitem"], [role="menuitemcheckbox"])[data-action="${action}"]`));
  await m.settle();
}

describe("KoeBandTest", () => {
  it("pins this computer's Koe at the foot of the session list: its state, or the offer to create it, without a motto", async () => {
    const { m } = await rig();
    expect(bands(m)).toEqual([OWN_ENGINE_ID, REMOTE]);
    // Outside the scrolling list and its engine groups, after it and before the sidebar's footer, as the Mac's.
    const sidebar = one(m.container, "nav.koe-sidebar");
    const pinned = one(sidebar, ":scope > .koe-sidebar-pinned");
    expect(all(pinned, ".koe-band").map((element) => element.dataset.engine)).toEqual([OWN_ENGINE_ID, REMOTE]);
    expect(one(sidebar, ".koe-sidebar-groups").compareDocumentPosition(pinned) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy();
    expect(pinned.compareDocumentPosition(one(sidebar, ".koe-sidebar-footer")) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy();
    // A shared ListRow; it says under «Koe» whose it is: the computer's symbol and the engine's name
    // (the Mac's EngineNameTag).
    expect(band(m, OWN_ENGINE_ID).classList.contains("koe-ui-list-row")).toBe(true);
    const engine = one(pinned, ".koe-band-engine");
    expect(engine.textContent).toBe("Este equipo");
    expect(one(engine, "svg").getAttribute("data-icon")).toBe("desktopcomputer");
    // The Mac's pixel fox with its paws, in the leading column, not kept still: it lives as on the Mac
    // (OrchestratorBandView's KoePixelView; at rest here, the tests ask for reduced motion).
    const bandFox = one(band(m, OWN_ENGINE_ID), ".koe-ui-list-row-leading .koe-band-icon svg.koe-fox");
    expect([bandFox.dataset.paws, bandFox.dataset.still]).toEqual(["true", undefined]);

    const own = band(m, OWN_ENGINE_ID);
    expect(own.dataset.exists).toBe("true");
    expect(one(own, ".koe-band-name").textContent).toBe(es("orchestrator_session_name"));
    // «Koe» and whose it is: no state under it, its dot, then the «⋯» of Koe's menu.
    expect(own.querySelector(".koe-session-status-text, .koe-band-error")).toBeNull();
    expect(all(own, ".koe-ui-icon-button[aria-haspopup]").map((button) => button.getAttribute("aria-label"))).toEqual([es("koe_menu")]);
    const koe = koeSession(OWN_KOE);
    expect(one(own, ".koe-band-dot").dataset.color).toBe(isRunning(koe) ? sessionStatus(koe).color : "gray");
    // Koe is never one of a project's sessions.
    expect(all(m.container, ".koe-session-row").some((row) => row.dataset.ref?.includes(OWN_KOE))).toBe(false);
  });

  it("before Koe exists, the band says «Koe» and nothing under it but whose it is: no «Gobierna todos tus proyectos»", async () => {
    const { m } = await rig({ koe: null });
    const own = band(m, OWN_ENGINE_ID);
    expect(own.dataset.exists).toBe("false");
    expect(own.querySelector(".koe-band-dot"), "no dot before Koe exists").toBeNull();
    expect(textsOf(own, ".koe-ui-list-row-subtitle")).toEqual(["Este equipo"]);
    expect(own.textContent).not.toContain("Gobierna");
    expect(Object.keys(TEXT_TABLES.en)).not.toContain("orchestrator_subtitle");
  });

  it("with one engine the band still says where Koe lives: this computer's symbol and name, or a remote engine's", async () => {
    const { m } = await rig();
    const both = m.engines.entries.value;
    // This computer's engine alone: «Koe», and under it this computer's symbol and its engine's name.
    act(() => m.engines.entries.set(both.filter((entry) => entry.engineId === OWN_ENGINE_ID)));
    await m.settle();
    expect(m.engines.client.state.value.listsSeveralEngines).toBe(false);
    const own = band(m, OWN_ENGINE_ID);
    expect(one(own, ".koe-band-name").textContent).toBe(es("orchestrator_session_name"));
    expect(textsOf(own, ".koe-ui-list-row-subtitle")).toEqual(["Este equipo"]);
    expect(one(own, ".koe-band-engine svg").getAttribute("data-icon")).toBe("desktopcomputer");
    expect(own.textContent).not.toContain("Gobierna");
    // A remote engine alone is the foot one: its band names it, with a server's symbol.
    act(() => m.engines.entries.set(both.filter((entry) => entry.engineId === REMOTE)));
    await m.settle();
    const remote = band(m, REMOTE);
    expect(textsOf(remote, ".koe-ui-list-row-subtitle")).toEqual(["Servidor"]);
    expect(one(remote, ".koe-band-engine svg").getAttribute("data-icon")).toBe("server.rack");
  });

  it("on a laptop the band says so under «Koe», as its engine says; a remote engine's band stays a server", async () => {
    const { m } = await rig({ machines: { own: "laptop", remote: "laptop" } });
    expect(one(band(m, OWN_ENGINE_ID), ".koe-band-engine svg").getAttribute("data-icon")).toBe("laptopcomputer");
    const both = m.engines.entries.value;
    act(() => m.engines.entries.set(both.filter((entry) => entry.engineId === REMOTE)));
    await m.settle();
    expect(one(band(m, REMOTE), ".koe-band-engine svg").getAttribute("data-icon")).toBe("server.rack");
  });

  it("creates a missing remote Koe on its own engine from its band", async () => {
    const { m } = await rig();
    expect(band(m, REMOTE).dataset.exists).toBe("false");
    await press(m, REMOTE);
    expect(selected(m)).toEqual(sessionRef(REMOTE, REMOTE_KOE));
    expect(m.engines.remote.host.callsOf(M.KoeEnsure)).toHaveLength(1);
    expect(m.engines.own.host.callsOf(M.KoeEnsure)).toEqual([]);
  });

  it("creates the Koe of the engine pressed, opens it, and opens the same one the second time", async () => {
    const { m, own, remote } = await rig({ koe: null });
    await addKoe(m, remote, koeSession(REMOTE_KOE));
    const remoteBefore = band(m, REMOTE).outerHTML;

    await press(m, OWN_ENGINE_ID);
    expect(m.engines.own.host.callsOf(M.KoeEnsure)).toHaveLength(1);
    expect(m.engines.remote.host.callsOf(M.KoeEnsure)).toEqual([]);
    expect(selected(m)).toEqual(sessionRef(OWN_ENGINE_ID, OWN_KOE));
    expect(band(m, OWN_ENGINE_ID).dataset.exists).toBe("true");
    expect(band(m, OWN_ENGINE_ID).dataset.selected).toBe("true");
    expect(own.koe?.id).toBe(OWN_KOE);
    // The other engine's band is as it was (the selection moved away from nothing of it).
    expect(band(m, REMOTE).outerHTML).toBe(remoteBefore);
    expect(remote.koe?.id).toBe(REMOTE_KOE);

    // The second time: the same Koe, opened, no second one asked for.
    m.app.navigation.select(null);
    await m.settle();
    await press(m, OWN_ENGINE_ID);
    expect(selected(m)).toEqual(sessionRef(OWN_ENGINE_ID, OWN_KOE));
    expect(m.engines.own.host.callsOf(M.KoeEnsure)).toHaveLength(1);
    expect([...(m.engines.client.state.value.engine(OWN_ENGINE_ID)?.state.sessions.values() ?? [])].filter((s) => s.role === "orchestrator")).toHaveLength(1);
  });

  it("asks the engine again when its Koe is still on the way, and gets the same one", async () => {
    const { m, own } = await rig({ koe: null });
    // The engine answers with Koe before its `session.upsert` reaches the app.
    const held: (() => void)[] = [];
    own.attach({
      emit: () => {},
      sessions: () => m.engines.own.host.sessions,
      upsertSession: (session) => {
        m.engines.own.host.sessions = [...m.engines.own.host.sessions, session];
        held.push(() => m.engines.own.link.current.emit(KoeWire.upsert(session)));
      },
    });
    await press(m, OWN_ENGINE_ID);
    m.app.navigation.select(null);
    await m.settle();
    await press(m, OWN_ENGINE_ID);
    expect(m.engines.own.host.callsOf(M.KoeEnsure)).toHaveLength(2);
    expect(selected(m)).toEqual(sessionRef(OWN_ENGINE_ID, OWN_KOE));
    act(() => {
      for (const deliver of held) deliver();
    });
    await m.settle();
    expect(band(m, OWN_ENGINE_ID).dataset.exists).toBe("true");
  });

  it("says a refusal of koe.ensure in the app's language in the band, and nothing changes", async () => {
    const { m, own } = await rig({ koe: null });
    own.failing.set(M.KoeEnsure.name, new FakeRpcError("unavailable", "no agent provider can run"));
    await press(m, OWN_ENGINE_ID);
    expect(one(band(m, OWN_ENGINE_ID), ".koe-band-error").textContent).toBe(es("session_action_failed"));
    expect(band(m, OWN_ENGINE_ID).querySelector(".koe-band-engine"), "the error, in red, takes the engine's place").toBeNull();
    expect(band(m, OWN_ENGINE_ID).dataset.exists).toBe("false");
    expect(selected(m)).toBeNull();

    // Not connected: nothing sent, and said so.
    act(() => m.engines.own.link.drop());
    await m.settle();
    await press(m, OWN_ENGINE_ID);
    expect(one(band(m, OWN_ENGINE_ID), ".koe-band-error").textContent).toBe(es("engine_action_not_connected"));
    expect(m.engines.own.host.callsOf(M.KoeEnsure)).toHaveLength(1);
  });

  it("opens a stopped Koe without starting it; its menu has «Lo que hizo Koe» and «Sobre Koe» with its memory", async () => {
    const stopped = koeSession(OWN_KOE, { status: "stopped", path: "~/KoeCode/Koe" });
    const { m } = await rig({ koe: stopped });
    await press(m, OWN_ENGINE_ID);
    expect(selected(m)).toEqual(sessionRef(OWN_ENGINE_ID, OWN_KOE));
    expect(m.engines.own.host.callsOf(M.KoeEnsure)).toEqual([]);
    expect(m.engines.own.host.callsOf(M.SessionStart)).toEqual([]);

    // Stopped: nothing to close; «Limpiar contexto» shown but disabled; it cannot be deleted.
    expect(await openMenu(m, OWN_ENGINE_ID)).toEqual(["pause", "log", "about", "clear"]);
    expect(all(menu(OWN_ENGINE_ID), ITEMS).map((item) => item.textContent)).toEqual([
      es("koe_menu_pause"),
      es("autonomy_log_title"),
      es("about_koe"),
      es("clear_context"),
    ]);

    // The right button opens the context menu with the same entries.
    const native = m.app.contextMenu as FakeContextMenu;
    fireEvent.contextMenu(band(m, OWN_ENGINE_ID), { clientX: 12, clientY: 34 });
    await m.settle();
    // The Mac's band menu (MacSidebarView.swift): «Limpiar contexto» disabled while Koe cannot take a prompt.
    expect(native.ids()).toEqual(["pause", "-", "log", "about", "-", "clear"]);
    expect(native.item("clear")?.enabled).toBe(false);
    expect(native.last?.point).toEqual({ x: 12, y: 34 });
    native.dismiss();

    await choose(m, OWN_ENGINE_ID, "about");
    const about = one(document.body, ".koe-about-koe");
    // The living fox with its paws over the text, 6 px per art pixel (the Mac's AboutKoeView), not kept still.
    const aboutFox = one(about, ".koe-about-koe-body > svg.koe-fox.koe-about-koe-fox:first-child");
    expect([aboutFox.dataset.paws, aboutFox.dataset.still, aboutFox.getAttribute("width"), aboutFox.getAttribute("height")]).toEqual(["true", undefined, "96", "102"]);
    expect(one(about, ".koe-about-koe-memory").textContent).toBe(es("about_koe_memory", "~/KoeCode/Koe"));
    expect(one(about, ".koe-about-koe-story").textContent).toBe(es("about_koe_story"));
    // The shared Dialog with one button, Close, which has the focus; Escape closes it too.
    expect(textsOf(about, ".koe-ui-dialog-footer button")).toEqual([es("close")]);
    expect(document.activeElement).toBe(one(about, ".koe-ui-dialog-primary"));
    act(() => void fireEvent.keyDown(document.activeElement!, { key: "Escape" }));
    await m.settle();
    expect(document.body.querySelector(".koe-about-koe")).toBeNull();
    await choose(m, OWN_ENGINE_ID, "about");
    fireEvent.click(one(document.body, ".koe-about-koe .koe-ui-dialog-primary"));
    await m.settle();
    expect(document.body.querySelector(".koe-about-koe")).toBeNull();

    // The log of this engine.
    await choose(m, OWN_ENGINE_ID, "log");
    const log = one(document.body, ".koe-koe-log");
    expect(log.dataset.engine).toBe(OWN_ENGINE_ID);
    expect(one(log, ".koe-ui-dialog-title").textContent).toBe(es("autonomy_log_title"));
    fireEvent.click(one(log, ".koe-ui-dialog-primary"));
    await m.settle();

    // Without a Koe there is no memory to show, and no session to act on.
    const { m: fresh } = await rig({ koe: null });
    expect(await openMenu(fresh, OWN_ENGINE_ID)).toEqual(["log", "about"]);
    await choose(fresh, OWN_ENGINE_ID, "about");
    expect(one(document.body, ".koe-about-koe")).toBeDefined();
    expect(document.body.querySelector(".koe-about-koe-memory")).toBeNull();
  });

  it("closes (asking while it works) and clears Koe on its own engine, and never deletes it", async () => {
    const { m, own } = await rig();
    // Running and idle.
    expect(await openMenu(m, OWN_ENGINE_ID)).toEqual(["pause", "log", "about", "close", "clear"]);
    await choose(m, OWN_ENGINE_ID, "clear");
    expect(m.engines.own.host.callsOf(M.SessionClear).map((call) => call.paramsOf(M.SessionClear).sessionId)).toEqual([OWN_KOE]);
    await choose(m, OWN_ENGINE_ID, "close");
    expect(m.engines.own.host.callsOf(M.SessionClose).map((call) => call.paramsOf(M.SessionClose).sessionId)).toEqual([OWN_KOE]);

    // Working: close asks first, and clearing is not offered.
    await addKoe(m, own, koeSession(OWN_KOE, { rev: 2, activity: "working" }));
    expect(await openMenu(m, OWN_ENGINE_ID)).toEqual(["pause", "log", "about", "close", "clear"]);
    await choose(m, OWN_ENGINE_ID, "close");
    expect(one(document.body, ".koe-confirm .koe-confirm-message").textContent).toBe(es("close_session_processing_confirm"));
    fireEvent.click(one(document.body, ".koe-confirm .koe-ui-dialog-primary"));
    await m.settle();
    expect(m.engines.own.host.callsOf(M.SessionClose)).toHaveLength(2);
  });

  it("says a refusal of the menu's actions in the app's language and keeps Koe as the engine has it", async () => {
    const { m } = await rig();
    m.engines.own.host.failing.set(M.SessionClear.name, "internal");
    await choose(m, OWN_ENGINE_ID, "clear");
    expect(all(m.container, ".koe-notice").map((notice) => notice.textContent)).toContain(es("session_action_failed"));
    expect(band(m, OWN_ENGINE_ID).dataset.exists).toBe("true");
  });

  it("«Pausar a Koe» and «Reanudar a Koe» in its menu, as the Mac's: an item with its symbol, one `decision.pause` on its own engine as `decision.paused` says; no mode", async () => {
    const { m, own } = await rig();
    expect(await openMenu(m, OWN_ENGINE_ID)).not.toContain("mode-manager");
    const pause = () => one(menu(OWN_ENGINE_ID), '[role="menuitem"][data-action="pause"]');
    // An item like the others: no check mark, its text and its symbol say what it does.
    const says = () => [pause().querySelector(".koe-ui-menu-label")?.textContent, pause().querySelector(".koe-ui-menu-icon svg") !== null];
    expect(says()).toEqual([es("koe_menu_pause"), true]);
    expect(menu(OWN_ENGINE_ID).querySelector('[role="menuitemcheckbox"]')).toBeNull();
    await choose(m, OWN_ENGINE_ID, "pause");
    expect(m.engines.own.host.callsOf(M.DecisionPause).map((call) => call.paramsOf(M.DecisionPause))).toEqual([{ paused: true }]);
    expect(m.engines.remote.host.callsOf(M.DecisionPause)).toEqual([]);
    expect(own.koePaused).toBe(true);
    await openMenu(m, OWN_ENGINE_ID);
    expect(says()).toEqual([es("koe_menu_resume"), true]);
    await choose(m, OWN_ENGINE_ID, "pause");
    expect(m.engines.own.host.callsOf(M.DecisionPause).map((call) => call.paramsOf(M.DecisionPause))).toEqual([{ paused: true }, { paused: false }]);
    // Paused from elsewhere: the menu follows the engine without asking again.
    act(() => own.setPaused(true));
    await m.settle();
    await openMenu(m, OWN_ENGINE_ID);
    expect(says()).toEqual([es("koe_menu_resume"), true]);
    // A refusal is said and the engine's value stays.
    own.failing.set(M.DecisionPause.name, new FakeRpcError("internal", "boom"));
    await choose(m, OWN_ENGINE_ID, "pause");
    expect(all(m.container, ".koe-notice")).not.toHaveLength(0);
    expect(own.koePaused).toBe(true);
  });

  it("shows Koe of an engine that is not connected as not available", async () => {
    const { m } = await rig();
    act(() => m.engines.own.link.drop());
    await m.settle();
    const own = band(m, OWN_ENGINE_ID);
    expect(own.dataset.unavailable).toBe("true");
    expect(one(own, ".koe-band-dot").dataset.color, "the failed engine overrides Koe’s status").toBe("red");
    // Nothing that needs the engine: only «Sobre Koe», which is the app's own.
    expect(await openMenu(m, OWN_ENGINE_ID)).toEqual(["about"]);
  });
});
