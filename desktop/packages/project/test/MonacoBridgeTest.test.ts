/**
 * The bridge to the Mac's Monaco pages: a real iframe of the test's window, with a stand-in page that has
 * the Mac's functions and posts as the Mac's pages do (`window.webkit.messageHandlers.X.postMessage`), since jsdom
 * cannot run Monaco itself. The last cases read the Mac's HTML: what the bridge calls is what the pages declare.
 */
import { readFileSync } from "node:fs";
import { resolve } from "node:path";
import { act, cleanup, fireEvent, render } from "@testing-library/react";
import { createElement } from "react";
import { afterEach, describe, expect, it, vi } from "vitest";
import {
  MONACO_HANDLERS,
  MONACO_PAGE_FILES,
  MONACO_PAGE_FUNCTIONS,
  MonacoBridge,
  type MonacoEvents,
  MonacoFrame,
  type MonacoPage,
  iframeFrame,
  messageHandlersSource,
  monacoLanguageFor,
  monacoPageUrl,
} from "../src";

const MAC_RESOURCES = resolve(import.meta.dirname, "..", "..", "..", "..", "apple", "Shared", "Monaco", "Resources");

/** The stand-in page: the Mac's functions, recording their calls in `calls`, and `editor` as a `let`. */
const STAND_IN = `
var calls = [];
let editor = null;
let lineChanges = 3;
let diffIndex = -1;
function initEditor(config) {
  calls.push(["initEditor", config.language, config.readOnly]);
  editor = {
    getValue: function () { return "texto sin guardar"; },
    updateOptions: function (options) { window.editorOptions = JSON.stringify(options); },
  };
  setTimeout(function () { window.webkit.messageHandlers.monacoReady.postMessage({}); }, 0);
}
var revision = 0;
function setContent(content, viewState, r) { revision = r; calls.push(["setContent", content, viewState]); }
function getViewState() { return '{"cursor":1}'; }
function setLanguage(language) { calls.push(["setLanguage", language]); }
function setTheme(theme) { calls.push(["setTheme", theme]); }
function revealLine(line, column) { calls.push(["revealLine", line, column]); }
function revealRange(a, b, c, d) { calls.push(["revealRange", a, b, c, d]); }
function getEditorState() {
  return JSON.stringify({ line: 4, column: 2, selection_start_line: 4, selection_start_column: 2,
    selection_end_line: 5, selection_end_column: 7, selected_text: "hola", language: "typescript" });
}
var diffText = "";
function setDiffContent(original, modified, r) { calls.push(["setDiffContent", original, modified]); diffText = modified; revision = r; }
var modifiedModel = { getValue: () => diffText };
function userTypes(text) { diffText += text; window.webkit.messageHandlers.monacoModified.postMessage({ text: diffText, revision: revision }); }
function setSideBySide(enabled) { calls.push(["setSideBySide", enabled]); }
function navigateNextDiff() { diffIndex = (diffIndex + 1) % lineChanges; return JSON.stringify({ index: diffIndex, total: lineChanges }); }
function navigatePrevDiff() { diffIndex = diffIndex <= 0 ? lineChanges - 1 : diffIndex - 1; return JSON.stringify({ index: diffIndex, total: lineChanges }); }
function resetDiffNavigation() { calls.push(["resetDiffNavigation"]); diffIndex = -1; }
function userSaves(text) { window.webkit.messageHandlers.monacoSave.postMessage({ text: text, revision: revision }); }
function userEdits() { window.webkit.messageHandlers.monacoModified.postMessage({ text: "texto sin guardar", revision: revision }); }
`;

const frames: HTMLIFrameElement[] = [];
const stops: (() => void)[] = [];

afterEach(() => {
  cleanup();
  for (const stop of stops.splice(0)) stop();
  for (const frame of frames.splice(0)) frame.remove();
});

/** An iframe with the stand-in page loaded. */
function standInFrame(): HTMLIFrameElement {
  const iframe = document.createElement("iframe");
  document.body.appendChild(iframe);
  frames.push(iframe);
  iframeFrame(iframe).run(STAND_IN);
  return iframe;
}

function calls(iframe: HTMLIFrameElement): unknown[][] {
  return (iframe.contentWindow as unknown as { calls: unknown[][] }).calls;
}

/** A listening bridge for a page (connected by each case, so it can send before). */
function bridgeOn(page: MonacoPage = "editor", events: MonacoEvents = {}) {
  const bridge = new MonacoBridge(page, window, events);
  stops.push(bridge.listen());
  return bridge;
}

describe("MonacoBridge", () => {
  it("connects like the Mac: the handlers go in, then initEditor with the config", async () => {
    const iframe = standInFrame();
    const onReady = vi.fn();
    const bridge = bridgeOn("editor", { onReady });
    bridge.connect(iframeFrame(iframe), { language: "typescript", readOnly: false });

    const handlers = (iframe.contentWindow as unknown as { webkit: { messageHandlers: Record<string, unknown> } }).webkit
      .messageHandlers;
    expect(Object.keys(handlers)).toEqual([...MONACO_HANDLERS]);
    expect(calls(iframe)).toEqual([["initEditor", "typescript", false]]);
    expect(bridge.ready).toBe(false);
    await vi.waitFor(() => expect(onReady).toHaveBeenCalledTimes(1));
    expect(bridge.ready).toBe(true);
  });

  it("keeps the commands sent before the page is ready, in order, and runs them when it is", async () => {
    const iframe = standInFrame();
    const bridge = bridgeOn();
    bridge.setContent("primera");
    bridge.connect(iframeFrame(iframe), { language: "plaintext" });
    bridge.setLanguage("rust");
    bridge.setContent("fn main() {}", '{"cursor":3}');
    bridge.revealRange(2, 0);
    expect(calls(iframe)).toEqual([["initEditor", "plaintext", undefined]]);

    await vi.waitFor(() => expect(bridge.ready).toBe(true));
    expect(calls(iframe).slice(1)).toEqual([
      ["setContent", "primera", null],
      ["setLanguage", "rust"],
      ["setContent", "fn main() {}", '{"cursor":3}'],
      ["revealRange", 2, 1, 0, 0],
    ]);

    bridge.setTheme("vs");
    bridge.revealLine(7, 3);
    bridge.revealRange(0, 1);
    expect(calls(iframe).slice(5)).toEqual([
      ["setTheme", "vs"],
      ["revealLine", 7, 3],
    ]);
  });

  it("answers the questions once ready, and nothing before", async () => {
    const iframe = standInFrame();
    const bridge = bridgeOn();
    bridge.connect(iframeFrame(iframe));
    expect(await bridge.getEditorState()).toBeUndefined();
    expect(await bridge.currentContent()).toBeUndefined();

    await vi.waitFor(() => expect(bridge.ready).toBe(true));
    expect(await bridge.getEditorState()).toEqual({
      line: 4,
      column: 2,
      selectionStartLine: 4,
      selectionStartColumn: 2,
      selectionEndLine: 5,
      selectionEndColumn: 7,
      selectedText: "hola",
      language: "typescript",
    });
    expect(await bridge.getViewState()).toBe('{"cursor":1}');
    // `editor` is a `let` of the page, not a property of its window: it is read in the page's own scope.
    expect(await bridge.currentContent()).toBe("texto sin guardar");
  });

  it("passes the page's save and modified messages on", async () => {
    const iframe = standInFrame();
    const onSave = vi.fn();
    const onModified = vi.fn();
    const bridge = bridgeOn("editor", { onSave, onModified });
    bridge.connect(iframeFrame(iframe));
    await vi.waitFor(() => expect(bridge.ready).toBe(true));

    const page = iframe.contentWindow as unknown as { userSaves(text: string): void; userEdits(): void };
    page.userEdits();
    page.userSaves("contenido nuevo\n");
    await vi.waitFor(() => expect(onSave).toHaveBeenCalledWith("contenido nuevo\n"));
    expect(onModified).toHaveBeenCalledTimes(1);
  });

  it("tells the diff's edits, but not one of the text it had before", async () => {
    const iframe = standInFrame();
    const onModified = vi.fn();
    const bridge = bridgeOn("diff", { onModified });
    bridge.connect(iframeFrame(iframe), { language: "go" });
    bridge.setDiffContent("a\n", "b\n");
    await vi.waitFor(() => expect(bridge.ready).toBe(true));
    expect(bridge.editedModifiedContent()).toBeUndefined();
    const page = iframe.contentWindow as unknown as { userTypes(text: string): void };
    page.userTypes("c");
    // Read before the page's message arrives.
    expect(bridge.editedModifiedContent()).toBe("b\nc");
    bridge.setDiffContent("x\n", "y\n");
    await new Promise((resolve) => setTimeout(resolve, 20));
    expect(onModified).not.toHaveBeenCalled();
    expect(bridge.editedModifiedContent()).toBeUndefined();
    page.userTypes("z");
    await vi.waitFor(() => expect(onModified).toHaveBeenCalledTimes(1));
  });

  it("does not save over a file the text of the one before it", async () => {
    const iframe = standInFrame();
    const onSave = vi.fn();
    const onModified = vi.fn();
    const bridge = bridgeOn("editor", { onSave, onModified });
    bridge.connect(iframeFrame(iframe), { language: "go" });
    bridge.setContent("a\n");
    await vi.waitFor(() => expect(bridge.ready).toBe(true));
    const page = iframe.contentWindow as unknown as { userSaves(text: string): void; userEdits(): void };
    page.userEdits();
    page.userSaves("a, typed\n");
    bridge.setContent("b\n");
    page.userSaves("b, typed\n");
    await vi.waitFor(() => expect(onSave).toHaveBeenCalled());
    expect(onSave.mock.calls).toEqual([["b, typed\n"]]);
    expect(onModified).not.toHaveBeenCalled();
  });

  it("drives the diff page: content, side by side, navigation", async () => {
    const iframe = standInFrame();
    const bridge = bridgeOn("diff");
    bridge.connect(iframeFrame(iframe), { language: "go" });
    expect(await bridge.navigateNextDiff()).toEqual({ index: -1, total: 0 });
    bridge.setDiffContent("a\n", "b\n");
    await vi.waitFor(() => expect(bridge.ready).toBe(true));

    bridge.setSideBySide(false);
    expect(await bridge.navigateNextDiff()).toEqual({ index: 0, total: 3 });
    expect(await bridge.navigateNextDiff()).toEqual({ index: 1, total: 3 });
    expect(await bridge.navigatePrevDiff()).toEqual({ index: 0, total: 3 });
    expect(await bridge.navigatePrevDiff()).toEqual({ index: 2, total: 3 });
    bridge.resetDiffNavigation();
    expect(calls(iframe).slice(1)).toEqual([["setDiffContent", "a\n", "b\n"], ["setSideBySide", false], ["resetDiffNavigation"]]);
  });

  it("takes only its own channel's messages: two editors never mix", async () => {
    const first = standInFrame();
    const second = standInFrame();
    const firstSaves = vi.fn();
    const secondSaves = vi.fn();
    const one = bridgeOn("editor", { onSave: firstSaves });
    const two = bridgeOn("editor", { onSave: secondSaves });
    expect(one.channel).not.toBe(two.channel);
    one.connect(iframeFrame(first));
    two.connect(iframeFrame(second));
    await vi.waitFor(() => expect(one.ready && two.ready).toBe(true));

    (second.contentWindow as unknown as { userSaves(text: string): void }).userSaves("del segundo");
    window.postMessage({ koeMonaco: "monacoSave", channel: "otro", body: "ajeno" }, "*");
    await vi.waitFor(() => expect(secondSaves).toHaveBeenCalledWith("del segundo"));
    expect(firstSaves).not.toHaveBeenCalled();
  });

  it("waits for the page again after it reloads, and stops when told", async () => {
    const iframe = standInFrame();
    const onSave = vi.fn();
    const bridge = new MonacoBridge("editor", window, { onSave });
    const stop = bridge.listen();
    bridge.connect(iframeFrame(iframe));
    await vi.waitFor(() => expect(bridge.ready).toBe(true));

    bridge.connect(iframeFrame(iframe));
    expect(bridge.ready).toBe(false);
    await vi.waitFor(() => expect(bridge.ready).toBe(true));

    stop();
    (iframe.contentWindow as unknown as { userSaves(text: string): void }).userSaves("tarde");
    await new Promise((done) => setTimeout(done, 20));
    expect(onSave).not.toHaveBeenCalled();
  });

  it("names a function the page does not have", () => {
    const iframe = document.createElement("iframe");
    document.body.appendChild(iframe);
    frames.push(iframe);
    expect(() => iframeFrame(iframe).call("initEditor", {})).toThrow("initEditor");
  });
});

describe("MonacoFrame", () => {
  it("holds the page in a same-origin iframe, connects it when it loads and hands out its bridge", async () => {
    let bridge: MonacoBridge | undefined;
    const onReady = vi.fn();
    const onSave = vi.fn();
    const view = render(
      createElement(MonacoFrame, {
        page: "diff",
        config: { language: "go" },
        events: { onReady, onSave },
        onBridge: (b) => (bridge = b),
      }),
    );
    const iframe = view.container.querySelector("iframe")!;
    expect(iframe.getAttribute("src")).toBe("/monaco/monaco-diff.html");
    expect(bridge?.page).toBe("diff");

    iframeFrame(iframe).run(STAND_IN);
    act(() => {
      fireEvent.load(iframe);
    });
    expect(calls(iframe)).toEqual([["initEditor", "go", undefined]]);
    await vi.waitFor(() => expect(onReady).toHaveBeenCalledTimes(1));
    // Ready, Monaco's own context menu goes off: the window's edit menu is the one shown.
    expect((iframe.contentWindow as unknown as { editorOptions?: string }).editorOptions).toBe('{"contextmenu":false}');
    bridge!.setDiffContent("x", "y");
    expect(calls(iframe).at(-1)).toEqual(["setDiffContent", "x", "y"]);
    (iframe.contentWindow as unknown as { userSaves(text: string): void }).userSaves("guardado");
    await vi.waitFor(() => expect(onSave).toHaveBeenCalledWith("guardado"));

    view.unmount();
    expect(bridge).toBeUndefined();
  });
});

describe("the Mac's pages", () => {
  for (const page of ["editor", "diff"] as const) {
    const html = readFileSync(resolve(MAC_RESOURCES, MONACO_PAGE_FILES[page]), "utf8");

    it(`${MONACO_PAGE_FILES[page]} declares every function the bridge calls`, () => {
      for (const name of MONACO_PAGE_FUNCTIONS[page]) expect(html).toMatch(new RegExp(`function ${name}\\(`));
    });

    it(`${MONACO_PAGE_FILES[page]} posts only to the handlers the bridge stands in for, and loads vs/ relatively`, () => {
      const used = [...html.matchAll(/window\.webkit\.messageHandlers\.(\w+)/g)].map((m) => m[1]);
      expect(used.length).toBeGreaterThan(0);
      for (const name of used) expect(MONACO_HANDLERS).toContain(name);
      expect(html).toContain('<script src="vs/loader.js"></script>');
    });
  }

  it("is reached under /monaco/ of the window's origin", () => {
    expect(monacoPageUrl("editor")).toBe("/monaco/monaco-editor.html");
    expect(monacoPageUrl("diff")).toBe("/monaco/monaco-diff.html");
  });

  it("the stand-in handlers post with the channel", () => {
    expect(messageHandlersSource("c-1")).toContain('"c-1"');
  });
});

describe("monacoLanguageFor (the Mac's languageForFile)", () => {
  it.each([
    ["src/main.swift", "swift"],
    ["app.JSX", "javascript"],
    ["index.tsx", "typescript"],
    ["a/b/c.py", "python"],
    ["lib.rs", "rust"],
    ["build.gradle.kts", "kotlin"],
    ["x.hpp", "cpp"],
    ["Info.plist", "xml"],
    ["ci.yml", "yaml"],
    ["README.md", "markdown"],
    ["run.zsh", "shell"],
    ["Dockerfile", "dockerfile"],
    ["base.dockerfile", "dockerfile"],
    ["Makefile", "plaintext"],
    [".gitignore", "plaintext"],
    ["notas.txt", "plaintext"],
  ])("%s → %s", (name, language) => {
    expect(monacoLanguageFor(name)).toBe(language);
  });
});
