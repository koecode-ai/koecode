/*
 * The engine's folder browser: its model (folderBrowser.ts, folderPath.ts) on Unix and Windows engines, and its use by
 * «Nuevo proyecto» and «Nueva sesión» on a remote engine, which never ask to type a path.
 */
import { ActionResult } from "@koe/state";
import { FakeRpcError, KoeWireFixtures, resultFields } from "@koe/testing";
import { type FoldersListResult, RpcMethods } from "@koecode/koewire";
import { act, cleanup, fireEvent } from "@testing-library/react";
import { afterEach, describe, expect, it } from "vitest";
import { type Mounted, P_REMOTE, P_WEB, REMOTE, all, one, textsOf, twoEngines } from "../../shell/test/support";
import { FolderBrowser, type FolderUse, engineText, folderInside, folderName, isFolderName, newProjectForm, newSessionForm, relativeTo, textOf } from "../src/index";
import { browseTo, create, createCalls, dialog, es, field, folderDialog, hasDialog, hasField, hasFolderDialog, listedFolders, mountWith, projectCreateButton, projectDialog, projectField, serveFolders } from "./newSessionRig";

afterEach(cleanup);

type Answer = FoldersListResult | "fails";

/** A browser over `answers`, by path ("" the home). */
function browserOver(answers: Readonly<Record<string, Answer>>, use: FolderUse = "project", within?: string) {
  const asked: (string | undefined)[] = [];
  const browser = new FolderBrowser(
    async (path) => {
      asked.push(path);
      const answer = answers[path ?? ""];
      return answer === undefined || answer === "fails" ? ActionResult.notConnected : ActionResult.done(answer);
    },
    use,
    within,
  );
  return { browser, asked };
}

const HOME: FoldersListResult = { path: "/home/ana", parent: "/home", folders: [{ name: "web", projectId: P_WEB }, { name: "Api" }, { name: "a:b" }] };
const UNIX: Record<string, Answer> = {
  "": HOME,
  "/home/ana": HOME,
  "/home": { path: "/home", parent: "/", folders: [{ name: "ana" }] },
  "/": { path: "/", folders: [{ name: "home" }, { name: "srv" }] },
  "/home/ana/Api": { path: "/home/ana/Api", parent: "/home/ana", folders: [], truncated: true },
  "/home/ana/web": { path: "/home/ana/web", parent: "/home/ana", projectId: P_WEB, folders: [{ name: "src" }] },
  "/home/ana/web/src": { path: "/home/ana/web/src", parent: "/home/ana/web", folders: [] },
};

describe("FolderBrowser", () => {
  it("starts at the engine's home, keeps its order and goes up and down to the root of the disk", async () => {
    const { browser, asked } = browserOver(UNIX);
    await browser.open();
    const state = () => browser.state.value;
    expect(state().home).toBe("/home/ana");
    expect(state().listing?.folders.map((folder) => [folder.name, folder.path])).toEqual([
      ["web", "/home/ana/web"],
      ["Api", "/home/ana/Api"],
      ["a:b", "/home/ana/a:b"],
    ]);
    expect(browser.crumbs).toEqual([{ name: "ana", path: "/home/ana", home: true }]);
    await browser.enter(state().listing!.folders[1]!);
    expect(browser.crumbs.map((crumb) => crumb.name)).toEqual(["ana", "Api"]);
    expect([state().listing?.truncated, state().listing?.folders]).toEqual([true, []]);
    await browser.goUp();
    await browser.goUp();
    expect(browser.crumbs.map((crumb) => crumb.path)).toEqual(["/", "/home"]);
    await browser.goUp();
    // The root of the disk: nothing above.
    expect(state().listing?.parent).toBeUndefined();
    await browser.goUp();
    expect(asked).toEqual([undefined, "/home/ana/Api", "/home/ana", "/home", "/"]);
    expect(browser.canUse).toBe(true);
  });

  it("a project's folder is neither entered nor used for a project's root; for a session it is as any other", async () => {
    const forProject = browserOver(UNIX);
    await forProject.browser.open();
    await forProject.browser.enter(forProject.browser.state.value.listing!.folders[0]!);
    expect(forProject.asked).toEqual([undefined]);
    await forProject.browser.open("/home/ana/web");
    expect(forProject.browser.canUse).toBe(false);

    const forSession = browserOver(UNIX, "session");
    await forSession.browser.open();
    await forSession.browser.enter(forSession.browser.state.value.listing!.folders[0]!);
    expect(forSession.browser.state.value.listing?.path).toBe("/home/ana/web");
    expect(forSession.browser.canUse).toBe(true);
  });

  it("inside a project it does not leave its root, and one outside cannot be used", async () => {
    const { browser } = browserOver(UNIX, "session", "/home/ana/web");
    await browser.open("/home/ana/web/src");
    expect(browser.crumbs.map((crumb) => crumb.name)).toEqual(["web", "src"]);
    await browser.goUp();
    expect(browser.state.value.listing?.parent).toBeUndefined();
    expect(browser.canUse).toBe(true);
    await browser.open("/home/ana/Api");
    expect(browser.canUse).toBe(false);
  });

  it("a new folder only adds its name to the path; a name that is no folder's, or a project's one, is refused", async () => {
    const { browser } = browserOver(UNIX);
    expect(browser.newFolder("x")).toEqual({ kind: "invalid" });
    await browser.open();
    expect(browser.newFolder("  nuevo ")).toEqual({ kind: "path", path: "/home/ana/nuevo" });
    expect(browser.newFolder("a\\b")).toEqual({ kind: "path", path: "/home/ana/a\\b" });
    for (const name of ["", "  ", ".", "..", "a/b", "a\nb"]) expect(browser.newFolder(name), name).toEqual({ kind: "invalid" });
    expect(browser.newFolder("WEB")).toMatchObject({ kind: "taken", folder: { projectId: P_WEB } });
    // One that is there and is no project's is chosen as it is called.
    expect(browser.newFolder("api")).toEqual({ kind: "path", path: "/home/ana/Api" });
  });

  it("a Windows engine's folders keep its separator, from the home up to its drive", async () => {
    const { browser } = browserOver({
      "": { path: "C:\\Users\\Ana", parent: "C:\\Users", folders: [{ name: "Código" }] },
      "C:\\Users\\Ana\\Código": { path: "C:\\Users\\Ana\\Código", parent: "C:\\Users\\Ana", folders: [] },
      "C:\\Users": { path: "C:\\Users", parent: "C:\\", folders: [{ name: "Ana" }] },
      "C:\\": { path: "C:\\", folders: [{ name: "Users" }] },
    });
    await browser.open();
    await browser.enter(browser.state.value.listing!.folders[0]!);
    expect(browser.crumbs.map((crumb) => crumb.name)).toEqual(["Ana", "Código"]);
    expect(browser.newFolder("api")).toEqual({ kind: "path", path: "C:\\Users\\Ana\\Código\\api" });
    for (const name of ["a\\b", "a:b", "qué?", "a|b"]) expect(browser.newFolder(name), name).toEqual({ kind: "invalid" });
    await browser.open("C:\\Users");
    await browser.goUp();
    expect(browser.crumbs).toEqual([{ name: "C:\\", path: "C:\\", home: false }]);
    expect(browser.state.value.listing?.parent).toBeUndefined();
    expect(browser.state.value.listing?.folders[0]?.path).toBe("C:\\Users");
    expect(browser.newFolder("api")).toEqual({ kind: "path", path: "C:\\api" });
  });

  it("a folder that does not open says so, is tried again, and goes back to the one that was open", async () => {
    const answers: Record<string, Answer> = { ...UNIX, "/home/ana/Api": "fails" };
    const { browser } = browserOver(answers);
    await browser.open();
    const api = browser.state.value.listing!.folders[1]!;
    await browser.enter(api);
    expect(browser.state.value.failure).toEqual({ path: "/home/ana/Api", result: ActionResult.notConnected });
    expect([browser.canUse, browser.canGoBack]).toEqual([false, true]);
    await browser.goBack();
    expect([browser.state.value.failure, browser.state.value.listing?.path, browser.canUse]).toEqual([undefined, "/home/ana", true]);
    await browser.enter(api);
    answers["/home/ana/Api"] = UNIX["/home/ana/Api"]!;
    await browser.retry();
    expect(browser.state.value.listing?.path).toBe("/home/ana/Api");
  });

  it("the home that does not open has nowhere to go back to; a folder that does not, the home", async () => {
    const home = browserOver({});
    await home.browser.open();
    expect(home.browser.canGoBack).toBe(false);
    const gone = browserOver(UNIX, "session");
    await gone.browser.open("/gone");
    expect(gone.browser.canGoBack).toBe(true);
    await gone.browser.goBack();
    expect(gone.browser.state.value.listing?.path).toBe("/home/ana");
  });

  it("an answer that comes after another folder was asked for is dropped", async () => {
    const waiting = new Map<string, (answer: FoldersListResult) => void>();
    const browser = new FolderBrowser((path) => new Promise((resolve) => waiting.set(path ?? "", (answer) => resolve(ActionResult.done(answer)))), "project");
    const first = browser.open("/home");
    const second = browser.open("/");
    waiting.get("/")!(UNIX["/"] as FoldersListResult);
    await second;
    waiting.get("/home")!(UNIX["/home"] as FoldersListResult);
    await first;
    expect(browser.state.value.listing?.path).toBe("/");
    expect(browser.state.value.loading).toBe(false);
  });

  it("paths in pieces: shared folders, mixed separators and a «\\» in a Unix name", () => {
    expect(relativeTo("\\\\nas\\datos\\web", "\\\\nas\\datos\\web\\src\\app")).toBe("src\\app");
    expect(relativeTo("C:\\code", "C:\\code/api")).toBe("api");
    expect(relativeTo("/srv", "/srv/a\\b")).toBe("a\\b");
    expect(relativeTo("/srv", "srv")).toBeNull();
    expect(folderInside("/srv/", "a/b")).toBe("/srv/a/b");
    expect(folderName("\\\\nas\\datos")).toBe("\\\\nas\\datos\\");
    expect(isFolderName("a\\b", "/srv")).toBe(true);
  });
});

describe("a remote engine's folder in the forms", () => {
  const TREE = {
    "/home/ana": ["api", ["web", P_WEB], "vacía"],
    "/home/ana/api": [],
    "/home/ana/vacía": [],
    "/home/ana/web": ["src"],
    "/home/ana/web/src": [],
    "/home": ["ana"],
  } as const;

  async function mounted(): Promise<Mounted> {
    const e = await twoEngines();
    e.remote.host.projects = [
      { ...KoeWireFixtures.project(P_REMOTE, { name: "backend" }), rootDirectory: "/home/ana/backend" },
      { ...KoeWireFixtures.project(P_WEB, { name: "Tienda" }), rootDirectory: "/home/ana/web" },
    ];
    e.remote.store.reload();
    const m = await mountWith(e);
    serveFolders(m, "remote", "/home/ana", TREE);
    await m.settle();
    return m;
  }
  const openProject = async (m: Mounted) => {
    act(() => newProjectForm(m.app.client).show({ engineId: REMOTE }));
    await m.settle();
  };
  const openSession = async (m: Mounted, preset = {}) => {
    act(() => newSessionForm(m.app.client).show({ engineId: REMOTE, ...preset }));
    await m.settle();
  };
  const click = async (m: Mounted, selector: string) => {
    fireEvent.click(one(folderDialog(), selector));
    await m.settle();
  };
  const type = async (m: Mounted, name: string) => {
    fireEvent.change(one(folderDialog(), '[data-field="new-folder"]'), { target: { value: name } });
    await m.settle();
  };
  const folders = () => all(folderDialog(), "[data-folder]").map((row) => [row.getAttribute("data-folder"), (row as HTMLButtonElement).disabled]);

  it("«Nuevo proyecto»: from the home, the taken ones dimmed with their project, and the one used names the project", async () => {
    const m = await mounted();
    await openProject(m);
    expect(projectDialog().querySelector('input[data-field="folder"]')).toBeNull();
    fireEvent.click(one(projectDialog(), '[data-action="pick-folder"]'));
    await m.settle();
    expect(listedFolders(m)).toEqual([undefined]);
    expect(textsOf(folderDialog(), ".koe-ui-dialog-title")).toEqual([es("new_project_folder")]);
    expect(one(folderDialog(), '[data-field="crumbs"]').textContent).toBe("ana");
    expect(folders()).toEqual([["api", false], ["web", true], ["vacía", false]]);
    expect(textsOf(folderDialog(), ".koe-folder-row-project")).toEqual([es("folder_taken_by", "Tienda")]);
    await click(m, '[data-folder="api"]');
    expect(folderDialog().textContent).toContain(es("folder_no_subfolders"));
    await click(m, '[data-action="go-up"]');
    await click(m, '[data-folder="api"]');
    await click(m, ".koe-ui-dialog-primary");
    expect(hasFolderDialog()).toBe(false);
    expect(projectField("folder-path").textContent).toBe("/home/ana/api");
    expect(projectField("name").value).toBe("api");
    expect(projectCreateButton().disabled).toBe(false);
  });

  it("«Nueva carpeta…» takes a name, says why one cannot be, and Enter uses it; cancelling keeps the form as it was", async () => {
    const m = await mounted();
    await openProject(m);
    fireEvent.change(projectField("name"), { target: { value: "Mi API" } });
    fireEvent.click(one(projectDialog(), '[data-action="pick-folder"]'));
    await m.settle();
    fireEvent.click(one(folderDialog(), ".koe-ui-dialog-cancel"));
    await m.settle();
    expect(projectField("name").value).toBe("Mi API");
    fireEvent.click(one(projectDialog(), '[data-action="pick-folder"]'));
    await m.settle();
    await click(m, '[data-action="new-folder"]');
    expect(folderDialog().textContent).toContain(es("new_folder_note"));
    await type(m, "a/b");
    await click(m, '[data-action="use-new-folder"]');
    expect(textsOf(folderDialog(), '[role="alert"]')).toEqual([es("folder_name_invalid")]);
    await type(m, "Web");
    await click(m, '[data-action="use-new-folder"]');
    expect(textsOf(folderDialog(), '[role="alert"]')).toEqual([es("new_project_folder_taken", "Tienda")]);
    await type(m, "nuevo");
    fireEvent.keyDown(one(folderDialog(), '[data-field="new-folder"]'), { key: "Enter" });
    await m.settle();
    expect(projectField("folder-path").textContent).toBe("/home/ana/nuevo");
    expect(projectField("name").value).toBe("Mi API");
  });

  it("says that the list is cut short, and why a folder did not open, in the app's language", async () => {
    const m = await mounted();
    await openProject(m);
    fireEvent.click(one(projectDialog(), '[data-action="pick-folder"]'));
    await m.settle();
    const detail = textOf("folder_no_permission", { path: "/home/ana/api" }, "KoeCode may not read it");
    m.engines.remote.host.handlers.set(RpcMethods.FoldersList.name, () => {
      throw new FakeRpcError("unavailable", "no permission", { detail });
    });
    await click(m, '[data-folder="api"]');
    expect(textsOf(folderDialog(), '[role="alert"]')).toEqual([engineText(detail, "es")]);
    expect((one(folderDialog(), ".koe-ui-dialog-primary") as HTMLButtonElement).disabled).toBe(true);
    await click(m, '[data-action="back"]');
    expect(folders()).toHaveLength(3);
    m.engines.remote.host.handlers.set(RpcMethods.FoldersList.name, () => resultFields(RpcMethods.FoldersList, { path: "/home/ana/api", parent: "/home/ana", folders: [{ name: "uno" }], truncated: true }));
    await click(m, '[data-folder="api"]');
    expect(textsOf(folderDialog(), '[data-field="truncated"]')).toEqual([es("folders_truncated")]);
  });

  it("«Nueva sesión»: a project's folder, and one inside it, decide the project; a loose one offers «Nuevo proyecto…» with it", async () => {
    const m = await mounted();
    await openSession(m);
    expect(field(m, "folder-path").textContent).toBe("/home/ana/backend");
    fireEvent.click(one(dialog(m), '[data-action="pick-folder"]'));
    await m.settle();
    // It starts at the folder there is, gone here: back to the home.
    expect(listedFolders(m)).toEqual(["/home/ana/backend"]);
    await click(m, '[data-action="back"]');
    expect(folders()).toEqual([["api", false], ["web", false], ["vacía", false]]);
    expect(textsOf(folderDialog(), ".koe-folder-row-project")).toEqual(["Tienda"]);
    expect(folderDialog().querySelector('[data-action="new-folder"]')).toBeNull();
    await click(m, '[data-folder="web"]');
    await click(m, ".koe-ui-dialog-primary");
    expect(textsOf(dialog(m), ".koe-form-note")).toEqual([es("new_session_in_project", "Tienda")]);
    await browseTo(m, dialog(m), "src");
    expect(field(m, "folder-path").textContent).toBe("/home/ana/web/src");
    expect(field(m, "name").value).toBe("src");
    expect(textsOf(dialog(m), ".koe-form-note")).toEqual([es("new_session_in_project", "Tienda")]);

    fireEvent.click(one(dialog(m), '[data-action="pick-folder"]'));
    await m.settle();
    await click(m, '[data-action="go-up"]');
    await click(m, '[data-action="go-up"]');
    await click(m, '[data-folder="api"]');
    await click(m, ".koe-ui-dialog-primary");
    expect(hasField(m, "no-project")).toBe(true);
    fireEvent.click(one(dialog(m), '[data-action="new-project"]'));
    await m.settle();
    expect(projectField("folder-path").textContent).toBe("/home/ana/api");
  });

  it("inside a project only its root or a folder in it", async () => {
    const m = await mounted();
    await openSession(m, { projectId: P_WEB, inProject: true });
    fireEvent.click(one(dialog(m), '[data-action="pick-folder"]'));
    await m.settle();
    expect(listedFolders(m)).toEqual(["/home/ana/web"]);
    // At the root there is nothing above to go to.
    expect(folderDialog().querySelector('[data-action="go-up"]')).toBeNull();
    await click(m, '[data-folder="src"]');
    await click(m, ".koe-ui-dialog-primary");
    expect(hasDialog(m)).toBe(true);
    expect(field(m, "folder-path").textContent).toBe("/home/ana/web/src");
    await create(m);
    expect(createCalls(m, "remote")).toEqual([{ projectId: P_WEB, name: "src", kind: "agent", cwd: "src" }]);
  });

  it("the browser gives way to the engine's explanation when it drops, and comes back with it", async () => {
    const m = await mounted();
    await openProject(m);
    fireEvent.click(one(projectDialog(), '[data-action="pick-folder"]'));
    await m.settle();
    await act(async () => m.engines.remote.link.drop());
    await m.settle();
    expect(hasFolderDialog()).toBe(false);
    expect(projectDialog().querySelector("[data-offline-engine]")).not.toBeNull();
    await act(async () => void m.engines.remote.link.connect({ transport: "tcp" }));
    await m.settle();
    expect(folders()).toHaveLength(3);
  });
});
