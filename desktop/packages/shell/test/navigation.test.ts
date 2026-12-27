/*
 * The navigation store and its persistence: the selection is a SessionRef; the selection,
 * each session's layout and the sidebar's width are kept by feature in `store/<featureId>.json`.
 */
import { readFileSync } from "node:fs";
import { resolve } from "node:path";
import { sessionRef } from "@koe/state";
import { describe, expect, it } from "vitest";
import {
  DEFAULT_SIDEBAR_WIDTH,
  FeatureStores,
  MemoryFiles,
  Navigation,
  type PanelLayout,
  type PanelNode,
  SHELL_STORE_ID,
  type SessionTabId,
  decodePanelLayout,
  drawnPanels,
  encodePanelLayout,
  enginePage,
  featureStorePath,
  leafIdContaining,
  panelLayoutToJSON,
  settingsSection,
} from "../src/index";

const A = sessionRef("own", "s-1");
const B = sessionRef("engine-b", "s-1");
const NONE: ReadonlySet<SessionTabId> = new Set();

/** What a layout shows, written as its shape: `H(agent V(files git))`. */
function shown(layout: PanelLayout | undefined): string {
  const text = (n: PanelNode): string => (n.type === "leaf" ? n.active : `${n.axis === "horizontal" ? "H" : "V"}(${n.children.map(text).join(" ")})`);
  return layout === undefined ? "none" : text(layout.root);
}

/** A layout saved in the older three-panel format: the common table's own example (assets/panel-layout/cases.json). */
function olderFormat(): unknown {
  const table = JSON.parse(readFileSync(resolve(import.meta.dirname, "../../../../assets/panel-layout/cases.json"), "utf8")) as { cases: { op: string; name: string; json?: string }[] };
  const row = table.cases.find((c) => c.op === "decode" && c.name.startsWith("the old format"));
  if (row?.json === undefined) throw new Error("cases.json has no row for the old format");
  return JSON.parse(row.json);
}

/** A layout as saved: the common reader reads it, normalized as it was written, in version 1 (assets/panel-layout). */
function expectSaved(raw: unknown, layout: PanelLayout | undefined): void {
  expect(layout).toBeDefined();
  const read = decodePanelLayout(JSON.stringify(raw));
  expect(read).toEqual(layout);
  expect(JSON.stringify(raw)).toBe(encodePanelLayout(layout!));
  expect(raw).toMatchObject({ version: 1 });
}

async function open(files: MemoryFiles): Promise<{ stores: FeatureStores; navigation: Navigation }> {
  const stores = await FeatureStores.open(files, [SHELL_STORE_ID]);
  return { stores, navigation: new Navigation(stores.store(SHELL_STORE_ID)) };
}

describe("feature stores", () => {
  it("keeps each feature's keys in its own file, store/<featureId>.json", async () => {
    const files = new MemoryFiles();
    const stores = await FeatureStores.open(files, ["shell", "voice"]);
    stores.store("shell").set("selected", "own/s-1");
    stores.store("voice").set("selected", "whisper");
    stores.store("voice").set("muted", true);
    await stores.flush();
    expect([...files.files.keys()].sort()).toEqual(["store/shell.json", "store/voice.json"]);
    expect(files.json("store/shell.json")).toEqual({ selected: "own/s-1" });
    expect(files.json("store/voice.json")).toEqual({ selected: "whisper", muted: true });
    expect(featureStorePath("sessions")).toBe("store/sessions.json");

    const again = await FeatureStores.open(files, ["shell", "voice"]);
    expect(again.store("voice").get("selected")).toBe("whisper");
    expect(again.store("shell").get("selected")).toBe("own/s-1");
    expect(again.store("shell").get("muted")).toBeUndefined();
  });

  it("writes several changes in a row once, and deletes keys", async () => {
    const files = new MemoryFiles();
    const stores = await FeatureStores.open(files, ["shell"]);
    const store = stores.store("shell");
    for (let i = 0; i < 20; i++) store.set("width", 200 + i);
    store.set("gone", 1);
    store.delete("gone");
    await stores.flush();
    expect(files.writes.get("store/shell.json")).toBe(1);
    expect(files.json("store/shell.json")).toEqual({ width: 219 });
  });

  it("starts empty with a file that is not a JSON object, and logs it", async () => {
    const logged: string[] = [];
    const files = new MemoryFiles({ "store/shell.json": "{not json", "store/voice.json": "[1]" });
    const stores = await FeatureStores.open(files, ["shell", "voice"], { logger: (event, fields) => void logged.push(`${event} ${String(fields?.["path"])}`) });
    expect(stores.store("shell").get("selected")).toBeUndefined();
    expect(logged.sort()).toEqual(["feature_store_unreadable store/shell.json", "feature_store_unreadable store/voice.json"]);
  });

  it("gives a store to a feature that was not loaded, and refuses an id that is not one", async () => {
    const files = new MemoryFiles();
    const stores = await FeatureStores.open(files, []);
    stores.store("engines").set("seen", true);
    await stores.flush();
    expect(files.json("store/engines.json")).toEqual({ seen: true });
    expect(() => stores.store("../engines")).toThrow(/not a feature id/);
  });

  it("goes on when a write fails", async () => {
    const logged: string[] = [];
    const files = new MemoryFiles();
    files.write = () => Promise.reject(new Error("disk full"));
    const stores = await FeatureStores.open(files, ["shell"], { logger: (event) => void logged.push(event) });
    stores.store("shell").set("a", 1);
    await stores.flush();
    expect(logged).toEqual(["feature_store_not_written"]);
  });
});

describe("navigation", () => {
  it("starts on the sessions with nothing selected", async () => {
    const { navigation } = await open(new MemoryFiles());
    expect(navigation.state.value).toEqual({ selected: null, settings: [], lastSection: "general", settingsEngineId: null, layouts: {}, sidebarWidth: DEFAULT_SIDEBAR_WIDTH, sidebarCollapsed: false, sidebarList: "projects", foldedEngines: [], openProject: null });
  });

  it("selects by SessionRef: the same session id on two engines is two selections", async () => {
    const { navigation } = await open(new MemoryFiles());
    navigation.select(A);
    expect(navigation.state.value.selected).toEqual(A);
    navigation.select(B);
    expect(navigation.state.value.selected).toEqual(B);
    expect(navigation.state.value.selected).not.toEqual(A);
  });

  it("goes to Settings and back without losing the selection", async () => {
    const { navigation } = await open(new MemoryFiles());
    navigation.select(A);
    navigation.openSettings("agent", "engine-b");
    expect(navigation.state.value).toMatchObject({ settings: [{ kind: "section", id: "agent" }], settingsEngineId: "engine-b", selected: A });
    navigation.openSettings();
    expect(settingsSection(navigation.state.value)).toBe("agent");
    navigation.setSettingsEngine(null);
    expect(navigation.state.value.settingsEngineId).toBeNull();
    navigation.showSessions();
    expect(navigation.state.value).toMatchObject({ settings: [], selected: A });
    navigation.openSettings();
    navigation.select(B);
    expect(navigation.state.value).toMatchObject({ settings: [], selected: B });
  });

  it("a link stacks over what was shown, once; an engine's page is apart from the picker's engine", async () => {
    const { navigation } = await open(new MemoryFiles());
    navigation.openSettings("agent", "engine-b");
    // «Ver motores» of the add-engine dialog: the new engine's page.
    navigation.openSettings("engines", "engine-c");
    navigation.openEnginePage("engine-c");
    expect(navigation.state.value).toMatchObject({ settings: [{ kind: "section", id: "agent" }, { kind: "engine", id: "engine-c" }], settingsEngineId: "engine-b" });
    expect([enginePage(navigation.state.value), settingsSection(navigation.state.value)]).toEqual(["engine-c", "engines"]);
    navigation.openSettings("account");
    navigation.openSettings("account");
    expect(navigation.state.value.settings).toHaveLength(3);
    expect(enginePage(navigation.state.value), "the page is under Account").toBeUndefined();
    // Two levels at once, as the stack's menu does; more than there are, the base.
    navigation.back(2);
    expect(navigation.state.value.settings).toEqual([{ kind: "section", id: "agent" }]);
    navigation.back(9);
    expect(navigation.state.value.settings).toEqual([]);
  });

  it("a base that goes leaves Settings where it was, over the home, and is not kept", async () => {
    const files = new MemoryFiles();
    const { navigation, stores } = await open(files);
    navigation.select(A);
    navigation.openSettings("engines");
    navigation.dropSelected();
    expect(navigation.state.value).toMatchObject({ selected: null, settings: [{ kind: "section", id: "engines" }] });
    await stores.flush();
    expect(files.json("store/shell.json")).toEqual({});
  });

  it("the stack is not kept: the app opens on its base, the session of last time", async () => {
    const files = new MemoryFiles();
    const first = await open(files);
    first.navigation.select(A);
    first.navigation.openSettings("engines");
    first.navigation.openEnginePage("engine-b");
    await first.stores.flush();
    expect(files.json("store/shell.json")).toEqual({ selected: "own/s-1" });
    const { navigation } = await open(files);
    expect(navigation.state.value).toMatchObject({ selected: A, settings: [], lastSection: "general" });
  });

  it("keeps a layout per session and recovers them after closing and opening the app", async () => {
    const files = new MemoryFiles();
    const first = await open(files);
    const nav = first.navigation;
    nav.select(A);
    nav.changePanels(A, NONE, { kind: "split", tab: "files", edge: "right" });
    nav.changePanels(A, NONE, { kind: "split", tab: "git", edge: "bottom" });
    nav.changePanels(A, NONE, { kind: "resize", path: [], sizes: [0.7, 0.3] });
    nav.changePanels(A, NONE, { kind: "resize", path: [1], sizes: [0.3, 0.7] });
    // Three levels: Files takes the focus, and Ctrl+click opens the page on its right, in the right column.
    nav.changePanels(A, NONE, { kind: "show", tab: "files" });
    nav.changePanels(A, NONE, { kind: "toggleBeside", tab: "web" });
    expect(shown(nav.layout(A))).toBe("H(agent V(H(files web) git))");
    nav.changePanels(B, NONE, { kind: "show", tab: "tasks" });
    nav.select(B);
    nav.setSidebarWidth(300);
    await first.stores.flush();

    const stored = files.json("store/shell.json") as { layouts: Record<string, unknown> };
    expect(stored).toEqual({
      selected: "engine-b/s-1",
      layouts: { "own/s-1": panelLayoutToJSON(nav.layout(A)!), "engine-b/s-1": panelLayoutToJSON(nav.layout(B)!) },
      sidebarWidth: 300,
    });
    expectSaved(stored.layouts["own/s-1"], nav.layout(A));
    expectSaved(stored.layouts["engine-b/s-1"], nav.layout(B));
    expect(shown(nav.layout(B))).toBe("tasks");

    const second = await open(files);
    expect(second.navigation.state.value).toEqual({
      selected: B,
      settings: [],
      lastSection: "general",
      settingsEngineId: null,
      layouts: { "own/s-1": nav.layout(A), "engine-b/s-1": nav.layout(B) },
      sidebarWidth: 300,
      sidebarCollapsed: false,
      sidebarList: "projects",
      foldedEngines: [],
      openProject: null,
    });
    expect(shown(second.navigation.layout(A))).toBe("H(agent V(H(files web) git))");
    const root = second.navigation.layout(A)?.root;
    expect(root?.type === "split" ? root.sizes : []).toEqual([0.7, 0.3]);
  });

  it("moves and closes panels of one session without touching another's", async () => {
    const { navigation: nav } = await open(new MemoryFiles());
    nav.changePanels(A, NONE, { kind: "split", tab: "files", edge: "right" });
    nav.changePanels(A, NONE, { kind: "split", tab: "git", edge: "bottom" });
    nav.changePanels(B, NONE, { kind: "split", tab: "tasks", edge: "right" });
    const other = nav.layout(B);
    // The agent dropped on the bottom edge of Files: it leaves its panel, which closes.
    nav.changePanels(A, NONE, { kind: "drop", tab: "agent", target: { leaf: leafIdContaining(nav.layout(A)!, "files")!, zone: "bottom" } });
    expect(shown(nav.layout(A))).toBe("V(files agent git)");
    nav.changePanels(A, NONE, { kind: "closePanel", tab: "files" });
    expect(shown(nav.layout(A))).toBe("V(agent git)");
    expect(nav.layout(B)).toBe(other);
    expect(shown(nav.layout(B))).toBe("H(agent tasks)");
  });

  it("writes the store once per change, and not at all for a gesture that changes nothing", async () => {
    const { stores, navigation: nav } = await open(new MemoryFiles());
    const store = stores.store(SHELL_STORE_ID);
    const writes: string[] = [];
    const set = store.set.bind(store);
    store.set = (key, value) => {
      writes.push(key);
      set(key, value);
    };
    nav.changePanels(A, NONE, { kind: "split", tab: "files", edge: "right" });
    expect(writes).toEqual(["layouts"]);
    nav.changePanels(A, NONE, { kind: "split", tab: "files", edge: "right" });
    // Files has the focus already: showing it, or a click inside its panel, changes nothing.
    nav.changePanels(A, NONE, { kind: "show", tab: "files" });
    nav.changePanels(A, NONE, { kind: "focus", leaf: nav.layout(A)!.focus });
    expect(writes).toEqual(["layouts"]);
    // A click inside the agent's panel moves the focus: one write.
    nav.changePanels(A, NONE, { kind: "show", tab: "agent" });
    expect(writes).toEqual(["layouts", "layouts"]);
  });

  it("does not read a layout in the older three-panel format: that session starts with the agent alone, and its first change writes version 1", async () => {
    const newer = { version: 1, root: { type: "split", axis: "horizontal", children: [{ type: "leaf", id: 1, tabs: ["agent"], active: "agent" }, { type: "leaf", id: 2, tabs: ["git"], active: "git" }], sizes: [0.6, 0.4] }, focus: 1 };
    const files = new MemoryFiles({
      "store/shell.json": JSON.stringify({
        selected: "own/s-1",
        layouts: { "own/s-1": olderFormat(), "engine-b/s-1": newer },
        sidebarWidth: 280,
      }),
    });
    const { stores, navigation: nav } = await open(files);
    expect(nav.layout(A)).toBeUndefined();
    expect(shown(drawnPanels(nav.layout(A), NONE))).toBe("agent");
    expect(nav.layout(B)).toEqual(newer);
    expect(nav.state.value).toMatchObject({ selected: A, sidebarWidth: 280 });

    nav.changePanels(A, NONE, { kind: "split", tab: "files", edge: "right" });
    await stores.flush();
    const stored = files.json("store/shell.json") as { layouts: Record<string, unknown> };
    expect(stored).toMatchObject({ selected: "own/s-1", sidebarWidth: 280, layouts: { "engine-b/s-1": newer } });
    expectSaved(stored.layouts["own/s-1"], nav.layout(A));
    expect(shown(nav.layout(A))).toBe("H(agent files)");
  });

  it("clamps the sidebar's width and ignores a damaged store", async () => {
    const files = new MemoryFiles({ "store/shell.json": JSON.stringify({ selected: 7, layouts: { "own/s-1": { primary: 3 }, bad: { primary: "files" } }, sidebarWidth: "wide" }) });
    const { navigation } = await open(files);
    expect(navigation.state.value).toMatchObject({ selected: null, layouts: {}, sidebarWidth: DEFAULT_SIDEBAR_WIDTH });
    navigation.setSidebarWidth(10_000);
    expect(navigation.state.value.sidebarWidth).toBe(320);
    navigation.setSidebarWidth(1);
    expect(navigation.state.value.sidebarWidth).toBe(200);
  });

  it("keeps the folded engines across a restart, and lets go of the ones no longer listed", async () => {
    const files = new MemoryFiles();
    const first = await open(files);
    first.navigation.toggleEngineFolded("own", ["own", "engine-b"]);
    first.navigation.toggleEngineFolded("engine-b", ["own", "engine-b"]);
    await first.stores.flush();
    const second = await open(files);
    expect(second.navigation.state.value.foldedEngines).toEqual(["own", "engine-b"]);
    second.navigation.toggleEngineFolded("own", ["own"]);
    expect(second.navigation.state.value.foldedEngines, "unfolded, and engine-b was forgotten").toEqual([]);
  });

  it("keeps the sidebar's list across a restart, projects on a first launch; the open project is not kept", async () => {
    const files = new MemoryFiles();
    const first = await open(files);
    expect(first.navigation.state.value).toMatchObject({ sidebarList: "projects", openProject: null });
    first.navigation.setSidebarList("inbox");
    first.navigation.enterProject("own", "p-1");
    expect(first.navigation.state.value).toMatchObject({ sidebarList: "inbox", openProject: { engineId: "own", projectId: "p-1" } });
    await first.stores.flush();
    expect(files.json("store/shell.json")).toEqual({ sidebarList: "inbox" });

    const second = await open(files);
    expect(second.navigation.state.value).toMatchObject({ sidebarList: "inbox", openProject: null });
    second.navigation.setSidebarList("active");
    second.navigation.enterProject("own", "p-1");
    second.navigation.leaveProject();
    expect(second.navigation.state.value).toMatchObject({ sidebarList: "active", openProject: null });

    // A value that is not a list falls back to the projects.
    await files.write("store/shell.json", JSON.stringify({ sidebarList: "elsewhere" }));
    expect((await open(files)).navigation.state.value.sidebarList).toBe("projects");
  });

  it("keeps the sidebar collapsed across a restart and brings it back at the same width", async () => {
    const files = new MemoryFiles();
    const first = await open(files);
    first.navigation.setSidebarWidth(288);
    first.navigation.setSidebarCollapsed(true);
    expect(first.navigation.state.value).toMatchObject({ sidebarCollapsed: true, sidebarWidth: 288 });
    await first.stores.flush();
    expect(files.json("store/shell.json")).toEqual({ sidebarWidth: 288, sidebarCollapsed: true });

    // Closed and opened again: still collapsed.
    const second = await open(files);
    expect(second.navigation.state.value).toMatchObject({ sidebarCollapsed: true, sidebarWidth: 288 });
    second.navigation.setSidebarCollapsed(false);
    expect(second.navigation.state.value).toMatchObject({ sidebarCollapsed: false, sidebarWidth: 288 });
    await second.stores.flush();
    expect(files.json("store/shell.json")).toEqual({ sidebarWidth: 288 });
  });

  it("reads anything but true in the store as a sidebar that shows", async () => {
    const { navigation } = await open(new MemoryFiles({ "store/shell.json": JSON.stringify({ sidebarCollapsed: "yes" }) }));
    expect(navigation.state.value.sidebarCollapsed).toBe(false);
  });

  it("clamps a stored width that is out of the range on load", async () => {
    const wide = await open(new MemoryFiles({ "store/shell.json": JSON.stringify({ sidebarWidth: 520 }) }));
    expect(wide.navigation.state.value.sidebarWidth).toBe(320);
    const old = await open(new MemoryFiles({ "store/shell.json": JSON.stringify({ sidebarWidth: 280 }) }));
    expect(old.navigation.state.value.sidebarWidth).toBe(280);
    const narrow = await open(new MemoryFiles({ "store/shell.json": JSON.stringify({ sidebarWidth: 120 }) }));
    expect(narrow.navigation.state.value.sidebarWidth).toBe(200);
    expect(DEFAULT_SIDEBAR_WIDTH).toBe(240);
  });

  it("tells its listeners only when something changes", async () => {
    const { navigation } = await open(new MemoryFiles());
    let changes = 0;
    navigation.state.subscribe(() => changes++);
    navigation.select(A);
    navigation.select(A);
    navigation.showSessions();
    navigation.setSidebarWidth(DEFAULT_SIDEBAR_WIDTH);
    expect(changes).toBe(1);
  });
});
