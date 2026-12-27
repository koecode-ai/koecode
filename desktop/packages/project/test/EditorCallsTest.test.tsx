/*
 * The engine's `editor.*` calls: `editor.open_file` opens the session's Files tab with the file and selects
 * the range, answering the absolute path, or an error for a file that is not there, a folder or a path outside the
 * session's folder (the engine's `files.read` says so); `editor.state` answers what the Files tab on screen shows, or
 * `open: false`. The whole window with the sessions and the project features over its two engine doubles with
 * the fake engine's files; the calls go through the app's own device dispatcher, as a connection hands them. Monaco is
 * a stand-in page in a real iframe (jsdom cannot run Monaco itself). The chat's «Abrir en Archivos» (`openInFiles`, the
 * destination `OPEN_FILE_TARGET_ID`) lands in the same opener.
 */
import { type DeviceAnswer, OWN_ENGINE_ID, type RpcFields } from "@koe/koewire-client";
import { openInFiles, sessionsFeature, useOpenInFiles } from "@koe/sessions";
import { AppProvider, OPEN_FILE_TARGET_ID } from "@koe/shell";
import { type SessionRef, sessionRef } from "@koe/state";
import { KoeValue, RpcMethods } from "@koecode/koewire";
import { act, cleanup, fireEvent, renderHook } from "@testing-library/react";
import type { ReactNode } from "react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { type Mounted, REMOTE, SHARED, all, mount, one, twoEngines } from "../../shell/test/support";
import { EDITOR_MISSING_PATH, editorViewsOf, filesMemoryOf, iframeFrame, normalizePath, projectFeature, relativePath, resolvePath, setTerminalEnvironment } from "../src/index";
import { FakeFiles, installFiles } from "../src/testing/index";

const OWN_MAIN = sessionRef(OWN_ENGINE_ID, SHARED);
const REMOTE_MAIN = sessionRef(REMOTE, SHARED);
const ROOT = "/Users/dev/app main";
const REMOTE_ROOT = "/Users/dev/remote api";
const MAIN_TS = `${ROOT}/src/main.ts`;

/** The stand-in of `monaco-editor.html`, recording `revealRange` and answering `getEditorState` with `state`. */
const STAND_IN = `
var calls = [];
var value = "";
var state = null;
let editor = null;
function initEditor(config) {
  editor = { getValue: function () { return value; } };
  setTimeout(function () { window.webkit.messageHandlers.monacoReady.postMessage({}); }, 0);
}
function setContent(content, viewState) { calls.push(["setContent", content]); value = content; }
function getViewState() { return "{}"; }
function setLanguage(language) { calls.push(["setLanguage", language]); }
function setTheme(theme) {}
function revealLine() {}
function revealRange(startLine, startColumn, endLine, endColumn) { calls.push(["revealRange", startLine, startColumn, endLine, endColumn]); }
function getEditorState() { return state === null ? null : JSON.stringify(state); }
`;

interface Page {
  calls: unknown[][];
  state: Record<string, unknown> | null;
}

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

interface Rig {
  readonly m: Mounted;
  settle(): Promise<void>;
  select(ref: SessionRef, tab?: string): Promise<void>;
  call(method: string, params: Record<string, unknown>, engineId?: string): Promise<DeviceAnswer>;
  /** The Monaco page of the Files tab, loaded with the stand-in the first time it is asked for. */
  page(): Promise<Page>;
}

async function setUp(): Promise<Rig> {
  const engines = await twoEngines();
  const m = await mount({ features: [sessionsFeature, projectFeature], engines });
  setTerminalEnvironment(m.app.client, { keyboard: "pc" });
  installFiles(
    m.engines.own.host,
    new FakeFiles().seed({ [MAIN_TS]: "export const a = 1;\nexport const b = 2;\n", [`${ROOT}/README.md`]: "# app\n", [`${ROOT}/docs/guide.md`]: "guide\n" }),
  );
  installFiles(m.engines.remote.host, new FakeFiles().seed({ [`${REMOTE_ROOT}/src/main.ts`]: "remote\n" }));
  const stop = m.app.start();
  afterEachStops.push(stop);
  const once = async () => {
    await m.settle();
    await new Promise((resolve) => setTimeout(resolve, 0));
    await m.settle();
  };
  const settle = async () => {
    for (let i = 0; i < 4; i++) await act(once);
  };
  let loaded: { iframe: HTMLIFrameElement; page: Page } | undefined;
  return {
    m,
    settle,
    async select(ref, tab) {
      act(() => m.app.navigation.select(ref));
      await settle();
      if (tab !== undefined) {
        fireEvent.click(one(m.container, `.koe-session-rail [data-tab="${tab}"]`));
        await settle();
      }
    },
    async call(method, params, engineId = OWN_ENGINE_ID) {
      const fields: RpcFields = new Map(Object.entries(params).map(([key, value]) => [key, KoeValue.of(value)]));
      let answer: DeviceAnswer | undefined;
      await act(async () => {
        answer = await m.app.composition.protocol.deviceRpc.answer(engineId, method, fields, new AbortController().signal);
      });
      await settle();
      if (answer === undefined) throw new Error("no answer");
      return answer;
    },
    async page() {
      const iframe = one(m.container, ".koe-files-editor iframe") as HTMLIFrameElement;
      if (loaded?.iframe !== iframe) {
        iframeFrame(iframe).run(STAND_IN);
        act(() => {
          fireEvent.load(iframe);
        });
        await settle();
        loaded = { iframe, page: iframe.contentWindow as unknown as Page };
      }
      return loaded.page;
    },
  };
}

const afterEachStops: (() => void)[] = [];
afterEach(() => {
  for (const stop of afterEachStops.splice(0)) stop();
});

/** A result's fields as plain values. */
function fields(answer: DeviceAnswer): Record<string, unknown> {
  if (answer.kind !== "result") throw new Error(`not a result: ${JSON.stringify(answer)}`);
  return Object.fromEntries([...answer.value].map(([key, value]) => [key, plain(value)]));
}

function plain(value: KoeValue): unknown {
  switch (value.kind) {
    case "obj":
      return Object.fromEntries([...value.value].map(([key, v]) => [key, plain(v)]));
    case "arr":
      return value.value.map(plain);
    case "int":
      return Number(value.value);
    default:
      return "value" in value ? value.value : null;
  }
}

const error = (answer: DeviceAnswer) => (answer.kind === "error" ? { code: answer.code, message: answer.message } : answer);
const selectedTab = (r: Rig) => r.m.container.querySelector('.koe-session-rail [aria-selected="true"]')?.getAttribute("data-tab");
const fileTabs = (r: Rig) =>
  all(r.m.container, ".koe-files-tabs [data-strip-tab]").map((tab) => [tab.dataset["stripTab"], tab.getAttribute("aria-selected") === "true"]);

describe("EditorCallsTest", () => {
  it("editor.open_file with a relative path opens the session's Files tab on the file, selects the range and answers its absolute path", async () => {
    const r = await setUp();
    await r.select(OWN_MAIN);
    expect(selectedTab(r)).not.toBe("files");

    const answer = await r.call("editor.open_file", { session_id: SHARED, path: "./src/../src/main.ts", line: 2, column: 3, end_line: 2, end_column: 9 });
    expect(fields(answer)).toEqual({ resolved_path: MAIN_TS });
    expect(selectedTab(r)).toBe("files");
    expect(fileTabs(r)).toEqual([[MAIN_TS, true]]);
    // The engine was asked for the file once: the tab shows the read the call made.
    expect(r.m.engines.own.host.callsOf(RpcMethods.FilesRead.name).map((c) => c.paramsOf(RpcMethods.FilesRead))).toEqual([{ sessionId: SHARED, path: MAIN_TS }]);

    const page = await r.page();
    await r.settle();
    expect(page.calls).toContainEqual(["setContent", "export const a = 1;\nexport const b = 2;\n"]);
    expect(page.calls.filter((c) => c[0] === "revealRange")).toEqual([["revealRange", 2, 3, 2, 9]]);

    // An absolute path, already open, with only a line: the cursor goes there; the tab is the same.
    const again = await r.call("editor.open_file", { session_id: SHARED, path: MAIN_TS, line: 1 });
    expect(fields(again)).toEqual({ resolved_path: MAIN_TS });
    await r.settle();
    expect(fileTabs(r)).toEqual([[MAIN_TS, true]]);
    expect(page.calls.filter((c) => c[0] === "revealRange")).toEqual([
      ["revealRange", 2, 3, 2, 9],
      ["revealRange", 1, 1, 0, 0],
    ]);
  });

  it("a file outside the session's folder that the agent opened shows and saves as one of the folder's; opened again, it shows what the engine has now", async () => {
    const r = await setUp();
    const outside = "/Users/dev/private/notes.md";
    const files = installFiles(r.m.engines.own.host, new FakeFiles().seed({ [outside]: "before\n", [`${ROOT}/README.md`]: "# app\n" }));
    files.opened.add(outside);
    expect(fields(await r.call("editor.open_file", { session_id: SHARED, path: outside }))).toEqual({ resolved_path: outside });
    expect(fileTabs(r)).toEqual([[outside, true]]);
    const model = filesMemoryOf(r.m.app.client).model(OWN_MAIN, ROOT, () => {
      throw new Error("the session has its files");
    });
    await act(async () => {
      model.markModified(outside);
      expect(await model.save(outside, "saved\n")).toBe(true);
    });
    expect(files.writes).toEqual([{ path: outside, content: "saved\n" }]);

    files.write({ sessionId: SHARED, path: outside, content: "by the agent\n" });
    await r.call("editor.open_file", { session_id: SHARED, path: outside });
    expect(fileTabs(r)).toEqual([[outside, true]]);
    expect(model.snapshot.open[0]!.view).toMatchObject({ kind: "text", saved: "by the agent\n" });
  });

  it("the file is opened from another tab or another session, and kept in the session's memory", async () => {
    const r = await setUp();
    await r.select(REMOTE_MAIN);
    const answer = await r.call("editor.open_file", { session_id: SHARED, path: "README.md" });
    expect(fields(answer)).toEqual({ resolved_path: `${ROOT}/README.md` });
    // The window goes to the session asked for, on its Files tab.
    expect(r.m.app.context.selectedSession()).toEqual(OWN_MAIN);
    expect(selectedTab(r)).toBe("files");
    expect(fileTabs(r)).toEqual([[`${ROOT}/README.md`, true]]);
  });

  it("a file that is not there, a folder, a path outside the session's folder and a call without what it needs are errors; nothing opens", async () => {
    const r = await setUp();
    await r.select(OWN_MAIN);
    expect(error(await r.call("editor.open_file", { session_id: SHARED, path: "src/nada.ts" }))).toEqual({ code: "not_found", message: `file not found: ${ROOT}/src/nada.ts` });
    expect(error(await r.call("editor.open_file", { session_id: SHARED, path: "docs" }))).toEqual({ code: "invalid_params", message: `path is a directory: ${ROOT}/docs` });
    // Outside: the engine refuses it with invalid_params and its text, which the answer carries.
    const outside = error(await r.call("editor.open_file", { session_id: SHARED, path: "../../etc/passwd" }));
    expect(outside).toMatchObject({ code: "invalid_params" });
    expect((outside as { message: string }).message).toContain("/Users/etc/passwd");
    expect(error(await r.call("editor.open_file", { session_id: SHARED }))).toEqual({ code: "invalid_params", message: EDITOR_MISSING_PATH });
    expect(error(await r.call("editor.open_file", { path: "README.md" }))).toMatchObject({ code: "invalid_params" });
    expect(error(await r.call("editor.open_file", { session_id: "0e3b9f6c-2222-4a2b-9c3d-000000000000", path: "README.md" }))).toMatchObject({ code: "not_found" });
    expect(selectedTab(r)).not.toBe("files");
  });

  it("the same session id on two engines: each engine's call opens its own session's file", async () => {
    const r = await setUp();
    const answer = await r.call("editor.open_file", { session_id: SHARED, path: "src/main.ts" }, REMOTE);
    expect(fields(answer)).toEqual({ resolved_path: `${REMOTE_ROOT}/src/main.ts` });
    expect(r.m.app.context.selectedSession()).toEqual(REMOTE_MAIN);
    expect(fileTabs(r)).toEqual([[`${REMOTE_ROOT}/src/main.ts`, true]]);
    expect(r.m.engines.own.host.callsOf(RpcMethods.FilesRead.name)).toEqual([]);
  });

  it("editor.state answers the open file, its language, the cursor and the selection; open: false with no file or the tab not on screen", async () => {
    const r = await setUp();
    await r.select(OWN_MAIN);
    // No Files tab on screen.
    expect(fields(await r.call("editor.state", { session_id: SHARED }))).toEqual({ open: false });

    // On screen, no file open.
    await r.select(OWN_MAIN, "files");
    expect(editorViewsOf(r.m.app.client).view(OWN_MAIN)).toBeDefined();
    expect(fields(await r.call("editor.state", { session_id: SHARED }))).toEqual({ open: false });

    await r.call("editor.open_file", { session_id: SHARED, path: "src/main.ts" });
    const page = await r.page();
    page.state = {
      line: 2,
      column: 9,
      selection_start_line: 2,
      selection_start_column: 1,
      selection_end_line: 2,
      selection_end_column: 9,
      selected_text: "export c",
      language: "typescript",
    };
    expect(fields(await r.call("editor.state", { session_id: SHARED }))).toEqual({
      open: true,
      path: MAIN_TS,
      relative_path: "src/main.ts",
      language: "typescript",
      cursor: { line: 2, column: 9 },
      selection: { start: { line: 2, column: 1 }, end: { line: 2, column: 9 }, is_empty: false, text: "export c" },
    });

    // Nothing selected: the selection is the cursor.
    page.state = { ...page.state, selection_start_column: 9, selected_text: "" };
    expect(fields(await r.call("editor.state", { session_id: SHARED }))).toMatchObject({
      selection: { start: { line: 2, column: 9 }, end: { line: 2, column: 9 }, is_empty: true, text: "" },
    });

    // The other engine's session with the same id has no editor on screen.
    expect(fields(await r.call("editor.state", { session_id: SHARED }, REMOTE))).toEqual({ open: false });

    // Another tab: the Files tab is not on screen any more.
    fireEvent.click(one(r.m.container, '.koe-session-rail [data-tab="agent"]'));
    await r.settle();
    expect(editorViewsOf(r.m.app.client).view(OWN_MAIN)).toBeUndefined();
    expect(fields(await r.call("editor.state", { session_id: SHARED }))).toEqual({ open: false });
  });

  it("before Monaco is ready, editor.state gives the file and its language only (the Mac's)", async () => {
    const r = await setUp();
    await r.call("editor.open_file", { session_id: SHARED, path: "src/main.ts" });
    // The page never loads the stand-in here: no editor state.
    expect(fields(await r.call("editor.state", { session_id: SHARED }))).toEqual({ open: true, path: MAIN_TS, relative_path: "src/main.ts", language: "typescript" });
  });
});

describe("the chat's «Abrir en Archivos»", () => {
  it("a relative path with a line opens the session's Files tab on the file and reveals its line, as editor.open_file does", async () => {
    const r = await setUp();
    await r.select(OWN_MAIN);
    expect(selectedTab(r)).not.toBe("files");

    let opened = false;
    act(() => {
      opened = openInFiles(r.m.app.context, OWN_MAIN, "src/main.ts", 2);
    });
    expect(opened).toBe(true);
    await r.settle();
    expect(selectedTab(r)).toBe("files");
    expect(fileTabs(r)).toEqual([[MAIN_TS, true]]);
    expect(r.m.engines.own.host.callsOf(RpcMethods.FilesRead.name).map((c) => c.paramsOf(RpcMethods.FilesRead))).toEqual([{ sessionId: SHARED, path: MAIN_TS }]);
    const page = await r.page();
    await r.settle();
    expect(page.calls).toContainEqual(["setContent", "export const a = 1;\nexport const b = 2;\n"]);
    expect(page.calls.filter((c) => c[0] === "revealRange")).toEqual([["revealRange", 2, 1, 0, 0]]);

    // The engine's call lands in the same opener: the same tab, the range revealed again.
    await r.call("editor.open_file", { session_id: SHARED, path: "src/main.ts", line: 1 });
    expect(fileTabs(r)).toEqual([[MAIN_TS, true]]);
    expect(page.calls.filter((c) => c[0] === "revealRange")).toEqual([
      ["revealRange", 2, 1, 0, 0],
      ["revealRange", 1, 1, 0, 0],
    ]);
  });

  it("useOpenInFiles opens from a component, on its own engine's session, and without a line reveals nothing", async () => {
    const r = await setUp();
    await r.select(OWN_MAIN);
    const wrapper = ({ children }: { children?: ReactNode }) => <AppProvider app={r.m.app}>{children}</AppProvider>;
    const { result: hook } = renderHook(() => useOpenInFiles(), { wrapper });
    act(() => {
      expect(hook.current(REMOTE_MAIN, "src/main.ts")).toBe(true);
    });
    await r.settle();
    expect(r.m.app.context.selectedSession()).toEqual(REMOTE_MAIN);
    expect(selectedTab(r)).toBe("files");
    expect(fileTabs(r)).toEqual([[`${REMOTE_ROOT}/src/main.ts`, true]]);
    expect(r.m.engines.own.host.callsOf(RpcMethods.FilesRead.name)).toEqual([]);
    const page = await r.page();
    await r.settle();
    expect(page.calls.filter((c) => c[0] === "revealRange")).toEqual([]);
  });

  it("a session that is gone or data that is not a file goes nowhere; a file that is not there opens nothing", async () => {
    const r = await setUp();
    await r.select(OWN_MAIN);
    const gone = sessionRef(OWN_ENGINE_ID, "0e3b9f6c-2222-4a2b-9c3d-000000000000");
    expect(r.m.app.context.canNavigate({ kind: "target", targetId: OPEN_FILE_TARGET_ID, data: { engineId: OWN_ENGINE_ID, sessionId: SHARED, path: "README.md" } })).toBe(true);
    expect(openInFiles(r.m.app.context, gone, "README.md", 1)).toBe(false);
    for (const data of [null, { engineId: OWN_ENGINE_ID, sessionId: SHARED }, { engineId: OWN_ENGINE_ID, sessionId: SHARED, path: "" }, { engineId: OWN_ENGINE_ID, sessionId: SHARED, path: "README.md", line: 0 }]) {
      expect(r.m.app.context.navigate({ kind: "target", targetId: OPEN_FILE_TARGET_ID, data })).toBe(false);
    }
    act(() => {
      openInFiles(r.m.app.context, OWN_MAIN, "src/nada.ts", 3);
    });
    await r.settle();
    expect(selectedTab(r)).not.toBe("files");
  });
});

describe("the paths of editor.*", () => {
  it("resolves relative paths from the session's folder, normalizes them, and gives the name for a file outside", () => {
    expect(normalizePath("/a//b/./c/../d/")).toBe("/a/b/d");
    expect(normalizePath("/../..")).toBe("/");
    expect(resolvePath("/r/app", "src/x.ts")).toBe("/r/app/src/x.ts");
    expect(resolvePath("/r/app", "../other/y.ts")).toBe("/r/other/y.ts");
    expect(resolvePath("/r/app", "/etc/hosts")).toBe("/etc/hosts");
    // A Windows engine: inside the folder as the tree names it, outside as the engine gave it.
    expect(resolvePath("C:\\r\\app", "src/x.ts")).toBe("C:\\r\\app/src/x.ts");
    expect(resolvePath("C:\\r\\app", "c:\\r\\app\\src\\x.ts")).toBe("C:\\r\\app/src/x.ts");
    expect(resolvePath("C:\\r\\app", "C:\\r\\application\\y.ts")).toBe("C:\\r\\application\\y.ts");
    expect(relativePath("C:\\r\\app", "D:\\notes\\y.md")).toBe("y.md");
    expect(relativePath("/r/app", "/r/app/src/x.ts")).toBe("src/x.ts");
    expect(relativePath("/r/app/", "/r/app/x.ts")).toBe("x.ts");
    expect(relativePath("/r/app", "/r/application/x.ts")).toBe("x.ts");
    expect(relativePath("/r/app", "/etc/hosts")).toBe("hosts");
  });
});
