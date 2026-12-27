/**
 * The page webview's console script (crates/koe-project/src/web_console.js), run in a document of its own (an
 * iframe of the test's window, with a silent console of its own) before the page's scripts, as the core runs it: what the page writes from its first line, its
 * uncaught errors and rejected promises reach the app through `plugin:koe-project|web_console`, in order and in
 * batches.
 */
import { readFileSync } from "node:fs";
import { dirname, resolve } from "node:path";
import { fileURLToPath } from "node:url";
import { afterEach, describe, expect, it } from "vitest";
import { type ConsoleEntry, WebConsole, inlinePatternMatcher, recordInConsole } from "../src";

const SCRIPT = readFileSync(
  resolve(dirname(fileURLToPath(import.meta.url)), "../../../crates/koe-project/src/web_console.js"),
  "utf8",
);

interface Posted {
  command: string;
  entries: ConsoleEntry[];
  focus?: boolean;
}

const frames: HTMLIFrameElement[] = [];

afterEach(() => {
  for (const frame of frames.splice(0)) frame.remove();
});

type PageWindow = Window & { __TAURI_INTERNALS__?: unknown; eval(code: string): unknown; MouseEvent: typeof MouseEvent; FocusEvent: typeof FocusEvent };

/** A document whose console script ran first; `withIpc` false: Tauri's IPC is not there yet. */
function page(withIpc = true) {
  const frame = document.createElement("iframe");
  document.body.appendChild(frame);
  frames.push(frame);
  const window = frame.contentWindow as unknown as PageWindow;
  const silent = () => {};
  Object.defineProperty(window, "console", {
    value: { log: silent, info: silent, warn: silent, error: silent, debug: silent },
    configurable: true,
    writable: true,
  });
  const posted: Posted[] = [];
  const ipc = {
    invoke: (command: string, args: { entries: ConsoleEntry[]; focus?: boolean }) => {
      posted.push({ command, entries: args.entries, ...(args.focus === undefined ? {} : { focus: args.focus }) });
      return Promise.resolve();
    },
  };
  if (withIpc) window.__TAURI_INTERNALS__ = ipc;
  window.eval(SCRIPT);
  const run = (code: string) => window.eval(code);
  const settle = (ms = 0) => new Promise((resolve) => setTimeout(resolve, ms + 5));
  const entries = () => posted.flatMap((post) => post.entries);
  return { window, posted, ipc, run, settle, entries };
}

describe("web console script", () => {
  it("tells the app when the user presses inside the page or its window takes the focus, through the same command, after what is queued", async () => {
    const p = page();
    p.run("console.log('antes')");
    p.window.document.body.dispatchEvent(new p.window.MouseEvent("pointerdown", { bubbles: true }));
    expect(p.posted).toEqual([
      { command: "plugin:koe-project|web_console", entries: [expect.objectContaining({ level: "log", message: "antes" })] },
      { command: "plugin:koe-project|web_console", entries: [], focus: true },
    ]);
    p.window.dispatchEvent(new p.window.FocusEvent("focus"));
    await p.settle();
    expect(p.posted.slice(2)).toEqual([{ command: "plugin:koe-project|web_console", entries: [], focus: true }]);
    // A press stopped by the page itself still reaches the script, which listens first.
    p.window.document.body.addEventListener("pointerdown", (event) => event.stopPropagation());
    p.window.document.body.dispatchEvent(new p.window.MouseEvent("pointerdown", { bubbles: true }));
    expect(p.posted.filter((post) => post.focus === true)).toHaveLength(3);
  });

  it("tells nothing of the focus before Tauri's IPC is there", () => {
    const p = page(false);
    p.window.document.body.dispatchEvent(new p.window.MouseEvent("pointerdown", { bubbles: true }));
    expect(p.posted).toEqual([]);
  });

  it("posts what the page writes, at its level, in one batch and in order", async () => {
    const p = page();
    p.run(`console.info("parsing"); console.log("a", 1, null, undefined, {x: [1, 2]}); console.warn("w"); console.debug("d"); console.error("e")`);
    expect(p.posted).toHaveLength(0);
    await p.settle();
    expect(p.posted).toHaveLength(1);
    expect(p.posted[0]!.command).toBe("plugin:koe-project|web_console");
    expect(p.entries().map((e) => [e.level, e.message])).toEqual([
      ["info", "parsing"],
      ["log", 'a 1 null undefined {"x":[1,2]}'],
      ["warn", "w"],
      ["debug", "d"],
      ["error", "e"],
    ]);
    for (const entry of p.entries()) expect(entry.timestamp).toBeGreaterThan(1_600_000_000_000);
  });

  it("an object that cannot be JSON is written as text", async () => {
    const p = page();
    p.run(`var o = {}; o.self = o; console.log(o)`);
    await p.settle();
    expect(p.entries()[0]!.message).toBe("[object Object]");
  });

  it("uncaught errors and rejected promises are errors", async () => {
    const p = page();
    p.run(`
      var failure = new window.Event("error");
      failure.message = "boom"; failure.filename = "http://localhost:5173/app.js"; failure.lineno = 7;
      window.dispatchEvent(failure);
      var rejection = new window.Event("unhandledrejection");
      rejection.reason = new Error("nope");
      window.dispatchEvent(rejection);
      var bare = new window.Event("unhandledrejection");
      bare.reason = "plain";
      window.dispatchEvent(bare);
    `);
    await p.settle();
    expect(p.entries().map((e) => [e.level, e.message])).toEqual([
      ["error", "boom at http://localhost:5173/app.js:7"],
      ["error", "Unhandled promise rejection: nope"],
      ["error", "Unhandled promise rejection: plain"],
    ]);
  });

  it("what is written before the IPC is there waits for it", async () => {
    const p = page(false);
    p.run(`console.log("early")`);
    await p.settle();
    expect(p.posted).toHaveLength(0);
    p.window.__TAURI_INTERNALS__ = p.ipc;
    p.run(`console.log("later")`);
    await p.settle(60);
    expect(p.entries().map((e) => e.message)).toEqual(["early", "later"]);
  });

  it("runs once per document, and keeps the page's own console working", async () => {
    const p = page();
    p.run(`var seen = []; var original = console.log; console.log = function () { seen.push(arguments[0]); original.apply(console, arguments); }`);
    p.window.eval(SCRIPT);
    p.run(`console.log("once")`);
    await p.settle();
    expect(p.entries().map((e) => e.message)).toEqual(["once"]);
    expect(p.run("seen")).toEqual(["once"]);
  });

  it("a huge message crosses cut, and the console keeps at most its own cut", async () => {
    const p = page();
    p.run(`console.log("x".repeat(100000))`);
    await p.settle();
    const [posted] = p.entries();
    expect(posted!.message.length).toBe(WebConsole.MAX_MESSAGE_CHARS + 1);
    const console = new WebConsole(WebConsole.MAX_ENTRIES, inlinePatternMatcher);
    recordInConsole(console, { kind: "console", entries: p.entries() });
    const [kept] = await console.read();
    expect(kept!.message).toBe(`${"x".repeat(WebConsole.MAX_MESSAGE_CHARS)}…`);
  });

  it("a page that writes without end only sends the newest thousand", async () => {
    const p = page();
    p.run(`for (var i = 0; i < 1500; i++) console.log("m" + i)`);
    await p.settle();
    const messages = p.entries().map((e) => e.message);
    expect(messages).toHaveLength(1000);
    expect(messages[0]).toBe("m500");
  });

  it("leaves before the document goes away", async () => {
    const p = page();
    p.run(`console.log("bye"); window.dispatchEvent(new window.Event("pagehide"))`);
    expect(p.entries().map((e) => e.message)).toEqual(["bye"]);
  });
});
