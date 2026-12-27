/*
 * The Git tab on screen: the repository and its picker, the branch,
 * «Preparados» and «Cambios» with the Mac's letters and colours, the clean and no-repository states, the diff in the
 * Mac's diff page (side by side or inline, previous / next, a new file, a rename), saving the working tree's side with
 * `git.save`, staging, unstaging, discarding with its question, and the commit; a past commit opened by its sha, the
 * scope «esta carpeta / todo el repo», and the git summary in the status bar (the session row has none). The
 * whole window with the sessions and the project features, over its engine doubles with the fake engine's git (`FakeGit`). The diff page
 * is a stand-in in a real iframe of the test's window, with the Mac's functions (jsdom cannot run Monaco itself).
 */
import { OWN_ENGINE_ID } from "@koe/koewire-client";
import { sessionsFeature } from "@koe/sessions";
import { type SessionRef, refKey, sessionRef } from "@koe/state";
import { FakeRpcError, Gate, readParams, resultFields, settle } from "@koe/testing";
import { createTexts } from "@koe/texts";
import { RpcMethods } from "@koecode/koewire";
import { act, cleanup, fireEvent } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { type Mounted, P_APP, SHARED, S_LOOSE, S_WEB, all, mount, one, twoEngines } from "../../shell/test/support";
import {
  GIT_TARGET_ID,
  addedLines,
  gitScopePrefix,
  gitSections,
  gitSummary,
  iframeFrame,
  inGitScope,
  openGitTab,
  parseGitDiff,
  projectFeature,
  removedLines,
  scopedPath,
  setTerminalEnvironment,
} from "../src/index";
import { gitNeighbour } from "../src/git/GitTab";
import { DEMO_GIT_FILES, FakeGit, fakeVersion, installGit, unifiedDiff } from "../src/testing/index";
import { DIFF_PAGE, type DiffPage } from "./monacoStandIns";

const es = createTexts("es").t;

const MAIN = sessionRef(OWN_ENGINE_ID, SHARED);
/** «scratch», a folder with two repositories inside. */
const SCRATCH = sessionRef(OWN_ENGINE_ID, S_LOOSE);
/** «web main», a folder without a repository. */
const WEB = sessionRef(OWN_ENGINE_ID, S_WEB);
const ROOT = "/Users/dev/app main";
const WORKSPACE = "/Users/dev/scratch";
const MAIN_KT = "app/src/Main.kt";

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
  readonly git: FakeGit;
  settle(): Promise<void>;
  open(ref: SessionRef): Promise<void>;
  click(selector: string, within?: Element): Promise<void>;
  /** The diff page, loaded with the stand-in the first time it is asked for. */
  page(): Promise<DiffPage>;
}

async function setUp(): Promise<Rig> {
  const engines = await twoEngines();
  const m = await mount({ features: [sessionsFeature, projectFeature], engines });
  setTerminalEnvironment(m.app.client, { keyboard: "pc" });
  const git = installGit(
    m.engines.own.host,
    m.engines.own.link,
    new FakeGit()
      .seed(ROOT, "main", DEMO_GIT_FILES)
      .seed(`${WORKSPACE}/api`, "dev", { "go.mod": { head: "module api\n", index: "module api\n", working: "module api\n\ngo 1.23\n" } })
      .seed(`${WORKSPACE}/web`, "main", { "index.html": { head: "<p>\n", index: "<p>\n", working: "<p>\n" } }),
  );
  const once = async () => {
    await settle();
    await new Promise((resolve) => setTimeout(resolve, 0));
    await settle();
  };
  const run = async () => {
    for (let i = 0; i < 4; i++) await act(once);
  };
  let loaded: { iframe: HTMLIFrameElement; page: DiffPage } | undefined;
  return {
    m,
    git,
    settle: run,
    async open(ref) {
      act(() => m.app.navigation.select(ref));
      await run();
      fireEvent.click(one(m.container, '.koe-session-rail [data-tab="git"]'));
      await run();
    },
    async click(selector, within = m.container) {
      fireEvent.click(one(within as HTMLElement, selector));
      await run();
    },
    async page() {
      const iframe = one(m.container, ".koe-git-diff iframe") as HTMLIFrameElement;
      if (loaded?.iframe !== iframe) {
        iframeFrame(iframe).run(DIFF_PAGE);
        act(() => {
          fireEvent.load(iframe);
        });
        await run();
        loaded = { iframe, page: iframe.contentWindow as unknown as DiffPage };
      }
      return loaded.page;
    },
  };
}

const paramsOf = <P = Record<string, unknown>,>(r: Rig, method: { name: string; params: unknown }) => r.m.engines.own.host.callsOf(method.name).map((call) => call.paramsOf(method as never) as P);
const callsOf = (r: Rig, method: { name: string }) => r.m.engines.own.host.callsOf(method.name).length;
/** Each section's rows: name, letter and its colour. */
const rows = (r: Rig, section: "staged" | "changes") =>
  all(r.m.container, `.koe-git-section[data-section="${section}"] .koe-git-row`).map((row) => [
    row.dataset["path"],
    row.querySelector(".koe-git-letter")?.textContent,
    (row.querySelector(".koe-git-letter") as HTMLElement | null)?.dataset["color"],
  ]);
const row = (r: Rig, section: "staged" | "changes", path: string) => one(r.m.container, `.koe-git-section[data-section="${section}"] .koe-git-row[data-path="${path}"]`);
/** The open confirmation: the shared dialog, over the window. */
const dialog = (_r: Rig) => document.body.querySelector<HTMLElement>('[role="alertdialog"]');
const dialogTitle = (r: Rig) => dialog(r)?.querySelector(".koe-ui-dialog-title")?.textContent;
/** Opens the header's picker `selector`: the shared `Menu`, in the window's overlay layer. */
async function openMenu(r: Rig, selector: string): Promise<HTMLElement> {
  await r.click(selector);
  return one(document.body, '[role="menu"]');
}
/** The open menu's items: each label and whether it is checked. */
const menuChoices = (menu: HTMLElement) => all(menu, '[role="menuitemcheckbox"]').map((item) => [item.textContent, item.getAttribute("aria-checked")]);
/** Chooses the open menu's item `label`. */
async function chooseFromMenu(r: Rig, label: string): Promise<void> {
  const item = all(one(document.body, '[role="menu"]'), '[role="menuitemcheckbox"]').find((element) => element.textContent === label);
  if (item === undefined) throw new Error(`no menu item ${label}`);
  fireEvent.click(item);
  await r.settle();
}

describe("GitTabTest", () => {
  it("the tab is the Mac's `git` and shows only where the engine offers git", async () => {
    const r = await setUp();
    act(() => r.m.app.navigation.select(MAIN));
    await r.settle();
    expect(one(r.m.container, '.koe-session-rail [data-tab="git"]').getAttribute("aria-label")).toBe(es("session_tab_git"));
  });

  it("keeps the changes readable without offering engine actions during a cut", async () => {
    const r = await setUp();
    await r.open(MAIN);
    const staged = rows(r, "staged");
    expect(staged.length).toBeGreaterThan(0);
    act(() => r.m.engines.own.link.drop());
    await r.settle();
    expect(rows(r, "staged")).toEqual(staged);
    expect(one(r.m.container, '[data-action="reload"]').hasAttribute("disabled")).toBe(true);
    expect(all(r.m.container, ".koe-git-action:enabled")).toEqual([]);
    act(() => void r.m.engines.own.link.connect());
    await r.settle();
    expect(all(r.m.container, ".koe-git-action:enabled").length).toBeGreaterThan(0);
  });

  it("opens the first repository of git.repos with its branch, «Preparados» and «Cambios» with the Mac's letters and colours", async () => {
    const r = await setUp();
    await r.open(MAIN);
    // The status bar's summary asks once for itself, the tab once.
    expect(paramsOf(r, RpcMethods.GitRepos)).toEqual([{ sessionId: SHARED }, { sessionId: SHARED }]);
    expect(paramsOf(r, RpcMethods.GitChanges).at(-1)).toEqual({ sessionId: SHARED, repoRoot: ROOT });
    // One repository: the header is the branch alone, as the Mac's; the repository's folder is its tooltip.
    expect(one(r.m.container, ".koe-git-header .koe-ui-panel-header-title").textContent).toBe("main");
    expect(one(r.m.container, ".koe-git-title").getAttribute("title")).toBe(ROOT);
    expect(r.m.container.querySelector(".koe-git-repo")).toBeNull();
    expect(r.m.container.querySelector(".koe-git-repos")).toBeNull();
    expect(one(r.m.container, ".koe-git-branch").textContent).toBe("main");

    const titles = all(r.m.container, ".koe-git-section-title").map((e) => e.textContent);
    expect(titles).toEqual([es("git_staged_changes"), es("git_changes")]);
    expect(rows(r, "staged")).toEqual([["README.md", "M", "blue"]]);
    // Unstaged first (the parser's order), then untracked with its green U; a deletion in red.
    expect(rows(r, "changes")).toEqual([
      [MAIN_KT, "M", "blue"],
      ["docs/old.md", "D", "red"],
      ["notas.txt", "U", "green"],
    ]);
    expect(all(r.m.container, ".koe-git-count").map((e) => [e.textContent, e.dataset["color"]])).toEqual([
      ["1", "green"],
      ["3", "orange"],
    ]);
    // The name and its folder, as the Mac's row.
    expect(row(r, "changes", MAIN_KT).querySelector(".koe-git-name")?.textContent).toBe("Main.kt");
    expect(row(r, "changes", MAIN_KT).querySelector(".koe-git-folder")?.textContent).toBe("app/src");
    // No file chosen yet: the Mac's hint.
    expect(one(r.m.container, '[data-note="select-file"]').textContent).toBe(es("git_select_file") + es("git_select_file_hint"));
  });

  it("a folder with several repositories has a picker; choosing one shows it, and the tab remembers it", async () => {
    const r = await setUp();
    await r.open(SCRATCH);
    // Several repositories: «repo · branch», and the picker is a menu with the current one checked.
    expect(one(r.m.container, ".koe-git-header .koe-ui-panel-header-title").textContent).toBe("api · dev");
    expect(menuChoices(await openMenu(r, ".koe-git-repos"))).toEqual([
      ["api", "true"],
      ["web", "false"],
    ]);
    expect(one(r.m.container, ".koe-git").dataset["repo"]).toBe(`${WORKSPACE}/api`);
    expect(one(r.m.container, ".koe-git-branch").textContent).toBe("dev");
    expect(rows(r, "changes")).toEqual([["go.mod", "M", "blue"]]);

    await chooseFromMenu(r, "web");
    expect(paramsOf(r, RpcMethods.GitChanges).at(-1)).toEqual({ sessionId: S_LOOSE, repoRoot: `${WORKSPACE}/web` });
    expect(one(r.m.container, ".koe-git-branch").textContent).toBe("main");
    expect(one(r.m.container, '[data-state="clean"]').textContent).toBe(es("git_no_changes") + es("git_directory_clean"));

    // Another tab and back: still `web`.
    fireEvent.click(one(r.m.container, '.koe-session-rail [data-tab="files"]'));
    await r.settle();
    fireEvent.click(one(r.m.container, '.koe-session-rail [data-tab="git"]'));
    await r.settle();
    expect(one(r.m.container, ".koe-git").dataset["repo"]).toBe(`${WORKSPACE}/web`);
    expect(menuChoices(await openMenu(r, ".koe-git-repos"))).toEqual([
      ["api", "false"],
      ["web", "true"],
    ]);
  });

  it("is hidden without a repository, and until the engine says there is one, as the Mac's hiddenTabs", async () => {
    const r = await setUp();
    act(() => r.m.app.navigation.select(WEB));
    await r.settle();
    expect(callsOf(r, RpcMethods.GitRepos)).toBeGreaterThan(0);
    expect(r.m.container.querySelector('.koe-session-rail [data-tab="git"]')).toBeNull();

    // An engine that does not answer `git.repos`: never known, never shown.
    r.m.engines.own.host.failing.set(RpcMethods.GitRepos.name, "unavailable");
    act(() => r.m.app.navigation.select(SCRATCH));
    await r.settle();
    expect(r.m.container.querySelector('.koe-session-rail [data-tab="git"]')).toBeNull();
  });

  it("its rail badge is the files changed over every repository, orange, and goes on the main tab", async () => {
    const r = await setUp();
    act(() => r.m.app.navigation.select(MAIN));
    await r.settle();
    const badge = () => all(r.m.container, '.koe-session-rail [data-tab="git"] .koe-ui-badge');
    // README.md staged, Main.kt changed, old.md deleted and notas.txt untracked; LICENSE is clean.
    expect(badge().map((b) => b.textContent)).toEqual(["4"]);
    expect(badge()[0]!.getAttribute("style")).toContain("--koe-system-orange");
    await r.open(MAIN);
    expect(badge()).toEqual([]);
  });

  it("a file's diff is the Mac's diff page, HEAD against the working tree, side by side or inline, with previous / next", async () => {
    const r = await setUp();
    await r.open(MAIN);
    await r.click(`.koe-git-section[data-section="changes"] .koe-git-row[data-path="${MAIN_KT}"]`);
    const page = await r.page();
    expect(paramsOf(r, RpcMethods.GitContent)).toEqual([
      { sessionId: SHARED, repoRoot: ROOT, path: MAIN_KT, kind: "head" },
      { sessionId: SHARED, repoRoot: ROOT, path: MAIN_KT, kind: "working" },
    ]);
    const file = DEMO_GIT_FILES[MAIN_KT]!;
    expect(page.calls).toContainEqual(["initEditor", false]);
    expect(page.calls).toContainEqual(["setLanguage", "kotlin"]);
    expect(page.calls).toContainEqual(["setSideBySide", true]);
    expect(page.calls).toContainEqual(["setDiffContent", file.head, file.working]);
    expect(row(r, "changes", MAIN_KT).dataset["selected"]).toBe("true");
    expect(one(r.m.container, ".koe-git-path").textContent).toBe(MAIN_KT);
    expect(all(r.m.container, ".koe-git-counts span").map((e) => e.textContent)).toEqual(["+1", "−1"]);
    expect(one(r.m.container, '[data-layout="side-by-side"]').getAttribute("aria-checked")).toBe("true");

    await r.click('[data-layout="inline"]');
    expect(page.calls.at(-1)).toEqual(["setSideBySide", false]);
    expect(one(r.m.container, '[data-layout="inline"]').getAttribute("aria-checked")).toBe("true");

    await r.click('[data-action="next-change"]');
    expect(one(r.m.container, '[data-note="position"]').textContent).toBe("1/2");
    await r.click('[data-action="next-change"]');
    expect(one(r.m.container, '[data-note="position"]').textContent).toBe("2/2");
    await r.click('[data-action="previous-change"]');
    expect(one(r.m.container, '[data-note="position"]').textContent).toBe("1/2");

    // The layout is the window's: another file opens inline too.
    await r.click(`.koe-git-section[data-section="staged"] .koe-git-row[data-path="README.md"]`);
    expect(page.calls.at(-3)).toEqual(["setSideBySide", false]);
    expect(page.calls.at(-2)).toEqual(["setDiffContent", "# KoeCode\n", "# KoeCode\nVoz para Claude Code.\n"]);
    expect(r.m.container.querySelector('[data-note="position"]')).toBeNull();
  });

  it("an open untracked file follows repository updates without replacing a draft", async () => {
    const r = await setUp();
    await r.open(MAIN);
    await r.click('.koe-git-section[data-section="changes"] .koe-git-row[data-path="notas.txt"]');
    const page = await r.page();
    r.git.edit(ROOT, "notas.txt", "First edit\n");
    await r.settle();
    expect(page.shownText()).toBe("First edit\n");
    act(() => page.userTypes("Mine\n"));
    await r.settle();
    r.git.edit(ROOT, "notas.txt", "Second edit\n");
    await r.settle();
    expect(page.shownText()).toBe("First edit\nMine\n");
    act(() => page.userUndoes("Mine\n"));
    await r.settle();
    expect(page.shownText()).toBe("Second edit\n");
  });

  it("a new file comes whole and inline with «Archivo nuevo»; a renamed one says where it comes from", async () => {
    const r = await setUp();
    await r.open(MAIN);
    await r.click(`.koe-git-section[data-section="changes"] .koe-git-row[data-path="notas.txt"]`);
    const page = await r.page();
    // No HEAD version to ask for.
    expect(paramsOf(r, RpcMethods.GitContent)).toEqual([{ sessionId: SHARED, repoRoot: ROOT, path: "notas.txt", kind: "working" }]);
    expect(page.calls).toContainEqual(["setSideBySide", false]);
    expect(page.calls).toContainEqual(["setDiffContent", "", "Ideas para la demo\n"]);
    expect(one(r.m.container, '[data-note="new-file"]').textContent).toBe(es("git_new_file"));
    expect(r.m.container.querySelector(".koe-git-layout")).toBeNull();

    // A staged rename (the engine's raw diff): R in orange, its origin in the header, its HEAD read at the old path.
    const rename = "diff --git a/docs/old.md b/docs/new.md\nsimilarity index 90%\nrename from docs/old.md\nrename to docs/new.md\n--- a/docs/old.md\n+++ b/docs/new.md\n@@ -1 +1 @@\n-Viejo\n+Nuevo\n";
    r.m.engines.own.host.handlers.set(RpcMethods.GitChanges.name, () => resultFields(RpcMethods.GitChanges, { stagedDiff: rename, unstagedDiff: "", untracked: [] }));
    r.m.engines.own.host.handlers.set(RpcMethods.GitContent.name, () => resultFields(RpcMethods.GitContent, { content: "Viejo\n" }));
    r.git.edit(ROOT, "LICENSE", "MIT License\n");
    await r.settle();
    expect(rows(r, "staged")).toEqual([["docs/new.md", "R", "orange"]]);
    await r.click(`.koe-git-section[data-section="staged"] .koe-git-row[data-path="docs/new.md"]`);
    expect(one(r.m.container, '[data-note="renamed"]').textContent).toBe(es("git_renamed_from", "docs/old.md"));
    expect(paramsOf(r, RpcMethods.GitContent).slice(-2)).toEqual([
      { sessionId: SHARED, repoRoot: ROOT, path: "docs/old.md", kind: "head" },
      { sessionId: SHARED, repoRoot: ROOT, path: "docs/new.md", kind: "working" },
    ]);
  });

  it("editing the working tree's side and saving sends git.save, and the diff and the list follow", async () => {
    const r = await setUp();
    await r.open(MAIN);
    await r.click(`.koe-git-section[data-section="changes"] .koe-git-row[data-path="${MAIN_KT}"]`);
    const page = await r.page();
    const working = DEMO_GIT_FILES[MAIN_KT]!.working!;

    // Ctrl+S in Monaco.
    act(() => page.userTypes("fun step13() = 13\n"));
    act(() => page.userSaves());
    await r.settle();
    expect(paramsOf(r, RpcMethods.GitSave)).toEqual([{ sessionId: SHARED, repoRoot: ROOT, path: MAIN_KT, content: `${working}fun step13() = 13\n`, ifVersion: fakeVersion(working) }]);
    expect(r.git.filesOf(ROOT).get(MAIN_KT)?.working).toBe(`${working}fun step13() = 13\n`);
    // The list's counts follow the engine; the editor keeps what the user saved (nothing new to put in).
    const hunks = parseGitDiff(unifiedDiff(MAIN_KT, DEMO_GIT_FILES[MAIN_KT]!.index, `${working}fun step13() = 13\n`))[0]!.diff.hunks;
    expect(all(r.m.container, ".koe-git-counts span").map((e) => e.textContent)).toEqual([`+${addedLines(hunks)}`, `−${removedLines(hunks)}`]);
    expect(page.calls.filter((c) => c[0] === "setDiffContent")).toHaveLength(1);

    // The Save button and Ctrl+S in the detail do the same.
    act(() => page.userTypes("// fin\n"));
    await r.click('.koe-git-detail-header [data-action="save"]');
    expect(paramsOf(r, RpcMethods.GitSave).at(-1)?.content).toBe(`${working}fun step13() = 13\n// fin\n`);
    act(() => page.userTypes("// otra\n"));
    fireEvent.keyDown(one(r.m.container, ".koe-git-detail"), { key: "s", ctrlKey: true });
    await r.settle();
    expect(paramsOf(r, RpcMethods.GitSave)).toHaveLength(3);

    // The agent changes the file: the open diff reads it again (no unsaved edits).
    r.git.edit(ROOT, MAIN_KT, "fun agent() = 1\n");
    await r.settle();
    expect(page.calls.filter((c) => c[0] === "setDiffContent").at(-1)).toEqual(["setDiffContent", DEMO_GIT_FILES[MAIN_KT]!.head, "fun agent() = 1\n"]);

    // A refused save says so and keeps the edits.
    r.m.engines.own.host.failing.set(RpcMethods.GitSave.name, "conflict");
    act(() => page.userTypes("x"));
    act(() => page.userSaves());
    await r.settle();
    expect(one(r.m.container, '[data-error="save"]').textContent).toContain(es("git_save_failed", "").trim());
    expect(r.git.filesOf(ROOT).get(MAIN_KT)?.working).toBe("fun agent() = 1\n");
  });

  it("saving with nothing typed writes nothing", async () => {
    const r = await setUp();
    await r.open(MAIN);
    await r.click(`.koe-git-section[data-section="changes"] .koe-git-row[data-path="${MAIN_KT}"]`);
    const page = await r.page();
    act(() => page.userSaves());
    await r.click('.koe-git-detail-header [data-action="save"]');
    act(() => page.userTypes("a"));
    act(() => page.userUndoes("a"));
    act(() => page.userSaves());
    await r.settle();
    expect(callsOf(r, RpcMethods.GitSave)).toBe(0);
    expect(dialog(r)).toBeNull();
  });

  it("with no version known, the user is asked before writing over the file", async () => {
    const r = await setUp();
    r.m.engines.own.host.handlers.set(RpcMethods.GitContent.name, (params) => {
      const { path, kind } = readParams(RpcMethods.GitContent, params);
      return resultFields(RpcMethods.GitContent, { content: r.git.filesOf(ROOT).get(path)![kind === "head" ? "head" : "working"]! });
    });
    await r.open(MAIN);
    await r.click(`.koe-git-section[data-section="changes"] .koe-git-row[data-path="${MAIN_KT}"]`);
    const page = await r.page();
    act(() => page.userTypes("mine\n"));
    act(() => page.userSaves());
    await r.settle();
    expect(callsOf(r, RpcMethods.GitSave)).toBe(0);
    expect(dialog(r)?.textContent).toContain(es("files_overwrite_message"));
    await r.click('[role="alertdialog"] [data-action="confirm"]', document.body);
    expect(r.git.filesOf(ROOT).get(MAIN_KT)?.working).toBe(`${DEMO_GIT_FILES[MAIN_KT]!.working!}mine\n`);
  });

  it("a save over another program's version asks, keeps the text and writes over it only if the user says so", async () => {
    const r = await setUp();
    await r.open(MAIN);
    await r.click(`.koe-git-section[data-section="changes"] .koe-git-row[data-path="${MAIN_KT}"]`);
    const page = await r.page();
    const working = DEMO_GIT_FILES[MAIN_KT]!.working!;
    const onEngine = () => r.git.filesOf(ROOT).get(MAIN_KT)?.working;

    // Two saves in a row: the second is over what the first wrote.
    act(() => page.userTypes("a\n"));
    act(() => page.userSaves());
    act(() => page.userTypes("b\n"));
    act(() => page.userSaves());
    await r.settle();
    expect(document.body.querySelector('[role="alertdialog"]')).toBeNull();
    expect(onEngine()).toBe(`${working}a\nb\n`);

    act(() => page.userTypes("mine\n"));
    r.git.edit(ROOT, MAIN_KT, "fun agent() = 1\n");
    await r.settle();
    act(() => page.userSaves());
    await r.settle();
    expect(one(document.body, '[role="alertdialog"]').textContent).toContain(es("files_overwrite_message"));
    await r.click('[role="alertdialog"] [data-action="cancel"]', document.body);
    expect(document.body.querySelector('[role="alertdialog"]')).toBeNull();
    expect(onEngine()).toBe("fun agent() = 1\n");
    expect(page.calls.filter((c) => c[0] === "setDiffContent"), "the editor keeps the user's text").toHaveLength(1);

    act(() => page.userSaves());
    await r.settle();
    await r.click('[role="alertdialog"] [data-action="confirm"]', document.body);
    expect(paramsOf(r, RpcMethods.GitSave).at(-1)?.ifVersion).toBeUndefined();
    expect(onEngine()).toBe(`${working}a\nb\nmine\n`);
  });

  it("what is typed over a file stays through another file, and is saved over the version it was typed over", async () => {
    const r = await setUp();
    await r.open(MAIN);
    const main = `.koe-git-section[data-section="changes"] .koe-git-row[data-path="${MAIN_KT}"]`;
    await r.click(main);
    const page = await r.page();
    const working = DEMO_GIT_FILES[MAIN_KT]!.working!;
    expect(r.m.container.querySelector(".koe-git-unsaved")).toBeNull();
    act(() => page.userTypes("// mine\n"));
    await r.settle();
    expect(one(r.m.container, ".koe-git-unsaved").getAttribute("aria-label")).toBe(es("files_modified"));

    await r.click('.koe-git-row[data-path="README.md"]');
    expect(page.shownText()).toBe(DEMO_GIT_FILES["README.md"]!.working);
    expect(r.m.container.querySelector(".koe-git-unsaved")).toBeNull();
    // Another program writes the file meanwhile.
    r.git.edit(ROOT, MAIN_KT, "fun agent() = 1\n");
    await r.settle();
    await r.click(main);
    expect(page.shownText()).toBe(`${working}// mine\n`);
    act(() => page.userSaves());
    await r.settle();
    expect(paramsOf(r, RpcMethods.GitSave).at(-1)?.ifVersion).toBe(fakeVersion(working));
    expect(dialog(r)?.textContent).toContain(es("files_overwrite_message"));
    await r.click('[role="alertdialog"] [data-action="confirm"]', document.body);
    expect(r.git.filesOf(ROOT).get(MAIN_KT)?.working).toBe(`${working}// mine\n`);
    expect(r.m.container.querySelector(".koe-git-unsaved")).toBeNull();
  });

  it("a save while another file loads writes neither's text in the other, and the one typed is kept", async () => {
    const r = await setUp();
    await r.open(MAIN);
    const main = `.koe-git-section[data-section="changes"] .koe-git-row[data-path="${MAIN_KT}"]`;
    await r.click(main);
    const page = await r.page();
    const working = DEMO_GIT_FILES[MAIN_KT]!.working!;
    const readme = DEMO_GIT_FILES["README.md"]!.working!;
    act(() => page.userTypes("// mine\n"));
    const gate = new Gate();
    r.m.engines.own.host.gates.set(RpcMethods.GitContent.name, gate);
    await r.click('.koe-git-row[data-path="README.md"]');
    act(() => page.userSaves());
    fireEvent.keyDown(one(r.m.container, ".koe-git-detail"), { key: "s", ctrlKey: true });
    fireEvent.keyDown(one(r.m.container, ".koe-git-detail"), { key: "s", metaKey: true });
    await r.settle();
    gate.open();
    r.m.engines.own.host.gates.delete(RpcMethods.GitContent.name);
    await r.settle();
    expect(page.shownText()).toBe(readme);
    expect(callsOf(r, RpcMethods.GitSave)).toBe(0);
    expect(r.git.filesOf(ROOT).get("README.md")?.working).toBe(readme);

    await r.click(main);
    expect(page.shownText()).toBe(`${working}// mine\n`);
    act(() => page.userSaves());
    await r.settle();
    expect(paramsOf(r, RpcMethods.GitSave)).toMatchObject([{ path: MAIN_KT, content: `${working}// mine\n`, ifVersion: fakeVersion(working) }]);
  });

  it("what is typed while the file is read again stays", async () => {
    const r = await setUp();
    await r.open(MAIN);
    await r.click(`.koe-git-section[data-section="changes"] .koe-git-row[data-path="${MAIN_KT}"]`);
    const page = await r.page();
    const working = DEMO_GIT_FILES[MAIN_KT]!.working!;
    const gate = new Gate();
    r.m.engines.own.host.gates.set(RpcMethods.GitContent.name, gate);
    r.git.edit(ROOT, MAIN_KT, "fun agent() = 1\n");
    await r.settle();
    act(() => page.userTypes("// mine\n"));
    gate.open();
    r.m.engines.own.host.gates.delete(RpcMethods.GitContent.name);
    await r.settle();
    expect(page.shownText()).toBe(`${working}// mine\n`);
  });

  it("once what was typed is undone, the file shows as another program left it meanwhile", async () => {
    const r = await setUp();
    await r.open(MAIN);
    await r.click(`.koe-git-section[data-section="changes"] .koe-git-row[data-path="${MAIN_KT}"]`);
    const page = await r.page();
    act(() => page.userTypes("// mine\n"));
    await r.settle();
    r.git.edit(ROOT, MAIN_KT, "fun agent() = 1\n");
    await r.settle();
    act(() => page.userUndoes("// mine\n"));
    await r.settle();
    expect(page.shownText()).toBe("fun agent() = 1\n");

    // Typed while the file is read again, and undone.
    const gate = new Gate();
    r.m.engines.own.host.gates.set(RpcMethods.GitContent.name, gate);
    r.git.edit(ROOT, MAIN_KT, "fun agent() = 2\n");
    await r.settle();
    act(() => page.userTypes("// mine\n"));
    gate.open();
    r.m.engines.own.host.gates.delete(RpcMethods.GitContent.name);
    await r.settle();
    act(() => page.userUndoes("// mine\n"));
    await r.settle();
    expect(page.shownText()).toBe("fun agent() = 2\n");
    act(() => page.userTypes("// mine\n"));
    act(() => page.userSaves());
    await r.settle();
    expect(paramsOf(r, RpcMethods.GitSave).at(-1)?.ifVersion).toBe(fakeVersion("fun agent() = 2\n"));
  });

  it("what is typed just as the file read again goes in is saved over the version it was typed over", async () => {
    const r = await setUp();
    await r.open(MAIN);
    await r.click(`.koe-git-section[data-section="changes"] .koe-git-row[data-path="${MAIN_KT}"]`);
    const page = await r.page();
    const working = DEMO_GIT_FILES[MAIN_KT]!.working!;
    // The app looks for typed text before reading the file, and once it is read.
    page.userTypesAfterReads(2, "// mine\n");
    r.git.edit(ROOT, MAIN_KT, "fun agent() = 1\n");
    await r.settle();
    expect(page.shownText()).toBe(`${working}// mine\n`);
    act(() => page.userSaves());
    await r.settle();
    expect(paramsOf(r, RpcMethods.GitSave).at(-1)?.ifVersion).toBe(fakeVersion(working));
    expect(r.git.filesOf(ROOT).get(MAIN_KT)?.working).toBe("fun agent() = 1\n");
  });

  it("what is typed stays when the tab is left, and when git no longer lists the file", async () => {
    const r = await setUp();
    await r.open(MAIN);
    await r.click(`.koe-git-section[data-section="changes"] .koe-git-row[data-path="${MAIN_KT}"]`);
    const { index, working } = DEMO_GIT_FILES[MAIN_KT]!;
    const page = await r.page();
    act(() => page.userTypes("// mine\n"));
    await r.settle();
    await r.click('.koe-session-rail [data-tab="files"]');
    // The file is as the last commit has it: no change left.
    r.git.edit(ROOT, MAIN_KT, index);
    await r.settle();
    await r.click('.koe-session-rail [data-tab="git"]');
    expect(rows(r, "changes").map(([path]) => path)).toContain(MAIN_KT);
    expect((await r.page()).shownText()).toBe(`${working}// mine\n`);
  });

  it("discarding a file's changes takes what was typed over them", async () => {
    const r = await setUp();
    await r.open(MAIN);
    const main = `.koe-git-section[data-section="changes"] .koe-git-row[data-path="${MAIN_KT}"]`;
    await r.click(main);
    const page = await r.page();
    act(() => page.userTypes("// mine\n"));
    await r.settle();
    await r.click(`.koe-git-row[data-path="${MAIN_KT}"] [data-action="discard"]`);
    await r.click('[role="alertdialog"] [data-action="confirm"]', document.body);
    expect(rows(r, "changes").map(([path]) => path)).not.toContain(MAIN_KT);
    r.git.edit(ROOT, MAIN_KT, "fun agent() = 1\n");
    await r.settle();
    expect(page.shownText()).toBe("fun agent() = 1\n");
  });

  it("stages and unstages a file and everything; the list follows git.changed", async () => {
    const r = await setUp();
    await r.open(MAIN);
    await r.click(`.koe-git-row[data-path="${MAIN_KT}"] [data-action="stage"]`);
    expect(paramsOf(r, RpcMethods.GitAction)).toEqual([{ sessionId: SHARED, repoRoot: ROOT, action: "stage", path: MAIN_KT }]);
    expect(rows(r, "staged").map(([path]) => path)).toEqual(["README.md", MAIN_KT]);
    expect(rows(r, "changes").map(([path]) => path)).toEqual(["docs/old.md", "notas.txt"]);

    await r.click(`.koe-git-section[data-section="staged"] .koe-git-row[data-path="README.md"] [data-action="unstage"]`);
    expect(paramsOf(r, RpcMethods.GitAction).at(-1)).toEqual({ sessionId: SHARED, repoRoot: ROOT, action: "unstage", path: "README.md" });
    expect(rows(r, "staged").map(([path]) => path)).toEqual([MAIN_KT]);

    await r.click('[data-action="stage-all"]');
    expect(paramsOf(r, RpcMethods.GitAction).at(-1)).toEqual({ sessionId: SHARED, repoRoot: ROOT, action: "stage_all" });
    expect(r.m.container.querySelector('.koe-git-section[data-section="changes"]')).toBeNull();
    expect(rows(r, "staged").map(([path, letter]) => `${letter} ${path}`)).toEqual(["M README.md", `M ${MAIN_KT}`, "D docs/old.md", "A notas.txt"]);

    await r.click('[data-action="unstage-all"]');
    expect(paramsOf(r, RpcMethods.GitAction).at(-1)).toEqual({ sessionId: SHARED, repoRoot: ROOT, action: "unstage_all" });
    expect(r.m.container.querySelector('.koe-git-section[data-section="staged"]')).toBeNull();
    // None of these asked first.
    expect(dialog(r)).toBeNull();
  });

  it("the open file follows its path when it is staged", async () => {
    const r = await setUp();
    await r.open(MAIN);
    await r.click(`.koe-git-section[data-section="changes"] .koe-git-row[data-path="${MAIN_KT}"]`);
    await r.click(`.koe-git-row[data-path="${MAIN_KT}"] [data-action="stage"]`);
    expect(row(r, "staged", MAIN_KT).dataset["selected"]).toBe("true");
    expect(one(r.m.container, ".koe-git-path").textContent).toBe(MAIN_KT);
  });

  it("discarding a file, everything, or deleting an untracked file asks first; «Cancelar» sends nothing", async () => {
    const r = await setUp();
    await r.open(MAIN);

    await r.click(`.koe-git-row[data-path="${MAIN_KT}"] [data-action="discard"]`);
    expect(dialogTitle(r)).toBe(es("git_discard_confirm_title", "Main.kt"));
    expect(one(dialog(r)!, ".koe-project-confirm-message").textContent).toBe(es("git_discard_message"));
    await r.click('[role="alertdialog"] [data-action="cancel"]', document.body);
    expect(dialog(r)).toBeNull();
    expect(callsOf(r, RpcMethods.GitAction)).toBe(0);

    await r.click(`.koe-git-row[data-path="${MAIN_KT}"] [data-action="discard"]`);
    expect(one(dialog(r)!, '[data-action="confirm"]').textContent).toBe(es("git_discard_changes"));
    await r.click('[role="alertdialog"] [data-action="confirm"]', document.body);
    expect(paramsOf(r, RpcMethods.GitAction)).toEqual([{ sessionId: SHARED, repoRoot: ROOT, action: "discard", path: MAIN_KT }]);
    expect(rows(r, "changes").map(([path]) => path)).toEqual(["docs/old.md", "notas.txt"]);

    await r.click('.koe-git-row[data-path="notas.txt"] [data-action="delete"]');
    expect(dialogTitle(r)).toBe(es("git_delete_title", "notas.txt"));
    expect(one(dialog(r)!, ".koe-project-confirm-message").textContent).toBe(es("git_delete_message"));
    fireEvent.keyDown(document, { key: "Escape" });
    await r.settle();
    expect(callsOf(r, RpcMethods.GitAction)).toBe(1);
    await r.click('.koe-git-row[data-path="notas.txt"] [data-action="delete"]');
    await r.click('[role="alertdialog"] [data-action="confirm"]', document.body);
    expect(paramsOf(r, RpcMethods.GitAction).at(-1)).toEqual({ sessionId: SHARED, repoRoot: ROOT, action: "remove_untracked", path: "notas.txt" });
    expect(r.git.filesOf(ROOT).has("notas.txt")).toBe(false);

    await r.click('[data-action="discard-all"]');
    expect(dialogTitle(r)).toBe(es("git_discard_all_title"));
    await r.click('[role="alertdialog"] [data-action="cancel"]', document.body);
    expect(callsOf(r, RpcMethods.GitAction)).toBe(2);
    await r.click('[data-action="discard-all"]');
    await r.click('[role="alertdialog"] [data-action="confirm"]', document.body);
    expect(paramsOf(r, RpcMethods.GitAction).at(-1)).toEqual({ sessionId: SHARED, repoRoot: ROOT, action: "discard_all" });
    expect(r.m.container.querySelector('.koe-git-section[data-section="changes"]')).toBeNull();
    expect(rows(r, "staged").map(([path]) => path)).toEqual(["README.md"]);
  });

  it("an action git refuses shows git's reason", async () => {
    const r = await setUp();
    await r.open(MAIN);
    r.m.engines.own.host.handlers.set(RpcMethods.GitAction.name, () => {
      throw new FakeRpcError("conflict", "fatal: Unable to create '.git/index.lock': File exists.");
    });
    await r.click(`.koe-git-row[data-path="${MAIN_KT}"] [data-action="stage"]`);
    expect(one(r.m.container, '[data-error="action"]').textContent).toBe(es("git_action_failed", "fatal: Unable to create '.git/index.lock': File exists."));
  });

  it("«Commit» only with something staged and a message; accepted, the field empties and the list follows; refused, git's text shows and the message stays", async () => {
    const r = await setUp();
    await r.open(MAIN);
    const button = () => one(r.m.container, '[data-action="commit"]') as HTMLButtonElement;
    const field = () => one(r.m.container, ".koe-git-message") as HTMLTextAreaElement;
    expect(button().textContent).toBe(es("git_commit_action"));
    expect(field().getAttribute("placeholder")).toBe(es("git_commit_message_hint"));
    // README.md is staged, but there is no message (or only spaces).
    expect(button().disabled).toBe(true);
    fireEvent.change(field(), { target: { value: "   \n " } });
    await r.settle();
    expect(button().disabled).toBe(true);

    // Nothing staged: off, whatever the message.
    await r.click('[data-action="unstage-all"]');
    fireEvent.change(field(), { target: { value: "e3: prueba" } });
    await r.settle();
    expect(button().disabled).toBe(true);

    await r.click(`.koe-git-row[data-path="${MAIN_KT}"] [data-action="stage"]`);
    expect(button().disabled).toBe(false);
    await r.click('[data-action="commit"]');
    expect(paramsOf(r, RpcMethods.GitCommit)).toEqual([{ sessionId: SHARED, repoRoot: ROOT, message: "e3: prueba" }]);
    expect(field().value).toBe("");
    expect(r.git.log(ROOT)[0]?.subject).toBe("e3: prueba");
    expect(r.m.container.querySelector('.koe-git-section[data-section="staged"]')).toBeNull();
    expect(button().disabled).toBe(true);

    // git refuses: its text is seen, and the message stays.
    await r.click('[data-action="stage-all"]');
    r.m.engines.own.host.handlers.set(RpcMethods.GitCommit.name, () => {
      throw new FakeRpcError("conflict", "error: gpg failed to sign the data");
    });
    fireEvent.change(field(), { target: { value: "segundo" } });
    await r.settle();
    await r.click('[data-action="commit"]');
    expect(one(r.m.container, '[data-error="commit"]').textContent).toBe(es("git_commit_failed", "error: gpg failed to sign the data"));
    expect(field().value).toBe("segundo");
    // Writing again clears it.
    fireEvent.change(field(), { target: { value: "segundo intento" } });
    await r.settle();
    expect(r.m.container.querySelector('[data-error="commit"]')).toBeNull();
  });

  it("the sidebar is drawn with the shared primitives: PanelHeader, count capsules, ListRow options, TextArea and the primary Button", async () => {
    const r = await setUp();
    await r.open(MAIN);
    const header = one(r.m.container, ".koe-git-sidebar > .koe-ui-panel-header");
    expect(header.querySelector('[data-icon="arrow.triangle.branch"]')).not.toBeNull();
    expect(one(header, '[data-action="reload"]').getAttribute("aria-label")).toBe(es("git_reload"));
    expect(all(r.m.container, ".koe-git-count").every((count) => count.classList.contains("koe-ui-badge"))).toBe(true);
    const staged = row(r, "staged", "README.md");
    expect(staged.classList.contains("koe-ui-list-row")).toBe(true);
    expect(staged.getAttribute("role")).toBe("option");
    expect(staged.getAttribute("aria-selected")).toBe("false");
    expect(one(staged, '[data-action="unstage"] [data-icon="minus"]')).not.toBeNull();
    expect(one(row(r, "changes", MAIN_KT), '[data-action="discard"] [data-icon="arrow.uturn.backward"]')).not.toBeNull();
    expect(one(row(r, "changes", MAIN_KT), '[data-action="stage"] [data-icon="plus"]')).not.toBeNull();
    expect(row(r, "changes", "docs/old.md").dataset["kind"]).toBe("D");
    expect(one(r.m.container, ".koe-git-message").classList.contains("koe-ui-text-area")).toBe(true);
    expect(one(r.m.container, '[data-action="commit"]').dataset["variant"]).toBe("primary");
  });

  it("the diff header and the empty states are the shared primitives: PanelHeader, Segmented, chevron IconButtons, EmptyState", async () => {
    const r = await setUp();
    await r.open(MAIN);
    expect(one(r.m.container, '[data-note="select-file"]').classList.contains("koe-ui-empty-state")).toBe(true);
    await r.click(`.koe-git-section[data-section="changes"] .koe-git-row[data-path="${MAIN_KT}"]`);
    await r.page();
    const header = one(r.m.container, ".koe-git-detail-header");
    expect(header.classList.contains("koe-ui-panel-header")).toBe(true);
    expect(one(header, ".koe-git-layout").getAttribute("role")).toBe("radiogroup");
    expect(one(header, ".koe-git-layout").getAttribute("aria-label")).toBe(es("git_diff_view"));
    expect(one(header, '[data-action="previous-change"] [data-icon="chevron.up"]')).not.toBeNull();
    expect(one(header, '[data-action="next-change"] [data-icon="chevron.down"]')).not.toBeNull();
    expect(one(header, '[data-action="save"] [data-icon="square.and.arrow.down"]')).not.toBeNull();
    expect(header.querySelector("svg:not([data-icon])")).toBeNull();
  });

  it("a section folds and unfolds with its chevron, for as long as the tab is shown", async () => {
    const r = await setUp();
    await r.open(MAIN);
    const toggle = () => one(r.m.container, '.koe-git-section[data-section="changes"] .koe-git-section-toggle');
    expect(toggle().getAttribute("aria-expanded")).toBe("true");
    expect(one(toggle(), '[data-icon="chevron.right"]')).not.toBeNull();
    await r.click('.koe-git-section[data-section="changes"] .koe-git-section-toggle');
    expect(toggle().getAttribute("aria-expanded")).toBe("false");
    expect(rows(r, "changes")).toEqual([]);
    expect(rows(r, "staged")).toEqual([["README.md", "M", "blue"]]);
    // The count and the actions stay on the folded header.
    expect(one(r.m.container, '.koe-git-section[data-section="changes"] .koe-git-count').textContent).toBe("3");
    expect(r.m.container.querySelector('[data-action="stage-all"]')).not.toBeNull();
    await r.click('.koe-git-section[data-section="changes"] .koe-git-section-toggle');
    expect(rows(r, "changes").map(([path]) => path)).toEqual([MAIN_KT, "docs/old.md", "notas.txt"]);
  });

  it("Up and Down in the list select the previous or next file, across the sections, and show its diff", async () => {
    const r = await setUp();
    await r.open(MAIN);
    // One row in the tab order: the first, while nothing is chosen.
    expect(all(r.m.container, '.koe-git-row[tabindex="0"]').map((e) => e.dataset["path"])).toEqual(["README.md"]);
    await r.click(`.koe-git-section[data-section="changes"] .koe-git-row[data-path="${MAIN_KT}"]`);
    expect(all(r.m.container, '.koe-git-row[tabindex="0"]').map((e) => e.dataset["path"])).toEqual([MAIN_KT]);
    const press = async (key: string) => {
      fireEvent.keyDown(document.activeElement as HTMLElement, { key });
      await r.settle();
    };
    row(r, "changes", MAIN_KT).focus();

    await press("ArrowDown");
    expect(row(r, "changes", "docs/old.md").dataset["selected"]).toBe("true");
    expect(document.activeElement).toBe(row(r, "changes", "docs/old.md"));
    expect(one(r.m.container, ".koe-git-path").textContent).toBe("docs/old.md");

    await press("ArrowUp");
    await press("ArrowUp");
    expect(row(r, "staged", "README.md").dataset["selected"]).toBe("true");
    expect(document.activeElement).toBe(row(r, "staged", "README.md"));
    expect(one(r.m.container, ".koe-git-path").textContent).toBe("README.md");
    // The first row stays where it is.
    await press("ArrowUp");
    expect(row(r, "staged", "README.md").dataset["selected"]).toBe("true");

    // A folded section is skipped: from the last staged file there is nothing below.
    await r.click('.koe-git-section[data-section="changes"] .koe-git-section-toggle');
    row(r, "staged", "README.md").focus();
    await press("ArrowDown");
    expect(row(r, "staged", "README.md").dataset["selected"]).toBe("true");
  });

  it("the list's neighbours: the previous and next key, none past either end or for an unknown key", () => {
    expect(gitNeighbour(["a", "b", "c"], "b", 1)).toBe("c");
    expect(gitNeighbour(["a", "b", "c"], "b", -1)).toBe("a");
    expect(gitNeighbour(["a", "b", "c"], "c", 1)).toBeUndefined();
    expect(gitNeighbour(["a", "b", "c"], "a", -1)).toBeUndefined();
    expect(gitNeighbour(["a", "b"], "x", 1)).toBeUndefined();
  });

  it("Ctrl+Enter in the message commits", async () => {
    const r = await setUp();
    await r.open(MAIN);
    const field = one(r.m.container, ".koe-git-message") as HTMLTextAreaElement;
    fireEvent.change(field, { target: { value: "atajo" } });
    await r.settle();
    fireEvent.keyDown(field, { key: "Enter", ctrlKey: true });
    await r.settle();
    expect(paramsOf(r, RpcMethods.GitCommit)).toEqual([{ sessionId: SHARED, repoRoot: ROOT, message: "atajo" }]);
  });

  it("the message and the open file stay when the tab is left and shown again", async () => {
    const r = await setUp();
    await r.open(MAIN);
    await r.click(`.koe-git-section[data-section="changes"] .koe-git-row[data-path="${MAIN_KT}"]`);
    fireEvent.change(one(r.m.container, ".koe-git-message"), { target: { value: "a medias" } });
    await r.settle();
    fireEvent.click(one(r.m.container, '.koe-session-rail [data-tab="files"]'));
    await r.settle();
    fireEvent.click(one(r.m.container, '.koe-session-rail [data-tab="git"]'));
    await r.settle();
    expect((one(r.m.container, ".koe-git-message") as HTMLTextAreaElement).value).toBe("a medias");
    expect(row(r, "changes", MAIN_KT).dataset["selected"]).toBe("true");
  });
});

/** The sums the Git view's files add up to, from what the engine has now (the same parser and sections as the view). */
async function sumsOf(r: Rig, ref: SessionRef, root: string, branch: string): Promise<string> {
  const changes = await r.m.app.context.dispatcher.request(ref, RpcMethods.GitChanges, { sessionId: ref.sessionId, repoRoot: root });
  if (changes.kind !== "done") throw new Error("git.changes failed");
  const summary = gitSummary(branch, gitSections(changes.value));
  return `${branch}${summary.additions > 0 ? `+${summary.additions}` : ""}${summary.deletions > 0 ? `−${summary.deletions}` : ""}`;
}

const statusBar = (r: Rig) => r.m.container.querySelector<HTMLElement>('.koe-slot[data-slot="session.agentStatus"] .koe-git-summary');
const rowSummary = (r: Rig, ref: SessionRef) => r.m.container.querySelector<HTMLElement>(`.koe-session-row[data-ref="${refKey(ref)}"] :is([data-git-summary], .koe-git-summary-branch)`);

describe("GitTabTest · a commit by its sha and the scope", () => {
  it("another tab opens a commit by its sha: its files and diff, read only, titled with its subject; «Copia de trabajo» goes back", async () => {
    const r = await setUp();
    act(() => r.m.app.navigation.select(MAIN));
    await r.settle();
    await act(async () => {
      await r.m.app.context.dispatcher.request(MAIN, RpcMethods.GitCommit, { sessionId: SHARED, repoRoot: ROOT, message: "docs: la voz\n\nCon detalle." });
    });
    const sha = r.git.log(ROOT)[0]!.sha;

    // From the Agent tab, as a link in the chat would.
    let opened = false;
    act(() => {
      opened = openGitTab(r.m.app.context, MAIN, { sha });
    });
    await r.settle();
    expect(opened).toBe(true);
    expect(one(r.m.container, '.koe-session-rail [data-tab="git"]').getAttribute("aria-selected")).toBe("true");
    expect(one(r.m.container, ".koe-git").dataset["mode"]).toBe("commit");
    expect(paramsOf(r, RpcMethods.GitCommitDiff)).toEqual([{ sessionId: SHARED, repoRoot: ROOT, sha }]);
    expect(paramsOf(r, RpcMethods.GitCommitSubject)).toEqual([{ sessionId: SHARED, repoRoot: ROOT, sha }]);
    expect(one(r.m.container, ".koe-git-commit-title").textContent).toBe(es("git_commit_title", sha.slice(0, 7)));
    expect(one(r.m.container, ".koe-git-commit-subject").textContent).toBe("docs: la voz");
    const back = one(r.m.container, '[data-action="working-tree"]');
    expect(back.textContent).toBe(es("git_working_tree"));
    expect(back.getAttribute("title")).toBe(es("git_back_to_working_tree"));
    expect(one(r.m.container, ".koe-git-section-title").textContent).toBe(es("git_commit_files"));
    expect(rows(r, "commit" as "staged")).toEqual([["README.md", "M", "blue"]]);

    // Read only: no commit box, no staging, no save; the first file opens on its own, the parent against the commit.
    expect(r.m.container.querySelector(".koe-git-commit")).toBeNull();
    expect(r.m.container.querySelector('[data-action="stage"], [data-action="unstage"], [data-action="discard"]')).toBeNull();
    expect(r.m.container.querySelector('.koe-git-detail [data-action="save"]')).toBeNull();
    const page = await r.page();
    expect(page.calls).toContainEqual(["initEditor", true]);
    expect(page.calls).toContainEqual(["setDiffContent", "# KoeCode\n", "# KoeCode\nVoz para Claude Code.\n"]);
    expect(paramsOf(r, RpcMethods.GitContent).slice(-2)).toEqual([
      { sessionId: SHARED, repoRoot: ROOT, path: "README.md", kind: "commit_parent", sha },
      { sessionId: SHARED, repoRoot: ROOT, path: "README.md", kind: "commit", sha },
    ]);

    // Back to the working tree: README.md is in HEAD now, the rest is as it was.
    await r.click('[data-action="working-tree"]');
    expect(one(r.m.container, ".koe-git").dataset["mode"]).toBe("working-tree");
    expect(r.m.container.querySelector('.koe-git-section[data-section="staged"]')).toBeNull();
    expect(rows(r, "changes").map(([path]) => path)).toEqual([MAIN_KT, "docs/old.md", "notas.txt"]);
    expect(r.m.container.querySelector(".koe-git-commit")).not.toBeNull();

    // On screen already, the tab follows a new request; a short sha is one.
    act(() => {
      openGitTab(r.m.app.context, MAIN, { sha: sha.slice(0, 7) });
    });
    await r.settle();
    expect(one(r.m.container, ".koe-git").dataset["mode"]).toBe("commit");
    expect(rows(r, "commit" as "staged").map(([path]) => path)).toEqual(["README.md"]);
  });

  it("the target «Git» opens the tab on a commit for packages that do not depend on this one; a sha that is not one, or an unknown commit, says so", async () => {
    const r = await setUp();
    act(() => r.m.app.navigation.select(MAIN));
    await r.settle();
    let results: boolean[] = [];
    act(() => {
      results = [
        r.m.app.context.navigate({ kind: "target", targetId: GIT_TARGET_ID, data: { engineId: OWN_ENGINE_ID, sessionId: SHARED, sha: "no-hex" } }),
        r.m.app.context.navigate({ kind: "target", targetId: GIT_TARGET_ID, data: { engineId: OWN_ENGINE_ID, sessionId: "eeeeeeee-eeee-4eee-8eee-eeeeeeeeeeee", sha: "abcdef1" } }),
        r.m.app.context.navigate({ kind: "target", targetId: GIT_TARGET_ID, data: { engineId: OWN_ENGINE_ID, sessionId: SHARED, sha: "abcdef1", repoRoot: ROOT } }),
      ];
    });
    await r.settle();
    expect(results).toEqual([false, false, true]);
    // git does not know it: the Mac's empty commit, with the way back.
    const empty = one(r.m.container, '[data-state="empty-commit"]');
    expect(empty.textContent).toContain(es("git_commit_no_visible_changes"));
    expect(empty.textContent).toContain(es("git_commit_no_visible_changes_hint"));
    expect(r.m.container.querySelector('[data-action="working-tree"]')).not.toBeNull();
  });

  it("a session in a folder inside the repository sees that folder by default, with «Todo el repo» and the staged files outside it; «… todo» keeps to the folder", async () => {
    const r = await setUp();
    const DEV = "/Users/dev";
    r.git.seed(DEV, "main", {
      "web main/index.ts": { head: "a\n", index: "a\n", working: "a\n" },
      "otro/x.ts": { head: "x\n", index: "x\n", working: "y\n" },
      "otro/listo.ts": { head: "1\n", index: "2\n", working: "2\n" },
    });
    await r.open(WEB);
    const scope = one(r.m.container, ".koe-git-scope");
    expect(scope.getAttribute("aria-label")).toBe(es("git_scope_menu_header"));
    expect(scope.dataset["scope"]).toBe("folder");
    expect(scope.textContent).toBe("web main/");
    expect(menuChoices(await openMenu(r, ".koe-git-scope"))).toEqual([
      ["web main/", "true"],
      [es("git_scope_all_repo"), "false"],
    ]);
    fireEvent.keyDown(one(document.body, ".koe-git-scope-menu"), { key: "Escape" });
    await r.settle();
    // Nothing in the folder, but there is elsewhere: the Mac's words, and one staged file outside.
    const empty = one(r.m.container, '[data-state="clean-folder"]');
    expect(empty.textContent).toBe(es("git_scope_no_changes_in_folder") + es("git_scope_hint_check_repo") + es("git_scope_show_all"));
    expect(one(r.m.container, '[data-note="staged-outside"]').textContent).toBe(es("git_scope_staged_outside", 1) + es("git_scope_show_all"));

    // The agent writes in the folder: it shows, named from the folder.
    act(() => {
      r.git.edit(DEV, "web main/index.ts", "a\nb\n");
      r.git.edit(DEV, "web main/nuevo.ts", "x\n");
    });
    await r.settle();
    expect(rows(r, "changes")).toEqual([
      ["web main/index.ts", "M", "blue"],
      ["web main/nuevo.ts", "U", "green"],
    ]);
    expect(row(r, "changes", "web main/index.ts").querySelector(".koe-git-name")?.textContent).toBe("index.ts");
    expect(row(r, "changes", "web main/index.ts").querySelector(".koe-git-folder")).toBeNull();

    await r.click('[data-action="stage-all"]');
    expect(paramsOf(r, RpcMethods.GitAction).at(-1)).toEqual({ sessionId: S_WEB, repoRoot: DEV, action: "stage_all", pathspec: "web main" });
    expect(rows(r, "staged").map(([path]) => path)).toEqual(["web main/index.ts", "web main/nuevo.ts"]);
    expect(r.git.filesOf(DEV).get("otro/x.ts")?.index).toBe("x\n");

    // The whole repository: everything, with its folders, and nothing «outside».
    await r.click('[data-note="staged-outside"] [data-action="show-all"]');
    expect(one(r.m.container, ".koe-git-scope").dataset["scope"]).toBe("repo");
    expect(rows(r, "staged").map(([path]) => path)).toEqual(["otro/listo.ts", "web main/index.ts", "web main/nuevo.ts"]);
    expect(rows(r, "changes").map(([path]) => path)).toEqual(["otro/x.ts"]);
    expect(row(r, "changes", "otro/x.ts").querySelector(".koe-git-folder")?.textContent).toBe("otro");
    expect(r.m.container.querySelector('[data-note="staged-outside"]')).toBeNull();
    await r.click('[data-action="unstage-all"]');
    expect(paramsOf(r, RpcMethods.GitAction).at(-1)).toEqual({ sessionId: S_WEB, repoRoot: DEV, action: "unstage_all" });

    // Back to the folder, and the tab remembers the choice.
    await openMenu(r, ".koe-git-scope");
    await chooseFromMenu(r, "web main/");
    expect(rows(r, "changes").map(([path]) => path)).toEqual(["web main/index.ts", "web main/nuevo.ts"]);
    await openMenu(r, ".koe-git-scope");
    await chooseFromMenu(r, es("git_scope_all_repo"));
    fireEvent.click(one(r.m.container, '.koe-session-rail [data-tab="files"]'));
    await r.settle();
    fireEvent.click(one(r.m.container, '.koe-session-rail [data-tab="git"]'));
    await r.settle();
    expect(one(r.m.container, ".koe-git-scope").dataset["scope"]).toBe("repo");

    // A session at the root of its repository has no scope to offer.
    await r.open(MAIN);
    expect(r.m.container.querySelector(".koe-git-scope")).toBeNull();
  });

  it("the scope's rules: the folder relative to the root, what falls under it, how a path is written", () => {
    expect(gitScopePrefix("/r", "/r")).toBeUndefined();
    expect(gitScopePrefix("/r", "/r/")).toBeUndefined();
    expect(gitScopePrefix("/r", "/other/b")).toBeUndefined();
    expect(gitScopePrefix("/r", "/rr/b")).toBeUndefined();
    expect(gitScopePrefix("/r/", "/r/a/b/")).toBe("a/b/");
    expect(inGitScope("a/b/c.ts", "a/b/")).toBe(true);
    expect(inGitScope("a/b", "a/b/")).toBe(true);
    expect(inGitScope("a/bc/d.ts", "a/b/")).toBe(false);
    expect(inGitScope("x", undefined)).toBe(true);
    expect(scopedPath("a/b/c.ts", "a/b/")).toBe("c.ts");
    expect(scopedPath("a/b/", "a/b/")).toBe(".");
    expect(scopedPath("x/c.ts", "a/b/")).toBe("x/c.ts");
  });
});

describe("GitTabTest · the git summary in the status bar and the session row", () => {
  it("the status bar shows the branch and +N −M, the Git view's sums, and follows git.changed; the sidebar's row shows none (as the Mac's); a click opens Git", async () => {
    const r = await setUp();
    // The row is inside its project in the sidebar.
    act(() => {
      r.m.app.navigation.select(MAIN);
      r.m.app.navigation.enterProject(OWN_ENGINE_ID, P_APP);
    });
    await r.settle();
    const expected = await sumsOf(r, MAIN, ROOT, "main");
    expect(expected).toMatch(/^main\+\d+−\d+$/);
    expect(statusBar(r)?.textContent).toBe(expected);
    expect(statusBar(r)?.getAttribute("title")).toBe(es("view_git_changes"));
    expect(rowSummary(r, MAIN)).toBeNull();
    // Only the selected session is asked: no git.* for the other rows.
    expect(paramsOf(r, RpcMethods.GitRepos)).toEqual([{ sessionId: SHARED }]);
    expect(rowSummary(r, sessionRef(OWN_ENGINE_ID, S_WEB))).toBeNull();

    // The agent writes: git.changed moves both.
    act(() => r.git.edit(ROOT, "LICENSE", "MIT\nCopyright\n"));
    await r.settle();
    const after = await sumsOf(r, MAIN, ROOT, "main");
    expect(after).not.toBe(expected);
    expect(statusBar(r)?.textContent).toBe(after);
    expect(rowSummary(r, MAIN)).toBeNull();

    // No row shows a summary when another session is selected either.
    act(() => r.m.app.navigation.select(WEB));
    await r.settle();
    expect(rowSummary(r, MAIN)).toBeNull();
    // «web main» has no repository: empty.
    expect(statusBar(r)).toBeNull();
    expect(rowSummary(r, WEB)).toBeNull();

    act(() => r.m.app.navigation.select(MAIN));
    await r.settle();
    await r.click('.koe-slot[data-slot="session.agentStatus"] .koe-git-summary');
    expect(one(r.m.container, '.koe-session-rail [data-tab="git"]').getAttribute("aria-selected")).toBe("true");
    expect(one(r.m.container, ".koe-git").dataset["repo"]).toBe(ROOT);
  });

  it("several repositories: «N repos» with the sums and a list of each; a row opens Git on it; after a commit that leaves it clean, no numbers", async () => {
    const r = await setUp();
    act(() => r.m.app.navigation.select(SCRATCH));
    await r.settle();
    const api = await sumsOf(r, SCRATCH, `${WORKSPACE}/api`, "dev");
    const [, added, removed] = /^dev(?:\+(\d+))?(?:−(\d+))?$/.exec(api)!;
    const sums = `${added === undefined ? "" : `+${added}`}${removed === undefined ? "" : `−${removed}`}`;
    expect(sums).not.toBe("");
    expect(statusBar(r)?.textContent).toBe(es("git_repos_count", 2) + sums);
    expect(rowSummary(r, SCRATCH)).toBeNull();

    await r.click('.koe-slot[data-slot="session.agentStatus"] .koe-git-summary');
    // The shared popover, in the overlay layer.
    const list = one(document.body, ".koe-git-repos-list");
    expect(list.getAttribute("aria-label")).toBe(es("workspace_repos_title"));
    expect(list.classList.contains("koe-ui-popover")).toBe(true);
    expect(all(list, ".koe-git-repos-list-row").map((e) => [e.dataset["repo"], e.textContent])).toEqual([
      [`${WORKSPACE}/api`, `apidev${sums}`],
      [`${WORKSPACE}/web`, "webmain"],
    ]);
    expect(one(list, '[data-action="open-changes"]').textContent).toBe(es("git_open_changes"));
    await r.click(`.koe-git-repos-list-row[data-repo="${WORKSPACE}/web"]`, document.body);
    expect(document.body.querySelector(".koe-git-repos-list")).toBeNull();
    expect(one(r.m.container, ".koe-git").dataset["repo"]).toBe(`${WORKSPACE}/web`);
    expect(menuChoices(await openMenu(r, ".koe-git-repos"))).toEqual([
      ["api", "false"],
      ["web", "true"],
    ]);
    expect(one(r.m.container, '[data-state="clean"]')).toBeTruthy();

    // api committed whole: clean, so the summary has no numbers left.
    await act(async () => {
      await r.m.app.context.dispatcher.request(SCRATCH, RpcMethods.GitAction, { sessionId: S_LOOSE, repoRoot: `${WORKSPACE}/api`, action: "stage_all" });
      await r.m.app.context.dispatcher.request(SCRATCH, RpcMethods.GitCommit, { sessionId: S_LOOSE, repoRoot: `${WORKSPACE}/api`, message: "go 1.23" });
    });
    await r.settle();
    // The status bar heads the Agent tab, as on the Mac: back to it.
    await r.click('.koe-ui-tab-rail-tab[data-tab="agent"]');
    expect(statusBar(r)?.textContent).toBe(es("git_repos_count", 2));
    expect(rowSummary(r, SCRATCH)).toBeNull();
  });

  it("when git does not answer, the slots stay empty", async () => {
    const down = await setUp();
    down.m.engines.own.host.handlers.set(RpcMethods.GitChanges.name, () => {
      throw new FakeRpcError("unavailable", "git is not installed");
    });
    act(() => down.m.app.navigation.select(MAIN));
    await down.settle();
    expect(callsOf(down, RpcMethods.GitRepos)).toBe(1);
    expect(statusBar(down)).toBeNull();
    expect(rowSummary(down, MAIN)).toBeNull();
  });
});
