/*
 * The menu of a session's row: what applies in the session's state
 * and what `canCall` allows; start, close, clear, dismiss and delete on the session's own engine; delete always
 * asks, close asks while the agent works; a refusal is said in the app's language and the list keeps what the
 * engine has. Over the app's window with two fake engines.
 */
import { OWN_ENGINE_ID } from "@koe/koewire-client";
import { type SessionRef, refKey, sessionRef } from "@koe/state";
import { FakeRpcError, KoeWire, KoeWireFixtures } from "@koe/testing";
import { createTexts } from "@koe/texts";
import { type RpcMethod, RpcMethods, type Session } from "@koecode/koewire";
import { act, cleanup, fireEvent } from "@testing-library/react";
import { afterEach, describe, expect, it } from "vitest";
import { type FakeContextMenu } from "../../shell/src/index";
import { type Mounted, P_APP, P_WEB, REMOTE, SHARED, S_APP_2, S_WEB, all, mount, one, textsOf, twoEngines } from "../../shell/test/support";
import { applies, asksFirst, engineText, isEnabled, sessionActions, sessionsFeature, textOf } from "../src/index";

afterEach(cleanup);

const es = createTexts("es").t;

const APP_MAIN = sessionRef(OWN_ENGINE_ID, SHARED);
const APP_TESTS = sessionRef(OWN_ENGINE_ID, S_APP_2);
const WEB = sessionRef(OWN_ENGINE_ID, S_WEB);
const REMOTE_API = sessionRef(REMOTE, SHARED);

/** The row of `ref` in the sidebar: inside its project when it has one (the projects list shows only project rows). */
const row = (m: Mounted, ref: SessionRef): HTMLElement => {
  const selector = `.koe-session-row[data-ref="${refKey(ref)}"]`;
  const projectId = m.app.client.state.value.engines.find((engine) => engine.engineId === ref.engineId)?.state.sessions.get(ref.sessionId)?.projectId;
  const open = m.app.navigation.state.value.openProject;
  const inside = open?.engineId === ref.engineId && open.projectId === projectId;
  if (m.container.querySelector(selector) === null || (projectId !== undefined && !inside)) {
    act(() => (projectId === undefined ? m.app.navigation.leaveProject() : m.app.navigation.enterProject(ref.engineId, projectId)));
  }
  return one(m.container, selector);
};
// The row's menu and its questions are the shell's Menu and Dialog, drawn in the overlay layer at the end of the
// document, with the row's ref.
const menu = (_m: Mounted, ref: SessionRef): HTMLElement =>
  document.body.querySelector<HTMLElement>(`.koe-session-actions[data-ref="${refKey(ref)}"]`) ?? document.createElement("div");
const items = (m: Mounted, ref: SessionRef): string[] => all(menu(m, ref), '[role="menuitem"]').map((item) => item.dataset.action ?? "");

/** The row's menu, when it offers any action (the rows have no «…» button). */
const menuOf = (m: Mounted, ref: SessionRef): HTMLElement | null => row(m, ref).querySelector(".koe-session-menu");

/** Opens the row's menu from the keyboard (Shift+F10): the rows have no «…» button, as on the Mac. */
async function openMenu(m: Mounted, ref: SessionRef): Promise<void> {
  const target = row(m, ref);
  target.focus();
  fireEvent.keyDown(target, { key: "F10", shiftKey: true });
  await m.settle();
}

async function choose(m: Mounted, ref: SessionRef, action: string): Promise<void> {
  if (all(menu(m, ref), '[role="menuitem"]').length === 0) await openMenu(m, ref);
  fireEvent.click(one(menu(m, ref), `[role="menuitem"][data-action="${action}"]`));
  await m.settle();
}

async function confirm(m: Mounted, answer: "confirm" | "cancel"): Promise<void> {
  fireEvent.click(one(document.body, `.koe-confirm ${answer === "confirm" ? ".koe-ui-dialog-primary" : ".koe-ui-dialog-cancel"}`));
  await m.settle();
}

const sessionIds = (m: Mounted, engine: "own" | "remote", method: RpcMethod<{ readonly sessionId: string }, unknown>): string[] =>
  m.engines[engine].host.callsOf(method.name).map((call) => call.paramsOf(method).sessionId);

async function emit(m: Mounted, engine: "own" | "remote", ...frames: Parameters<Mounted["engines"]["own"]["link"]["current"]["emit"]>[0][]): Promise<void> {
  act(() => {
    for (const frame of frames) m.engines[engine].link.current.emit(frame);
  });
  await m.settle();
}

/** The engine's view of web main, at `rev`, with `changes`. */
function web(rev: number, changes: Partial<Session> = {}): Session {
  return { ...KoeWireFixtures.session(S_WEB, { name: "web main", projectId: P_WEB, sortOrder: 2, rev }), ...changes };
}

describe("SessionActionsTest", () => {
  it("offers only what applies in each session's state", async () => {
    const m = await mount({ features: [sessionsFeature] });
    // Running and idle, with an answer not read yet.
    await openMenu(m, APP_MAIN);
    // The Mac's order (MacSessionContextMenu.swift): «Llévala tú, Koe», «Hecho», «Duplicar», «Cerrar», then «Limpiar contexto» and «Eliminar».
    expect(items(m, APP_MAIN)).toEqual(["koe-give", "dismiss", "duplicate", "close", "clear", "delete"]);
    expect(textsOf(menu(m, APP_MAIN), '[role="menuitem"]')).toEqual([
      es("koe_footprint_give"),
      es("session_dismiss"),
      es("duplicate_session"),
      es("close_session"),
      es("clear_context"),
      es("delete_session"),
    ]);
    const disabled = (ref: SessionRef) => all(menu(m, ref), '[role="menuitem"][aria-disabled="true"], [role="menuitem"][data-disabled]').map((item) => item.dataset.action);
    expect(disabled(APP_MAIN)).toEqual([]);
    // Stopped: start, never close; «Limpiar contexto» shown but disabled, as on the Mac.
    await openMenu(m, APP_TESTS);
    expect(items(m, APP_TESTS)).toEqual(["duplicate", "start", "clear", "delete"]);
    expect(disabled(APP_TESTS)).toEqual(["clear"]);
    // Working: no clearing while busy.
    await emit(m, "own", KoeWire.upsert(web(2, { activity: "working" })));
    await openMenu(m, WEB);
    expect(items(m, WEB)).toEqual(["koe-give", "duplicate", "close", "clear", "delete"]);
    expect(disabled(WEB)).toEqual(["clear"]);
  });

  it("each action calls its method on the session's own engine", async () => {
    const m = await mount({ features: [sessionsFeature] });
    await choose(m, APP_TESTS, "start");
    await choose(m, APP_MAIN, "clear");
    await choose(m, APP_MAIN, "dismiss");
    await choose(m, APP_MAIN, "close");
    await choose(m, REMOTE_API, "close");
    expect(sessionIds(m, "own", RpcMethods.SessionStart)).toEqual([S_APP_2]);
    expect(sessionIds(m, "own", RpcMethods.SessionClear)).toEqual([SHARED]);
    expect(sessionIds(m, "own", RpcMethods.SessionDismiss)).toEqual([SHARED]);
    // The same id on two engines: each close went to its own.
    expect(sessionIds(m, "own", RpcMethods.SessionClose)).toEqual([SHARED]);
    expect(sessionIds(m, "remote", RpcMethods.SessionClose)).toEqual([SHARED]);
    expect(sessionIds(m, "remote", RpcMethods.SessionStart)).toEqual([]);
    // Nothing was asked: none of these asks first while the agent is idle.
    expect(document.body.querySelector(".koe-confirm")).toBeNull();
  });

  it("delete asks first, with the session's name; cancel sends nothing", async () => {
    const m = await mount({ features: [sessionsFeature] });
    await choose(m, WEB, "delete");
    expect(textsOf(document.body, ".koe-confirm .koe-confirm-message")).toEqual([es("delete_session_confirm_named", "web main")]);
    await confirm(m, "cancel");
    expect(document.body.querySelector(".koe-confirm")).toBeNull();
    expect(sessionIds(m, "own", RpcMethods.SessionDelete)).toEqual([]);

    await choose(m, WEB, "delete");
    await confirm(m, "confirm");
    expect(sessionIds(m, "own", RpcMethods.SessionDelete)).toEqual([S_WEB]);
    // The row goes when the engine says so, not before.
    expect(m.container.querySelector(`.koe-session-row[data-ref="${refKey(WEB)}"]`)).not.toBeNull();
    await emit(m, "own", KoeWire.removed(S_WEB));
    expect(m.container.querySelector(`.koe-session-row[data-ref="${refKey(WEB)}"]`)).toBeNull();
  });

  it("the question is the shared Dialog: a destructive default button with the focus, Escape cancels, Enter does it, Tab stays inside", async () => {
    const m = await mount({ features: [sessionsFeature] });
    await choose(m, WEB, "delete");
    const question = one(document.body, ".koe-confirm");
    expect(question.classList.contains("koe-ui-dialog")).toBe(true);
    expect(question.getAttribute("role")).toBe("alertdialog");
    expect(question.getAttribute("aria-modal")).toBe("true");
    const primary = one(question, ".koe-ui-dialog-primary") as HTMLButtonElement;
    expect(primary.dataset["variant"]).toBe("destructive");
    // Cancel left of the default button.
    expect(textsOf(question, ".koe-ui-dialog-footer button")).toEqual([es("cancel"), es("delete")]);
    expect(document.activeElement).toBe(primary);
    fireEvent.keyDown(primary, { key: "Tab" });
    expect(document.activeElement).toBe(one(question, ".koe-ui-dialog-cancel"));

    act(() => void fireEvent.keyDown(document.activeElement!, { key: "Escape" }));
    await m.settle();
    expect(document.body.querySelector(".koe-confirm")).toBeNull();
    expect(sessionIds(m, "own", RpcMethods.SessionDelete)).toEqual([]);

    await choose(m, WEB, "delete");
    const again = one(document.body, ".koe-confirm");
    again.focus();
    await act(async () => void fireEvent.keyDown(again, { key: "Enter" }));
    await m.settle();
    expect(sessionIds(m, "own", RpcMethods.SessionDelete)).toEqual([S_WEB]);
  });

  it("the row's menu is the shared Menu: the Mac's symbols, delete apart in red, arrows and Escape", async () => {
    const m = await mount({ features: [sessionsFeature] });
    await openMenu(m, APP_MAIN);
    const list = menu(m, APP_MAIN);
    expect(list.getAttribute("role")).toBe("menu");
    expect(all(list, '[role="menuitem"]').map((item) => item.querySelector(".koe-ui-menu-icon [data-icon]")?.getAttribute("data-icon"))).toEqual([
      "pawprint",
      "checkmark.circle",
      "doc.on.doc",
      "xmark.circle",
      "arrow.counterclockwise",
      "trash",
    ]);
    expect(all(list, '[role="separator"]')).toHaveLength(1);
    expect(one(list, '[data-action="delete"]').hasAttribute("data-destructive")).toBe(true);
    // The focus goes to the first item; Down moves it.
    expect(document.activeElement?.getAttribute("data-action")).toBe("koe-give");
    fireEvent.keyDown(document.activeElement!, { key: "ArrowDown" });
    expect(document.activeElement?.getAttribute("data-action")).toBe("dismiss");
    // Escape closes it.
    act(() => void fireEvent.keyDown(document.activeElement!, { key: "Escape" }));
    await m.settle();
    expect(document.body.querySelector(`.koe-session-actions[data-ref="${refKey(APP_MAIN)}"]`)).toBeNull();
  });

  it("close asks while the agent works, and not while it is idle", async () => {
    const m = await mount({ features: [sessionsFeature] });
    await emit(m, "own", KoeWire.upsert(web(2, { activity: "working" })));
    await choose(m, WEB, "close");
    expect(textsOf(document.body, ".koe-confirm .koe-confirm-message")).toEqual([es("close_session_processing_confirm")]);
    expect(sessionIds(m, "own", RpcMethods.SessionClose)).toEqual([]);
    await confirm(m, "confirm");
    expect(sessionIds(m, "own", RpcMethods.SessionClose)).toEqual([S_WEB]);
  });

  it("a project's main session is not deleted from its row", async () => {
    const e = await twoEngines();
    e.own.host.projects = [{ ...KoeWireFixtures.project(P_APP, { name: "koecode app" }), mainSessionId: SHARED }, KoeWireFixtures.project(P_WEB, { name: "web" })];
    e.own.store.reload();
    const m = await mount({ features: [sessionsFeature], engines: e });
    await m.settle();
    await openMenu(m, APP_MAIN);
    expect(items(m, APP_MAIN)).toEqual(["koe-give", "dismiss", "duplicate", "close", "clear"]);
  });

  it("the row's context menu has the «…» menu's entries, drawn by the window with the app's menu piece, and choosing one runs it", async () => {
    const m = await mount({ features: [sessionsFeature] });
    const native = m.app.contextMenu as FakeContextMenu;
    fireEvent.contextMenu(row(m, APP_TESTS));
    await m.settle();
    expect(native.isDrawn()).toBe(true);
    expect(native.ids()).toEqual(["duplicate", "start", "-", "clear", "delete"]);
    expect(native.item("clear")?.enabled).toBe(false);
    expect(native.item("delete")?.destructive).toBe(true);
    // Delete still asks first, as from the «…» button.
    act(() => native.choose("delete"));
    await m.settle();
    expect(document.body.querySelector('[role="dialog"], [role="alertdialog"]')).not.toBeNull();
  });

  it("a refusal is said in the app's language and the list keeps what the engine has", async () => {
    const m = await mount({ features: [sessionsFeature] });
    const detail = textOf("session_action_failed", { error: "session is busy" }, "Could not complete the action: session is busy");
    m.engines.own.host.handlers.set(RpcMethods.SessionDelete.name, () => {
      throw new FakeRpcError("invalid_params", "session is busy", { detail });
    });
    await choose(m, WEB, "delete");
    await confirm(m, "confirm");
    expect(textsOf(m.container, ".koe-notice-text")).toEqual([engineText(detail, "es")]);
    expect(m.engines.own.store.state.value.sessions.has(S_WEB)).toBe(true);
    expect(m.container.querySelector(`.koe-session-row[data-ref="${refKey(WEB)}"]`)).not.toBeNull();

    // Without a reason, the app's own line; the session stays stopped until the engine says otherwise.
    m.engines.own.host.failing.set(RpcMethods.SessionStart.name, "internal");
    await choose(m, APP_TESTS, "start");
    expect(textsOf(m.container, ".koe-notice-text")).toEqual([engineText(detail, "es"), es("session_action_failed")]);
    expect(m.engines.own.store.state.value.sessions.get(S_APP_2)?.status).toBe("stopped");
    expect(row(m, APP_TESTS).dataset.status).toBe("stopped");
  });

  it("an engine that is not connected offers no actions on its rows", async () => {
    const m = await mount({ features: [sessionsFeature] });
    expect(menuOf(m, REMOTE_API)).not.toBeNull();
    await act(async () => m.engines.remote.link.drop());
    await m.settle();
    expect(menuOf(m, REMOTE_API)).toBeNull();
    expect(menuOf(m, WEB)).not.toBeNull();
  });

  it("the rules, as a table", () => {
    const stopped = KoeWireFixtures.session("s", { status: "stopped" });
    const working = KoeWireFixtures.session("s", { activity: "working" });
    const shell: Session = { ...KoeWireFixtures.session("s"), kind: "shell" };
    const all = () => true;
    expect(sessionActions(stopped, undefined, all)).toEqual(["duplicate", "start", "clear", "delete"]);
    expect(sessionActions(working, undefined, all)).toEqual(["koe-give", "duplicate", "close", "clear", "delete"]);
    expect(sessionActions(shell, undefined, all)).toEqual(["koe-give", "duplicate", "close", "delete"]);
    expect(sessionActions(stopped, undefined, (method) => method !== RpcMethods.SessionDelete.name)).toEqual(["duplicate", "start", "clear"]);
    expect(isEnabled("clear", stopped)).toBe(false);
    expect(isEnabled("clear", working)).toBe(false);
    expect(isEnabled("clear", KoeWireFixtures.session("s"))).toBe(true);
    // Koe is never duplicated.
    expect(sessionActions({ ...KoeWireFixtures.session("s"), isOrchestrator: true }, undefined, all)).not.toContain("duplicate");
    expect(applies("dismiss", { ...stopped, awaitingReplySince: 5 }, undefined)).toBe(true);
    expect(asksFirst("delete", stopped)).toBe(true);
    expect(asksFirst("close", working)).toBe(true);
    expect(asksFirst("close", { ...KoeWireFixtures.session("s"), activeSubagentIds: ["a"] })).toBe(true);
    expect(asksFirst("close", KoeWireFixtures.session("s"))).toBe(false);
    expect(asksFirst("start", stopped)).toBe(false);
  });
});
