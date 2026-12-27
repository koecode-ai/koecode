/*
 * The Web tab and the engine's `webview.*` calls. The whole window with the sessions and the project features over its two
 * engine doubles, with the fake engine's `session.set_web_view` and the core's page webviews' double. The device
 * calls go through the app's own dispatcher, as a connection hands them.
 */
import { type DeviceAnswer, LOCALHOST_TUNNEL, OWN_ENGINE_ID, type ReadonlyState, type RpcFields, StateValue, type TunnelDemand, type TunnelLease } from "@koe/koewire-client";
import { DRAG_THRESHOLD, Dialog, type Feature, type OverlayBounds, registerOverlay } from "@koe/shell";
import { sessionsFeature } from "@koe/sessions";
import { type EnginePairings, type SessionRef, refKey, sessionRef } from "@koe/state";
import { type TextKey, TextsProvider, createTexts } from "@koe/texts";
import { type Capability, KoeValue, type RpcErrorCode } from "@koecode/koewire";
import { act, cleanup, fireEvent, render } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { type Mounted, REMOTE, SHARED, S_APP_2, all, mount, one, sizedPanels, twoEngines } from "../../shell/test/support";
import {
  WEBVIEW_ENGINE_WITHOUT_TUNNEL,
  WEBVIEW_INVALID_URL,
  WEBVIEW_MISSING_SESSION,
  WEBVIEW_NOT_OPEN,
  WEBVIEW_NOT_OPEN_OR_VISIBLE,
  WEBVIEW_NO_NEXT_PAGE,
  WEBVIEW_NO_PREVIOUS_PAGE,
  WEBVIEW_URL_OR_NAV_ACTION,
  createProjectFeature,
  pageIdOf,
  projectFeature,
  setPageWebViews,
  webPagesOf,
} from "../src/index";
import { FAKE_PNG, FakePageWebViews, type FakeSessionWebViews, installSessionWebViews } from "../src/testing/index";

const es = createTexts("es").t;

const OWN_MAIN = sessionRef(OWN_ENGINE_ID, SHARED);
const OWN_TESTS = sessionRef(OWN_ENGINE_ID, S_APP_2);
const REMOTE_MAIN = sessionRef(REMOTE, SHARED);

/**
 * The grace of a `web_view` the state lost, short here, but long enough that a loaded machine (the whole suite at
 * once) does not let it end between two settles of a test that does not wait for it.
 */
const GRACE_MS = 250;

/** Lets the grace of a lost `web_view` pass. */
async function graceEnds(r: Rig): Promise<void> {
  await act(() => new Promise((resolve) => setTimeout(resolve, GRACE_MS * 3)));
  await r.settle();
}

class QuietResizeObserver {
  observe(): void {}
  disconnect(): void {}
  unobserve(): void {}
}

const started: (() => void)[] = [];

beforeEach(() => {
  vi.stubGlobal("ResizeObserver", QuietResizeObserver);
});

afterEach(() => {
  for (const stop of started.splice(0)) stop();
  cleanup();
  vi.unstubAllGlobals();
});

interface Rig {
  readonly m: Mounted;
  readonly views: FakePageWebViews;
  readonly own: FakeSessionWebViews;
  readonly remote: FakeSessionWebViews;
  settle(): Promise<void>;
  open(ref: SessionRef): Promise<void>;
  click(selector: string): Promise<void>;
  /** A call of the engine `engineId` to this computer, after the engine cleared the session's page as it does. */
  call(method: string, params: Record<string, unknown>, engineId?: string): Promise<DeviceAnswer>;
  /** The wants of tunnels the pages took, by engine: how many are held now. */
  readonly tunnels: RecordedTunnels;
}

/** A demand of tunnels that counts the leases held per engine. */
class RecordedTunnels implements TunnelDemand {
  readonly held = new Map<string, number>();
  readonly wanted: string[] = [];

  want(engineId: string): TunnelLease {
    this.wanted.push(engineId);
    this.held.set(engineId, (this.held.get(engineId) ?? 0) + 1);
    let released = false;
    return {
      routed: () => Promise.resolve(),
      release: () => {
        if (released) return;
        released = true;
        this.held.set(engineId, (this.held.get(engineId) ?? 1) - 1);
      },
    };
  }
}

/**
 * The window with its two engines. Both announce the loopback tunnel unless `capabilities` says otherwise; `tunnel`
 * is whether this system's page webview carries a remote engine's loopback (the core's capability).
 */
async function setUp(o: { feature?: Feature; screenshot?: boolean; capabilities?: readonly Capability[]; tunnel?: boolean; pairings?: ReadonlyState<EnginePairings> } = {}): Promise<Rig> {
  const tunnels = new RecordedTunnels();
  const engines = await twoEngines({ capabilities: o.capabilities ?? [LOCALHOST_TUNNEL], tunnels, ...(o.pairings === undefined ? {} : { pairings: o.pairings }) });
  // Before the window: its tab bar makes the pages as it paints.
  const views = new FakePageWebViews({ screenshot: o.screenshot ?? true, tunnel: o.tunnel ?? true });
  setPageWebViews(engines.client, views, { removalGraceMs: GRACE_MS });
  const m = await mount({ features: [sessionsFeature, o.feature ?? projectFeature], engines });
  const own = installSessionWebViews(m.engines.own.host, m.engines.own.link);
  const remote = installSessionWebViews(m.engines.remote.host, m.engines.remote.link);
  started.push(m.app.start());
  const settle = async () => {
    for (let i = 0; i < 3; i++) await m.settle();
  };
  await settle();
  return {
    m,
    views,
    own,
    remote,
    tunnels,
    settle,
    async open(ref) {
      act(() => m.app.navigation.select(ref));
      await settle();
    },
    async click(selector) {
      fireEvent.click(one(m.container, selector));
      await settle();
    },
    async call(method, params, engineId = OWN_ENGINE_ID) {
      const sessionId = params["session_id"];
      if ((method === "webview.open" || method === "webview.navigate") && typeof sessionId === "string") {
        act(() => (engineId === OWN_ENGINE_ID ? own : remote).clearBeforeDeviceCall(sessionId));
      }
      const fields: RpcFields = new Map(Object.entries(params).map(([key, value]) => [key, KoeValue.of(value)]));
      let answer: DeviceAnswer | undefined;
      await act(async () => {
        answer = await m.app.composition.protocol.deviceRpc.answer(engineId, method, fields, new AbortController().signal);
      });
      await settle();
      if (answer === undefined) throw new Error("no answer");
      return answer;
    },
  };
}

function result(fields: Record<string, unknown>): DeviceAnswer {
  return { kind: "result", value: new Map(Object.entries(fields).map(([key, value]) => [key, KoeValue.of(value)])) };
}

function error(code: RpcErrorCode, message: string): DeviceAnswer {
  return { kind: "error", code, message };
}

const tabs = (r: Rig) => all(r.m.container, '.koe-session-rail [role="tab"]').map((tab) => tab.dataset["tab"]);
const webPanel = (r: Rig): HTMLElement | null => r.m.container.querySelector('.koe-panel[data-tab="web"]');
/** The tab of each panel, in reading order: the main one first. */
const panelTabs = (r: Rig): (string | undefined)[] => all(r.m.container, ".koe-panel").map((panel) => panel.dataset["tab"]);
const callsOf = (r: Rig, method: string) => r.views.calls.filter((call) => call.method === method);
const consoleOf = async (r: Rig, params: Record<string, unknown> = {}, ref: SessionRef = OWN_MAIN) =>
  r.call("webview.console_logs", { session_id: ref.sessionId, ...params }, ref.engineId);

describe("WebTabTest", () => {
  let r: Rig;
  beforeEach(async () => {
    r = await setUp();
  });

  // --- webview.open ---

  it("webview.open keeps the page, answers its URL, publishes it once as given and opens the Web tab in the chat's panel", async () => {
    await r.open(OWN_MAIN);
    expect(tabs(r)).not.toContain("web");

    const answer = await r.call("webview.open", { session_id: SHARED, url: "http://localhost:5173/app", title: "Mi app" });
    expect(answer).toEqual(result({ url: "http://localhost:5173/app" }));
    expect(r.own.published).toEqual([{ sessionId: SHARED, webView: { url: "http://localhost:5173/app", title: "Mi app" } }]);
    expect(r.own.webViewOf(SHARED)).toEqual({ url: "http://localhost:5173/app", title: "Mi app" });
    expect(tabs(r)).toContain("web");
    // Without a presentation, the agent's panel (the common rule, placeWebPage): the page takes the chat's place.
    expect(webPanel(r)?.dataset["panel"]).toBe("0");
    expect(panelTabs(r)).toEqual(["web"]);
    // The page webview goes over the panel, loading the page.
    expect(r.views.urlOf(pageIdOf(OWN_MAIN))).toBe("http://localhost:5173/app");
    expect(r.views.pages.get(pageIdOf(OWN_MAIN))?.visible).toBe(true);
    expect(one(webPanel(r)!, 'input[name="address"]').title).toBe("Mi app");
    expect((one(webPanel(r)!, 'input[name="address"]') as HTMLInputElement).value).toBe("http://localhost:5173/app");
  });

  it("presentation fullscreen opens the Web tab in the agent's panel; split beside it on the right", async () => {
    await r.open(OWN_MAIN);
    await r.call("webview.open", { session_id: SHARED, url: "https://example.com/", presentation: "fullscreen" });
    expect(webPanel(r)?.dataset["panel"]).toBe("0");
    expect(panelTabs(r)).toEqual(["web"]);
    expect(r.own.published.at(-1)).toEqual({ sessionId: SHARED, webView: { url: "https://example.com/", presentation: "fullscreen" } });

    await r.open(OWN_TESTS);
    await r.call("webview.open", { session_id: S_APP_2, url: "https://example.com/b", presentation: "split" });
    expect(webPanel(r)?.dataset["panel"]).toBe("1");
    expect(panelTabs(r)).toEqual(["agent", "web"]);
    // An unknown presentation is none.
    await r.call("webview.open", { session_id: S_APP_2, url: "https://example.com/c", presentation: "sheet" });
    expect(r.own.published.at(-1)).toEqual({ sessionId: S_APP_2, webView: { url: "https://example.com/c" } });
  });

  it("a page already in a panel stays there for none and split; fullscreen takes it to the agent's panel", async () => {
    await r.open(OWN_MAIN);
    await r.call("webview.open", { session_id: SHARED, url: "https://example.com/a", presentation: "split" });
    expect(panelTabs(r)).toEqual(["agent", "web"]);
    await r.call("webview.open", { session_id: SHARED, url: "https://example.com/b" });
    expect(panelTabs(r)).toEqual(["agent", "web"]);
    await r.call("webview.open", { session_id: SHARED, url: "https://example.com/c", presentation: "split" });
    expect(panelTabs(r)).toEqual(["agent", "web"]);
    await r.call("webview.open", { session_id: SHARED, url: "https://example.com/d", presentation: "fullscreen" });
    expect(panelTabs(r)).toEqual(["web"]);
    // The user splits the agent to the page's left, so the page is on the right: it stays there for none.
    act(() => r.m.app.navigation.changePanels(OWN_MAIN, new Set(), { kind: "split", tab: "agent", edge: "left" }));
    await r.settle();
    expect(panelTabs(r)).toEqual(["agent", "web"]);
    await r.call("webview.open", { session_id: SHARED, url: "https://example.com/e" });
    expect(panelTabs(r)).toEqual(["agent", "web"]);
  });

  it("a press inside the native page (the page's focus notice) gives its panel the focus, saved once, without moving the keyboard (criterion 2)", async () => {
    await r.open(OWN_MAIN);
    await r.call("webview.open", { session_id: SHARED, url: "https://example.com/a", presentation: "split" });
    expect(panelTabs(r)).toEqual(["agent", "web"]);
    const focusedTab = (): string | undefined => r.m.container.querySelector<HTMLElement>(".koe-panel[data-focused]")?.dataset["tab"];
    // The user goes into the agent's panel, then presses inside the page, which the window's own listeners never see.
    fireEvent.pointerDown(one(r.m.container, '.koe-panel[data-tab="agent"]'));
    await r.settle();
    expect(focusedTab()).toBe("agent");
    const field = document.createElement("input");
    document.body.appendChild(field);
    field.focus();
    const store = r.m.stores.store("shell");
    const writes: string[] = [];
    const set = store.set.bind(store);
    store.set = (key, value) => {
      writes.push(key);
      set(key, value);
    };
    act(() => r.views.emit(pageIdOf(OWN_MAIN), { kind: "focus" }));
    await r.settle();
    expect(focusedTab()).toBe("web");
    expect(one(r.m.container, '.koe-session-rail [data-tab="web"]').dataset["state"]).toBe("selected");
    expect(writes).toEqual(["layouts"]);
    // The keyboard stays where it was, and so does the selection.
    expect(document.activeElement).toBe(field);
    expect(r.m.app.navigation.state.value.selected).toEqual(OWN_MAIN);
    // Again: the focus is there already, nothing is written.
    act(() => r.views.emit(pageIdOf(OWN_MAIN), { kind: "focus" }));
    await r.settle();
    expect(writes).toEqual(["layouts"]);
    expect(panelTabs(r)).toEqual(["agent", "web"]);
    field.remove();
  });

  it("a session not on screen keeps its page and gets its tab, without changing the selection; it loads when shown", async () => {
    await r.open(OWN_MAIN);
    const answer = await r.call("webview.open", { session_id: S_APP_2, url: "http://localhost:3000/" });
    expect(answer).toEqual(result({ url: "http://localhost:3000/" }));
    expect(r.m.app.navigation.state.value.selected).toEqual(OWN_MAIN);
    expect(tabs(r)).not.toContain("web");
    expect(r.views.pages.size).toBe(0);
    expect(r.own.published).toEqual([{ sessionId: S_APP_2, webView: { url: "http://localhost:3000/" } }]);

    await r.open(OWN_TESTS);
    expect(tabs(r)).toContain("web");
    await r.click('.koe-session-rail [data-tab="web"]');
    expect(r.views.urlOf(pageIdOf(OWN_TESTS))).toBe("http://localhost:3000/");
  });

  it("a remote engine's page loads the agent's URL as it is, with its engine, for the page and the answer, and holds a want of tunnels while it lives; the same session id on two engines has two pages", async () => {
    await r.open(REMOTE_MAIN);
    const url = "http://localhost:8080/x?y=1#top";
    expect(await r.call("webview.open", { session_id: SHARED, url }, REMOTE)).toEqual(result({ url }));
    expect(r.remote.published).toEqual([{ sessionId: SHARED, webView: { url } }]);
    expect(r.own.published).toEqual([]);
    const id = pageIdOf(REMOTE_MAIN);
    expect(r.views.urlOf(id)).toBe(url);
    // Made with its engine: the core gives it the proxy of that engine's tunnel.
    expect(callsOf(r, "create").map((call) => [call.id, call.args[0], call.args[2]])).toEqual([[id, url, REMOTE]]);
    expect(r.views.pages.get(id)?.remoteEngine).toBe(REMOTE);
    expect(r.tunnels.wanted).toEqual([REMOTE]);
    expect(r.tunnels.held.get(REMOTE)).toBe(1);
    expect((one(webPanel(r)!, 'input[name="address"]') as HTMLInputElement).value).toBe(url);
    expect(one(webPanel(r)!, 'input[name="address"]').title).toBe("localhost:8080");
    expect(webPagesOf(r.m.app.context).page(OWN_MAIN)).toBeUndefined();
    expect(pageIdOf(REMOTE_MAIN)).not.toBe(pageIdOf(OWN_MAIN));

    // A redirect of the page to another loopback address is followed as it is: nothing is loaded again.
    act(() => r.views.emit(id, { kind: "page_load", phase: "started", url: "http://127.0.0.1:9000/login" }));
    await r.settle();
    expect(callsOf(r, "navigate")).toEqual([]);
    expect((one(webPanel(r)!, 'input[name="address"]') as HTMLInputElement).value).toBe("http://127.0.0.1:9000/login");
    // A new window loads here, as it is.
    act(() => r.views.emit(id, { kind: "new_window", url: "http://localhost:9000/callback?code=1" }));
    await r.settle();
    expect(r.views.urlOf(id)).toBe("http://localhost:9000/callback?code=1");
    expect(r.remote.published).toHaveLength(1);
    // A navigation of the agent: the same page webview, the same want.
    expect(await r.call("webview.navigate", { session_id: SHARED, url: "http://[::1]:5173/" }, REMOTE)).toEqual(result({ url: "http://[::1]:5173/" }));
    expect(r.views.urlOf(id)).toBe("http://[::1]:5173/");
    expect(callsOf(r, "create")).toHaveLength(1);
    expect(r.tunnels.wanted).toEqual([REMOTE]);

    // The page closes: its want of tunnels goes.
    await r.click('[data-action="web-close"]');
    expect(r.views.pages.has(id)).toBe(false);
    expect(r.tunnels.held.get(REMOTE)).toBe(0);
  });

  it("a hidden engine's pages close and keep their storage; unpaired, it is removed", async () => {
    const pairings = new StateValue<EnginePairings>(new Map([[REMOTE, "pin"]]));
    cleanup();
    r = await setUp({ pairings });
    await r.open(REMOTE_MAIN);
    await r.call("webview.open", { session_id: SHARED, url: "http://localhost:8080/" }, REMOTE);
    act(() => r.m.engines.entries.set(r.m.engines.entries.value.filter((entry) => entry.engineId !== REMOTE)));
    await r.settle();
    expect(r.views.pages.has(pageIdOf(REMOTE_MAIN))).toBe(false);
    expect(callsOf(r, "forgetEngine")).toEqual([]);
    act(() => pairings.set(new Map()));
    await r.settle();
    expect(callsOf(r, "forgetEngine").map((call) => call.args)).toEqual([[REMOTE]]);
  });

  it("the own engine's page is made as always: no engine, no tunnel", async () => {
    await r.open(OWN_MAIN);
    await r.call("webview.open", { session_id: SHARED, url: "http://localhost:5173/" });
    expect(callsOf(r, "create").map((call) => call.args)).toEqual([["http://localhost:5173/", expect.anything()]]);
    expect(r.views.pages.get(pageIdOf(OWN_MAIN))?.remoteEngine).toBeUndefined();
    expect(r.tunnels.wanted).toEqual([]);
  });

  it("webview.open refuses what is not a web page, or a call without its session, with the iPhone's texts and nothing published", async () => {
    await r.open(OWN_MAIN);
    for (const url of ["javascript:alert(1)", "file:///etc/passwd", "ftp://example.com/", "http://", ""]) {
      expect(await r.call("webview.open", { session_id: SHARED, url })).toEqual(error("invalid_params", WEBVIEW_INVALID_URL));
    }
    expect(await r.call("webview.open", { url: "https://example.com/" })).toEqual(error("invalid_params", WEBVIEW_MISSING_SESSION));
    expect(await r.call("webview.open", { session_id: "not-a-uuid", url: "https://example.com/" })).toEqual(error("invalid_params", WEBVIEW_MISSING_SESSION));
    expect(r.own.published).toEqual([]);
    expect(tabs(r)).not.toContain("web");
  });

  // --- webview.navigate ---

  it("webview.navigate with a URL loads it in the page and publishes it again with the title and presentation of before; without a page it opens one", async () => {
    await r.open(OWN_MAIN);
    expect(await r.call("webview.navigate", { session_id: SHARED, url: "https://example.com/first" })).toEqual(result({ url: "https://example.com/first" }));
    expect(tabs(r)).toContain("web");
    expect(r.views.urlOf(pageIdOf(OWN_MAIN))).toBe("https://example.com/first");
    expect(r.own.published).toEqual([{ sessionId: SHARED, webView: { url: "https://example.com/first" } }]);

    await r.call("webview.open", { session_id: SHARED, url: "https://example.com/a", title: "A", presentation: "split" });
    const navigated = await r.call("webview.navigate", { session_id: SHARED, url: "https://example.com/b" });
    expect(navigated).toEqual(result({ url: "https://example.com/b" }));
    expect(r.views.urlOf(pageIdOf(OWN_MAIN))).toBe("https://example.com/b");
    expect(callsOf(r, "create")).toHaveLength(1);
    expect(r.own.published.slice(1)).toEqual([
      { sessionId: SHARED, webView: { url: "https://example.com/a", title: "A", presentation: "split" } },
      { sessionId: SHARED, webView: { url: "https://example.com/b", title: "A", presentation: "split" } },
    ]);
    expect(await r.call("webview.navigate", { session_id: SHARED, url: "javascript:void(0)" })).toEqual(error("invalid_params", "invalid url: javascript:void(0)"));
    expect(r.own.published).toHaveLength(3);
  });

  it("webview.navigate back, forward and reload move the page webview and publish the page again; without one unavailable, without history conflict", async () => {
    await r.open(OWN_MAIN);
    expect(await r.call("webview.navigate", { session_id: SHARED, nav_action: "back" })).toEqual(error("unavailable", WEBVIEW_NOT_OPEN));
    expect(await r.call("webview.navigate", { session_id: SHARED })).toEqual(error("invalid_params", WEBVIEW_URL_OR_NAV_ACTION));
    expect(await r.call("webview.navigate", { session_id: SHARED, nav_action: "sideways" })).toEqual(error("invalid_params", "unknown nav_action: sideways"));

    await r.call("webview.open", { session_id: SHARED, url: "https://example.com/1", title: "Uno" });
    await r.call("webview.navigate", { session_id: SHARED, url: "https://example.com/2" });
    const id = pageIdOf(OWN_MAIN);
    expect(await r.call("webview.navigate", { session_id: SHARED, nav_action: "forward" })).toEqual(error("conflict", WEBVIEW_NO_NEXT_PAGE));
    const before = r.own.published.length;
    expect(await r.call("webview.navigate", { session_id: SHARED, nav_action: "back" })).toEqual(result({ nav_action: "back" }));
    expect(r.views.urlOf(id)).toBe("https://example.com/1");
    expect(r.own.published.slice(before)).toEqual([{ sessionId: SHARED, webView: { url: "https://example.com/2", title: "Uno" } }]);
    expect(await r.call("webview.navigate", { session_id: SHARED, nav_action: "back" })).toEqual(error("conflict", WEBVIEW_NO_PREVIOUS_PAGE));
    expect(await r.call("webview.navigate", { session_id: SHARED, nav_action: "forward" })).toEqual(result({ nav_action: "forward" }));
    expect(await r.call("webview.navigate", { session_id: SHARED, nav_action: "reload" })).toEqual(result({ nav_action: "reload" }));
    expect(callsOf(r, "history").map((call) => call.args[0])).toEqual(["forward", "back", "back", "forward", "reload"]);
  });

  // --- webview.console_logs ---

  it("webview.console_logs answers what the page wrote from the start of each document, filtered as Android's WebConsole; a failed load is an error in it", async () => {
    await r.open(OWN_MAIN);
    expect(await consoleOf(r)).toEqual(error("unavailable", WEBVIEW_NOT_OPEN_OR_VISIBLE));
    await r.call("webview.open", { session_id: SHARED, url: "https://example.com/" });
    const id = pageIdOf(OWN_MAIN);
    act(() =>
      r.views.emit(id, {
        kind: "console",
        entries: [
          { level: "info", message: "parsing head", timestamp: 1_000 },
          { level: "log", message: "loaded 3 items", timestamp: 1_001 },
          { level: "warn", message: '{"slow":true}', timestamp: 1_002 },
        ],
      }),
    );
    const entries = (answer: DeviceAnswer) => {
      const logs = answer.kind === "result" ? answer.value.get("logs") : undefined;
      if (logs?.kind !== "arr") return [];
      return logs.value.map((entry) => {
        const fields = entry.kind === "obj" ? entry.value : new Map();
        const field = (key: string) => fields.get(key)?.value as unknown;
        return { level: field("level"), message: field("message"), timestamp: Number(field("timestamp")) };
      });
    };
    expect(entries(await consoleOf(r)).map((e) => e.message)).toEqual(["parsing head", "loaded 3 items", '{"slow":true}']);
    expect(entries(await consoleOf(r))[0]).toEqual({ level: "info", message: "parsing head", timestamp: 1_000 });
    expect(entries(await consoleOf(r, { level: "warn" })).map((e) => e.message)).toEqual(['{"slow":true}']);
    expect(entries(await consoleOf(r, { pattern: "\\d+ items" })).map((e) => e.message)).toEqual(["loaded 3 items"]);
    expect(entries(await consoleOf(r, { limit: 1 })).map((e) => e.message)).toEqual(['{"slow":true}']);
    expect(entries(await consoleOf(r, { clear: true }))).toHaveLength(3);
    expect(entries(await consoleOf(r))).toEqual([]);

    act(() => r.views.emit(id, { kind: "load_failed", url: "https://example.com/", message: "Could not connect", domain: "NSURLErrorDomain", code: -1004 }));
    await r.settle();
    expect(entries(await consoleOf(r))).toEqual([expect.objectContaining({ level: "error", message: "Navigation failed: Could not connect [NSURLErrorDomain -1004]" })]);
  });

  // --- the tab ---

  it("the tab's bar: back, forward and reload move the page webview; the title is the engine's, else the page's, else the host; a failed load says so over the hidden page", async () => {
    await r.open(OWN_MAIN);
    await r.call("webview.open", { session_id: SHARED, url: "https://example.com/a" });
    const id = pageIdOf(OWN_MAIN);
    expect(one(webPanel(r)!, 'input[name="address"]').title).toBe("example.com");
    act(() => r.views.load(id, "Página A"));
    await r.settle();
    expect(one(webPanel(r)!, 'input[name="address"]').title).toBe("Página A");

    await r.click('[data-action="web-reload"]');
    await r.click('[data-action="web-back"]');
    await r.click('[data-action="web-forward"]');
    expect(callsOf(r, "history").map((call) => call.args[0])).toEqual(["reload", "back", "forward"]);
    // Moving by the bar publishes nothing: only the agent's moves do.
    expect(r.own.published).toHaveLength(1);

    act(() => r.views.emit(id, { kind: "load_failed", url: "https://example.com/a", message: "Server not found", domain: "WebKitNetworkError", code: 0 }));
    await r.settle();
    expect(one(webPanel(r)!, ".koe-web-error .koe-ui-empty-state-headline").textContent).toBe(es("webview_load_failed"));
    expect(one(webPanel(r)!, ".koe-web-error-detail").textContent).toBe("Server not found");
    expect(r.views.pages.get(id)?.visible).toBe(false);
    // Loading again shows the page.
    act(() => r.views.emit(id, { kind: "page_load", phase: "started", url: "https://example.com/a" }));
    await r.settle();
    expect(webPanel(r)!.querySelector(".koe-web-error")).toBeNull();
    expect(r.views.pages.get(id)?.visible).toBe(true);
  });

  it("an address typed in the field loads and is published once as typed; another scheme shows a localized error and sends nothing", async () => {
    await r.open(OWN_MAIN);
    await r.call("webview.open", { session_id: SHARED, url: "https://example.com/a", title: "A", presentation: "split" });
    const field = () => one(webPanel(r)!, 'input[name="address"]') as HTMLInputElement;

    fireEvent.change(field(), { target: { value: "ftp://example.com/file" } });
    fireEvent.submit(one(webPanel(r)!, ".koe-web-address"));
    await r.settle();
    expect(one(webPanel(r)!, ".koe-web-address-error").textContent).toBe(es("web_invalid_address"));
    expect(one(webPanel(r)!, '.koe-web-address-error[role="alert"]').dataset["tone"], "an error notice").toBe("error");
    expect(field().getAttribute("aria-invalid"), "the field in the error tone").toBe("true");
    expect(r.own.published).toHaveLength(1);

    fireEvent.change(field(), { target: { value: "  http://localhost:4000/docs  " } });
    fireEvent.submit(one(webPanel(r)!, ".koe-web-address"));
    await r.settle();
    expect(webPanel(r)!.querySelector(".koe-web-address-error")).toBeNull();
    expect(r.views.urlOf(pageIdOf(OWN_MAIN))).toBe("http://localhost:4000/docs");
    expect(r.own.published.slice(1)).toEqual([{ sessionId: SHARED, webView: { url: "http://localhost:4000/docs", presentation: "split" } }]);
  });

  it("closing the page publishes none once, closes the page webview, the tab goes and the session goes back to Agent", async () => {
    await r.open(OWN_MAIN);
    await r.call("webview.open", { session_id: SHARED, url: "https://example.com/", presentation: "fullscreen" });
    expect(webPanel(r)?.dataset["panel"]).toBe("0");
    await r.click('[data-action="web-close"]');
    expect(r.own.published.slice(1)).toEqual([{ sessionId: SHARED, webView: undefined }]);
    expect(r.own.webViewOf(SHARED)).toBeUndefined();
    expect(tabs(r)).not.toContain("web");
    expect(r.views.pages.has(pageIdOf(OWN_MAIN))).toBe(false);
    expect(one(r.m.container, '.koe-panel[data-panel="0"]').dataset["tab"]).toBe("agent");
    expect(panelTabs(r)).toEqual(["agent"]);
  });

  it("closing a page beside the agent leaves the agent alone, with no empty panel", async () => {
    await r.open(OWN_MAIN);
    await r.call("webview.open", { session_id: SHARED, url: "https://example.com/", presentation: "split" });
    expect(panelTabs(r)).toEqual(["agent", "web"]);
    await r.click('[data-action="web-close"]');
    expect(panelTabs(r)).toEqual(["agent"]);
    expect(r.m.container.querySelector('.koe-session [role="separator"]')).toBeNull();
  });

  it("a closed page leaves the session's panels: the next one without a presentation opens in the agent's panel, with split beside it", async () => {
    await r.open(OWN_MAIN);
    await r.call("webview.open", { session_id: SHARED, url: "https://example.com/a", presentation: "split" });
    expect(panelTabs(r)).toEqual(["agent", "web"]);
    await r.click('[data-action="web-close"]');
    expect(panelTabs(r)).toEqual(["agent"]);
    await r.call("webview.open", { session_id: SHARED, url: "https://example.com/b" });
    expect(panelTabs(r)).toEqual(["web"]);

    await r.click('[data-action="web-close"]');
    expect(panelTabs(r)).toEqual(["agent"]);
    await r.call("webview.open", { session_id: SHARED, url: "https://example.com/c", presentation: "split" });
    expect(panelTabs(r)).toEqual(["agent", "web"]);
  });

  it("a page another client closes leaves the session's panels too, on screen or not, without changing the selection", async () => {
    await r.open(OWN_MAIN);
    await r.call("webview.open", { session_id: SHARED, url: "https://example.com/a", presentation: "split" });
    expect(panelTabs(r)).toEqual(["agent", "web"]);
    act(() => r.own.setByOtherClient(SHARED, undefined));
    await graceEnds(r);
    expect(panelTabs(r)).toEqual(["agent"]);
    expect(r.m.app.navigation.state.value.selected).toEqual(OWN_MAIN);
    await r.call("webview.open", { session_id: SHARED, url: "https://example.com/b" });
    expect(panelTabs(r)).toEqual(["web"]);

    // Off screen: the selection stays on the other session, and the page is out of the layout when it comes back.
    await r.call("webview.open", { session_id: SHARED, url: "https://example.com/c", presentation: "split" });
    expect(panelTabs(r)).toEqual(["web"]);
    act(() => r.m.app.navigation.changePanels(OWN_MAIN, new Set(), { kind: "split", tab: "agent", edge: "left" }));
    await r.settle();
    expect(panelTabs(r)).toEqual(["agent", "web"]);
    await r.open(OWN_TESTS);
    act(() => r.own.setByOtherClient(SHARED, undefined));
    await graceEnds(r);
    expect(r.m.app.navigation.state.value.selected).toEqual(OWN_TESTS);
    await r.open(OWN_MAIN);
    expect(panelTabs(r)).toEqual(["agent"]);
    await r.call("webview.open", { session_id: SHARED, url: "https://example.com/d" });
    expect(panelTabs(r)).toEqual(["web"]);
  });

  it("a close of a page an agent's newer one replaced publishes nothing: the last one wins", async () => {
    await r.open(OWN_MAIN);
    await r.call("webview.open", { session_id: SHARED, url: "https://example.com/old" });
    const pages = webPagesOf(r.m.app.context);
    const old = pages.page(OWN_MAIN)!.generation;
    await r.call("webview.open", { session_id: SHARED, url: "https://example.com/new" });
    let closed = true;
    act(() => {
      closed = pages.close(OWN_MAIN, old);
    });
    await r.settle();
    expect(closed).toBe(false);
    expect(r.own.published.map((p) => p.webView?.url)).toEqual(["https://example.com/old", "https://example.com/new"]);
    expect(pages.page(OWN_MAIN)?.url).toBe("https://example.com/new");
  });

  // --- another client's page ---

  it("a page another client publishes shows here without publishing it again, as given on a remote engine; when it clears it, the tab goes", async () => {
    await r.open(REMOTE_MAIN);
    act(() => r.remote.setByOtherClient(SHARED, { url: "http://localhost:3000/", title: "Desde el iPhone" }));
    await r.settle();
    expect(tabs(r)).toContain("web");
    await r.click('.koe-session-rail [data-tab="web"]');
    expect(r.views.urlOf(pageIdOf(REMOTE_MAIN))).toBe("http://localhost:3000/");
    expect(one(webPanel(r)!, 'input[name="address"]').title).toBe("Desde el iPhone");
    expect(webPagesOf(r.m.app.context).page(REMOTE_MAIN)?.origin).toBe("state");
    expect(r.remote.published).toEqual([]);

    // Another page from it: loaded in the same page webview, nothing published.
    act(() => r.remote.setByOtherClient(SHARED, { url: "http://localhost:3000/b" }));
    await r.settle();
    expect(r.views.urlOf(pageIdOf(REMOTE_MAIN))).toBe("http://localhost:3000/b");
    expect(r.remote.published).toEqual([]);

    act(() => r.remote.setByOtherClient(SHARED, undefined));
    await r.settle();
    // As the engine's clear before a device call, it waits a moment for what follows.
    expect(tabs(r)).toContain("web");
    await graceEnds(r);
    expect(tabs(r)).not.toContain("web");
    expect(r.views.pages.has(pageIdOf(REMOTE_MAIN))).toBe(false);
    expect(r.remote.published).toEqual([]);
    expect(r.tunnels.held.get(REMOTE)).toBe(0);
  });

  it("the engine's clear before each device call does not close the page, and each open publishes exactly once", async () => {
    await r.open(OWN_MAIN);
    for (const path of ["a", "b", "c"]) await r.call("webview.open", { session_id: SHARED, url: `https://example.com/${path}` });
    expect(await r.call("webview.navigate", { session_id: SHARED, nav_action: "back" })).toEqual(result({ nav_action: "back" }));
    await graceEnds(r);
    expect(r.own.published.map((p) => p.webView?.url)).toEqual(["https://example.com/a", "https://example.com/b", "https://example.com/c", "https://example.com/c"]);
    expect(tabs(r)).toContain("web");
    expect(callsOf(r, "close")).toEqual([]);
    expect(r.views.urlOf(pageIdOf(OWN_MAIN))).toBe("https://example.com/b");
  });

  it("a web_view that is not http(s), from another client, is not loaded: the tab shows the load error", async () => {
    await r.open(OWN_MAIN);
    act(() => r.own.setByOtherClient(SHARED, { url: "file:///etc/hosts" }));
    await r.settle();
    await r.click('.koe-session-rail [data-tab="web"]');
    expect(one(webPanel(r)!, ".koe-web-error .koe-ui-empty-state-headline").textContent).toBe(es("webview_load_failed"));
    expect(callsOf(r, "create")).toEqual([]);
    expect(r.own.published).toEqual([]);
  });

  it("the tab's page webview hides while another tab is shown, and shows again at the panel when it comes back", async () => {
    await r.open(OWN_MAIN);
    await r.call("webview.open", { session_id: SHARED, url: "https://example.com/", presentation: "fullscreen" });
    const id = pageIdOf(OWN_MAIN);
    expect(r.views.pages.get(id)?.visible).toBe(true);
    await r.click('.koe-session-rail [data-tab="agent"]');
    expect(r.views.pages.get(id)?.visible).toBe(false);
    await r.click('.koe-session-rail [data-tab="web"]');
    expect(r.views.pages.get(id)?.visible).toBe(true);
    expect(callsOf(r, "create")).toHaveLength(1);
    expect(refKey(OWN_MAIN)).toBe(one(r.m.container, ".koe-web").dataset["ref"]);
  });
  // --- webview.screenshot ---

  it("webview.screenshot answers a PNG of the page its tab shows; without the tab showing it, unavailable", async () => {
    cleanup();
    r = await setUp({ feature: createProjectFeature({ screenshot: true }) });
    await r.open(OWN_MAIN);
    expect(await r.call("webview.screenshot", { session_id: SHARED })).toEqual(error("unavailable", WEBVIEW_NOT_OPEN_OR_VISIBLE));
    await r.call("webview.open", { session_id: SHARED, url: "https://example.com/", presentation: "fullscreen" });
    const answer = await r.call("webview.screenshot", { session_id: SHARED });
    expect(answer).toEqual(result({ image: FAKE_PNG, mime_type: "image/png" }));
    expect(callsOf(r, "snapshot").map((call) => call.id)).toEqual([pageIdOf(OWN_MAIN)]);
    // Another tab hides the page webview: nothing is drawn to capture.
    await r.click('.koe-session-rail [data-tab="agent"]');
    expect(await r.call("webview.screenshot", { session_id: SHARED })).toEqual(error("unavailable", WEBVIEW_NOT_OPEN_OR_VISIBLE));
    expect(await r.call("webview.screenshot", {})).toEqual(error("invalid_params", WEBVIEW_MISSING_SESSION));
  });

  it("where the page webview cannot capture, webview.screenshot is not registered (unknown_method); a core that cannot after all answers unknown_method too", async () => {
    cleanup();
    r = await setUp({ feature: createProjectFeature({ screenshot: false }) });
    expect(r.m.app.composition.protocol.deviceCapabilities).not.toContain("screenshot");
    // Not served: the connection answers `unknown_method`.
    expect(await r.call("webview.screenshot", { session_id: SHARED })).toEqual({ kind: "unknown" });

    cleanup();
    r = await setUp({ feature: createProjectFeature({ screenshot: true }), screenshot: false });
    await r.open(OWN_MAIN);
    await r.call("webview.open", { session_id: SHARED, url: "https://example.com/", presentation: "fullscreen" });
    expect(await r.call("webview.screenshot", { session_id: SHARED })).toMatchObject({ kind: "error", code: "unknown_method" });
  });
});

/*
 * A remote engine's page that shows no page says why in the app's words: its tunnel refused the main frame
 * (the cause the core took from the status of the tunnel's answer), its engine opens no tunnels, or this system cannot
 * carry its loopback. Each one hides the page webview, and the next load clears it.
 */
describe("WebTabTest: why a remote engine's page shows no page", () => {
  const refusalOf = (r: Rig) => webPanel(r)?.querySelector<HTMLElement>(".koe-web-error")?.dataset["refusal"];
  const headline = (r: Rig) => one(webPanel(r)!, ".koe-web-error .koe-ui-empty-state-headline").textContent;
  const detail = (r: Rig) => one(webPanel(r)!, ".koe-web-error-detail").textContent;

  it("the tunnel's refusal of the main frame: no server on the port (with its number), too many connections, engine offline; the next load clears it", async () => {
    const r = await setUp();
    await r.open(REMOTE_MAIN);
    await r.call("webview.open", { session_id: SHARED, url: "http://localhost:5173/" }, REMOTE);
    const id = pageIdOf(REMOTE_MAIN);
    expect(r.views.pages.get(id)?.visible).toBe(true);

    // The proxy's refusal of an http:// request commits an empty page first, then the core tells the cause.
    act(() => r.views.emit(id, { kind: "page_load", phase: "started", url: "http://localhost:5173/" }));
    act(() => r.views.emit(id, { kind: "main_frame_refused", url: "http://localhost:5173/", port: 5173, cause: "port_not_served" }));
    await r.settle();
    expect(refusalOf(r)).toBe("port_not_served");
    expect(headline(r)).toBe(es("web_preview_port_not_served_title"));
    expect(detail(r)).toBe(es("web_preview_port_not_served_message", "5173"));
    expect(detail(r)).toContain("5173");
    expect(r.views.pages.get(id)?.visible).toBe(false);
    expect(webPagesOf(r.m.app.context).page(REMOTE_MAIN)?.loading).toBe(false);

    // Loading again (the reload once a server starts) shows the page.
    act(() => r.views.emit(id, { kind: "page_load", phase: "started", url: "http://localhost:5173/" }));
    await r.settle();
    expect(refusalOf(r)).toBeUndefined();
    expect(r.views.pages.get(id)?.visible).toBe(true);

    // After a failed load (https through the tunnel), the cause wins over the system's words.
    act(() => r.views.emit(id, { kind: "load_failed", url: "https://localhost:5173/", message: "Proxy refused", domain: "WebKitNetworkError", code: 7 }));
    act(() => r.views.emit(id, { kind: "main_frame_refused", url: "https://localhost:5173/", port: 5173, cause: "too_many_connections" }));
    await r.settle();
    expect(refusalOf(r)).toBe("too_many_connections");
    expect(headline(r)).toBe(es("web_preview_too_many_connections_title"));
    expect(r.views.pages.get(id)?.visible).toBe(false);

    act(() => r.views.emit(id, { kind: "page_load", phase: "started", url: "http://localhost:5173/" }));
    act(() => r.views.emit(id, { kind: "main_frame_refused", url: "http://localhost:5173/", port: 5173, cause: "engine_offline" }));
    await r.settle();
    expect(refusalOf(r)).toBe("engine_offline");
    expect(headline(r)).toBe(es("web_preview_engine_offline_title"));
    expect(detail(r)).toBe(es("web_preview_engine_offline_message"));

    // The engine back, a reload works.
    await r.click('[data-action="web-reload"]');
    act(() => r.views.load(id, "App"));
    await r.settle();
    expect(refusalOf(r)).toBeUndefined();
    expect(r.views.pages.get(id)?.visible).toBe(true);
    // Nothing of it was published: the page is the agent's as it gave it.
    expect(r.remote.published).toEqual([{ sessionId: SHARED, webView: { url: "http://localhost:5173/" } }]);
  });

  it("a resource that fails through the tunnel changes nothing: only the main frame's refusal is told", async () => {
    const r = await setUp();
    await r.open(REMOTE_MAIN);
    await r.call("webview.open", { session_id: SHARED, url: "http://localhost:5173/" }, REMOTE);
    const id = pageIdOf(REMOTE_MAIN);
    act(() => r.views.load(id, "App"));
    act(() => r.views.emit(id, { kind: "console", entries: [{ level: "error", message: "GET http://localhost:6006/api 403", timestamp: 1 }] }));
    await r.settle();
    expect(refusalOf(r)).toBeUndefined();
    expect(webPanel(r)!.querySelector(".koe-web-error")).toBeNull();
    expect(r.views.pages.get(id)?.visible).toBe(true);
  });

  it("an engine that opens no tunnels: a loopback address says «actualiza el motor», loads nothing and is answered unavailable; another address loads", async () => {
    const r = await setUp({ capabilities: [] });
    await r.open(REMOTE_MAIN);
    const answer = await r.call("webview.open", { session_id: SHARED, url: "http://localhost:5173/" }, REMOTE);
    // The answer of the iPhone, the Mac and Android: the same code and message for the agent.
    expect(WEBVIEW_ENGINE_WITHOUT_TUNNEL).toBe("the engine must be updated to preview its localhost on this device");
    expect(answer).toEqual(error("unavailable", WEBVIEW_ENGINE_WITHOUT_TUNNEL));
    expect(refusalOf(r)).toBe("update_engine");
    expect(headline(r)).toBe(es("web_preview_update_engine_title"));
    expect(detail(r)).toBe(es("web_preview_update_engine_message"));
    expect(callsOf(r, "create")).toEqual([]);
    expect(r.tunnels.wanted).toEqual([]);
    const navigated = await r.call("webview.navigate", { session_id: SHARED, url: "http://127.0.0.1:3000/" }, REMOTE);
    expect(navigated).toEqual(error("unavailable", WEBVIEW_ENGINE_WITHOUT_TUNNEL));
    expect(refusalOf(r)).toBe("update_engine");
    expect(callsOf(r, "create")).toEqual([]);

    // The own engine's localhost is this computer's: it loads as always.
    await r.open(OWN_MAIN);
    await r.call("webview.open", { session_id: SHARED, url: "http://localhost:5173/" });
    expect(r.views.urlOf(pageIdOf(OWN_MAIN))).toBe("http://localhost:5173/");

    await r.open(REMOTE_MAIN);
    await r.call("webview.open", { session_id: SHARED, url: "https://example.com/" }, REMOTE);
    expect(refusalOf(r)).toBeUndefined();
    expect(r.views.urlOf(pageIdOf(REMOTE_MAIN))).toBe("https://example.com/");
    expect(r.views.pages.get(pageIdOf(REMOTE_MAIN))?.visible).toBe(true);
  });

  it("«actualiza el motor» goes once the engine, updated, says it opens tunnels: the page loads", async () => {
    const r = await setUp({ capabilities: [] });
    await r.open(REMOTE_MAIN);
    await r.call("webview.open", { session_id: SHARED, url: "http://localhost:5173/" }, REMOTE);
    expect(refusalOf(r)).toBe("update_engine");

    act(() => {
      r.m.engines.remote.link.drop();
      r.m.engines.remote.host.capabilities = new Set([LOCALHOST_TUNNEL]);
      r.m.engines.remote.link.connect({ transport: "tcp" });
    });
    await r.settle();
    expect(refusalOf(r)).toBeUndefined();
    expect(r.views.urlOf(pageIdOf(REMOTE_MAIN))).toBe("http://localhost:5173/");
    expect(r.views.pages.get(pageIdOf(REMOTE_MAIN))?.remoteEngine).toBe(REMOTE);
  });

  it("where this system's page webview cannot carry a remote engine's loopback: «no disponible en este sistema», nothing loaded; other addresses and the own engine load", async () => {
    const r = await setUp({ tunnel: false });
    await r.open(REMOTE_MAIN);
    await r.call("webview.open", { session_id: SHARED, url: "http://localhost:5173/" }, REMOTE);
    expect(refusalOf(r)).toBe("unavailable");
    expect(headline(r)).toBe(es("web_preview_unavailable_title"));
    expect(detail(r)).toBe(es("web_preview_unavailable_message"));
    expect(r.views.pages.has(pageIdOf(REMOTE_MAIN))).toBe(false);
    // No tunnel to want where there is none.
    expect(r.tunnels.wanted).toEqual([]);

    await r.call("webview.open", { session_id: SHARED, url: "https://example.com/" }, REMOTE);
    expect(refusalOf(r)).toBeUndefined();
    expect(r.views.urlOf(pageIdOf(REMOTE_MAIN))).toBe("https://example.com/");
    expect(r.views.pages.get(pageIdOf(REMOTE_MAIN))?.visible).toBe(true);
    // Its page webview made, a loopback navigation is refused by the core too.
    await r.call("webview.navigate", { session_id: SHARED, url: "http://127.0.0.1:3000/" }, REMOTE);
    expect(refusalOf(r)).toBe("unavailable");
    expect(r.views.urlOf(pageIdOf(REMOTE_MAIN))).toBe("https://example.com/");
    expect(r.views.pages.get(pageIdOf(REMOTE_MAIN))?.visible).toBe(false);

    await r.open(OWN_MAIN);
    await r.call("webview.open", { session_id: SHARED, url: "http://localhost:5173/" });
    expect(r.views.urlOf(pageIdOf(OWN_MAIN))).toBe("http://localhost:5173/");
  });

  it("the texts say the same in English", () => {
    const en = createTexts("en").t;
    expect(en("web_preview_port_not_served_message", "5173")).toContain("port 5173");
    expect(es("web_preview_port_not_served_message", "5173")).toContain("puerto 5173");
    const keys: readonly TextKey[] = [
      "web_preview_port_not_served_title",
      "web_preview_port_not_served_message",
      "web_preview_too_many_connections_title",
      "web_preview_too_many_connections_message",
      "web_preview_engine_offline_title",
      "web_preview_engine_offline_message",
      "web_preview_update_engine_title",
      "web_preview_update_engine_message",
      "web_preview_unavailable_title",
      "web_preview_unavailable_message",
    ];
    for (const key of keys) {
      expect(en(key)).not.toBe(key);
      expect(es(key)).not.toBe(en(key));
    }
  });
});

/*
 * The page webview under the window's overlays: it paints above every web
 * overlay, so it hides while a dialog is open or a menu or popover falls on it, and comes back as it was, without
 * loading again, when the last one closes. The tab's panel is given a place, as jsdom has no layout.
 */
describe("WebTabTest under overlays", () => {
  /** The Web tab's panel over the window. */
  const PANEL: OverlayBounds = { x: 300, y: 80, width: 600, height: 500 };
  /** Where a menu over the page would be, and one over the sidebar. */
  const OVER_PAGE: OverlayBounds = { x: 500, y: 200, width: 180, height: 140 };
  const OVER_SIDEBAR: OverlayBounds = { x: 20, y: 200, width: 180, height: 140 };

  let r: Rig;
  let id: string;
  /** Where the panel is now: a test moves it. */
  let place: OverlayBounds;
  beforeEach(async () => {
    place = PANEL;
    const original = HTMLElement.prototype.getBoundingClientRect;
    vi.spyOn(HTMLElement.prototype, "getBoundingClientRect").mockImplementation(function (this: HTMLElement) {
      if (!this.classList.contains("koe-web-surface")) return original.call(this);
      const { x, y, width, height } = place;
      return { x, y, left: x, top: y, width, height, right: x + width, bottom: y + height, toJSON: () => ({}) } as DOMRect;
    });
    r = await setUp();
    await r.open(OWN_MAIN);
    await r.call("webview.open", { session_id: SHARED, url: "https://example.com/", presentation: "fullscreen" });
    id = pageIdOf(OWN_MAIN);
    act(() => r.views.load(id, "Example"));
    await r.settle();
  });

  afterEach(() => {
    vi.restoreAllMocks();
  });

  const visible = () => r.views.pages.get(id)?.visible;
  /** The calls that would load the page again. */
  const reloads = () => r.views.calls.filter((call) => call.method === "create" || call.method === "navigate" || call.method === "history");

  async function overlay(area: "window" | OverlayBounds): Promise<() => Promise<void>> {
    let handle: ReturnType<typeof registerOverlay> | undefined;
    act(() => {
      handle = registerOverlay(area === "window" ? "window" : () => area);
    });
    await r.settle();
    return async () => {
      act(() => handle?.close());
      await r.settle();
    };
  }

  /** Lets a couple of frames pass, as the tab reads its panel's place once per frame. */
  async function frames(): Promise<void> {
    for (let i = 0; i < 2; i++) await act(() => new Promise<void>((resolve) => requestAnimationFrame(() => resolve())));
    await r.settle();
  }

  it("the page webview follows its panel when it only moves, with no change of size", async () => {
    expect(r.views.pages.get(id)?.bounds).toEqual(PANEL);
    // The sidebar narrowed, or a tab opened on the left of the same width: the panel moves, its size stays.
    place = { ...PANEL, x: 120 };
    await frames();
    expect(r.views.pages.get(id)?.bounds).toEqual(place);
    expect(callsOf(r, "setBounds").at(-1)?.args).toEqual([place]);
    place = { ...PANEL, x: 120, y: 140 };
    await frames();
    expect(r.views.pages.get(id)?.bounds).toEqual(place);
    // Nothing moved: nothing is sent.
    const sent = callsOf(r, "setBounds").length;
    await frames();
    expect(callsOf(r, "setBounds")).toHaveLength(sent);
    expect(visible()).toBe(true);
  });

  it("the page webview goes with its tab when the tab changes panel while shown: to the right, and back to the left", async () => {
    const navigation = r.m.app.navigation;
    const swap = async (to: OverlayBounds, change: () => void) => {
      place = to;
      act(() => change());
      await r.settle();
    };
    const right = { ...PANEL, x: 620, width: 280 };
    // The tab's view is moved with it, not made again; the page webview is placed at once, not a frame later.
    const view = one(r.m.container, ".koe-web");
    // «Dividir a la izquierda» with the agent, from the page's panel: the page goes to the right.
    await swap(right, () => navigation.changePanels(OWN_MAIN, new Set(), { kind: "split", tab: "agent", edge: "left" }));
    expect(webPanel(r)?.dataset["panel"]).toBe("1");
    expect(r.views.pages.get(id)?.bounds).toEqual(right);
    // Back to the first panel through the rail's menu: the agent's panel takes the focus and the page splits it on the left.
    const left = { ...PANEL, width: 300 };
    await swap(left, () => {
      const agent = Number(one(r.m.container, '.koe-panel[data-tab="agent"]').dataset["leaf"]);
      navigation.changePanels(OWN_MAIN, new Set(), { kind: "focus", leaf: agent });
      navigation.changePanels(OWN_MAIN, new Set(), { kind: "split", tab: "web", edge: "left" });
    });
    expect(webPanel(r)?.dataset["panel"]).toBe("0");
    expect(r.views.pages.get(id)?.bounds).toEqual(left);
    expect(one(r.m.container, ".koe-web")).toBe(view);
    expect(visible()).toBe(true);
    expect(reloads()).toHaveLength(1);
  });

  it("the page webview hides while its panel is not seen: another session, Settings; it comes back at its panel", async () => {
    await r.open(OWN_TESTS);
    expect(visible()).toBe(false);
    await r.open(OWN_MAIN);
    expect(visible()).toBe(true);
    act(() => r.m.app.navigation.openSettings());
    await r.settle();
    expect(r.m.container.querySelector(".koe-web")).toBeNull();
    expect(visible()).toBe(false);
    // Moved meanwhile (the sidebar of Settings is another width): it comes back where its panel is now.
    place = { ...PANEL, x: 260 };
    act(() => r.m.app.navigation.showSessions());
    await r.settle();
    expect(visible()).toBe(true);
    expect(r.views.pages.get(id)?.bounds).toEqual(place);
    expect(callsOf(r, "create")).toHaveLength(1);
  });

  it("an open Dialog hides the page webview; closing it shows the same page again at the panel, without loading it again", async () => {
    expect(visible()).toBe(true);
    const before = reloads().length;
    const texts = createTexts("en");
    const dialog = (open: boolean) => (
      <TextsProvider texts={texts}>
        <Dialog open={open} title="Delete" cancel={{ onAction: () => {} }} />
      </TextsProvider>
    );
    const view = render(dialog(true));
    await r.settle();
    expect(document.querySelector(".koe-ui-dialog")).not.toBeNull();
    expect(visible()).toBe(false);

    view.rerender(dialog(false));
    await r.settle();
    expect(visible()).toBe(true);
    expect(r.views.pages.get(id)?.bounds).toEqual(PANEL);
    expect(r.views.urlOf(id)).toBe("https://example.com/");
    expect(reloads()).toHaveLength(before);
    view.unmount();
  });

  it("a menu or popover that falls on the page hides it; one over the sidebar leaves it shown", async () => {
    const hides = () => callsOf(r, "hide").length;
    const before = hides();
    const closeSidebarMenu = await overlay(OVER_SIDEBAR);
    expect(visible()).toBe(true);
    expect(hides()).toBe(before);
    await closeSidebarMenu();
    expect(visible()).toBe(true);

    const closePageMenu = await overlay(OVER_PAGE);
    expect(visible()).toBe(false);
    await closePageMenu();
    expect(visible()).toBe(true);
    expect(r.views.urlOf(id)).toBe("https://example.com/");
  });

  it("with a menu and then a dialog open over it, the page stays hidden until the last one closes", async () => {
    const closeMenu = await overlay(OVER_PAGE);
    const closeDialog = await overlay("window");
    expect(visible()).toBe(false);
    await closeMenu();
    expect(visible()).toBe(false);
    await closeDialog();
    expect(visible()).toBe(true);

    // The other order too.
    const closeDialog2 = await overlay("window");
    const closeMenu2 = await overlay(OVER_PAGE);
    await closeDialog2();
    expect(visible()).toBe(false);
    await closeMenu2();
    expect(visible()).toBe(true);
  });

  it("an overlay that closes after the tab changed, or after the page closed, does not bring the page webview back", async () => {
    let close = await overlay("window");
    expect(visible()).toBe(false);
    await r.click('.koe-session-rail [data-tab="agent"]');
    await close();
    expect(visible()).toBe(false);
    // Back on the Web tab, it shows again as it was.
    await r.click('.koe-session-rail [data-tab="web"]');
    expect(visible()).toBe(true);

    close = await overlay(OVER_PAGE);
    expect(visible()).toBe(false);
    await r.click('[data-action="web-close"]');
    expect(r.views.pages.has(id)).toBe(false);
    const calls = r.views.calls.length;
    await close();
    expect(r.views.pages.has(id)).toBe(false);
    expect(r.views.calls).toHaveLength(calls);
  });

  it("a page whose load failed stays hidden before, during and after an overlay", async () => {
    act(() => r.views.emit(id, { kind: "load_failed", url: "https://example.com/", message: "Server not found", domain: "WebKitNetworkError", code: 0 }));
    await r.settle();
    expect(visible()).toBe(false);
    const close = await overlay("window");
    expect(visible()).toBe(false);
    await close();
    expect(visible()).toBe(false);
    expect(one(webPanel(r)!, ".koe-web-error-detail").textContent).toBe("Server not found");
  });

  it("an overlay open when the tab first shows the page: the page webview is made and loads, and shows when it closes", async () => {
    cleanup();
    r = await setUp();
    await r.open(OWN_MAIN);
    const close = await overlay("window");
    await r.call("webview.open", { session_id: SHARED, url: "https://example.com/b", presentation: "fullscreen" });
    expect(callsOf(r, "create")).toHaveLength(1);
    expect(r.views.urlOf(id)).toBe("https://example.com/b");
    expect(visible()).toBe(false);
    await close();
    expect(visible()).toBe(true);
    expect(callsOf(r, "create")).toHaveLength(1);
  });
});

/*
 * The page in compact mode: when the window is too small for the session's panels, only the focused one is drawn and
 * the others stay mounted, hidden, so the page webview is neither made nor loaded again when the panels come back.
 */
describe("WebTabTest in compact mode", () => {
  let size: ReturnType<typeof sizedPanels>;
  beforeEach(() => {
    // The agent and the page side by side need 280 + 1 + 240 = 521 px across.
    size = sizedPanels(1001, 601);
  });
  afterEach(() => size.restore());

  it("shrinking the window under the panels' minimum and growing it back makes and loads the page once, and writes nothing (P10)", async () => {
    const r = await setUp();
    await r.open(OWN_MAIN);
    await r.call("webview.open", { session_id: SHARED, url: "https://example.com/", presentation: "split" });
    const id = pageIdOf(OWN_MAIN);
    act(() => r.views.load(id, "Example"));
    await r.settle();
    await r.m.stores.flush();
    const shown = () => all(r.m.container, ".koe-panel").map((panel) => [panel.dataset["tab"], panel.closest("[hidden]") === null]);
    expect(shown()).toEqual([["agent", true], ["web", true]]);
    const page = one(r.m.container, ".koe-web");
    const saved = r.m.files.files.get("store/shell.json");
    const loads = () => r.views.calls.filter((call) => call.method === "create" || call.method === "navigate" || call.method === "history").length;
    expect(loads()).toBe(1);

    for (const [width, height, compact] of [[500, 601, true], [1001, 601, false], [1001, 190, true], [1001, 601, false]] as const) {
      size.resize(width, height);
      await r.settle();
      // In compact mode only the focused panel is drawn; the other stays mounted, hidden.
      const focused = one(r.m.container, '.koe-session-rail [role="tab"][data-state="selected"]').dataset["tab"];
      expect(shown()).toEqual([["agent", !compact || focused === "agent"], ["web", !compact || focused === "web"]]);
    }
    expect(shown()).toEqual([["agent", true], ["web", true]]);
    expect(one(r.m.container, ".koe-web")).toBe(page);
    expect(loads()).toBe(1);
    expect(callsOf(r, "close")).toEqual([]);
    await r.m.stores.flush();
    expect(r.m.files.files.get("store/shell.json")).toBe(saved);
  });
});

/*
 * The page webview while a rail tab is dragged: the drag counts as an overlay over the panels, so the page, drawn above
 * the window, hides when the drag starts (it would take the drop and cover the preview) and shows again when it ends,
 * where its panel is then. jsdom lays nothing out: the panels' container is x 300-900, y 80-580, the rail's tabs at
 * x 0-40, one per 40 px down, and the page's surface is its panel's rectangle, as the panels lay it out.
 */
describe("WebTabTest while a rail tab is dragged", () => {
  const PANELS: OverlayBounds = { x: 300, y: 80, width: 600, height: 500 };
  let r: Rig;
  let id: string;
  beforeEach(async () => {
    const original = HTMLElement.prototype.getBoundingClientRect;
    vi.spyOn(HTMLElement.prototype, "getBoundingClientRect").mockImplementation(function (this: HTMLElement) {
      const rect = (x: number, y: number, width: number, height: number) =>
        ({ x, y, left: x, top: y, width, height, right: x + width, bottom: y + height, toJSON: () => ({}) }) as DOMRect;
      if (this.matches(".koe-panels, .koe-panel-drop")) return rect(PANELS.x, PANELS.y, PANELS.width, PANELS.height);
      if (this.classList.contains("koe-session-rail-drag")) {
        const index = Array.from(this.parentElement?.querySelectorAll(".koe-session-rail-drag") ?? []).indexOf(this);
        return rect(0, index * 40, 40, 36);
      }
      if (!this.classList.contains("koe-web-surface")) return original.call(this);
      // The page alone fills the panels; beside the agent it is the right half of 599 px (the divider takes 1).
      const beside = this.closest('.koe-panel[data-panel="1"]') !== null;
      return beside ? rect(PANELS.x + 300.5, PANELS.y, 299.5, PANELS.height) : rect(PANELS.x, PANELS.y, PANELS.width, PANELS.height);
    });
    r = await setUp();
    await r.open(OWN_MAIN);
    await r.call("webview.open", { session_id: SHARED, url: "https://example.com/", presentation: "fullscreen" });
    id = pageIdOf(OWN_MAIN);
    act(() => r.views.load(id, "Example"));
    await r.settle();
  });
  afterEach(async () => {
    vi.restoreAllMocks();
    // dnd-kit swallows clicks for 50 ms after a drag.
    await new Promise((done) => setTimeout(done, 60));
  });

  const visible = () => r.views.pages.get(id)?.visible;
  const pointer = { pointerId: 1, isPrimary: true, pointerType: "mouse" };
  const moveTo = (x: number, y: number) => fireEvent.pointerMove(document, { ...pointer, buttons: 1, clientX: x, clientY: y });
  /** Presses the rail's tab `tab` and drags it past the threshold, still over the rail. */
  async function pickUp(tab: string): Promise<void> {
    const button = one(r.m.container, `.koe-session-rail [role="tab"][data-tab="${tab}"]`);
    const y = all(r.m.container, ".koe-session-rail-drag").findIndex((wrapper) => wrapper.contains(button)) * 40 + 18;
    fireEvent.pointerDown(button, { ...pointer, button: 0, buttons: 1, clientX: 18, clientY: y });
    moveTo(18 + DRAG_THRESHOLD + 2, y);
    moveTo(18 + DRAG_THRESHOLD + 6, y);
    await r.settle();
  }

  it("hides the page when a tab's drag starts and shows it at its new panel's rectangle when the tab is dropped on an edge, without loading it again (criterion 11)", async () => {
    expect(panelTabs(r)).toEqual(["web"]);
    expect(visible()).toBe(true);
    const page = one(r.m.container, ".koe-web");
    const hides = callsOf(r, "hide").length;
    await pickUp("agent");
    expect(callsOf(r, "hide")).toHaveLength(hides + 1);
    expect(visible()).toBe(false);
    // The agent on the page's left edge: the page goes to the right half.
    moveTo(PANELS.x + 30, PANELS.y + 250);
    fireEvent.pointerUp(document, { ...pointer, button: 0, buttons: 0, clientX: PANELS.x + 30, clientY: PANELS.y + 250 });
    await r.settle();
    expect(panelTabs(r)).toEqual(["agent", "web"]);
    const right = { x: PANELS.x + 300.5, y: PANELS.y, width: 299.5, height: PANELS.height };
    expect(visible()).toBe(true);
    expect(r.views.pages.get(id)?.bounds).toEqual(right);
    // Placed at the new panel before it is shown: never at the panel it left.
    const calls = r.views.calls.map((call) => call.method);
    const shown = calls.lastIndexOf("show");
    expect(calls.slice(shown - 1, shown + 1)).toEqual(["setBounds", "show"]);
    expect(callsOf(r, "setBounds").at(-1)?.args).toEqual([right]);
    expect(one(r.m.container, ".koe-web")).toBe(page);
    expect(r.views.calls.filter((call) => call.method === "create" || call.method === "navigate" || call.method === "history")).toHaveLength(1);
  });

  it("shows the page again where it was when the drag is cancelled with Escape or dropped outside the panels", async () => {
    for (const end of ["escape", "outside"] as const) {
      await pickUp("agent");
      expect(visible()).toBe(false);
      moveTo(PANELS.x + 30, PANELS.y + 250);
      if (end === "escape") fireEvent.keyDown(document, { key: "Escape", code: "Escape" });
      // dnd-kit drops where the pointer last moved.
      else moveTo(950, PANELS.y + 250);
      fireEvent.pointerUp(document, { ...pointer, button: 0, buttons: 0, clientX: end === "escape" ? PANELS.x + 30 : 950, clientY: PANELS.y + 250 });
      await r.settle();
      expect(panelTabs(r), end).toEqual(["web"]);
      expect(visible(), end).toBe(true);
      expect(r.views.pages.get(id)?.bounds, end).toEqual(PANELS);
      await act(() => new Promise((done) => setTimeout(done, 60)));
    }
  });
});
