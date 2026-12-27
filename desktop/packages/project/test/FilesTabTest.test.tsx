/*
 * The Files tab on screen: the tree as the engine
 * lists it with the git colours, the viewer of each `kind`, the editor's tabs, saving with the shortcut, the button
 * and Monaco's own, a failed save, and the question before closing a file with changes. The whole window with
 * the sessions and the project features, over its two engine doubles with the fake engine's files. Monaco is a
 * stand-in page in a real iframe of the test's window, with the Mac's functions (jsdom cannot run Monaco itself).
 */
import { chatImageScale } from "../src/files/ImageView";
import { OWN_ENGINE_ID } from "@koe/koewire-client";
import { sessionsFeature } from "@koe/sessions";
import { type SessionRef, sessionRef } from "@koe/state";
import { FakeRpcError, FakeSession, KoeWire, resultFields, settle } from "@koe/testing";
import { createTexts } from "@koe/texts";
import { type GitFileStatus, type Message, RpcMethods } from "@koecode/koewire";
import { act, cleanup, configure, fireEvent } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { type FakeContextMenu, type ShownContextMenu } from "../../shell/src/index";
import { type Mounted, REMOTE, SHARED, all, mount, one, twoEngines } from "../../shell/test/support";
import { FilesSystem, PdfDocuments, type PdfPage, PreviewFolder, type PreviewFolderApi, filesMemoryOf, formatBytes, gitSummariesOf, gitWatchesOf, iframeFrame, projectFeature, setTerminalEnvironment } from "../src/index";
import { FakeFiles, installFiles, fakeVersion } from "../src/testing/index";
import { EDITOR_PAGE, type EditorPage } from "./monacoStandIns";

const es = createTexts("es").t;

const OWN_MAIN = sessionRef(OWN_ENGINE_ID, SHARED);
const REMOTE_MAIN = sessionRef(REMOTE, SHARED);
/** The folder of «app main» on the own engine (the fixtures' `/Users/dev/<name>`). */
const ROOT = "/Users/dev/app main";
const REMOTE_ROOT = "/Users/dev/remote api";

/** A PNG of 3 × 2 pixels' header: the kind is the extension's, the size the window's. */
const PNG = new Uint8Array([0x89, 0x50, 0x4e, 0x47, 0x0d, 0x0a, 0x1a, 0x0a, 0, 0, 0, 13]);

/** The own engine's folder of «app main». */
const OWN_FILES: Readonly<Record<string, string | Uint8Array>> = {
  [`${ROOT}/src/main.ts`]: "export const a = 1;\n",
  [`${ROOT}/src/util/strings.rs`]: "fn main() {}\n",
  [`${ROOT}/docs/.keep`]: "",
  [`${ROOT}/README.md`]: "# app\n",
  [`${ROOT}/notas.txt`]: "notas\n",
  [`${ROOT}/logo.png`]: PNG,
  [`${ROOT}/voz.bin`]: new Uint8Array([0xff, 0xfe, 0x00, 0x80, ...new Array(2044).fill(0xff)]),
  [`${ROOT}/huge.log`]: new Uint8Array(5_000_001).fill(0x61),
};

class QuietResizeObserver {
  observe(): void {}
  disconnect(): void {}
  unobserve(): void {}
}

const systemActions = { ...FilesSystem };
/** The system actions of the menu that fail in the current test. */
let systemFailing = new Set<string>();

beforeEach(() => {
  vi.stubGlobal("ResizeObserver", QuietResizeObserver);
});

afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
  Object.assign(FilesSystem, systemActions);
});

interface Rig {
  readonly m: Mounted;
  readonly own: FakeFiles;
  readonly remote: FakeFiles;
  /** What `git.status` answers on both engines; a test changes it. */
  readonly statuses: Map<string, GitFileStatus>;
  /** What the context menu asked of the system. */
  readonly system: string[][];
  settle(): Promise<void>;
  open(ref: SessionRef): Promise<void>;
  click(selector: string, within?: Element): Promise<void>;
  /** The Monaco page, loaded with the stand-in the first time it is asked for. */
  page(): Promise<EditorPage>;
}

async function setUp(o: { keyboard?: "mac" | "pc"; statuses?: Record<string, GitFileStatus>; fresh?: boolean } = {}): Promise<Rig> {
  const engines = await twoEngines({ capabilities: o.fresh === true ? ["files_watch"] : [] });
  const m = await mount({ features: [sessionsFeature, projectFeature], engines });
  setTerminalEnvironment(m.app.client, { keyboard: o.keyboard ?? "pc" });
  const own = installFiles(m.engines.own.host, new FakeFiles().seed(OWN_FILES), o.fresh === true ? m.engines.own.link : undefined);
  const remote = installFiles(m.engines.remote.host, new FakeFiles().seed({ [`${REMOTE_ROOT}/server.go`]: "package main\n" }));
  const statuses = new Map<string, GitFileStatus>(Object.entries(o.statuses ?? {}));
  for (const host of [m.engines.own.host, m.engines.remote.host]) host.handlers.set(RpcMethods.GitStatus.name, () => resultFields(RpcMethods.GitStatus, { statuses }));
  m.engines.own.host.handlers.set(RpcMethods.GitRepos.name, () => resultFields(RpcMethods.GitRepos, { repos: [{ name: "app main", root: ROOT }] }));
  m.engines.remote.host.handlers.set(RpcMethods.GitRepos.name, () => resultFields(RpcMethods.GitRepos, { repos: [{ name: "remote api", root: REMOTE_ROOT }] }));
  const system: string[][] = [];
  const failing = new Set<string>();
  const record = (what: string) => async (value: string) => {
    system.push([what, value]);
    if (failing.has(what)) throw new Error(`no ${what}`);
  };
  Object.assign(FilesSystem, { copy: record("copy"), open: record("open"), reveal: record("reveal") });
  systemFailing = failing;

  // Each pass in its own `act`; the page's messages travel by `postMessage`, so real time passes too.
  const once = async () => {
    await settle();
    await new Promise((resolve) => setTimeout(resolve, 0));
    await settle();
  };
  const run = async () => {
    for (let i = 0; i < 4; i++) await act(once);
  };
  let loaded: { iframe: HTMLIFrameElement; page: EditorPage } | undefined;
  return {
    m,
    own,
    remote,
    statuses,
    system,
    settle: run,
    async open(ref) {
      act(() => m.app.navigation.select(ref));
      await run();
      fireEvent.click(one(m.container, '.koe-session-rail [data-tab="files"]'));
      await run();
    },
    async click(selector, within = m.container) {
      fireEvent.click(one(within as HTMLElement, selector));
      await run();
    },
    async page() {
      // A tab that shows again has a new page.
      const iframe = one(m.container, ".koe-files-editor iframe") as HTMLIFrameElement;
      if (loaded?.iframe !== iframe) {
        iframeFrame(iframe).run(EDITOR_PAGE);
        act(() => {
          fireEvent.load(iframe);
        });
        await run();
        loaded = { iframe, page: iframe.contentWindow as unknown as EditorPage };
      }
      return loaded.page;
    },
  };
}

const callsOf = (r: Rig, method: { name: string }, engine: "own" | "remote" = "own") => r.m.engines[engine].host.callsOf(method.name);
const paramsOf = <P,>(r: Rig, method: { name: string; params: unknown }, engine: "own" | "remote" = "own") =>
  callsOf(r, method, engine).map((call) => call.paramsOf(method as never) as P);
const node = (r: Rig, path: string) => one(r.m.container, `.koe-files-node[data-path="${path}"] > .koe-files-row`);
const names = (r: Rig, within: Element = r.m.container) => all(within as HTMLElement, ".koe-files-tree .koe-files-name").map((e) => e.textContent);
const tabs = (r: Rig) =>
  all(r.m.container, ".koe-files-tabs .koe-ui-tab-strip-tab").map((tab) => [
    tab.querySelector(".koe-ui-tab-strip-label")?.textContent,
    tab.dataset["selected"] !== undefined,
    tab.querySelector(".koe-ui-tab-strip-modified") !== null,
  ]);
const note = (r: Rig): string | null => r.m.container.querySelector(".koe-files-layer [data-note]")?.textContent ?? null;

async function openFile(r: Rig, path: string): Promise<void> {
  await r.click(`.koe-files-node[data-path="${path}"] > .koe-files-row`);
}

/** An event of the own engine, as it would reach the app. */
async function emit(r: Rig, message: Message): Promise<void> {
  const { host, link } = r.m.engines.own;
  const session = link.session.value;
  host.seq += 1;
  if (session instanceof FakeSession) session.emit(KoeWire.event(message, host.seq));
  await r.settle();
}

const README = `${ROOT}/README.md`;
const NOTAS = `${ROOT}/notas.txt`;
const tabName = (path: string) => `.koe-files-tabs [data-strip-tab="${path}"]`;
const tabClose = (path: string) => `.koe-files-tabs [data-strip-tab="${path}"] + .koe-ui-tab-strip-close`;

/** The context menu's double. */
const nativeMenu = (r: Rig): FakeContextMenu => r.m.app.contextMenu as FakeContextMenu;
/** The open context menu, which the window draws as it is with the app's menu piece. */
const openMenu = (r: Rig): ShownContextMenu | null => {
  expect(nativeMenu(r).isDrawn()).toBe(true);
  return nativeMenu(r).last;
};

/** Right-clicks `path`'s entry: the texts of its menu. */
async function contextMenu(r: Rig, path: string): Promise<string[]> {
  nativeMenu(r).dismiss();
  fireEvent.contextMenu(node(r, path), { clientX: 40, clientY: 60 });
  await r.settle();
  expect(openMenu(r)?.point).toEqual({ x: 40, y: 60 });
  return nativeMenu(r).texts();
}

/** Chooses the context menu's item with the text of `key`. */
async function choose(r: Rig, key: Parameters<typeof es>[0]): Promise<void> {
  act(() => nativeMenu(r).chooseText(es(key)));
  await r.settle();
}

async function pressSave(r: Rig, o: { ctrlKey?: boolean; metaKey?: boolean } = { ctrlKey: true }): Promise<void> {
  fireEvent.keyDown(one(r.m.container, ".koe-files"), { key: "s", ...o });
  await r.settle();
}

describe("FilesTabTest", () => {
  it("the tab is the Mac's `files` with its name", async () => {
    const r = await setUp();
    act(() => r.m.app.navigation.select(OWN_MAIN));
    await r.settle();
    expect(one(r.m.container, '.koe-session-rail [data-tab="files"]').getAttribute("aria-label")).toBe(es("session_tab_files"));
  });

  it("the tree is files.list of each folder in the engine's order; a folder expands and collapses, and an empty one says so", async () => {
    const r = await setUp();
    await r.open(OWN_MAIN);
    expect(paramsOf(r, RpcMethods.FilesList)).toEqual([{ sessionId: SHARED, path: ROOT }]);
    expect(names(r)).toEqual(["docs", "src", "huge.log", "logo.png", "notas.txt", "README.md", "voz.bin"]);
    expect(one(r.m.container, ".koe-files-root").textContent).toBe("app main");

    await r.click(`.koe-files-node[data-path="${ROOT}/src"] > .koe-files-row`);
    expect(paramsOf(r, RpcMethods.FilesList).at(-1)).toEqual({ sessionId: SHARED, path: `${ROOT}/src` });
    expect(names(r)).toEqual(["docs", "src", "util", "main.ts", "huge.log", "logo.png", "notas.txt", "README.md", "voz.bin"]);
    expect(node(r, `${ROOT}/src`).getAttribute("aria-expanded")).toBe("true");

    // `docs` holds only a hidden file: the engine lists nothing, and the tree says «Carpeta vacía».
    await r.click(`.koe-files-node[data-path="${ROOT}/docs"] > .koe-files-row`);
    const empty = one(r.m.container, `.koe-files-node[data-path="${ROOT}/docs"] [data-note="empty-folder"]`);
    expect(empty.textContent).toBe(es("files_empty_folder"));

    // Collapsing asks nothing; expanding again neither (the folder is known).
    const listed = callsOf(r, RpcMethods.FilesList).length;
    await r.click(`.koe-files-node[data-path="${ROOT}/src"] > .koe-files-row`);
    expect(names(r)).not.toContain("main.ts");
    await r.click(`.koe-files-node[data-path="${ROOT}/src"] > .koe-files-row`);
    expect(names(r)).toContain("main.ts");
    expect(callsOf(r, RpcMethods.FilesList).length).toBe(listed);
  });

  it("the tree is a `tree` of `treeitem`s the keyboard walks: Up/Down, Right/Left, Home/End, Enter and Shift+F10", async () => {
    const r = await setUp();
    await r.open(OWN_MAIN);
    const tree = one(r.m.container, '[role="tree"]');
    expect(tree.getAttribute("aria-label")).toBe(es("files_tree"));
    const items = () => all(tree, '[role="treeitem"]');
    expect(items().map((item) => item.textContent)).toEqual(["docs", "src", "huge.log", "logo.png", "notas.txt", "README.md", "voz.bin"]);
    expect(node(r, `${ROOT}/src`).getAttribute("aria-expanded")).toBe("false");
    expect(node(r, README).hasAttribute("aria-expanded"), "a file has no aria-expanded").toBe(false);
    // One stop for Tab: the first row.
    expect(items().map((item) => item.tabIndex)).toEqual([0, -1, -1, -1, -1, -1, -1]);

    const focused = () => document.activeElement?.closest<HTMLElement>(".koe-files-node")?.dataset["path"];
    const press = async (key: string, o: { shiftKey?: boolean } = {}) => {
      fireEvent.keyDown(document.activeElement ?? document.body, { key, ...o });
      await r.settle();
    };
    act(() => node(r, `${ROOT}/docs`).focus());
    await press("ArrowDown");
    expect(focused()).toBe(`${ROOT}/src`);
    expect(node(r, `${ROOT}/src`).tabIndex, "the focused row takes the Tab stop").toBe(0);
    expect(node(r, `${ROOT}/docs`).tabIndex).toBe(-1);

    // Right expands a collapsed folder, then goes into it; Left goes to the parent, then collapses.
    await press("ArrowRight");
    expect(node(r, `${ROOT}/src`).getAttribute("aria-expanded")).toBe("true");
    expect(paramsOf(r, RpcMethods.FilesList).at(-1)).toEqual({ sessionId: SHARED, path: `${ROOT}/src` });
    expect(focused()).toBe(`${ROOT}/src`);
    await press("ArrowRight");
    expect(focused()).toBe(`${ROOT}/src/util`);
    expect(node(r, `${ROOT}/src/util`).getAttribute("aria-level")).toBe("2");
    await press("ArrowDown");
    expect(focused()).toBe(`${ROOT}/src/main.ts`);
    await press("ArrowLeft");
    expect(focused()).toBe(`${ROOT}/src`);
    await press("ArrowLeft");
    expect(node(r, `${ROOT}/src`).getAttribute("aria-expanded")).toBe("false");
    expect(names(r)).not.toContain("main.ts");

    // Up and Down stop at the ends; Home and End go there.
    await press("End");
    expect(focused()).toBe(`${ROOT}/voz.bin`);
    await press("ArrowDown");
    expect(focused()).toBe(`${ROOT}/voz.bin`);
    await press("Home");
    expect(focused()).toBe(`${ROOT}/docs`);
    await press("ArrowUp");
    expect(focused()).toBe(`${ROOT}/docs`);

    // Enter opens a file, and its row is the selected one.
    await press("End");
    await press("ArrowUp");
    expect(focused()).toBe(README);
    await press("Enter");
    expect(tabs(r)).toEqual([["README.md", true, false]]);
    expect(node(r, README).getAttribute("aria-selected")).toBe("true");
    expect(node(r, NOTAS).getAttribute("aria-selected")).toBe("false");

    // Shift+F10 opens the entry's context menu, under it.
    nativeMenu(r).dismiss();
    await press("F10", { shiftKey: true });
    expect(nativeMenu(r).texts()[0]).toBe(es("files_copy_full_path"));
    const rect = node(r, README).getBoundingClientRect();
    expect(openMenu(r)?.point).toEqual({ x: rect.left, y: rect.bottom });
  });

  it("an empty root says «Carpeta vacía»; the tree hides and shows again", async () => {
    const r = await setUp();
    r.own.seed({});
    await r.open(OWN_MAIN);
    expect(one(r.m.container, ".koe-files-empty-tree").textContent).toBe(es("files_empty_folder"));

    const hide = one(r.m.container, '.koe-files-sidebar [data-action="toggle-tree"]');
    expect(hide.getAttribute("title")).toBe(es("files_toggle_tree"));
    await r.click('.koe-files-sidebar [data-action="toggle-tree"]');
    expect(r.m.container.querySelector(".koe-files-sidebar")).toBeNull();
    await r.click('.koe-files-tabbar [data-action="toggle-tree"]');
    expect(r.m.container.querySelector(".koe-files-sidebar")).not.toBeNull();
  });

  it("files wear the Mac's colours from git.status and folders none", async () => {
    const r = await setUp({
      statuses: {
        [`${ROOT}/README.md`]: "modified",
        [`${ROOT}/notas.txt`]: "untracked",
        [`${ROOT}/voz.bin`]: "deleted",
        [`${ROOT}/logo.png`]: "renamed",
        [`${ROOT}/huge.log`]: "conflicted",
        [`${ROOT}/src`]: "modified",
      },
    });
    await r.open(OWN_MAIN);
    expect(paramsOf(r, RpcMethods.GitStatus)).toEqual([{ sessionId: SHARED }]);
    const colour = (path: string) => [node(r, path).dataset["gitColor"] ?? null, node(r, path).dataset["git"] ?? null];
    expect(colour(`${ROOT}/README.md`)).toEqual(["orange", "modified"]);
    expect(colour(`${ROOT}/notas.txt`)).toEqual(["green", "untracked"]);
    expect(colour(`${ROOT}/voz.bin`)).toEqual(["red", "deleted"]);
    expect(colour(`${ROOT}/logo.png`)).toEqual(["blue", "renamed"]);
    expect(colour(`${ROOT}/huge.log`)).toEqual(["red", "conflicted"]);
    expect(colour(`${ROOT}/src`), "a folder keeps the text's colour").toEqual([null, null]);
  });

  it("formats the current draft without resetting Monaco or loading embedded content", async () => {
    const r = await setUp();
    await r.open(OWN_MAIN);
    await openFile(r, README);
    const page = await r.page();
    page.userTypes("## Draft\n\n![x](https://example.org/a.png) <script>x()</script>");
    await r.settle();
    await r.click(`button[aria-label="${es("files_show_markdown")}"]`);
    const preview = one(r.m.container, ".koe-files-viewer .koe-markdown");
    expect(preview.textContent).toContain("Draft");
    expect(preview.querySelector("script,img")).toBeNull();
    await r.click(`button[aria-label="${es("files_show_source")}"]`);
    expect(page.calls.filter(call => call[0] === "setContent")).toHaveLength(1);
    expect(r.own.text(README)).toBe("# app\n");
  });

  it("a text file opens in Monaco with its extension's language; several open in tabs, and switching keeps each one's edits", async () => {
    const r = await setUp();
    await r.open(OWN_MAIN);
    expect(note(r)).toBe(es("files_select_file_hint"));

    await openFile(r, `${ROOT}/README.md`);
    expect(paramsOf(r, RpcMethods.FilesRead)).toEqual([{ sessionId: SHARED, path: `${ROOT}/README.md` }]);
    const page = await r.page();
    expect(page.calls.slice(0, 3)).toEqual([["initEditor", undefined, false], ["setContent", "# app\n", null], ["setLanguage", "markdown"]]);
    expect(tabs(r)).toEqual([["README.md", true, false]]);
    expect(r.m.container.querySelector(".koe-files-layer"), "nothing over the editor").toBeNull();

    // An edit marks the tab.
    page.userTypes("más\n");
    await r.settle();
    expect(tabs(r)).toEqual([["README.md", true, true]]);
    expect(one(r.m.container, ".koe-files-tabs .koe-ui-tab-strip-modified").getAttribute("aria-label")).toBe(es("files_modified"));

    // A second file: its own tab, its text and language in the same page.
    await r.click(`.koe-files-node[data-path="${ROOT}/src"] > .koe-files-row`);
    await openFile(r, `${ROOT}/src/main.ts`);
    expect(page.calls.slice(-2)).toEqual([["setContent", "export const a = 1;\n", null], ["setLanguage", "typescript"]]);
    expect(tabs(r)).toEqual([
      ["README.md", false, true],
      ["main.ts", true, false],
    ]);
    expect(node(r, `${ROOT}/src/main.ts`).dataset["active"]).toBe("true");

    // Back to the first: its unsaved text and its place come back.
    await r.click(tabName(README));
    expect(page.calls.slice(-2)).toEqual([["setContent", "# app\nmás\n", JSON.stringify({ at: 10 })], ["setLanguage", "markdown"]]);
    expect(callsOf(r, RpcMethods.FilesRead).length, "an open file is not read again").toBe(2);

    // Opening one that is open goes to its tab.
    await openFile(r, `${ROOT}/src/main.ts`);
    expect(tabs(r).map(([name, active]) => [name, active])).toEqual([
      ["README.md", false],
      ["main.ts", true],
    ]);
    expect(callsOf(r, RpcMethods.FilesRead).length).toBe(2);
  });

  it("keeps the editor draft but blocks writes and new reads until recovery", async () => {
    const r = await setUp({ keyboard: "pc" });
    await r.open(OWN_MAIN);
    await openFile(r, NOTAS);
    const page = await r.page();
    page.userTypes("pendiente");
    act(() => r.m.engines.own.link.drop());
    await r.settle();
    expect(one(r.m.container, '[data-action="save"]').hasAttribute("disabled")).toBe(true);
    expect(one(r.m.container, '[data-action="rescan"]').hasAttribute("disabled")).toBe(true);
    expect(all(r.m.container, '.koe-files-tree [aria-disabled="true"]').length).toBeGreaterThan(0);
    await pressSave(r, { ctrlKey: true });
    expect(r.m.container.querySelector('[data-error="save"]')).toBeNull();
    act(() => void r.m.engines.own.link.connect());
    await r.settle();
    expect(callsOf(r, RpcMethods.FilesWrite)).toHaveLength(0);
    await pressSave(r, { ctrlKey: true });
    expect(r.own.text(NOTAS)).toContain("pendiente");
  });

  it("Ctrl+S on Linux, the Save button and Monaco's own save send files.write with the whole text, and the mark goes", async () => {
    const r = await setUp({ keyboard: "pc" });
    await r.open(OWN_MAIN);
    await openFile(r, `${ROOT}/notas.txt`);
    const page = await r.page();
    const save = () => one(r.m.container, '[data-action="save"]') as HTMLButtonElement;
    expect(save().disabled, "nothing to save yet").toBe(true);
    expect(save().getAttribute("aria-label")).toBe(es("save"));

    page.userTypes("uno\n");
    await r.settle();
    expect(save().disabled).toBe(false);
    await pressSave(r, { metaKey: true });
    expect(callsOf(r, RpcMethods.FilesWrite), "⌘S is not Linux's shortcut").toEqual([]);
    await pressSave(r, { ctrlKey: true });
    expect(paramsOf(r, RpcMethods.FilesWrite)).toEqual([{ sessionId: SHARED, path: `${ROOT}/notas.txt`, content: "notas\nuno\n", ifVersion: fakeVersion("notas\n") }]);
    expect(r.own.text(`${ROOT}/notas.txt`)).toBe("notas\nuno\n");
    expect(tabs(r)).toEqual([["notas.txt", true, false]]);

    page.userTypes("dos\n");
    await r.settle();
    await r.click('[data-action="save"]');
    expect(r.own.text(`${ROOT}/notas.txt`)).toBe("notas\nuno\ndos\n");
    expect(tabs(r)).toEqual([["notas.txt", true, false]]);

    page.userTypes("tres\n");
    page.userSaves();
    await r.settle();
    expect(r.own.text(`${ROOT}/notas.txt`)).toBe("notas\nuno\ndos\ntres\n");
    expect(tabs(r)).toEqual([["notas.txt", true, false]]);
    expect(callsOf(r, RpcMethods.FilesWrite).length).toBe(3);
  });

  it("⌘S saves on macOS", async () => {
    const r = await setUp({ keyboard: "mac" });
    await r.open(OWN_MAIN);
    await openFile(r, `${ROOT}/notas.txt`);
    const page = await r.page();
    page.userTypes("x");
    await r.settle();
    await pressSave(r, { ctrlKey: true });
    expect(callsOf(r, RpcMethods.FilesWrite)).toEqual([]);
    await pressSave(r, { metaKey: true });
    expect(r.own.text(`${ROOT}/notas.txt`)).toBe("notas\nx");
  });

  it("a save the engine refuses shows a localized line and keeps the edits in the editor", async () => {
    const r = await setUp();
    await r.open(OWN_MAIN);
    await openFile(r, `${ROOT}/notas.txt`);
    const page = await r.page();
    page.userTypes("perdido no\n");
    await r.settle();
    r.own.refuseWrites = new FakeRpcError("conflict", "disk full");
    const before = page.calls.length;
    await pressSave(r);

    const error = one(r.m.container, '[data-error="save"]');
    expect(error.getAttribute("role")).toBe("alert");
    expect(error.textContent).toBe(es("engine_data_write_failed", es("session_action_failed")));
    expect(tabs(r)).toEqual([["notas.txt", true, true]]);
    expect(page.calls.slice(before), "the editor is not touched").toEqual([]);
    expect(page.value).toBe("notas\nperdido no\n");
    expect(r.own.text(`${ROOT}/notas.txt`)).toBe("notas\n");

    // A file outside the folder that the engine no longer serves (it started again): the way out is the agent.
    r.own.refuseWrites = new FakeRpcError("invalid_params", "the path is outside the scope's folder");
    await pressSave(r);
    expect(one(r.m.container, '[data-error="save"]').textContent).toBe(es("files_error_outside"));
    expect(tabs(r)).toEqual([["notas.txt", true, true]]);
    expect(page.value).toBe("notas\nperdido no\n");

    // The next save that works clears the line.
    r.own.refuseWrites = undefined;
    await pressSave(r);
    expect(r.m.container.querySelector('[data-error="save"]')).toBeNull();
    expect(r.own.text(`${ROOT}/notas.txt`)).toBe("notas\nperdido no\n");
  });

  it("closing a file with changes asks: «Cancelar» keeps it, «Descartar» closes without writing, «Guardar» writes and closes", async () => {
    const r = await setUp();
    await r.open(OWN_MAIN);
    await openFile(r, `${ROOT}/notas.txt`);
    await openFile(r, `${ROOT}/README.md`);
    const page = await r.page();
    page.userTypes("cambio\n");
    await r.settle();

    // A file without changes closes at once.
    await r.click(tabClose(NOTAS));
    expect(tabs(r)).toEqual([["README.md", true, true]]);
    await openFile(r, `${ROOT}/notas.txt`);
    await r.click(tabName(README));

    const close = tabClose(README);
    await r.click(close);
    // The shared dialog, over the window, with the Mac's order: «Descartar» leading, «Cancelar» and «Guardar» trailing.
    const dialog = one(document.body, '[role="alertdialog"]');
    expect(dialog.querySelector(".koe-ui-dialog-title")?.textContent).toBe("¿Guardar los cambios de «README.md»?");
    expect(all(dialog, "button").map((b) => b.textContent)).toEqual([es("files_discard"), es("cancel"), es("save")]);
    expect(document.activeElement, "«Cancelar» has the focus").toBe(one(dialog, '[data-action="cancel"]'));
    await r.click('[role="alertdialog"] [data-action="cancel"]', document.body);
    expect(document.body.querySelector('[role="alertdialog"]')).toBeNull();
    expect(tabs(r), "a reopened file goes at the end").toEqual([
      ["README.md", true, true],
      ["notas.txt", false, false],
    ]);

    await r.click(close);
    await r.click('[role="alertdialog"] [data-action="confirm"]', document.body);
    expect(r.own.text(`${ROOT}/README.md`)).toBe("# app\ncambio\n");
    expect(tabs(r), "the neighbour becomes the active tab").toEqual([["notas.txt", true, false]]);

    await openFile(r, `${ROOT}/README.md`);
    page.userTypes("otro\n");
    await r.settle();
    await r.click(close);
    await r.click('[role="alertdialog"] [data-action="alternative"]', document.body);
    expect(tabs(r)).toEqual([["notas.txt", true, false]]);
    expect(r.own.text(`${ROOT}/README.md`), "discarded").toBe("# app\ncambio\n");
    expect(callsOf(r, RpcMethods.FilesWrite).length).toBe(1);
  });

  it("fits wide, phone and small chat images to the limiting axis", () => {
    const space = { width: 960, height: 720 };
    for (const [width, height] of [[1440, 810], [390, 844], [96, 64]] as const) {
      const scale = chatImageScale({ width, height }, space);
      expect(Math.max(width * scale / space.width, height * scale / space.height)).toBeCloseTo(1);
    }
  });

  it("an image shows with its zoom and «W × H px»; binary, too large and unreadable files show the Mac's texts with the size", async () => {
    const r = await setUp();
    await r.open(OWN_MAIN);
    await openFile(r, `${ROOT}/logo.png`);
    expect(r.m.container.querySelector(".koe-files-editor"), "no Monaco for an image").toBeNull();
    const image = one(r.m.container, ".koe-files-image img") as HTMLImageElement;
    expect(image.getAttribute("src")).toMatch(/^(blob:|data:image\/png;base64,)/);
    Object.defineProperty(image, "naturalWidth", { value: 3 });
    Object.defineProperty(image, "naturalHeight", { value: 2 });
    fireEvent.load(image);
    await r.settle();
    expect(one(r.m.container, '[data-info="dimensions"]').textContent).toBe("3 × 2 px");
    expect(one(r.m.container, '[data-info="bytes"]').textContent).toBe(formatBytes(PNG.length, "es"));
    const view = () => one(r.m.container, ".koe-files-image");
    expect(view().dataset["fit"]).toBe("true");
    expect(one(r.m.container, '[data-action="zoom-out"]').getAttribute("title")).toBe(es("files_zoom_out"));
    await r.click('[data-action="zoom-in"]');
    expect([view().dataset["fit"], view().dataset["zoom"]]).toEqual(["false", "1.25"]);
    expect(image.style.width).toBe("3.75px");
    await r.click('[data-action="zoom-out"]');
    await r.click('[data-action="zoom-out"]');
    expect(view().dataset["zoom"]).toBe("0.8");
    await r.click('[data-action="zoom-actual"]');
    expect(view().dataset["zoom"]).toBe("1");
    expect(one(r.m.container, '[data-action="zoom-actual"]').getAttribute("title")).toBe(es("files_zoom_actual_size"));
    await r.click('[data-action="zoom-fit"]');
    expect(view().dataset["fit"]).toBe("true");
    expect(one(r.m.container, '[data-action="zoom-fit"]').textContent).toBe(es("files_zoom_fit"));

    // An image the window cannot paint.
    fireEvent.error(image);
    await r.settle();
    expect(one(r.m.container, '[data-note="image-unavailable"]').textContent).toBe(es("files_image_unavailable"));

    await openFile(r, `${ROOT}/voz.bin`);
    expect(note(r)).toBe(es("files_binary_file", formatBytes(2048, "es")) + es("files_open_with_default_app"));
    await openFile(r, `${ROOT}/huge.log`);
    expect(note(r)).toBe(es("files_too_large", formatBytes(5_000_001, "es")) + es("files_open_with_default_app"));

    // A file gone between the listing and the read.
    r.own.seed({ [`${ROOT}/README.md`]: "# app\n" });
    await openFile(r, `${ROOT}/notas.txt`);
    expect(note(r)).toBe(es("files_unreadable"));
  });

  it("the same session id on two engines: each tab lists its own engine's folder", async () => {
    const r = await setUp();
    await r.open(REMOTE_MAIN);
    expect(paramsOf(r, RpcMethods.FilesList, "remote")).toEqual([{ sessionId: SHARED, path: REMOTE_ROOT }]);
    expect(names(r)).toEqual(["server.go"]);
    expect(callsOf(r, RpcMethods.FilesList)).toEqual([]);
  });

  it("each session keeps its open files, the active one, the expanded folders, each one's place and unsaved text while the app lives", async () => {
    const r = await setUp();
    await r.open(OWN_MAIN);
    await r.click(`.koe-files-node[data-path="${ROOT}/src"] > .koe-files-row`);
    await openFile(r, `${ROOT}/src/main.ts`);
    await openFile(r, README);
    const page = await r.page();
    page.userTypes("sin guardar\n");
    await r.settle();
    expect(filesMemoryOf(r.m.app.client).has(OWN_MAIN)).toBe(true);

    // Another session, with the same id on another engine: its own tree, nothing of the first one.
    await r.open(REMOTE_MAIN);
    expect(names(r)).toEqual(["server.go"]);
    expect(tabs(r)).toEqual([]);

    // Back: the same tabs, the same active one with its mark, the same expanded folder.
    await r.open(OWN_MAIN);
    expect(tabs(r)).toEqual([
      ["main.ts", false, false],
      ["README.md", true, true],
    ]);
    expect(node(r, `${ROOT}/src`).getAttribute("aria-expanded")).toBe("true");
    expect(names(r)).toContain("main.ts");
    // A new page, with the unsaved text and its place.
    const again = await r.page();
    expect(again).not.toBe(page);
    expect(again.calls.slice(1, 3)).toEqual([
      ["setContent", "# app\nsin guardar\n", JSON.stringify({ at: 18 })],
      ["setLanguage", "markdown"],
    ]);
    expect(callsOf(r, RpcMethods.FilesWrite)).toEqual([]);

    // The other file kept its place too; and saving the kept text writes it.
    await r.click(tabName(`${ROOT}/src/main.ts`));
    expect(again.calls.at(-2)?.[0]).toBe("setContent");
    await r.click(tabName(README));
    expect(again.calls.at(-2)).toEqual(["setContent", "# app\nsin guardar\n", JSON.stringify({ at: 18 })]);
    await pressSave(r);
    expect(r.own.text(README)).toBe("# app\nsin guardar\n");
    expect(tabs(r)).toEqual([
      ["main.ts", false, false],
      ["README.md", true, false],
    ]);
  });

  it("«Volver a escanear» lists the expanded folders again, the colours, and reads again the open files without changes; one with changes is not touched", async () => {
    const r = await setUp({ statuses: { [README]: "modified" } });
    await r.open(OWN_MAIN);
    await r.click(`.koe-files-node[data-path="${ROOT}/src"] > .koe-files-row`);
    await openFile(r, NOTAS);
    await openFile(r, README);
    const page = await r.page();
    page.userTypes("mío\n");
    await r.settle();
    await r.click(tabName(NOTAS));
    expect(page.calls.at(-2)).toEqual(["setContent", "notas\n", null]);

    // The agent changes the disk and git's state.
    r.own.seed({ ...OWN_FILES, [NOTAS]: "notas del agente\n", [README]: "# del agente\n", [`${ROOT}/src/nuevo.ts`]: "x\n" });
    r.statuses.clear();
    r.statuses.set(`${ROOT}/src/nuevo.ts`, "untracked");
    const listed = callsOf(r, RpcMethods.FilesList).length;
    const read = callsOf(r, RpcMethods.FilesRead).length;
    expect(one(r.m.container, '[data-action="rescan"]').getAttribute("title")).toBe(es("files_rescan"));
    await r.click('[data-action="rescan"]');

    expect(
      paramsOf<{ path: string }>(r, RpcMethods.FilesList)
        .slice(listed)
        .map((p) => p.path)
        .sort(),
    ).toEqual([ROOT, `${ROOT}/src`]);
    expect(names(r)).toContain("nuevo.ts");
    expect(node(r, `${ROOT}/src/nuevo.ts`).dataset["gitColor"]).toBe("green");
    expect(node(r, README).dataset["gitColor"]).toBeUndefined();
    // Only the file without changes is read again, and its new text goes into the editor in its place.
    expect(paramsOf<{ path: string }>(r, RpcMethods.FilesRead).slice(read)).toEqual([{ sessionId: SHARED, path: NOTAS }]);
    expect(page.calls.at(-1)).toEqual(["setContent", "notas del agente\n", JSON.stringify({ at: 6 })]);
    expect(tabs(r)).toEqual([
      ["notas.txt", true, false],
      ["README.md", false, true],
    ]);
    // The one with changes keeps them.
    await r.click(tabName(README));
    expect(page.calls.at(-2)).toEqual(["setContent", "# app\nmío\n", JSON.stringify({ at: 10 })]);

    // A rescan that finds nothing new leaves the editor alone.
    await r.click(tabName(NOTAS));
    const before = page.calls.length;
    await r.click('[data-action="rescan"]');
    expect(page.calls.slice(before)).toEqual([]);
  });

  it("another program's change shows by itself in the editor, in the formatted Markdown and in an image, and the watch goes with the tab", async () => {
    const r = await setUp({ fresh: true });
    await r.open(OWN_MAIN);
    await openFile(r, NOTAS);
    const page = await r.page();
    act(() => r.own.change(NOTAS, "cambiado\n"));
    await r.settle();
    expect(page.value).toBe("cambiado\n");

    // Typed, and not said by the page yet when the change arrives.
    page.userTypes("mío\n");
    act(() => r.own.change(NOTAS, "otro\n"));
    await r.settle();
    expect(page.value).toBe("cambiado\nmío\n");
    expect(tabs(r)).toEqual([["notas.txt", true, true]]);

    await openFile(r, README);
    await r.click(`button[aria-label="${es("files_show_markdown")}"]`);
    act(() => r.own.change(README, "# Otro título\n"));
    await r.settle();
    expect(one(r.m.container, ".koe-files-viewer .koe-markdown").textContent).toContain("Otro título");

    await openFile(r, `${ROOT}/logo.png`);
    act(() => r.own.change(`${ROOT}/logo.png`, undefined));
    await r.settle();
    expect(note(r)).toBe(es("files_unreadable"));
    await r.open(REMOTE_MAIN);
    expect(r.own.watches).toEqual([]);
  });

  it("what is typed is unsaved in React's strict mode too, which mounts the editor twice", async () => {
    configure({ reactStrictMode: true });
    try {
      const r = await setUp();
      await r.open(OWN_MAIN);
      await openFile(r, NOTAS);
      const page = await r.page();
      expect(page.value).toBe("notas\n");
      page.userTypes("mío\n");
      await r.settle();
      expect(tabs(r)).toEqual([["notas.txt", true, true]]);
    } finally {
      configure({ reactStrictMode: false });
    }
  });

  it("what is typed just as another program's text goes in stays, and is saved over the text it was typed over", async () => {
    const r = await setUp({ fresh: true });
    await r.open(OWN_MAIN);
    await openFile(r, NOTAS);
    const page = await r.page();
    page.userTypesOnReload("mío\n");
    act(() => r.own.change(NOTAS, "otro\n"));
    await r.settle();
    expect(page.value).toBe("notas\nmío\n");
    await pressSave(r);
    expect(one(document.body, '[role="alertdialog"]').textContent).toContain(es("files_overwrite_message"));
    expect(r.own.text(NOTAS)).toBe("otro\n");
  });

  it("saving over another program's change asks: «Seguir editando» keeps the text unsaved, «Sobrescribir» writes it", async () => {
    const r = await setUp({ fresh: true });
    await r.open(OWN_MAIN);
    await openFile(r, NOTAS);
    const page = await r.page();
    page.userTypes("mío\n");
    await r.settle();
    act(() => r.own.change(NOTAS, "otro\n"));
    await r.settle();
    await pressSave(r);
    const dialog = one(document.body, '[role="alertdialog"]');
    expect(dialog.textContent).toContain(es("files_overwrite_message"));
    expect(all(dialog, "button").map((b) => b.textContent)).toEqual([es("project_context_keep_editing"), es("files_overwrite")]);
    await r.click('[role="alertdialog"] [data-action="cancel"]', document.body);
    expect(document.body.querySelector('[role="alertdialog"]')).toBeNull();
    expect([page.value, r.own.text(NOTAS)]).toEqual(["notas\nmío\n", "otro\n"]);
    expect(tabs(r)).toEqual([["notas.txt", true, true]]);

    await pressSave(r);
    await r.click('[role="alertdialog"] [data-action="confirm"]', document.body);
    expect(r.own.text(NOTAS)).toBe("notas\nmío\n");
    expect(tabs(r)).toEqual([["notas.txt", true, false]]);

    // Closing with «Guardar» asks the same, and the file stays open.
    page.userTypes("más\n");
    await r.settle();
    act(() => r.own.change(NOTAS, "otro más\n"));
    await r.settle();
    await r.click(tabClose(NOTAS));
    await r.click('[role="alertdialog"] [data-action="confirm"]', document.body);
    expect(one(document.body, '[role="alertdialog"]').textContent).toContain(es("files_overwrite_message"));
    expect(tabs(r)).toEqual([["notas.txt", true, true]]);
  });

  it("a git.changed of the session's repository refreshes like «Volver a escanear»; one watch per repository, again after a reconnection, gone with the tab", async () => {
    const r = await setUp();
    await r.open(OWN_MAIN);
    // The tab's, and the status bar's git summary's: one watch for both.
    expect(paramsOf(r, RpcMethods.GitRepos)).toEqual([{ sessionId: SHARED }, { sessionId: SHARED }]);
    expect(paramsOf(r, RpcMethods.GitWatch)).toEqual([{ sessionId: SHARED, repoRoot: ROOT }]);
    expect(gitWatchesOf(r.m.app.client).engine(OWN_ENGINE_ID)?.followersOf({ sessionId: SHARED, repoRoot: ROOT })).toBe(2);
    await openFile(r, NOTAS);
    const page = await r.page();

    r.own.seed({ ...OWN_FILES, [NOTAS]: "cambiado\n" });
    let listed = callsOf(r, RpcMethods.FilesList).length;
    await emit(r, { type: "git.changed", sessionId: SHARED, repoRoot: ROOT });
    expect(callsOf(r, RpcMethods.FilesList).length).toBe(listed + 1);
    expect(page.calls.at(-1)).toEqual(["setContent", "cambiado\n", JSON.stringify({ at: 6 })]);

    // Another repository's change, or another session's: nothing.
    listed = callsOf(r, RpcMethods.FilesList).length;
    await emit(r, { type: "git.changed", sessionId: SHARED, repoRoot: "/Users/dev/otro" });
    await emit(r, { type: "git.changed", sessionId: "eeeeeeee-eeee-4eee-8eee-eeeeeeeeeeee", repoRoot: ROOT });
    expect(callsOf(r, RpcMethods.FilesList).length).toBe(listed);

    // A new connection watches it again, and the tab refreshes (changes may have been missed).
    r.m.engines.own.link.drop();
    await r.settle();
    r.m.engines.own.link.connect();
    await r.settle();
    expect(paramsOf(r, RpcMethods.GitWatch)).toEqual([
      { sessionId: SHARED, repoRoot: ROOT },
      { sessionId: SHARED, repoRoot: ROOT },
    ]);
    expect(callsOf(r, RpcMethods.FilesList).length).toBeGreaterThan(listed);

    // Leaving the tab leaves the watch to the session's summary (a visited session keeps it); once nothing needs it,
    // it ends. The other session's tab watches its own repository on its engine.
    await r.open(REMOTE_MAIN);
    expect(paramsOf(r, RpcMethods.GitUnwatch)).toEqual([]);
    expect(gitWatchesOf(r.m.app.client).engine(OWN_ENGINE_ID)?.followersOf({ sessionId: SHARED, repoRoot: ROOT })).toBe(1);
    act(() => gitSummariesOf(r.m.app).forget(OWN_MAIN));
    await r.settle();
    expect(paramsOf(r, RpcMethods.GitUnwatch)).toEqual([{ sessionId: SHARED, repoRoot: ROOT }]);
    expect(paramsOf(r, RpcMethods.GitWatch, "remote")).toEqual([{ sessionId: SHARED, repoRoot: REMOTE_ROOT }]);
  });

  it("the context menu copies the full path or the name; on the own engine it also opens with the default app and shows in the file manager", async () => {
    const r = await setUp();
    await r.open(OWN_MAIN);
    expect(await contextMenu(r, README)).toEqual([
      es("files_copy_full_path"),
      es("files_copy_name"),
      es("files_open_with_default_app"),
      es("files_show_in_file_manager"),
    ]);
    await choose(r, "files_copy_full_path");
    expect(openMenu(r), "an item closes the menu").toBeNull();
    await contextMenu(r, README);
    await choose(r, "files_copy_name");
    await contextMenu(r, `${ROOT}/src`);
    await choose(r, "files_open_with_default_app");
    await contextMenu(r, README);
    await choose(r, "files_show_in_file_manager");
    expect(r.system).toEqual([
      ["copy", README],
      ["copy", "README.md"],
      ["open", `${ROOT}/src`],
      ["reveal", README],
    ]);
    expect(r.m.container.querySelector('[data-error="menu"]')).toBeNull();

    // What the system could not do says so.
    systemFailing.add("open");
    await contextMenu(r, README);
    await choose(r, "files_open_with_default_app");
    expect(one(r.m.container, '[data-error="menu"]').textContent).toBe(es("files_open_failed"));
    systemFailing.add("copy");
    await contextMenu(r, README);
    await choose(r, "files_copy_name");
    expect(one(r.m.container, '[data-error="menu"]').textContent).toBe(es("files_copy_failed"));

    // Dismissed (Escape, a click elsewhere), it does nothing.
    await contextMenu(r, README);
    act(() => nativeMenu(r).dismiss());
    expect(openMenu(r)).toBeNull();
    expect(r.system.length).toBe(6);

    // A remote engine's file: only the two copies.
    await r.open(REMOTE_MAIN);
    expect(await contextMenu(r, `${REMOTE_ROOT}/server.go`)).toEqual([es("files_copy_full_path"), es("files_copy_name")]);
  });
});

describe("formatBytes", () => {
  it("writes sizes as the Mac's ByteCountFormatter does, in the app's language", () => {
    expect(formatBytes(512, "en")).toBe("512 bytes");
    expect(formatBytes(2048, "en")).toBe("2 kB");
    expect(formatBytes(1_250_000, "es")).toBe("1,3 MB");
  });
});

/** The core's folder of copies for the window's tests: in memory, with a gate that holds the chunks back. */
class TabFolder {
  readonly copies = new Map<string, number>();
  readonly reads: [string, number, number][] = [];
  private next = 0;
  private gate: Promise<void> | undefined;
  private release: (() => void) | undefined;

  hold(): void {
    this.gate = new Promise((resolve) => (this.release = resolve));
  }

  open(): void {
    this.release?.();
    this.gate = undefined;
  }

  readonly api: PreviewFolderApi = {
    create: async (name: string) => {
      const id = `c${++this.next}`;
      this.copies.set(id, 0);
      return { id, path: `/cache/previews/${id}/${name}` };
    },
    append: async (id: string, _offset: number, data: Uint8Array) => {
      if (this.copies.get(id) !== 0 && this.gate !== undefined) await this.gate;
      const length = (this.copies.get(id) ?? 0) + data.length;
      if (this.copies.has(id)) this.copies.set(id, length);
      return length;
    },
    finish: async (id: string) => ({ id, path: `/cache/previews/${id}/copy` }),
    allow: async () => `o${++this.next}`,
    read: async (id: string, offset: number, length: number) => {
      this.reads.push([id, offset, length]);
      return new ArrayBuffer(length);
    },
    remove: async (id: string) => {
      this.copies.delete(id);
    },
    url: (id: string) => `koe-preview://localhost/${id}`,
  };
}

const previewFolder = { ...PreviewFolder };
const pdfDocuments = { ...PdfDocuments };

/** A PDF of `pages` pages of 600 × 800 that pdf.js would give: what it painted, page by page. */
function fakePdf(pages: number, painted: number[], fail = false) {
  Object.assign(PdfDocuments, {
    open: async (_size: number, read: (offset: number, length: number) => Promise<ArrayBuffer>) => {
      await read(0, 1024);
      if (fail) throw new Error("Invalid PDF structure");
      return {
        pages,
        page: async (n: number): Promise<PdfPage> => ({
          width: 600,
          height: 800,
          render: () => {
            painted.push(n);
            return { done: Promise.resolve(), cancel: () => {} };
          },
        }),
        close: () => {},
      };
    },
  });
}

/** `n` bytes that are not text. */
const bytes = (n: number) => new Uint8Array(n).fill(0xff);

describe("FilesTabTest: the previews", () => {
  afterEach(() => {
    Object.assign(PreviewFolder, previewFolder);
    Object.assign(PdfDocuments, pdfDocuments);
  });

  async function remoteRig(files: Record<string, Uint8Array>) {
    const r = await setUp();
    const folder = new TabFolder();
    Object.assign(PreviewFolder, folder.api);
    r.remote.seed({ [`${REMOTE_ROOT}/server.go`]: "package main\n", ...files });
    await r.open(REMOTE_MAIN);
    return { r, folder };
  }

  it("a remote PDF of 3 MB downloads with the bar «x de y» and «Cancelar», then shows its pages fitted, only those near the view, with the image viewer's bar", async () => {
    const painted: number[] = [];
    fakePdf(3, painted);
    const { r, folder } = await remoteRig({ [`${REMOTE_ROOT}/doc.pdf`]: bytes(3_000_000) });
    folder.hold();
    await openFile(r, `${REMOTE_ROOT}/doc.pdf`);
    const download = one(r.m.container, '[data-note="downloading"]');
    expect(download.querySelector(".koe-ui-empty-state-headline")?.textContent).toBe("doc.pdf");
    const progress = one(download, '[data-info="progress"]').textContent;
    expect(progress).toBe(`${formatBytes(524_288, "es")} de ${formatBytes(3_000_000, "es")}`);
    expect(one(download, '[role="progressbar"]').getAttribute("aria-valuenow")).toBe("524288");
    expect(one(download, '[data-action="preview-cancel"]').textContent).toBe(es("cancel"));

    folder.open();
    await r.settle();
    expect(r.m.container.querySelector('[data-note="downloading"]')).toBeNull();
    const pages = all(r.m.container, ".koe-files-pdf-page");
    expect(pages.map((page) => page.dataset["page"])).toEqual(["1", "2", "3"]);
    // jsdom has no IntersectionObserver: only the first page counts as near the view.
    expect(painted).toEqual([1]);
    expect(pages.map((page) => page.dataset["painted"])).toEqual(["true", "false", "false"]);
    expect(folder.reads[0]?.slice(1)).toEqual([0, 1024]);
    expect(one(r.m.container, '[data-info="bytes"]').textContent).toBe(formatBytes(3_000_000, "es"));
    const view = () => one(r.m.container, ".koe-files-pdf");
    expect(view().dataset["fit"]).toBe("true");
    await r.click('[data-action="zoom-actual"]');
    expect(view().dataset["zoom"]).toBe("1");
    expect(pages[0]!.style.width).toBe("600px");
    await r.click('[data-action="zoom-in"]');
    expect(view().dataset["zoom"]).toBe("1.25");
    expect(one(r.m.container, ".koe-files-pdf-page").style.width).toBe("750px");
    await r.click('[data-action="zoom-fit"]');
    expect(view().dataset["fit"]).toBe("true");
  });

  it("«Cancelar» leaves the notice with «Mostrar vista previa», which starts again; under 1 MB only the loading note", async () => {
    fakePdf(1, []);
    const { r, folder } = await remoteRig({ [`${REMOTE_ROOT}/big.pdf`]: bytes(2_000_000), [`${REMOTE_ROOT}/small.mp4`]: bytes(600_000) });
    folder.hold();
    await openFile(r, `${REMOTE_ROOT}/big.pdf`);
    await r.click('[data-action="preview-cancel"]');
    folder.open();
    await r.settle();
    const offer = one(r.m.container, '[data-note="binary"]');
    expect(offer.dataset["problem"]).toBe("cancelled");
    expect(offer.querySelector(".koe-ui-empty-state-footer")?.textContent).toBe(es("files_binary_file", formatBytes(2_000_000, "es")));
    expect(folder.copies.size, "no partial copy").toBe(0);
    await r.click('[data-action="show-preview"]');
    expect(all(r.m.container, ".koe-files-pdf-page")).toHaveLength(1);

    folder.hold();
    await openFile(r, `${REMOTE_ROOT}/small.mp4`);
    expect(r.m.container.querySelector('[data-note="downloading"]'), "no bar under 1 MB").toBeNull();
    expect(r.m.container.querySelector('.koe-files-layer [data-note="loading"]')).not.toBeNull();
    folder.open();
    await r.settle();
  });

  it("video and audio play in the webview's player from the copy; one the window cannot play offers the default app", async () => {
    const { r } = await remoteRig({ [`${REMOTE_ROOT}/demo.mp4`]: bytes(4096), [`${REMOTE_ROOT}/voz.mp3`]: bytes(4096), [`${REMOTE_ROOT}/foto.png`]: bytes(10_000_001) });
    await openFile(r, `${REMOTE_ROOT}/demo.mp4`);
    const video = one(r.m.container, ".koe-files-media video") as HTMLVideoElement;
    expect(video.controls).toBe(true);
    expect(video.getAttribute("src")).toMatch(/^koe-preview:\/\/localhost\/c\d+$/);
    await openFile(r, `${REMOTE_ROOT}/voz.mp3`);
    const audio = one(r.m.container, ".koe-files-media audio") as HTMLAudioElement;
    expect(audio.controls).toBe(true);
    fireEvent.error(audio);
    await r.settle();
    const notice = one(r.m.container, '[data-note="cannot-show"]');
    expect(notice.querySelector(".koe-ui-empty-state-footer")?.textContent).toBe(es("files_preview_cannot_show"));
    expect(one(notice, '[data-action="open-with-default-app"]').textContent).toBe(es("files_open_with_default_app"));
    await r.click('[data-action="open-with-default-app"]');
    expect(r.system.at(-1)?.[0]).toBe("open");
    expect(r.system.at(-1)?.[1]).toMatch(/^\/cache\/previews\/c\d+\//);

    // An image over 10 MB, brought as a copy, is the image viewer of before, from its address.
    await openFile(r, `${REMOTE_ROOT}/foto.png`);
    const image = one(r.m.container, ".koe-files-image img");
    expect(image.getAttribute("src")).toMatch(/^koe-preview:\/\/localhost\//);
    expect(r.m.container.querySelector('[data-action="zoom-fit"]')).not.toBeNull();
  });

  it("a .docx offers «Abrir con la app por defecto» and asks for nothing until pressed; a failure to open shows files_open_failed (historia 3)", async () => {
    const { r } = await remoteRig({ [`${REMOTE_ROOT}/informe.docx`]: bytes(4096) });
    await openFile(r, `${REMOTE_ROOT}/informe.docx`);
    const offer = one(r.m.container, '[data-note="binary"]');
    expect(one(offer, '[data-action="open-with-default-app"]').textContent).toBe(es("files_open_with_default_app"));
    expect(callsOf(r, RpcMethods.FilesReadRange, "remote")).toEqual([]);
    systemFailing.add("open");
    await r.click('[data-action="open-with-default-app"]');
    expect(callsOf(r, RpcMethods.FilesReadRange, "remote").length).toBeGreaterThan(0);
    expect(one(r.m.container, '[data-error="open"]').textContent).toBe(es("files_open_failed"));
  });

  it("a PDF pdf.js cannot read says so with the default app's button", async () => {
    fakePdf(1, [], true);
    const { r } = await remoteRig({ [`${REMOTE_ROOT}/roto.pdf`]: bytes(4096) });
    await openFile(r, `${REMOTE_ROOT}/roto.pdf`);
    expect(one(r.m.container, '[data-note="cannot-show"] [data-action="open-with-default-app"]')).not.toBeNull();
  });
});
