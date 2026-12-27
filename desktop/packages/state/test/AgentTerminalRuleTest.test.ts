/*
 * The one rule of what a session's Agent tab shows (`EngineState.showsAgentTerminal`, `engine/docs/protocol.md`
 * «Terminals: open on one device»): the terminal of the sessions whose terminal is this device's, the chat of the
 * others; the user's Chat or Terminal shown at once until the engine says the same or the connection goes.
 */
import { FakeHost, KoeWire, type StoreRig, settle, storeRig } from "@koe/testing";
import { RpcMethods, type Session } from "@koecode/koewire";
import { describe, expect, it } from "vitest";
import { EngineState, sessionRef } from "../src/index";

const ME = "app:desktop_app";
const IPAD = "device:ipad";
const S2 = KoeWire.S2;

function session(id: string, openOn?: string, rev = 1): Session {
  return { ...KoeWire.session({ id, rev }), ...(openOn === undefined ? {} : { agentTerminalOpenOn: openOn }) };
}

/** A state of the engine as a list of sessions, seen by this device (`terminalDevice`). */
function state(terminalDevice: string, sessions: readonly Session[]): EngineState {
  return new EngineState("engine-1").withTerminalDevice(terminalDevice).withSessionList({ sessions: [...sessions] }, 1);
}

async function rig(): Promise<StoreRig> {
  const host = new FakeHost("engine-1");
  host.terminalDevice = ME;
  host.sessions = [session(KoeWire.S1, ME), session(S2)];
  return storeRig(host);
}

const shows = (r: StoreRig, id: string = KoeWire.S1): boolean => r.store.state.value.showsAgentTerminal(id, true);

/** The engine moves `id`'s agent terminal to `openOn` (undefined: nobody's). */
function moveTo(r: StoreRig, id: string, openOn: string | undefined): void {
  r.host.updateSession(id, (s) => ({ ...session(s.id, openOn), rev: s.rev }));
}

describe("AgentTerminalRuleTest", () => {
  it("the same state of the engine shows the same: the terminal where it is this device's, the chat elsewhere and nowhere", () => {
    const sessions = [session(KoeWire.S1, ME), session(S2, IPAD), session("0e3b9f6c-2222-4a2b-9c3d-5e6f7a8b9c0d")];
    for (const s of [state(ME, sessions), state(ME, [...sessions].reverse()), state(ME, sessions)]) {
      expect(s.showsAgentTerminal(KoeWire.S1, true)).toBe(true);
      expect(s.showsAgentTerminal(S2, true)).toBe(false);
      expect(s.showsAgentTerminal("0e3b9f6c-2222-4a2b-9c3d-5e6f7a8b9c0d", true)).toBe(false);
      // This device's own view only counts while the engine decides.
      expect(s.showsAgentTerminal(S2, false)).toBe(false);
    }
  });

  it("switching session and showing it again keeps what it shows; a reconnection too", async () => {
    const r = await rig();
    expect(shows(r)).toBe(true);
    expect(shows(r, S2)).toBe(false);
    r.link.drop();
    r.link.connect();
    await settle();
    expect(shows(r)).toBe(true);
    expect(shows(r, S2)).toBe(false);
  });

  it("another device's take shows the chat", async () => {
    const r = await rig();
    moveTo(r, KoeWire.S1, IPAD);
    await settle();
    expect(shows(r)).toBe(false);
  });

  it("Chat shows at once, sends terminal.release, and the engine's release settles it", async () => {
    const r = await rig();
    r.dispatcher.chooseAgentTerminal(sessionRef("engine-1", KoeWire.S1), false);
    expect(shows(r)).toBe(false);
    expect(r.store.state.value.agentTerminalChoice(KoeWire.S1)).toBe(false);
    await settle();
    expect(r.host.callsOf(RpcMethods.TerminalRelease).map((call) => call.paramsOf(RpcMethods.TerminalRelease))).toEqual([{ sessionId: KoeWire.S1, slot: "agent" }]);
    moveTo(r, KoeWire.S1, undefined);
    await settle();
    expect(r.store.state.value.agentTerminalChoice(KoeWire.S1)).toBeUndefined();
    expect(shows(r)).toBe(false);
    // Settled: another device taking it later and this one taking it back are the engine's word alone.
    moveTo(r, KoeWire.S1, ME);
    await settle();
    expect(shows(r)).toBe(true);
  });

  it("Terminal shows at once and waits for the engine; a connection that goes takes the unconfirmed choice with it", async () => {
    const r = await rig();
    r.dispatcher.chooseAgentTerminal(sessionRef("engine-1", S2), true);
    expect(shows(r, S2)).toBe(true);
    expect(r.store.state.value.agentTerminalChoice(S2)).toBe(true);
    // Terminal sends nothing by itself: the terminal view takes it with its subscription.
    expect(r.host.callsOf(RpcMethods.TerminalRelease)).toEqual([]);
    // Another device's word meanwhile does not undo what the user just chose.
    moveTo(r, S2, IPAD);
    await settle();
    expect(shows(r, S2)).toBe(true);
    r.link.drop();
    r.link.connect();
    await settle();
    expect(r.store.state.value.agentTerminalChoice(S2)).toBeUndefined();
    expect(shows(r, S2)).toBe(false);
  });

  it("a terminal that could not be opened lets the waiting Terminal go: the engine's word again", async () => {
    const r = await rig();
    r.dispatcher.chooseAgentTerminal(sessionRef("engine-1", S2), true);
    r.dispatcher.agentTerminalFailed(sessionRef("engine-1", S2));
    expect(shows(r, S2)).toBe(false);
  });

  it("session.open_view goes only while connected", async () => {
    const r = await rig();
    r.dispatcher.openView(sessionRef("engine-1", S2), "terminal");
    await settle();
    expect(r.host.callsOf(RpcMethods.SessionOpenView).map((call) => call.paramsOf(RpcMethods.SessionOpenView))).toEqual([{ sessionId: S2, view: "terminal" }]);
    r.link.drop();
    r.dispatcher.openView(sessionRef("engine-1", S2), "terminal");
    r.link.connect();
    await settle();
    expect(r.host.callsOf(RpcMethods.SessionOpenView)).toHaveLength(1);
  });

  it("a session just opened waits for the engine: the terminal once the session says it is here, the chat with any other answer or the user's own", () => {
    const opened = state(ME, [session(KoeWire.S1), session(S2, ME)]).withOpeningView(KoeWire.S1);
    expect(opened.isDecidingAgentView(KoeWire.S1)).toBe(true);
    expect(opened.showsAgentTerminal(KoeWire.S1, true), "what goes around the view is this device's own").toBe(true);
    expect(opened.reduce(KoeWire.upsert(session(KoeWire.S1, undefined, 2))).isDecidingAgentView(KoeWire.S1), "another change decides nothing").toBe(true);

    const here = opened.reduce(KoeWire.upsert(session(KoeWire.S1, ME, 2)));
    expect([here.isDecidingAgentView(KoeWire.S1), here.showsAgentTerminal(KoeWire.S1, true)]).toEqual([false, true]);
    const chat = opened.withoutOpeningView(KoeWire.S1);
    expect([chat.isDecidingAgentView(KoeWire.S1), chat.showsAgentTerminal(KoeWire.S1, true)]).toEqual([false, false]);
    const chosen = opened.withAgentTerminalChoice(KoeWire.S1, false);
    expect([chosen.isDecidingAgentView(KoeWire.S1), chosen.showsAgentTerminal(KoeWire.S1, true)]).toEqual([false, false]);
    expect(opened.disconnected().isDecidingAgentView(KoeWire.S1), "the call went with its connection").toBe(false);
    // Its terminal is already here: opening it keeps it, and waits for nothing.
    expect(opened.withOpeningView(S2).isDecidingAgentView(S2)).toBe(false);
  });
});
