/*
 * The tabs with a terminal: the Agent tab, on the agent's terminal while the session's terminal is this device's, and
 * the Shell tab. The whole window
 * with the sessions and the project features, over its two engine doubles with the fake engine's `terminal.*`
 * (which keeps where each terminal is open and answers `session.open_view` and `terminal.release`) and xterm.js's
 * headless parser in place of the screen.
 */
import { OWN_ENGINE_ID } from "@koe/koewire-client";
import { noticesOf, sessionsFeature } from "@koe/sessions";
import { type SessionRef, refKey, sessionRef } from "@koe/state";
import { Gate, KoeWire, THIS_DESKTOP_DEVICE, settle } from "@koe/testing";
import { createTexts } from "@koe/texts";
import { type AgentProvider, RpcMethods, type Session } from "@koecode/koewire";
import { act, cleanup, fireEvent } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { type Mounted, REMOTE, SHARED, S_APP_2, S_LOOSE, S_WEB, all, mount, one, sizedPanels, twoEngines } from "../../shell/test/support";
import { type TerminalSystem, projectFeature, setTerminalEnvironment, terminalsOf } from "../src/index";
import { type FakeTerminal, FakeTerminals, HeadlessEmulator, ManualTimers, OtherDevice, installTerminals } from "../src/testing/index";

const es = createTexts("es").t;

const OWN_MAIN = sessionRef(OWN_ENGINE_ID, SHARED);
const STOPPED = sessionRef(OWN_ENGINE_ID, S_APP_2);
const REMOTE_MAIN = sessionRef(REMOTE, SHARED);

/** jsdom has no ResizeObserver: none fires here, the views keep the size they were opened at. */
class QuietResizeObserver {
  observe(): void {}
  disconnect(): void {}
  unobserve(): void {}
}

beforeEach(() => {
  vi.stubGlobal("ResizeObserver", QuietResizeObserver);
});

afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
});

const system: TerminalSystem = {
  copy: async () => {},
  paste: async () => "",
  images: async () => [],
  open: async () => {},
};

interface Rig {
  readonly m: Mounted;
  readonly own: FakeTerminals;
  readonly remote: FakeTerminals;
  /** Every emulator the views created, oldest first. */
  readonly emulators: HeadlessEmulator[];
  settle(): Promise<void>;
  open(ref: SessionRef): Promise<void>;
  /** Clicks the tab `id` of the bar (it becomes the main panel's). */
  tab(id: string): Promise<void>;
  click(selector: string, within?: Element): Promise<void>;
}

/**
 * The window over two engines with terminals, started (its features' `start`, which tells the engine the sessions the
 * user brings on screen). `again` is the app started anew over the same engines, terminals and saved window.
 */
async function setUp(o: { features?: "sessions" | "both"; engines?: Awaited<ReturnType<typeof twoEngines>>; again?: Rig } = {}): Promise<Rig> {
  const engines = o.engines ?? o.again?.m.engines;
  const m = await mount({
    features: o.features === "sessions" ? [sessionsFeature] : [sessionsFeature, projectFeature],
    ...(engines === undefined ? {} : { engines }),
    ...(o.again === undefined ? {} : { files: o.again.m.files }),
  });
  started.push(m.app.start());
  const own = o.again?.own ?? installTerminals(m.engines.own.host, new FakeTerminals());
  const remote = o.again?.remote ?? installTerminals(m.engines.remote.host, new FakeTerminals());
  // Who this device is where terminals are open comes with a connection's `welcome`: connected again with it.
  for (const engine of [m.engines.own, m.engines.remote]) {
    act(() => engine.link.drop());
    act(() => void engine.link.connect());
  }
  const emulators: HeadlessEmulator[] = [];
  setTerminalEnvironment(m.app.client, {
    emulator: () => {
      const emulator = new HeadlessEmulator();
      emulators.push(emulator);
      return emulator;
    },
    system,
    keyboard: "pc",
    timers: new ManualTimers(),
  });
  // The stores and fakes run on promises; xterm.js parses on a timer of its own: until both are done. A few times: a
  // view that appears once a call is answered (the agent's terminal after `session.start`) subscribes in a later turn.
  const once = async () => {
    await settle();
    while (emulators.some((emulator) => emulator.writing > 0)) {
      await new Promise((resolve) => setTimeout(resolve, 0));
      await settle();
    }
  };
  // Each pass in its own `act`, which renders what the last one changed when it ends.
  const run = async () => {
    for (let i = 0; i < 3; i++) await act(once);
  };
  await run();
  return {
    m,
    own,
    remote,
    emulators,
    settle: run,
    async open(ref) {
      act(() => m.app.navigation.select(ref));
      await run();
    },
    async tab(id) {
      fireEvent.click(one(m.container, `.koe-session-rail [data-tab="${id}"]`));
      await run();
    },
    async click(selector, within = m.container) {
      fireEvent.click(one(within as HTMLElement, selector));
      await run();
    },
  };
}

const started: (() => void)[] = [];
afterEach(() => {
  for (const stop of started.splice(0)) stop();
});

const callsOf = (r: Rig, method: { name: string }, engine: "own" | "remote" = "own") => r.m.engines[engine].host.callsOf(method.name);
const subscribes = (r: Rig, engine: "own" | "remote" = "own") => callsOf(r, RpcMethods.TerminalSubscribe, engine).map((call) => call.paramsOf(RpcMethods.TerminalSubscribe));
const unsubscribes = (r: Rig, engine: "own" | "remote" = "own") => callsOf(r, RpcMethods.TerminalUnsubscribe, engine).map((call) => call.paramsOf(RpcMethods.TerminalUnsubscribe));
/** The shell's subscriptions only: the Agent tab subscribes its agent's terminal as soon as a session opens. */
const shellSubscribes = (r: Rig, engine: "own" | "remote" = "own") => subscribes(r, engine).filter((params) => params.slot === "shell");
const agentTab = (r: Rig): HTMLElement => one(r.m.container, ".koe-agent-tab");
/** The header's view button while it can act: it goes to the view not shown, what switches the agent's view. */
const OTHER_VIEW = '.koe-session-header-actions [data-action="toggle-view"]:not(:disabled)';
const toggle = (r: Rig): HTMLElement | null => r.m.container.querySelector(OTHER_VIEW);
const chatOnly = (r: Rig): HTMLElement | null => r.m.container.querySelector('.koe-session-header-actions [data-chat-only]');
const noticeTexts = (r: Rig): string[] => noticesOf(r.m.app.client).state.value.map((notice) => (notice.content.kind === "app" ? notice.content.text : ""));
const terminalOf = (r: Rig, slot: string): HTMLElement => one(r.m.container, `.koe-terminal[data-slot="${slot}"]`);
const lastLines = (r: Rig): string[] => r.emulators.at(-1)?.lines() ?? [];
const openViews = (r: Rig, engine: "own" | "remote" = "own") => callsOf(r, RpcMethods.SessionOpenView, engine).map((call) => call.paramsOf(RpcMethods.SessionOpenView));
const releases = (r: Rig, engine: "own" | "remote" = "own") => callsOf(r, RpcMethods.TerminalRelease, engine).map((call) => call.paramsOf(RpcMethods.TerminalRelease));
/** Where the engine says `id`'s agent terminal is open (`agent_terminal_open_on`), as the app holds it. */
const openOn = (r: Rig, id: string, engine: "own" | "remote" = "own") => r.m.app.client.state.value.engines.find((e) => e.engineId === (engine === "own" ? OWN_ENGINE_ID : REMOTE))?.state.sessions.get(id)?.agentTerminalOpenOn;
const methodsOf = (r: Rig): string[] => r.m.engines.own.host.calls.map((call) => call.method).filter((method) => method.startsWith("terminal.") || method === RpcMethods.SessionStart.name);

describe("TerminalTabsTest", () => {
  it("a session the user brings on screen sends session.open_view {terminal}: the engine makes its terminal this device's and it opens on it; Chat releases it", async () => {
    const r = await setUp();
    r.own.open(SHARED, "agent", "claude> hola");
    await r.open(OWN_MAIN);
    expect(openViews(r)).toEqual([{ sessionId: SHARED, view: "terminal" }]);
    expect(openOn(r, SHARED)).toBe(THIS_DESKTOP_DEVICE);
    expect(agentTab(r).dataset.shows).toBe("terminal");
    expect(r.m.container.querySelector(".koe-chat")).toBeNull();
    // Showing it takes nothing: the engine made it this device's, the view resumes it.
    expect(subscribes(r)).toEqual([{ sessionId: SHARED, slot: "agent", cols: 100, rows: 30, resume: true }]);
    expect(terminalOf(r, "agent").dataset.phase).toBe("live");
    expect(lastLines(r)).toEqual(["claude> hola"]);
    expect(toggle(r)?.getAttribute("title")).toBe(es("view_chat"));
    expect(toggle(r)?.querySelector("svg")).not.toBeNull();
    // Showing the agent's terminal of a running session starts nothing.
    expect(callsOf(r, RpcMethods.SessionStart)).toEqual([]);

    await r.click(OTHER_VIEW);
    expect(agentTab(r).dataset.shows).toBe("chat");
    expect(releases(r)).toEqual([{ sessionId: SHARED, slot: "agent" }]);
    expect(openOn(r, SHARED)).toBeUndefined();
    expect(unsubscribes(r)).toEqual([{ sessionId: SHARED, slot: "agent" }]);
    expect(terminalsOf(r.m.app.client).viewsOf(OWN_ENGINE_ID, { sessionId: SHARED, slot: "agent" })).toBe(0);
    expect(r.m.container.querySelector(".koe-chat")).not.toBeNull();
    expect(toggle(r)?.getAttribute("title")).toBe(es("view_terminal"));

    // Shown again: the engine keeps the Chat its user chose here, it stays on its chat.
    await r.open(sessionRef(OWN_ENGINE_ID, S_WEB));
    await r.open(OWN_MAIN);
    expect(openViews(r).map((params) => params.sessionId)).toEqual([SHARED, S_WEB, SHARED]);
    expect(agentTab(r).dataset.shows).toBe("chat");

    await r.click(OTHER_VIEW);
    expect(agentTab(r).dataset.shows).toBe("terminal");
    expect(subscribes(r).at(-1), "the Terminal button takes it").toMatchObject({ sessionId: SHARED, drive: true });
    expect(openOn(r, SHARED)).toBe(THIS_DESKTOP_DEVICE);
  });

  it("a session brought on screen shows neither its chat nor its terminal until the engine answers session.open_view", async () => {
    const r = await setUp();
    r.own.open(SHARED, "agent", "claude> hola");
    const gate = new Gate();
    r.m.engines.own.host.gates.set(RpcMethods.SessionOpenView.name, gate);
    await r.open(OWN_MAIN);
    expect(openViews(r)).toHaveLength(1);
    expect(r.m.container.querySelector(".koe-chat"), "the chat flashes before the terminal").toBeNull();
    expect(r.m.container.querySelector('.koe-terminal[data-slot="agent"]')).toBeNull();
    // The header's button is already that of this device's own view: the answer does not change it.
    expect(toggle(r)?.getAttribute("title")).toBe(es("view_chat"));

    gate.open();
    await r.settle();
    expect(agentTab(r).dataset.shows).toBe("terminal");
    expect(subscribes(r), "shown, not taken").toEqual([{ sessionId: SHARED, slot: "agent", cols: 100, rows: 30, resume: true }]);

    // One whose user chose its chat here: the chat, with the answer. And with the connection's end.
    await r.click(OTHER_VIEW);
    await r.open(sessionRef(OWN_ENGINE_ID, S_WEB));
    const again = new Gate();
    r.m.engines.own.host.gates.set(RpcMethods.SessionOpenView.name, again);
    await r.open(OWN_MAIN);
    expect(agentTab(r).dataset.shows).toBe("deciding");
    again.open();
    await r.settle();
    expect(agentTab(r).dataset.shows).toBe("chat");

    await r.open(sessionRef(OWN_ENGINE_ID, S_WEB));
    r.m.engines.own.host.gates.set(RpcMethods.SessionOpenView.name, new Gate());
    await r.open(OWN_MAIN);
    expect(agentTab(r).dataset.shows).toBe("deciding");
    act(() => r.m.engines.own.link.drop());
    await r.settle();
    expect(agentTab(r).dataset.shows).toBe("chat");
  });

  it("the terminal taken by another device sends the session to its chat, with no notice; a reconnection or another tab changes nothing, the session brought on screen again asks for it", async () => {
    const r = await setUp();
    const agent = r.own.open(SHARED, "agent", "claude> hola");
    r.own.open(SHARED, "shell", "$ ");
    await r.open(OWN_MAIN);
    expect(agentTab(r).dataset.shows).toBe("terminal");

    // The iPad takes it: the session goes to its chat, the terminal is let go, nothing is said.
    act(() => void agent.subscribeNow(new OtherDevice("ipad"), 132, 43, true));
    await r.settle();
    expect(openOn(r, SHARED)).toBe("device:ipad");
    expect(agentTab(r).dataset.shows).toBe("chat");
    expect(r.m.container.querySelector('[data-notice="open-elsewhere"]')).toBeNull();
    expect(noticeTexts(r)).toEqual([]);
    expect(toggle(r)?.getAttribute("title")).toBe(es("view_terminal"));
    expect(terminalsOf(r.m.app.client).viewsOf(OWN_ENGINE_ID, { sessionId: SHARED, slot: "agent" })).toBe(0);

    // Another tab and back, a reconnection: still its chat, nothing asked.
    await r.tab("shell");
    await r.tab("agent");
    act(() => r.m.engines.own.link.drop());
    act(() => void r.m.engines.own.link.connect());
    await r.settle();
    expect(agentTab(r).dataset.shows).toBe("chat");
    expect(openViews(r)).toHaveLength(1);
    expect(agent.snapshot().openOnClientId).toBe("ipad");

    // The user brings it on screen again: its view here is the terminal, so it asks for it, and the iPad loses it.
    await r.open(sessionRef(OWN_ENGINE_ID, S_WEB));
    await r.open(OWN_MAIN);
    expect(agentTab(r).dataset.shows).toBe("terminal");
    expect(agent.snapshot().openOnDevice).toBe(THIS_DESKTOP_DEVICE);
  });

  it("a terminal beside the agent outlives compact mode: shrinking the window and growing it back opens no terminal again, keeps its view and writes nothing (P10)", async () => {
    // The agent and the shell side by side need 280 + 1 + 240 = 521 px across.
    const size = sizedPanels(1001, 601);
    try {
      const r = await setUp();
      r.own.open(SHARED, "agent", "claude> hola");
      await r.open(OWN_MAIN);
      act(() => r.m.app.navigation.changePanels(OWN_MAIN, new Set(), { kind: "toggleBeside", tab: "shell" }));
      await r.settle();
      await r.m.stores.flush();
      const panels = () => all(r.m.container, ".koe-panel").map((panel) => [panel.dataset["tab"], panel.closest("[hidden]") === null]);
      expect(panels()).toEqual([["agent", true], ["shell", true]]);
      const shell = terminalOf(r, "shell");
      const opened = { shell: shellSubscribes(r).length, all: subscribes(r).length, emulators: r.emulators.length };
      expect(opened.shell).toBe(1);
      const saved = r.m.files.files.get("store/shell.json");

      size.resize(500, 601);
      await r.settle();
      // Only the focused panel, the shell, whole; the agent's stays mounted, hidden.
      expect(panels()).toEqual([["agent", false], ["shell", true]]);
      size.resize(1001, 601);
      await r.settle();
      expect(panels()).toEqual([["agent", true], ["shell", true]]);

      expect(terminalOf(r, "shell")).toBe(shell);
      expect({ shell: shellSubscribes(r).length, all: subscribes(r).length, emulators: r.emulators.length }).toEqual(opened);
      await r.m.stores.flush();
      expect(r.m.files.files.get("store/shell.json")).toBe(saved);
    } finally {
      size.restore();
    }
  });

  it("the agent and a terminal that change panels (the menu, a drop on another panel's edge) keep their views: no terminal is opened again and nothing new subscribes", async () => {
    const r = await setUp();
    r.own.open(SHARED, "agent", "claude> hola");
    await r.open(OWN_MAIN);
    act(() => r.m.app.navigation.changePanels(OWN_MAIN, new Set(), { kind: "toggleBeside", tab: "shell" }));
    await r.settle();
    const panels = () => all(r.m.container, ".koe-panel").map((panel) => panel.dataset["tab"]);
    expect(panels()).toEqual(["agent", "shell"]);
    const shell = terminalOf(r, "shell");
    const agent = agentTab(r);
    const opened = { all: subscribes(r).length, released: unsubscribes(r).length, emulators: r.emulators.length };
    // The two trade places, and back, by the menu's «Dividir…» from the agent's panel: each view is moved, not made again.
    const leafOf = (tab: string): number => Number(one(r.m.container, `.koe-panel[data-tab="${tab}"]`).dataset["leaf"]);
    const splitBesideAgent = (edge: "left" | "right") => {
      r.m.app.navigation.changePanels(OWN_MAIN, new Set(), { kind: "focus", leaf: leafOf("agent") });
      r.m.app.navigation.changePanels(OWN_MAIN, new Set(), { kind: "split", tab: "shell", edge });
    };
    act(() => splitBesideAgent("left"));
    await r.settle();
    expect(panels()).toEqual(["shell", "agent"]);
    act(() => splitBesideAgent("right"));
    await r.settle();
    expect(panels()).toEqual(["agent", "shell"]);
    // The agent dropped on the shell's bottom edge, then the shell on the agent's left edge (the gesture of a drop).
    act(() => r.m.app.navigation.changePanels(OWN_MAIN, new Set(), { kind: "drop", tab: "agent", target: { leaf: leafOf("shell"), zone: "bottom" } }));
    await r.settle();
    expect(panels()).toEqual(["shell", "agent"]);
    act(() => r.m.app.navigation.changePanels(OWN_MAIN, new Set(), { kind: "drop", tab: "shell", target: { leaf: leafOf("agent"), zone: "left" } }));
    await r.settle();
    expect(panels()).toEqual(["shell", "agent"]);
    expect(r.m.app.navigation.layout(OWN_MAIN)?.root).toMatchObject({ type: "split", axis: "horizontal" });
    expect(one(r.m.container, '.koe-panel[data-tab="shell"]').contains(shell)).toBe(true);
    expect(terminalOf(r, "shell")).toBe(shell);
    expect(agentTab(r)).toBe(agent);
    expect({ all: subscribes(r).length, released: unsubscribes(r).length, emulators: r.emulators.length }).toEqual(opened);
  });

  it("the app started again on its session sends nothing and shows what the engine says", async () => {
    const r = await setUp();
    r.own.open(SHARED, "agent", "claude> hola");
    r.remote.open(SHARED, "agent", "remota");
    await r.open(REMOTE_MAIN);
    await r.open(OWN_MAIN);
    await r.click(OTHER_VIEW);
    expect(agentTab(r).dataset.shows).toBe("chat");
    await r.settle();
    const views = openViews(r).length;
    cleanup();

    const again = await setUp({ again: r });
    await again.settle();
    expect(again.m.app.navigation.state.value.selected).toEqual(OWN_MAIN);
    expect(agentTab(again).dataset.shows).toBe("chat");
    expect(openViews(again)).toHaveLength(views);
    // The remote session is still this device's: it opens on its terminal, asking for nothing it does not have.
    await again.open(REMOTE_MAIN);
    expect(agentTab(again).dataset.shows).toBe("terminal");
  });

  it("only the selected terminal receives focus when returning to a split session", async () => {
    const r = await setUp();
    r.own.open(SHARED, "agent", "claude> hola");
    await r.open(OWN_MAIN);
    act(() => r.m.app.navigation.changePanels(OWN_MAIN, new Set(), { kind: "toggleBeside", tab: "shell" }));
    await r.settle();
    for (const selected of ["agent", "shell"]) {
      const leaf = Number(one(r.m.container, `.koe-panel[data-tab="${selected}"]`).dataset["leaf"]);
      act(() => r.m.app.navigation.changePanels(OWN_MAIN, new Set(), { kind: "focus", leaf }));
      await r.open(REMOTE_MAIN);
      await r.open(OWN_MAIN);
      await r.settle();
      for (const tab of ["agent", "shell"] as const) {
        const terminal = terminalOf(r, tab);
        expect(r.emulators.find((item) => terminal.contains(item.element))?.focused).toBe(tab === selected ? 1 : 0);
      }
    }
  });

  it("the terminal takes the keyboard focus when shown (a session opened, back from the chat, the Shell tab), the chat its field; not from a field being typed in", async () => {
    const r = await setUp();
    r.own.open(SHARED, "agent", "claude> hola");
    await r.open(OWN_MAIN);
    expect(r.emulators.at(-1)?.focused).toBe(1);

    await r.click(OTHER_VIEW);
    expect(document.activeElement?.classList.contains("koe-chat-input")).toBe(true);
    await r.click(OTHER_VIEW);
    expect(r.emulators.at(-1)?.focused).toBe(1);

    await r.tab("shell");
    expect(terminalOf(r, "shell")).toBeDefined();
    expect(r.emulators.at(-1)?.focused).toBe(1);

    // Typing in another field: the terminal shown next leaves it alone.
    const elsewhere = document.createElement("input");
    document.body.append(elsewhere);
    try {
      act(() => elsewhere.focus());
      await r.open(sessionRef(OWN_ENGINE_ID, S_WEB));
      expect(r.emulators.at(-1)?.focused).toBe(0);
      expect(document.activeElement).toBe(elsewhere);
    } finally {
      elsewhere.remove();
    }
  });

  it("each session shows what its engine says, not a window's choice: chat in one session is not chat in another, and a session switch changes neither", async () => {
    const r = await setUp();
    r.own.open(SHARED, "agent", "uno");
    r.remote.open(SHARED, "agent", "dos");
    await r.open(OWN_MAIN);
    await r.click(OTHER_VIEW);
    expect(agentTab(r).dataset.shows).toBe("chat");
    await r.open(REMOTE_MAIN);
    expect(agentTab(r).dataset.shows).toBe("terminal");
    expect(lastLines(r)).toEqual(["dos"]);
    await r.open(OWN_MAIN);
    expect(agentTab(r).dataset.shows).toBe("chat");
    await r.open(REMOTE_MAIN);
    expect(agentTab(r).dataset.shows).toBe("terminal");
    expect(subscribes(r, "remote").map((params) => params.drive)).toEqual([undefined, undefined]);
  });

  it("the Chat the engine has not confirmed shows at once and goes with its connection: the engine's word decides again", async () => {
    const r = await setUp();
    r.own.open(SHARED, "agent", "claude> hola");
    await r.open(OWN_MAIN);
    const gate = new Gate();
    r.m.engines.own.host.gates.set(RpcMethods.TerminalRelease.name, gate);
    await r.click(OTHER_VIEW);
    expect(agentTab(r).dataset.shows).toBe("chat");
    expect(openOn(r, SHARED)).toBe(THIS_DESKTOP_DEVICE);

    // The connection goes before the engine answers: the terminal is still this device's.
    act(() => r.m.engines.own.link.drop());
    act(() => void r.m.engines.own.link.connect());
    await r.settle();
    expect(agentTab(r).dataset.shows).toBe("terminal");
    gate.open();
  });

  it("a stopped session: shown on its terminal, it calls session.start first, then terminal.subscribe; on its chat nothing starts it", async () => {
    const r = await setUp();
    r.own.open(S_APP_2, "agent", "arrancada");
    await r.open(STOPPED);
    expect(agentTab(r).dataset.shows).toBe("terminal");
    expect(methodsOf(r)).toEqual([RpcMethods.SessionStart.name, RpcMethods.TerminalSubscribe.name]);
    expect(callsOf(r, RpcMethods.SessionStart)[0]?.paramsOf(RpcMethods.SessionStart)).toEqual({ sessionId: S_APP_2 });
    expect(lastLines(r)).toEqual(["arrancada"]);
    cleanup();

    const chat = await setUp();
    // Open on another device, and the engine does not give it here: this one shows its chat.
    chat.own.open(S_APP_2, "agent", "arrancada").placeOn("device:ipad");
    chat.m.engines.own.host.failing.set(RpcMethods.SessionOpenView.name, "internal");
    await chat.settle();
    await chat.open(STOPPED);
    expect(agentTab(chat).dataset.shows).toBe("chat");
    expect(callsOf(chat, RpcMethods.SessionStart)).toEqual([]);
  });

  it.each(["own", "remote"] as const)("a session that is starting (%s engine) shows its terminal, where its agent may be asking, and the same one goes on once it runs", async (engine) => {
    const r = await setUp();
    const ref = engine === "own" ? OWN_MAIN : REMOTE_MAIN;
    const host = r.m.engines[engine].host;
    const put = (changes: Pick<Session, "status" | "activity">) => act(() => host.updateSession(SHARED, (session) => ({ ...session, ...changes })));
    put({ status: "starting", activity: "waiting_folder_trust" });
    const agent = r[engine].open(SHARED, "agent", "Trust this folder?");
    await r.open(ref);
    expect(lastLines(r)).toEqual(["Trust this folder?"]);

    await r.click(OTHER_VIEW);
    expect(agentTab(r).dataset.shows).toBe("chat");
    await r.click(OTHER_VIEW);
    expect(lastLines(r)).toEqual(["Trust this folder?"]);

    r.emulators.at(-1)?.press("Enter");
    await r.settle();
    expect(agent.snapshot().typed).toBe("\r");
    const asked = subscribes(r, engine).length;
    put({ status: "running", activity: "idle" });
    await r.settle();
    expect(subscribes(r, engine)).toHaveLength(asked);
    expect(callsOf(r, RpcMethods.SessionStart, engine)).toEqual([]);
  });

  it("a session that cannot be started says the terminal could not be opened and subscribes nothing; Chat and Terminal try again", async () => {
    const r = await setUp();
    r.m.engines.own.host.failing.set(RpcMethods.SessionStart.name, "unavailable");
    await r.open(STOPPED);
    expect(agentTab(r).dataset.shows).toBe("terminal");
    expect(one(r.m.container, '.koe-terminal[data-phase="failed"]')).toBeDefined();
    expect(subscribes(r)).toEqual([]);
    expect(noticeTexts(r)).toEqual([es("terminal_failed")]);

    r.m.engines.own.host.failing.delete(RpcMethods.SessionStart.name);
    r.own.open(S_APP_2, "agent", "por fin");
    await r.click(OTHER_VIEW);
    expect(agentTab(r).dataset.shows).toBe("chat");
    await r.click(OTHER_VIEW);
    expect(agentTab(r).dataset.shows).toBe("terminal");
    expect(callsOf(r, RpcMethods.SessionStart)).toHaveLength(2);
    expect(subscribes(r)).toEqual([{ sessionId: S_APP_2, slot: "agent", cols: 100, rows: 30, drive: true }]);
    expect(lastLines(r)).toEqual(["por fin"]);
  });

  it("an agent without a terminal (unavailable, Codex) says so and shows its chat with no button and no retry; other sessions keep the terminal", async () => {
    const r = await setUp();
    r.m.engines.own.host.failing.set(RpcMethods.TerminalSubscribe.name, "unavailable");
    await r.open(OWN_MAIN);
    expect(agentTab(r).dataset.shows).toBe("chat");
    expect(noticeTexts(r)).toEqual([es("agent_terminal_unavailable")]);
    expect(toggle(r)).toBeNull();
    // Its agent turned out to have no terminal: «Solo chat» as for one that announces it.
    expect(chatOnly(r)?.title).toBe(es("chat_only_help"));
    await r.settle();
    await r.settle();
    expect(subscribes(r)).toHaveLength(1);

    r.remote.open(SHARED, "agent", "remota");
    await r.open(REMOTE_MAIN);
    expect(agentTab(r).dataset.shows).toBe("terminal");
    await r.open(OWN_MAIN);
    expect(agentTab(r).dataset.shows).toBe("chat");
    expect(subscribes(r)).toHaveLength(1);
  });

  it("terminal.closed (the agent stopped) says «El terminal del agente se cerró»; the session's terminal stays this device's", async () => {
    const r = await setUp();
    const agent = r.own.open(SHARED, "agent", "trabajando");
    await r.open(OWN_MAIN);
    expect(agentTab(r).dataset.shows).toBe("terminal");

    act(() => agent.end());
    await r.settle();
    expect(noticeTexts(r)).toEqual([es("agent_terminal_closed")]);
    // The notice is on screen, in the window's notices.
    expect(all(r.m.container, ".koe-notice-text").map((e) => e.textContent)).toContain(es("agent_terminal_closed"));
    expect(agentTab(r).dataset.shows).toBe("terminal");
    expect(terminalOf(r, "agent").dataset.phase).toBe("closed");
    expect(openOn(r, SHARED)).toBe(THIS_DESKTOP_DEVICE);
  });

  it("no button without a terminal to show: without the project feature, on a session that only runs a shell", async () => {
    const alone = await setUp({ features: "sessions" });
    await alone.open(OWN_MAIN);
    expect(toggle(alone)).toBeNull();
    expect(agentTab(alone).dataset.shows).toBe("chat");
    expect(alone.m.container.querySelector('.koe-session-rail [data-tab="shell"]')).toBeNull();
    cleanup();

    const engines = await twoEngines();
    engines.own.host.sessions = engines.own.host.sessions.map((session) => (session.id === S_LOOSE ? { ...session, kind: "shell" as const } : session));
    const r = await setUp({ engines });
    act(() => engines.own.link.drop());
    act(() => void engines.own.link.connect());
    await r.settle();
    await r.open(sessionRef(OWN_ENGINE_ID, S_LOOSE));
    expect(toggle(r)).toBeNull();
    expect(agentTab(r).dataset.shows).toBe("chat");
    await r.open(OWN_MAIN);
    expect(toggle(r)).not.toBeNull();
  });

  it("a session whose agent has no terminal (an ACP agent, an unknown provider) opens its chat with no button and subscribes no agent terminal", async () => {
    const engines = await twoEngines();
    engines.own.host.sessions = engines.own.host.sessions.map((session) =>
      session.id === S_LOOSE
        ? { ...session, provider: "acp" as const, agent: "fake-acp", providerCapabilities: ["resume" as const] }
        : session.id === S_APP_2
          ? { ...session, status: "running" as const, provider: "grok-native" as AgentProvider }
          : { ...session, provider: "claude_code" as const, providerCapabilities: ["pty_terminal" as const, "agent_terminal" as const, "resume" as const] },
    );
    const r = await setUp({ engines });
    act(() => engines.own.link.drop());
    act(() => void engines.own.link.connect());
    await r.settle();
    r.own.open(SHARED, "agent", "claude> hola");

    for (const id of [S_LOOSE, S_APP_2]) {
      await r.open(sessionRef(OWN_ENGINE_ID, id));
      expect(agentTab(r).dataset.shows).toBe("chat");
      expect(r.m.container.querySelector(".koe-chat")).not.toBeNull();
      expect(toggle(r)).toBeNull();
      expect(subscribes(r).filter((params) => params.sessionId === id)).toEqual([]);
      // Terminal disabled, saying what it means.
      expect(chatOnly(r)?.title).toBe(es("chat_only_help"));
    }
    // Claude Code, which announces it, keeps its terminal as before, without «Solo chat».
    await r.open(OWN_MAIN);
    expect(agentTab(r).dataset.shows).toBe("terminal");
    expect(toggle(r)).not.toBeNull();
    expect(chatOnly(r)).toBeNull();
  });

  it("a session the engine announces without a terminal while the window is on the terminal: its chat with «Solo chat», the terminal let go, the others unchanged", async () => {
    const engines = await twoEngines();
    engines.own.host.sessions = engines.own.host.sessions.map((session) =>
      session.id === SHARED ? { ...session, provider: "opencode" as const, providerCapabilities: ["pty_terminal" as const, "agent_terminal" as const, "resume" as const] } : session,
    );
    const r = await setUp({ engines });
    act(() => engines.own.link.drop());
    act(() => void engines.own.link.connect());
    await r.settle();
    r.own.open(SHARED, "agent", "opencode> hola");
    r.remote.open(SHARED, "agent", "remota");
    await r.open(OWN_MAIN);
    // OpenCode switches between chat and terminal, with no «Solo chat».
    expect(agentTab(r).dataset.shows).toBe("terminal");
    expect(toggle(r)).not.toBeNull();
    expect(chatOnly(r)).toBeNull();
    expect(subscribes(r).filter((params) => params.sessionId === SHARED)).toHaveLength(1);

    const session = engines.own.host.sessions.find((one) => one.id === SHARED);
    if (session === undefined) throw new Error("no session");
    act(() => engines.own.link.current.emit(KoeWire.upsert({ ...session, providerCapabilities: ["resume"], rev: session.rev + 1 })));
    await r.settle();
    expect(agentTab(r).dataset.shows).toBe("chat");
    expect(toggle(r)).toBeNull();
    expect(chatOnly(r)?.title).toBe(es("chat_only_help"));
    expect(unsubscribes(r).filter((params) => params.sessionId === SHARED)).toHaveLength(1);
    // No terminal asked for again while it stays without one.
    await r.settle();
    expect(subscribes(r).filter((params) => params.sessionId === SHARED)).toHaveLength(1);

    // The window is still on the terminal: the other engine's session shows its own.
    await r.open(REMOTE_MAIN);
    expect(agentTab(r).dataset.shows).toBe("terminal");
    expect(chatOnly(r)).toBeNull();
  });

  it("an ACP session that announces agent_terminal (Qwen Code in its own terminal) opens on it; the same agent over ACP is chat only", async () => {
    const engines = await twoEngines();
    engines.own.host.sessions = engines.own.host.sessions.map((session) =>
      session.id === SHARED
        ? { ...session, provider: "acp" as const, agent: "qwen", providerCapabilities: ["agent_terminal" as const, "pty_terminal" as const, "hooks" as const, "tool_deny" as const, "resume" as const] }
        : session.id === S_LOOSE
          ? { ...session, provider: "acp" as const, agent: "qwen", providerCapabilities: ["tool_deny" as const, "resume" as const] }
          : session,
    );
    const r = await setUp({ engines });
    act(() => engines.own.link.drop());
    act(() => void engines.own.link.connect());
    await r.settle();
    r.own.open(SHARED, "agent", "qwen> hola");
    await r.open(OWN_MAIN);
    expect(agentTab(r).dataset.shows).toBe("terminal");
    expect(toggle(r)?.getAttribute("title")).toBe(es("view_chat"));
    expect(chatOnly(r)).toBeNull();
    expect(subscribes(r).filter((params) => params.sessionId === SHARED)).toEqual([{ sessionId: SHARED, slot: "agent", cols: 100, rows: 30, resume: true }]);
    expect(lastLines(r)).toEqual(["qwen> hola"]);

    // The same agent without the mark (another system, an older CLI, the fallback at start): its chat alone.
    await r.open(sessionRef(OWN_ENGINE_ID, S_LOOSE));
    expect(agentTab(r).dataset.shows).toBe("chat");
    expect(toggle(r)).toBeNull();
    expect(chatOnly(r)?.title).toBe(es("chat_only_help"));
    expect(subscribes(r).filter((params) => params.sessionId === S_LOOSE)).toEqual([]);
  });

  it("the Shell tab subscribes to the session's shell; the island's «Cerrar terminal» asks first, sends terminal.close and closes its panel, the agent taking its place", async () => {
    const r = await setUp();
    r.own.open(SHARED, "shell", "$ ");
    await r.open(OWN_MAIN);
    const tab = one(r.m.container, '.koe-session-rail [data-tab="shell"]');
    expect(tab.getAttribute("aria-label")).toBe(es("session_tab_shell"));

    await r.tab("shell");
    expect(shellSubscribes(r)).toEqual([{ sessionId: SHARED, slot: "shell", cols: 100, rows: 30, resume: true }]);
    expect(lastLines(r)).toEqual(["$"]);
    // The close is the island's, in the header, never a bar of the terminal's own.
    expect(one(r.m.container, ".koe-panel").querySelector('[data-action="close-terminal"]')).toBeNull();
    const button = one(r.m.container, '.koe-session-header [data-island="capsule"] [data-action="close-terminal"]');
    expect(button.getAttribute("aria-label")).toBe(es("close_terminal"));

    // Asked first; cancelling keeps the shell.
    await r.click('[data-action="close-terminal"]');
    // The shared dialog, over the window.
    const dialog = one(document.body, '[role="alertdialog"]');
    expect(one(dialog, ".koe-ui-dialog-title").textContent).toBe(es("close_terminal"));
    expect(one(dialog, ".koe-project-confirm-message").textContent).toBe(es("close_terminal_confirm"));
    await r.click('[role="alertdialog"] [data-action="cancel"]', document.body);
    expect(document.body.querySelector('[role="alertdialog"]')).toBeNull();
    expect(callsOf(r, RpcMethods.TerminalClose)).toEqual([]);

    await r.click('[data-action="close-terminal"]');
    await r.click('[role="alertdialog"] [data-action="confirm"]', document.body);
    expect(callsOf(r, RpcMethods.TerminalClose).map((call) => call.paramsOf(RpcMethods.TerminalClose))).toEqual([{ sessionId: SHARED, slot: "shell" }]);
    expect(r.own.terminal(SHARED, "shell")?.ended).toBe(true);
    // It was the only panel: the agent takes its place.
    expect(all(r.m.container, ".koe-panel").map((panel) => panel.dataset["tab"])).toEqual(["agent"]);
    expect(r.m.container.querySelector('.koe-terminal[data-slot="shell"]')).toBeNull();

    // The shell again from the rail: subscribed again, and the engine starts one with an empty screen.
    await r.tab("shell");
    expect(shellSubscribes(r)).toHaveLength(2);
    const second = r.own.terminal(SHARED, "shell") as FakeTerminal;
    expect(second.ended).toBe(false);
    act(() => second.write("nueva$ "));
    await r.settle();
    expect(lastLines(r)).toEqual(["nueva$"]);
  });

  it("a cut preserves both terminal panels and cancels an unconfirmed close", async () => {
    const r = await setUp();
    r.own.open(SHARED, "shell", "$ ready");
    r.own.open(SHARED, "agent", "claude> hola");
    await r.open(OWN_MAIN);
    act(() => r.m.app.navigation.changePanels(OWN_MAIN, new Set(), { kind: "toggleBeside", tab: "shell" }));
    await r.settle();
    const screens = all(r.m.container, ".koe-terminal-screen");
    expect(screens).toHaveLength(2);
    await r.click('[data-action="close-terminal"]');
    act(() => r.m.engines.own.link.drop());
    await r.settle();
    expect(document.querySelector('[role="alertdialog"]')).toBeNull();
    expect(one(r.m.container, '[data-action="close-terminal"]').hasAttribute("disabled")).toBe(true);
    expect(screens.every(screen => screen.isConnected)).toBe(true);
    expect(lastLines(r)).toEqual(["$ ready"]);
    expect(callsOf(r, RpcMethods.TerminalClose)).toHaveLength(0);
    act(() => void r.m.engines.own.link.connect());
    await r.settle();
    expect(one(r.m.container, '[data-action="close-terminal"]').hasAttribute("disabled")).toBe(false);
  });

  it("with two panels, «Cerrar terminal» closes only the shell's panel, and the other one keeps its view", async () => {
    const r = await setUp();
    r.own.open(SHARED, "shell", "$ ");
    r.own.open(SHARED, "agent", "claude> hola");
    await r.open(OWN_MAIN);
    act(() => r.m.app.navigation.changePanels(OWN_MAIN, new Set(), { kind: "toggleBeside", tab: "shell" }));
    await r.settle();
    const panels = () => all(r.m.container, ".koe-panel").map((panel) => panel.dataset["tab"]);
    expect(panels()).toEqual(["agent", "shell"]);
    const agent = agentTab(r);
    await r.click('[data-action="close-terminal"]');
    await r.click('[role="alertdialog"] [data-action="confirm"]', document.body);
    expect(callsOf(r, RpcMethods.TerminalClose).map((call) => call.paramsOf(RpcMethods.TerminalClose))).toEqual([{ sessionId: SHARED, slot: "shell" }]);
    expect(panels()).toEqual(["agent"]);
    expect(agentTab(r)).toBe(agent);
  });

  it("a shell that exits by itself (terminal.closed) leaves the tab the same, with a new shell on offer", async () => {
    const r = await setUp();
    const shell = r.own.open(SHARED, "shell", "$ exit");
    await r.open(OWN_MAIN);
    await r.tab("shell");
    act(() => shell.end());
    await r.settle();
    expect(one(r.m.container, '[data-note="shell-closed"]').textContent).toBe(es("shell_closed"));
    expect(callsOf(r, RpcMethods.TerminalClose)).toEqual([]);

    await r.click('[data-action="open-shell"]');
    expect(shellSubscribes(r)).toHaveLength(2);
    expect(terminalOf(r, "shell").dataset.phase).toBe("live");
  });

  it("a terminal not on screen is unsubscribed, and painted again from the engine's buffer when it comes back", async () => {
    const r = await setUp();
    const shell = r.own.open(SHARED, "shell", "$ ");
    await r.open(OWN_MAIN);
    await r.tab("shell");
    act(() => shell.write("ls\r\nnota.txt\r\n$ "));
    await r.settle();

    // Another tab in the main panel: the shell is no longer on screen.
    await r.tab("agent");
    expect(unsubscribes(r)).toEqual([{ sessionId: SHARED, slot: "shell" }]);
    expect(shell.subscribers()).toEqual([]);
    act(() => shell.write("mientras\r\n$ "));

    await r.tab("shell");
    expect(shellSubscribes(r)).toHaveLength(2);
    expect(lastLines(r)).toEqual(["$ ls", "nota.txt", "$ mientras", "$"]);

    // Another session: the same.
    await r.open(STOPPED);
    expect(unsubscribes(r)).toHaveLength(2);
    expect(terminalsOf(r.m.app.client).viewsOf(OWN_ENGINE_ID, { sessionId: SHARED, slot: "shell" })).toBe(0);
  });

  it("the same session id on two engines: each shell is its engine's, and opening one touches nothing of the other", async () => {
    const r = await setUp();
    r.own.open(SHARED, "shell", "propia$ ");
    r.remote.open(SHARED, "shell", "remota$ ");
    await r.open(OWN_MAIN);
    await r.tab("shell");
    expect(shellSubscribes(r, "own")).toHaveLength(1);
    expect(shellSubscribes(r, "remote")).toEqual([]);
    expect(lastLines(r)).toEqual(["propia$"]);
    expect(terminalOf(r, "shell").dataset.engine).toBe(OWN_ENGINE_ID);

    await r.open(REMOTE_MAIN);
    await r.tab("shell");
    expect(shellSubscribes(r, "remote")).toEqual([{ sessionId: SHARED, slot: "shell", cols: 100, rows: 30, resume: true }]);
    expect(unsubscribes(r, "own")).toHaveLength(1);
    expect(unsubscribes(r, "remote")).toEqual([]);
    expect(lastLines(r)).toEqual(["remota$"]);
    expect(terminalOf(r, "shell").dataset.engine).toBe(REMOTE);
    expect(one(r.m.container, ".koe-terminal-tab").dataset.ref).toBe(refKey(REMOTE_MAIN));

    // Closing the remote one closes only that one.
    await r.click('[data-action="close-terminal"]');
    await r.click('[role="alertdialog"] [data-action="confirm"]', document.body);
    expect(callsOf(r, RpcMethods.TerminalClose, "remote")).toHaveLength(1);
    expect(callsOf(r, RpcMethods.TerminalClose, "own")).toEqual([]);
    expect(r.own.terminal(SHARED, "shell")?.ended).toBe(false);
  });
});

async function withTerminalAgents(): Promise<Rig> {
  const engines = await twoEngines();
  for (const e of [engines.own, engines.remote]) {
    e.host.sessions = e.host.sessions.map((session) => ({ ...session, provider: "claude_code" as const, providerCapabilities: ["pty_terminal" as const, "agent_terminal" as const, "resume" as const] }));
  }
  const r = await setUp({ engines });
  await r.settle();
  r.own.open(SHARED, "agent", "claude> hola");
  return r;
}

describe("session.open_view", () => {
  it("session.open_view sends the local preference on each session change, defaulting to terminal", async () => {
    const r = await withTerminalAgents();
    await r.open(OWN_MAIN);
    expect(openViews(r)).toEqual([{ sessionId: SHARED, view: "terminal" }]);
    // Another tab, a reconnection: not a session brought on screen.
    await r.tab("shell");
    await r.tab("agent");
    act(() => r.m.engines.own.link.drop());
    act(() => void r.m.engines.own.link.connect());
    await r.settle();
    expect(openViews(r)).toHaveLength(1);
    r.m.app.context.store("sessions").set("opening_view", "chat");
    await r.open(sessionRef(OWN_ENGINE_ID, S_WEB));
    await r.open(OWN_MAIN);
    expect(openViews(r)).toEqual([
      { sessionId: SHARED, view: "terminal" },
      { sessionId: S_WEB, view: "chat" },
      { sessionId: SHARED, view: "chat" },
    ]);
    // Without a connection when it happens, nothing goes, nor later.
    act(() => r.m.engines.own.link.drop());
    await r.open(sessionRef(OWN_ENGINE_ID, S_WEB));
    act(() => void r.m.engines.own.link.connect());
    await r.settle();
    expect(openViews(r)).toHaveLength(3);
  });
});
