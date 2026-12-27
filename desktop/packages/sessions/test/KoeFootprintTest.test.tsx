/*
 * Koe's footprint: the paw print on a session Koe looks after, in its sidebar row and its header, never on Koe
 * nor on one the user took; the fox on Koe's messages in the chat, live and in a history rebuilt after a restart;
 * «Llévala tú, Koe» / «La llevo yo» in the session's menu (row and header), sent to the engine, the paw print following
 * what the engine publishes; nothing offered for Koe, a stopped session or a
 * connection that cannot call the method; and the app never changing a footprint itself. Over the app's window with
 * the fake engine's Koe double.
 */
import { OWN_ENGINE_ID } from "@koe/koewire-client";
import { type SessionRef, refKey, sessionRef } from "@koe/state";
import { KoeWire, KoeWireFixtures, page } from "@koe/testing";
import { createTexts } from "@koe/texts";
import { type ChatItem, RpcMethods } from "@koecode/koewire";
import { act, cleanup, fireEvent } from "@testing-library/react";
import { afterEach, describe, expect, it } from "vitest";
import { type Mounted, S_APP_2, S_LOOSE, S_WEB, all, mount, one, twoEngines } from "../../shell/test/support";
import { sessionActions, sessionsFeature } from "../src/index";
import { koeSession } from "../src/testing";
import { OWN_KOE, addKoe, installKoe } from "./koeRig";

afterEach(cleanup);

const es = createTexts("es").t;

const WEB = sessionRef(OWN_ENGINE_ID, S_WEB);
const LOOSE = sessionRef(OWN_ENGINE_ID, S_LOOSE);
const STOPPED = sessionRef(OWN_ENGINE_ID, S_APP_2);
const KOE = sessionRef(OWN_ENGINE_ID, OWN_KOE);

async function rig() {
  const engines = await twoEngines();
  const m = await mount({ features: [sessionsFeature], engines });
  const koe = installKoe(m.engines.own);
  await addKoe(m, koe, koeSession(OWN_KOE));
  return { m, koe };
}

/** The row of `ref` in the sidebar: inside its project when it has one. */
function row(m: Mounted, ref: SessionRef): HTMLElement {
  const selector = `.koe-session-row[data-ref="${refKey(ref)}"]`;
  const projectId = m.app.client.state.value.engines.find((engine) => engine.engineId === ref.engineId)?.state.sessions.get(ref.sessionId)?.projectId;
  const open = m.app.navigation.state.value.openProject;
  const inside = open?.engineId === ref.engineId && open.projectId === projectId;
  if (m.container.querySelector(selector) === null || (projectId !== undefined && !inside)) {
    act(() => (projectId === undefined ? m.app.navigation.leaveProject() : m.app.navigation.enterProject(ref.engineId, projectId)));
  }
  return one(m.container, selector);
}

const rowFox = (m: Mounted, ref: SessionRef): Element | null => row(m, ref).querySelector('[data-field="koe-footprint"]');

async function select(m: Mounted, ref: SessionRef): Promise<void> {
  act(() => m.app.navigation.select(ref));
  await m.settle();
}

const header = (m: Mounted): HTMLElement => one(m.container, ".koe-session-header");
const headerFox = (m: Mounted): Element | null => header(m).querySelector('[data-field="koe-footprint"]');

const menu = (ref: SessionRef): HTMLElement | null => document.body.querySelector<HTMLElement>(`.koe-session-actions[data-ref="${refKey(ref)}"]`);
const menuActions = (ref: SessionRef): string[] => {
  const open = menu(ref);
  return open === null ? [] : all(open, '[role="menuitem"]').map((item) => item.dataset.action ?? "");
};

/** Opens the row's menu from the keyboard (Shift+F10); its actions, none when the row offers no menu. */
async function rowMenu(m: Mounted, ref: SessionRef): Promise<string[]> {
  const target = row(m, ref);
  target.focus();
  fireEvent.keyDown(target, { key: "F10", shiftKey: true });
  await m.settle();
  const actions = menuActions(ref);
  fireEvent.keyDown(document.activeElement ?? document.body, { key: "Escape" });
  await m.settle();
  return actions;
}

/** Opens the menu of the header's title, the session shown; its actions. */
async function headerMenu(m: Mounted, ref: SessionRef): Promise<string[]> {
  const button = header(m).querySelector<HTMLElement>('[data-action="session-title"]');
  if (button === null) return [];
  fireEvent.click(button);
  await m.settle();
  return menuActions(ref);
}

async function choose(m: Mounted, ref: SessionRef, action: string): Promise<void> {
  const open = menu(ref);
  if (open === null) throw new Error("no menu open");
  fireEvent.click(one(open, `[role="menuitem"][data-action="${action}"]`));
  await m.settle();
}

const footprintCalls = (m: Mounted) => m.engines.own.host.callsOf(RpcMethods.SessionSetKoeFootprint).map((call) => call.paramsOf(RpcMethods.SessionSetKoeFootprint));

describe("KoeFootprintTest", () => {
  it("the paw print on the row and the header of a session with Koe's footprint; never on Koe, one taken by the user or one without", async () => {
    const { m, koe } = await rig();
    act(() => {
      koe.setFootprint(S_WEB, "koe");
      koe.setFootprint(S_LOOSE, "taken_by_user");
    });
    await m.settle();

    expect(rowFox(m, WEB)).not.toBeNull();
    expect(rowFox(m, WEB)?.getAttribute("aria-label")).toBe(es("koe_footprint_mark"));
    expect(rowFox(m, WEB)?.getAttribute("title")).toBe(es("koe_footprint_mark"));
    // The mark is Koe's paw print, the same symbol as on the Mac.
    expect(rowFox(m, WEB)?.querySelector('[data-icon="pawprint.fill"]')).not.toBeNull();
    // In the right column over the dot, not after the name; a row without it keeps the empty place, so the dots line up.
    expect(row(m, WEB).querySelector('.koe-session-footprint-slot [data-field="koe-footprint"]')).not.toBeNull();
    expect(row(m, WEB).querySelector('.koe-ui-list-row-title [data-field="koe-footprint"]')).toBeNull();
    expect(row(m, LOOSE).querySelector(".koe-session-footprint-slot")?.childElementCount).toBe(0);
    expect(rowFox(m, LOOSE)).toBeNull();
    expect(rowFox(m, STOPPED)).toBeNull();

    await select(m, WEB);
    expect(headerFox(m)).not.toBeNull();
    await select(m, LOOSE);
    expect(headerFox(m)).toBeNull();

    // Koe wears its own fox, never the footprint, even if an engine sent one.
    act(() => koe.upsertSession(koeSession(OWN_KOE, { rev: 2, koeFootprint: "koe" })));
    await m.settle();
    await select(m, KOE);
    expect(headerFox(m)).toBeNull();
    expect(header(m).querySelector(".koe-session-title-fox")).not.toBeNull();

    // The engine takes the footprint away: the fox goes.
    act(() => koe.setFootprint(S_WEB, undefined));
    await m.settle();
    expect(rowFox(m, WEB)).toBeNull();
  });

  it("Koe's messages wear the fox in the chat, live and in the history rebuilt after a restart", async () => {
    const { m } = await rig();
    const koeMessage = (id: string, ts: number, text: string): ChatItem => ({
      ...KoeWire.item(id, 1, ts, "peer", { sessionId: S_WEB }),
      peer: { messageId: id, text, outgoing: false, peerKind: "koe" },
    });
    const fromSession: ChatItem = { ...KoeWire.item("p0", 1, 1_500, "peer", { sessionId: S_WEB }), peer: { messageId: "p0", text: "Hecho", outgoing: false, peerKind: "session", sessionName: "app main" } };
    // The history the engine rebuilt from the agent's transcript (with its marks of Koe's deliveries).
    m.engines.own.host.history = (sessionId) => (sessionId === S_WEB ? page([koeMessage("k1", 1_000, "Revisa el login"), fromSession]) : page([]));
    await select(m, WEB);

    const chat = one(m.container, `.koe-chat[data-ref="${refKey(WEB)}"]`);
    const entry = (id: string): HTMLElement => one(chat, `[data-entry="${id}"]`);
    expect(entry("k1").dataset.peerKind).toBe("koe");
    // Still, as on the Mac (`.still()`): a chat may show many.
    expect(one(entry("k1"), "svg.koe-chat-peer-fox").dataset.still).toBe("true");
    expect(one(entry("k1"), '[data-field="peer-name"]').textContent).toBe(es("peer_message_delegated_by_koe"));
    expect(entry("p0").querySelector(".koe-chat-peer-fox")).toBeNull();

    // Live: a message Koe sends now.
    act(() => m.engines.own.link.current.emit(KoeWire.chat(koeMessage("k2", 2_000, "Y los tests"))));
    await m.settle();
    expect(entry("k2").querySelector(".koe-chat-peer-fox")).not.toBeNull();
  });

  it("«Llévala tú, Koe» and «La llevo yo» from the row's menu and the title's ask the engine; the fox follows what it publishes", async () => {
    const { m } = await rig();

    expect(await rowMenu(m, WEB)).toContain("koe-give");
    expect(await rowMenu(m, WEB)).not.toContain("koe-take");
    row(m, WEB).focus();
    fireEvent.keyDown(row(m, WEB), { key: "F10", shiftKey: true });
    await m.settle();
    expect(one(menu(WEB) ?? document.body, '[data-action="koe-give"]').textContent).toContain(es("koe_footprint_give"));
    await choose(m, WEB, "koe-give");
    expect(footprintCalls(m)).toEqual([{ sessionId: S_WEB, koe: true }]);
    // The engine published it: the fox is on, and the menu now offers the other action.
    expect(rowFox(m, WEB)).not.toBeNull();
    expect(await rowMenu(m, WEB)).toEqual(expect.arrayContaining(["koe-take"]));
    expect(await rowMenu(m, WEB)).not.toContain("koe-give");

    // From the header: «La llevo yo».
    await select(m, WEB);
    expect(headerFox(m)).not.toBeNull();
    expect(await headerMenu(m, WEB)).toContain("koe-take");
    expect(one(menu(WEB) ?? document.body, '[data-action="koe-take"]').textContent).toContain(es("koe_footprint_take"));
    await choose(m, WEB, "koe-take");
    expect(footprintCalls(m).at(-1)).toEqual({ sessionId: S_WEB, koe: false });
    expect(headerFox(m)).toBeNull();
    expect(rowFox(m, WEB)).toBeNull();
    expect(m.engines.own.store.state.value.sessions.get(S_WEB)?.koeFootprint).toBe("taken_by_user");

    // A session the user took can be given back to Koe.
    expect(await headerMenu(m, WEB)).toContain("koe-give");
  });

  it("the fox waits for the engine: nothing changes while the call is on its way, nor when the engine refuses", async () => {
    const { m } = await rig();
    m.engines.own.host.failing.set(RpcMethods.SessionSetKoeFootprint.name, "invalid_params");
    row(m, WEB).focus();
    fireEvent.keyDown(row(m, WEB), { key: "F10", shiftKey: true });
    await m.settle();
    await choose(m, WEB, "koe-give");
    expect(footprintCalls(m)).toEqual([{ sessionId: S_WEB, koe: true }]);
    expect(rowFox(m, WEB)).toBeNull();
    expect(m.engines.own.store.state.value.sessions.get(S_WEB)?.koeFootprint).toBeUndefined();
  });

  it("nothing offered for Koe or a stopped session", async () => {
    const { m } = await rig();
    expect(await rowMenu(m, STOPPED)).not.toEqual(expect.arrayContaining(["koe-give"]));
    expect(await rowMenu(m, STOPPED)).not.toEqual(expect.arrayContaining(["koe-take"]));
    await select(m, KOE);
    const koeActions = await headerMenu(m, KOE);
    expect(koeActions).not.toContain("koe-give");
    expect(koeActions).not.toContain("koe-take");
    // Nor is it ever deleted: its engine always has it.
    expect(koeActions).toEqual(["close", "clear"]);
  });

  it("the rules: running, not Koe and the connection can call it", () => {
    const all = () => true;
    const running = KoeWireFixtures.session("s");
    const withFootprint = { ...running, koeFootprint: "koe" as const };
    expect(sessionActions(running, undefined, all)).toContain("koe-give");
    expect(sessionActions({ ...running, koeFootprint: "taken_by_user" }, undefined, all)).toContain("koe-give");
    expect(sessionActions(withFootprint, undefined, all)).toContain("koe-take");
    expect(sessionActions(withFootprint, undefined, all)).not.toContain("koe-give");
    // Stopped, Koe, a connection that cannot call it: neither.
    for (const actions of [
      sessionActions({ ...withFootprint, status: "stopped" }, undefined, all),
      sessionActions({ ...running, status: "stopped" }, undefined, all),
      sessionActions(koeSession("k", { koeFootprint: "koe" }), undefined, all),
      sessionActions(koeSession("k"), undefined, all),
      sessionActions(withFootprint, undefined, (method) => method !== RpcMethods.SessionSetKoeFootprint.name),
    ]) {
      expect(actions).not.toContain("koe-give");
      expect(actions).not.toContain("koe-take");
    }
  });

  it("writing to a session Koe looks after never changes its footprint from the app: the engine does, and the app shows it", async () => {
    const { m, koe } = await rig();
    act(() => koe.setFootprint(S_WEB, "koe"));
    await m.settle();
    await select(m, WEB);

    const field = one(one(m.container, `.koe-chat-bar[data-ref="${refKey(WEB)}"]`), ".koe-chat-input");
    fireEvent.change(field, { target: { value: "Lo sigo yo" } });
    fireEvent.keyDown(field, { key: "Enter" });
    await m.settle();
    expect(m.engines.own.host.callsOf(RpcMethods.SessionSend).length).toBeGreaterThan(0);
    expect(footprintCalls(m)).toEqual([]);
    // Until the engine says so, the fox stays.
    expect(headerFox(m)).not.toBeNull();

    act(() => koe.setFootprint(S_WEB, "taken_by_user"));
    await m.settle();
    expect(headerFox(m)).toBeNull();
    expect(rowFox(m, WEB)).toBeNull();
  });
});
