/**
 * The core's page webviews as the window reaches them: each call is the crate's command
 * with its arguments, the events come through the channel given to `create`, errors keep their kind, a failed load
 * is an error in the console; and the double that the Web tab's tests use behaves as the core.
 */
import { describe, expect, it } from "vitest";
import {
  type PageWebViewIpc,
  PageWebViewError,
  WebConsole,
  type WebEvent,
  corePageWebViews,
  inlinePatternMatcher,
  loadFailureMessage,
  pageIdOf,
  recordInConsole,
} from "../src";
import { FAKE_PNG, FakePageWebViews } from "../src/testing";

class Channel<T> {
  readonly onMessage: (message: T) => void;

  constructor(onMessage: (message: T) => void) {
    this.onMessage = onMessage;
  }
}

function fakeIpc(answers: Record<string, unknown> = {}) {
  const calls: { command: string; args: Record<string, unknown> | undefined }[] = [];
  const ipc: PageWebViewIpc = {
    invoke: async <T>(command: string, args?: Record<string, unknown>) => {
      calls.push({ command, args });
      const answer = answers[command];
      if (answer instanceof Error || (typeof answer === "object" && answer !== null && "kind" in answer)) throw answer;
      return answer as T;
    },
    channel: <T>(onMessage: (message: T) => void) => new Channel<T>(onMessage),
  };
  return { ipc, calls };
}

const BOUNDS = { x: 10, y: 20, width: 300, height: 200 };

describe("corePageWebViews", () => {
  it("each call is the crate's command with its arguments", async () => {
    const { ipc, calls } = fakeIpc({ "plugin:koe-project|web_history": true });
    const views = corePageWebViews(ipc);
    const events: WebEvent[] = [];
    await views.create("s-1", "http://localhost:3000/", BOUNDS, (event) => events.push(event));
    await views.setBounds("s-1", { ...BOUNDS, width: 400 });
    await views.hide("s-1");
    await views.show("s-1");
    await views.navigate("s-1", "https://example.com/");
    expect(await views.history("s-1", "back")).toBe(true);
    await views.close("s-1");
    expect(calls.map((c) => c.command)).toEqual([
      "plugin:koe-project|web_create",
      "plugin:koe-project|web_bounds",
      "plugin:koe-project|web_hide",
      "plugin:koe-project|web_show",
      "plugin:koe-project|web_navigate",
      "plugin:koe-project|web_history",
      "plugin:koe-project|web_close",
    ]);
    const create = calls[0]!.args!;
    expect(create).toMatchObject({ id: "s-1", url: "http://localhost:3000/", bounds: BOUNDS });
    expect(calls[1]!.args).toEqual({ id: "s-1", bounds: { ...BOUNDS, width: 400 } });
    expect(calls[4]!.args).toEqual({ id: "s-1", url: "https://example.com/" });
    expect(calls[5]!.args).toEqual({ id: "s-1", action: "back" });

    const channel = create.events as Channel<WebEvent>;
    channel.onMessage({ kind: "title", title: "Hola" });
    expect(events).toEqual([{ kind: "title", title: "Hola" }]);
  });

  it("the capabilities say whether to announce the screenshot, and whether a remote engine's loopback can go through its tunnel", async () => {
    expect(await corePageWebViews(fakeIpc({ "plugin:koe-project|web_capabilities": { screenshot: true, tunnel: true } }).ipc).capabilities()).toEqual({
      screenshot: true,
      tunnel: true,
    });
    expect(await corePageWebViews(fakeIpc({ "plugin:koe-project|web_capabilities": {} }).ipc).capabilities()).toEqual({
      screenshot: false,
      tunnel: false,
    });
  });

  it("a remote engine's page is made with its engine; the own engine's without one", async () => {
    const { ipc, calls } = fakeIpc();
    const views = corePageWebViews(ipc);
    await views.create("s-1", "http://localhost:3000/", BOUNDS, () => {}, "engine-b");
    await views.create("s-2", "http://localhost:3000/", BOUNDS, () => {});
    expect(calls[0]!.args).toMatchObject({ id: "s-1", url: "http://localhost:3000/", remoteEngine: "engine-b" });
    expect(calls[1]!.args).not.toHaveProperty("remoteEngine");
  });

  it("the snapshot comes back as bytes", async () => {
    const png = FAKE_PNG.slice();
    expect(await corePageWebViews(fakeIpc({ "plugin:koe-project|web_snapshot": png.buffer }).ipc).snapshot("s-1")).toEqual(png);
    expect(await corePageWebViews(fakeIpc({ "plugin:koe-project|web_snapshot": [1, 2] }).ipc).snapshot("s-1")).toEqual(
      Uint8Array.from([1, 2]),
    );
  });

  it("errors keep the core's kind", async () => {
    const { ipc } = fakeIpc({
      "plugin:koe-project|web_navigate": { kind: "not_web", message: "file:///x" },
      "plugin:koe-project|web_snapshot": { kind: "unsupported", message: "screenshot" },
      "plugin:koe-project|web_create": { kind: "unavailable", message: "http://localhost:1/" },
      "plugin:koe-project|web_close": new Error("ipc down"),
    });
    const views = corePageWebViews(ipc);
    await expect(views.navigate("s-1", "file:///x")).rejects.toMatchObject({ kind: "not_web", message: "file:///x" });
    await expect(views.snapshot("s-1")).rejects.toMatchObject({ kind: "unsupported" });
    await expect(views.create("s-1", "http://localhost:1/", BOUNDS, () => {}, "engine-b")).rejects.toMatchObject({ kind: "unavailable" });
    const closing = await views.close("s-1").catch((error: unknown) => error);
    expect(closing).toBeInstanceOf(PageWebViewError);
    expect(closing).toMatchObject({ kind: "ipc", message: "ipc down" });
  });
});

describe("pageIdOf", () => {
  it("is a valid id, and two engines with the same session id have two pages", () => {
    const own = pageIdOf({ engineId: "own", sessionId: "3f1c2a4e-0000-4000-8000-000000000001" });
    const remote = pageIdOf({ engineId: "engine-b", sessionId: "3f1c2a4e-0000-4000-8000-000000000001" });
    expect(own).toMatch(/^[A-Za-z0-9_-]{1,100}$/);
    expect(own).not.toBe(remote);
    expect(pageIdOf({ engineId: "own", sessionId: "3f1c2a4e-0000-4000-8000-000000000001" })).toBe(own);
    expect(pageIdOf({ engineId: "e:1/x", sessionId: "a b/é".repeat(40) })).toMatch(/^[A-Za-z0-9_-]{1,100}$/);
  });
});

describe("recordInConsole", () => {
  it("puts the page's entries in order, and a failed load as an error the iPhone's way", async () => {
    const console = new WebConsole(WebConsole.MAX_ENTRIES, inlinePatternMatcher);
    recordInConsole(console, {
      kind: "console",
      entries: [
        { level: "log", message: "a", timestamp: 1 },
        { level: "warn", message: "b", timestamp: 2 },
      ],
    });
    const failure = {
      kind: "load_failed",
      url: "http://192.168.1.20:3000/",
      message: "Could not connect: Connection refused",
      domain: "WebKitNetworkError",
      code: 1,
    } as const;
    recordInConsole(console, failure, () => 99);
    recordInConsole(console, { kind: "title", title: "x" });
    expect(await console.read()).toEqual([
      { level: "log", message: "a", timestamp: 1 },
      { level: "warn", message: "b", timestamp: 2 },
      { level: "error", message: "Navigation failed: Could not connect: Connection refused [WebKitNetworkError 1]", timestamp: 99 },
    ]);
    expect(loadFailureMessage(failure)).toContain("[WebKitNetworkError 1]");
  });
});

describe("FakePageWebViews", () => {
  it("behaves as the core: ids, addresses, history, visibility and the screenshot", async () => {
    const views = new FakePageWebViews();
    const events: WebEvent[] = [];
    await views.create("p", "http://localhost:3000/a", BOUNDS, (event) => events.push(event));
    await expect(views.create("p/x", "http://a/", BOUNDS, () => {})).rejects.toMatchObject({ kind: "bad_id" });
    await expect(views.navigate("p", "javascript:alert(1)")).rejects.toMatchObject({ kind: "not_web" });
    await expect(views.show("nope")).rejects.toMatchObject({ kind: "not_open" });
    expect(await views.history("p", "back")).toBe(false);
    await views.navigate("p", "http://localhost:3000/b");
    expect(await views.history("p", "back")).toBe(true);
    expect(views.urlOf("p")).toBe("http://localhost:3000/a");
    expect(await views.history("p", "forward")).toBe(true);
    expect(await views.history("p", "forward")).toBe(false);
    expect(await views.history("p", "reload")).toBe(true);
    await views.hide("p");
    expect(views.pages.get("p")!.visible).toBe(false);
    views.load("p", "B");
    expect(events.map((e) => e.kind)).toEqual(["page_load", "title", "page_load"]);
    expect(await views.snapshot("p")).toEqual(FAKE_PNG);
    views.screenshot = false;
    await expect(views.snapshot("p")).rejects.toMatchObject({ kind: "unsupported" });
    await views.close("p");
    expect(views.urlOf("p")).toBeUndefined();
  });
});
