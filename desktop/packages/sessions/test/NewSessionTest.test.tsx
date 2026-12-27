/*
 * «+», «Nueva sesión» and «Nuevo proyecto»: the forms over the app's window
 * with its doubles of two engines. The top-level «+» is a menu; inside a project it opens «Nueva sesión» for it.
 * «Nueva sesión» creates in an existing project (folder the root or a subfolder, name the folder's), or makes the
 * project «Nuevo proyecto…» drafted for it with its session as the main one; «Nuevo proyecto» creates the project,
 * whose main session the engine makes with it, opens that session and enters it.
 */
import { CallError, OWN_ENGINE_ID } from "@koe/koewire-client";
import { sessionRef } from "@koe/state";
import { FakeHost, FakeRpcError, KoeWire, KoeWireFixtures, resultFields } from "@koe/testing";
import { type AgentConfig, type AgentSettings, type CatalogAgent, RpcMethods } from "@koecode/koewire";
import { act, cleanup, fireEvent, within } from "@testing-library/react";
import { afterEach, describe, expect, it } from "vitest";
import { iconKey, slot } from "../../shell/src/index";
import { AGENT_ICONS, GENERIC_AGENT_ID, agentLogo } from "../src/agentLogos";
import { type Mounted, P_APP, P_REMOTE, P_WEB, REMOTE, S_WEB, all, feature, one, textsOf, twoEngines } from "../../shell/test/support";
import {
  type NewSessionDraft,
  agentOptions,
  duplicatePreset,
  newProjectForm,
  relativeTo,
  engineText,
  folderName,
  isAbsolutePath,
  newSessionForm,
  sessionCreateOptions,
  sessionFormEngines,
  startingEngine,
  setFolderPicker,
  textOf,
} from "../src/index";
import { NEW_MAIN, NEW_PROJECT, browseTo, chooseItem, create, createButton, createCalls, dialog, es, field, hasDialog, hasField, hasProjectDialog, mountWith, openForm, openMenu, openProjectForm, options, projectCalls, projectCreateButton, projectDialog, projectField, serveFolders, serveProjects, serveStartingAgents, set, startCalls, updateCalls } from "./newSessionRig";
import { optionTexts, optionsOf, pickOption, selectValue } from "./selects";

afterEach(cleanup);

describe("NewSessionTest", () => {
  it("creates a session with an agent and a name, without a permission mode, and opens it as it arrives", async () => {
    const m = await mountWith();
    act(() => m.app.navigation.select(sessionRef(OWN_ENGINE_ID, S_WEB)));
    await openForm(m);
    expect(textsOf(dialog(m), ".koe-ui-dialog-title")).toEqual([es("new_session")]);
    // Two engines can create: the engine is chosen, the selected session's one first; its project too, said under the
    // folder (there is no project picker: the folder decides it).
    expect(options(m, "engine")).toEqual([OWN_ENGINE_ID, REMOTE]);
    expect(selectValue(field(m, "engine"))).toBe(OWN_ENGINE_ID);
    expect(textsOf(dialog(m), ".koe-form-note")).toEqual([es("new_session_in_project", "web")]);
    expect(options(m, "provider")).toEqual(["claude_code", "codex", "opencode"]);

    // The Mac's `NewSessionView`: the folder, the agent and the name. No kind (a new session is always an agent's; a
    // shell is its terminal tab), no permission mode and no model (the agent's defaults, from Settings › Agents).
    expect(all(dialog(m), "[data-field]").map((e) => e.getAttribute("data-field"))).toEqual(["engine", "folder-path", "provider", "name"]);
    // The name is the folder's: a project without a root takes the project's name.
    expect(field(m, "name").value).toBe("web");

    await set(m, "name", "api");
    await create(m);

    expect(createCalls(m)).toEqual([{ projectId: P_WEB, name: "api", kind: "agent" }]);
    expect(createCalls(m, "remote")).toEqual([]);
    expect(hasDialog(m)).toBe(false);
    expect(m.app.navigation.state.value.selected).toEqual(sessionRef(OWN_ENGINE_ID, FakeHost.NEW_SESSION));
    expect(m.container.querySelector(`.koe-chat[data-ref="${OWN_ENGINE_ID}/${FakeHost.NEW_SESSION}"]`)).not.toBeNull();
  });

  it("the top-level «+» is a menu with «Nueva sesión» and «Nuevo proyecto»; inside a project it opens «Nueva sesión» for it", async () => {
    const m = await mountWith();
    await openMenu(m);
    expect(textsOf(document.body, '[role="menu"] [role="menuitem"]')).toEqual([es("new_session"), es("new_project")]);
    await chooseItem(m, "new-project");
    expect(hasProjectDialog()).toBe(true);
    expect(hasDialog(m)).toBe(false);
    fireEvent.click(one(projectDialog(), ".koe-ui-dialog-cancel"));
    await m.settle();

    // Inside a project: no menu, the form at once, fixed to that project (no engine or project picker).
    act(() => m.app.navigation.enterProject(OWN_ENGINE_ID, P_WEB));
    await m.settle();
    expect(m.container.querySelector('.koe-sidebar-header [data-action="new-menu"]')).toBeNull();
    fireEvent.click(one(m.container, '.koe-sidebar-header [data-action="new-session"]'));
    await m.settle();
    expect(hasField(m, "project")).toBe(false);
    expect(hasField(m, "engine")).toBe(false);
    expect(textsOf(dialog(m), ".koe-ui-dialog-footer button")).toEqual([es("cancel"), es("create_session")]);
    await create(m);
    expect(createCalls(m)).toEqual([{ projectId: P_WEB, name: "web", kind: "agent" }]);
  });

  it("inside a project the folder is its root, a subfolder is picked inside it, and the name follows the folder", async () => {
    const e = await twoEngines();
    e.own.host.projects = [{ ...KoeWireFixtures.project(P_APP, { name: "koecode app" }), rootDirectory: "/home/ana/koecode" }];
    e.own.store.reload();
    const m = await mountWith(e);
    await m.settle();
    const picks = ["/home/ana/otro", "/home/ana/koecode/server"];
    const asked: { title: string; start?: string }[] = [];
    setFolderPicker(m.app.client, {
      pick: async (o) => {
        asked.push(o);
        return picks.shift() ?? null;
      },
    });
    act(() => newSessionForm(m.app.client).show({ engineId: OWN_ENGINE_ID, projectId: P_APP, inProject: true }));
    await m.settle();
    expect(field(m, "folder-path").textContent).toBe("/home/ana/koecode");
    expect(field(m, "name").value).toBe("koecode");

    // A folder outside the project is refused, naming the project.
    fireEvent.click(one(dialog(m), '[data-action="pick-folder"]'));
    await m.settle();
    expect(asked[0]).toEqual({ title: es("select_folder"), start: "/home/ana/koecode" });
    expect(textsOf(dialog(m), ".koe-form-error")).toEqual([es("new_session_folder_outside", "koecode app")]);

    fireEvent.click(one(dialog(m), '[data-action="pick-folder"]'));
    await m.settle();
    expect(field(m, "folder-path").textContent).toBe("/home/ana/koecode/server");
    expect(field(m, "name").value).toBe("server");
    await create(m);
    expect(createCalls(m)).toEqual([{ projectId: P_APP, name: "server", kind: "agent", cwd: "server" }]);

    expect(relativeTo("/home/ana/koecode/", "/home/ana/koecode")).toBe("");
    expect(relativeTo("/home/ana/koecode", "/home/ana/koecodex")).toBeNull();
    expect(relativeTo("C:\\code", "C:\\code\\api")).toBe("api");
  });

  it("from the top level the folder decides the project: the innermost whose root holds it, at the selected session's to start", async () => {
    const e = await twoEngines();
    e.own.host.projects = [
      { ...KoeWireFixtures.project(P_APP, { name: "koecode app" }), rootDirectory: "/home/ana/koecode" },
      { ...KoeWireFixtures.project(P_WEB, { name: "web" }), rootDirectory: "/home/ana/koecode/web" },
    ];
    e.own.store.reload();
    const m = await mountWith(e);
    await m.settle();
    const picks = ["/home/ana/koecode/web/src", "/home/ana/koecode/docs"];
    setFolderPicker(m.app.client, { pick: async () => picks.shift() ?? null });
    await openForm(m);
    expect(field(m, "folder-path").textContent).toBe("/home/ana/koecode");
    expect(textsOf(dialog(m), ".koe-form-note")).toEqual([es("new_session_in_project", "koecode app")]);

    fireEvent.click(one(dialog(m), '[data-action="pick-folder"]'));
    await m.settle();
    expect(field(m, "folder-path").textContent).toBe("/home/ana/koecode/web/src");
    expect(textsOf(dialog(m), ".koe-form-note")).toEqual([es("new_session_in_project", "web")]);
    expect(field(m, "name").value).toBe("src");
    fireEvent.click(one(dialog(m), '[data-action="pick-folder"]'));
    await m.settle();
    expect(textsOf(dialog(m), ".koe-form-note")).toEqual([es("new_session_in_project", "koecode app")]);
    // A folder in a project needs no other: no «Nuevo proyecto…».
    expect(dialog(m).querySelector('[data-action="new-project"]')).toBeNull();
    await create(m);
    expect(createCalls(m)).toEqual([{ projectId: P_APP, name: "docs", kind: "agent", cwd: "docs" }]);
    // A session in an existing project never becomes its main one.
    expect(updateCalls(m)).toEqual([]);
  });

  it("«Duplicar» opens «Nueva sesión» with the same project and folder and «<name> (copia)»", async () => {
    const m = await mountWith();
    const state = m.engines.own.store.state.value;
    const session = { ...state.sessions.get(S_WEB)!, path: "server", fullPath: "/home/ana/web/server" };
    const project = { ...state.projects.get(P_WEB)!, rootDirectory: "/home/ana/web" };
    const preset = duplicatePreset(OWN_ENGINE_ID, session, project, es("session_copy_name", session.name), "claude_code");
    expect(preset).toEqual({ agent: "claude_code", engineId: OWN_ENGINE_ID, projectId: P_WEB, inProject: true, subfolder: "server", name: "web main (copia)" });
    act(() => newSessionForm(m.app.client).show(preset));
    await m.settle();
    expect(hasField(m, "project")).toBe(false);
    expect(field(m, "name").value).toBe("web main (copia)");
    await create(m);
    // The original's agent counts as chosen while it can run.
    expect(createCalls(m)).toEqual([{ projectId: P_WEB, name: "web main (copia)", kind: "agent", agent: "claude_code", cwd: "server" }]);
  });

  it("«Nuevo proyecto» creates the project, which the engine makes with its main session started, opens that session and enters it", async () => {
    const m = await mountWith();
    serveProjects(m);
    const asked: { title: string; start?: string }[] = [];
    setFolderPicker(m.app.client, {
      pick: async (o) => {
        asked.push(o);
        return "/home/ana/nuevo";
      },
    });
    await openProjectForm(m);
    expect(textsOf(projectDialog(), ".koe-ui-dialog-title")).toEqual([es("new_project")]);
    expect(textsOf(projectDialog(), ".koe-ui-dialog-footer button")).toEqual([es("cancel"), es("create")]);
    // No folder yet: «Crear» waits. The engine here says no colour to give: none is marked; the icon is the default symbol.
    expect(projectCreateButton().disabled).toBe(true);
    expect(projectDialog().querySelector('[data-color][aria-checked="true"]')).toBeNull();
    expect(one(projectDialog(), '[role="radio"][aria-checked="true"][data-symbol]').getAttribute("data-symbol")).toBe("folder.fill");
    // The name first, with the focus; then the folder and the agent of its main session (the engine's only one).
    // (The engine picker, with two engines, goes before them as in «Nueva sesión».)
    expect(all(projectDialog(), "[data-field]").map((e) => e.getAttribute("data-field"))).toEqual(["engine", "name", "folder-path", "provider", "agent-use"]);
    expect(document.activeElement).toBe(projectField("name"));
    expect(selectValue(projectField("provider"))).toBe("claude_code");

    fireEvent.click(one(projectDialog(), '[data-action="pick-folder"]'));
    await m.settle();
    expect(asked).toEqual([{ title: es("select_new_project_folder") }]);
    expect(projectField("folder-path").textContent).toBe("/home/ana/nuevo");
    expect(projectField("name").value).toBe("nuevo");
    expect(projectCreateButton().disabled).toBe(false);
    // An empty name waits too.
    fireEvent.change(projectField("name"), { target: { value: "  " } });
    await m.settle();
    expect(projectCreateButton().disabled).toBe(true);
    fireEvent.change(projectField("name"), { target: { value: "nuevo" } });
    fireEvent.click(one(projectDialog(), '[data-color="green"]'));
    await m.settle();

    fireEvent.click(projectCreateButton());
    await m.settle();
    expect(projectCalls(m)).toEqual([{ name: "nuevo", rootDirectory: "/home/ana/nuevo", color: "green", icon: "folder.fill", mainSession: { start: true } }]);
    // The main session is the engine's, made and started with the project: the app makes none, names none and
    // starts none.
    expect(createCalls(m)).toEqual([]);
    expect(updateCalls(m)).toEqual([]);
    expect(startCalls(m)).toEqual([]);
    // One new project with its main session, that session open, the sidebar inside it, the form closed.
    expect([...m.engines.own.store.state.value.projects.keys()].filter((id) => id === NEW_PROJECT)).toHaveLength(1);
    expect(m.engines.own.store.state.value.sessions.get(NEW_MAIN)?.projectId).toBe(NEW_PROJECT);
    expect(m.app.navigation.state.value.selected).toEqual(sessionRef(OWN_ENGINE_ID, NEW_MAIN));
    expect(m.app.navigation.state.value.openProject).toEqual({ engineId: OWN_ENGINE_ID, projectId: NEW_PROJECT });
    expect(m.container.querySelector(".koe-sidebar-back")).not.toBeNull();
    expect(hasProjectDialog()).toBe(false);
  });

  it.each([
    ["new-project", "undecided", "trust"],
    ["new-project", "undecided", "decline"],
    ["new-project", "trusted", null],
    ["new-session", "undecided", "trust"],
    ["new-session", "undecided", "decline"],
    ["new-session", "trusted", null],
  ] as const)("right before the one project.create of «Nuevo proyecto» and of «Nueva sesión» with a drafted project, it asks whether the user trusts a folder the engine has no answer for; the engine keeps the answer (%s, %s, %s)", async (flow, decision, answer) => {
    const trustDialog = (): HTMLElement => one(document.body, ".koe-folder-trust");
    const hasTrustDialog = (): boolean => document.body.querySelector(".koe-folder-trust") !== null;
    const e = await twoEngines();
    if (flow === "new-session") {
      // A folder in no project: «Nueva sesión» offers «Nuevo proyecto…» with it.
      e.own.host.projects = [];
      e.own.store.reload();
    }
    const m = await mountWith(e);
    await m.settle();
    serveProjects(m);
    const host = m.engines.own.host;
    host.handlers.set(RpcMethods.FolderTrustStatus.name, () => resultFields(RpcMethods.FolderTrustStatus, { decision }));
    host.handlers.set(RpcMethods.FolderTrustSet.name, () => resultFields(RpcMethods.FolderTrustSet, { decision: answer === "trust" ? "trusted" : "declined" }));
    setFolderPicker(m.app.client, { pick: async () => "/home/ana/nuevo", home: async () => "/home/ana" });
    let make: () => void;
    let form: () => boolean;
    if (flow === "new-project") {
      await openProjectForm(m);
      fireEvent.click(one(projectDialog(), '[data-action="pick-folder"]'));
      await m.settle();
      make = () => fireEvent.click(projectCreateButton());
      form = hasProjectDialog;
    } else {
      await openForm(m);
      await set(m, "engine", OWN_ENGINE_ID);
      fireEvent.click(one(dialog(m), '[data-action="pick-folder"]'));
      await m.settle();
      fireEvent.click(one(dialog(m), '[data-field="no-project"] [data-action="new-project"]'));
      await m.settle();
      fireEvent.click(projectCreateButton());
      await m.settle();
      // «Continuar» drafts the project: nothing is made, so nothing is asked yet.
      expect(host.callsOf(RpcMethods.FolderTrustStatus)).toEqual([]);
      expect(hasTrustDialog()).toBe(false);
      make = () => fireEvent.click(createButton(m));
      form = () => hasDialog(m);
    }
    make();
    await m.settle();
    expect(host.callsOf(RpcMethods.FolderTrustStatus).map((c) => c.paramsOf(RpcMethods.FolderTrustStatus))).toEqual([{ path: "/home/ana/nuevo" }]);
    if (answer === null) {
      // Answered before: nothing is asked, and the project is made.
      expect(hasTrustDialog()).toBe(false);
      expect(host.callsOf(RpcMethods.FolderTrustSet)).toEqual([]);
      expect(projectCalls(m)).toHaveLength(1);
      return;
    }
    // The question, in the app's language, with the folder on a line of its own and `~` for the home, in place of
    // the form; nothing made yet.
    expect(textsOf(trustDialog(), ".koe-ui-dialog-title")).toEqual([es("folder_trust_title")]);
    expect(one(trustDialog(), '[data-field="folder-trust-message"]').textContent).toBe(es("folder_trust_message", "~/nuevo"));
    expect(es("folder_trust_message", "~/nuevo").startsWith("~/nuevo\n\n")).toBe(true);
    expect(trustDialog().dataset["folder"]).toBe("/home/ana/nuevo");
    // The message is the whole decision: the main text of a confirmation, not a field's grey note.
    expect(one(trustDialog(), '[data-field="folder-trust-message"]').className).toBe("koe-confirm-message");
    expect(textsOf(trustDialog(), ".koe-ui-dialog-footer button")).toEqual([es("folder_trust_decline"), es("folder_trust_trust")]);
    expect(form()).toBe(false);
    expect(projectCalls(m)).toEqual([]);
    expect(createCalls(m)).toEqual([]);

    const button = answer === "trust" ? ".koe-ui-dialog-primary" : ".koe-ui-dialog-footer button:not(.koe-ui-dialog-primary)";
    fireEvent.click(one(trustDialog(), button));
    await m.settle();
    // The answer is the engine's, kept before the one project.create that makes the project with its main session,
    // started: that session's agent gets it at its start.
    expect(host.callsOf(RpcMethods.FolderTrustSet).map((c) => c.paramsOf(RpcMethods.FolderTrustSet))).toEqual([{ path: "/home/ana/nuevo", trusted: answer === "trust" }]);
    const order = host.calls.map((c) => c.method).filter((method) => method === RpcMethods.FolderTrustSet.name || method === RpcMethods.ProjectCreate.name);
    expect(order).toEqual([RpcMethods.FolderTrustSet.name, RpcMethods.ProjectCreate.name]);
    expect(projectCalls(m)[0]?.mainSession).toEqual(flow === "new-project" ? { start: true } : { name: "nuevo", start: true });
    expect(createCalls(m)).toEqual([]);
    expect(startCalls(m)).toEqual([]);
    expect(hasTrustDialog()).toBe(false);
    expect(form()).toBe(false);
    expect(m.app.navigation.state.value.selected).toEqual(sessionRef(OWN_ENGINE_ID, NEW_MAIN));
  });

  it("an engine with no project yet is no dead end: «Nuevo proyecto…» inside the form drafts it, and «Crear» makes it with this session as its main one", async () => {
    const e = await twoEngines();
    e.own.host.projects = [];
    e.own.store.reload();
    const m = await mountWith(e);
    await m.settle();
    serveProjects(m);
    const asked: { title: string; start?: string }[] = [];
    setFolderPicker(m.app.client, {
      pick: async (o) => {
        asked.push(o);
        return "/home/ana/nuevo";
      },
    });
    await openForm(m);
    await set(m, "engine", OWN_ENGINE_ID);
    // No project yet: no folder, and nothing to create until one is chosen.
    expect(field(m, "folder-path").textContent).toBe(es("new_session_no_folder"));
    expect(hasField(m, "no-project")).toBe(false);
    expect(createButton(m).disabled).toBe(true);
    fireEvent.click(one(dialog(m), '[data-action="pick-folder"]'));
    await m.settle();
    expect(asked).toEqual([{ title: es("select_folder") }]);
    // A folder in no project: the engine keeps sessions per project, so the form offers one made with it.
    expect(field(m, "folder-path").textContent).toBe("/home/ana/nuevo");
    expect(textsOf(dialog(m), '[data-field="no-project"] .koe-form-note')).toEqual([es("new_session_folder_no_project")]);
    expect(createButton(m).disabled).toBe(true);
    // What the person chose goes with them and comes back.
    await set(m, "name", "primera");
    await set(m, "provider", "codex");

    fireEvent.click(one(dialog(m), '[data-field="no-project"] [data-action="new-project"]'));
    await m.settle();
    expect(hasDialog(m)).toBe(false);
    expect(textsOf(projectDialog(), '[data-field="for-session"]')).toEqual([es("new_project_for_session_note")]);
    expect(projectCreateButton().textContent).toBe(es("new_project_continue"));

    // It starts with that folder, named after it; its agent is the project's own, not yet chosen.
    expect(projectField("name").value).toBe("nuevo");
    expect(selectValue(projectField("provider"))).toBe("claude_code");

    // Cancelling goes back to «Nueva sesión» as it was.
    fireEvent.click(one(projectDialog(), ".koe-ui-dialog-cancel"));
    await m.settle();
    expect(hasProjectDialog()).toBe(false);
    expect(field(m, "name").value).toBe("primera");
    expect(selectValue(field(m, "provider"))).toBe("codex");
    expect(field(m, "folder-path").textContent).toBe("/home/ana/nuevo");

    fireEvent.click(one(dialog(m), '[data-action="new-project"]'));
    await m.settle();
    fireEvent.click(projectCreateButton());
    await m.settle();
    // «Continuar» makes nothing yet: back in «Nueva sesión», in the project drafted, as it was.
    expect(projectCalls(m)).toEqual([]);
    expect(createCalls(m)).toEqual([]);
    expect(hasProjectDialog()).toBe(false);
    expect(textsOf(dialog(m), ".koe-form-note")).toEqual([es("new_session_in_new_project", "nuevo")]);
    expect(hasField(m, "no-project")).toBe(false);
    expect(field(m, "name").value).toBe("primera");
    expect(selectValue(field(m, "provider"))).toBe("codex");
    expect(createButton(m).disabled).toBe(false);

    // «Crear»: one project.create with this session as its main one; no session.create, no project.update.
    await create(m);
    expect(projectCalls(m)).toEqual([
      { name: "nuevo", rootDirectory: "/home/ana/nuevo", icon: "folder.fill", mainSession: { name: "primera", agent: "codex", start: true } },
    ]);
    expect(createCalls(m)).toEqual([]);
    expect(updateCalls(m)).toEqual([]);
    expect(startCalls(m)).toEqual([]);
    // The project has one session, its main one, and it is open.
    const state = m.engines.own.store.state.value;
    expect([...state.sessions.values()].filter((session) => session.projectId === NEW_PROJECT).map((session) => session.id)).toEqual([NEW_MAIN]);
    expect(state.projects.get(NEW_PROJECT)?.mainSessionId).toBe(NEW_MAIN);
    expect(state.sessions.get(NEW_MAIN)?.name).toBe("primera");
    expect(m.app.navigation.state.value.selected).toEqual(sessionRef(OWN_ENGINE_ID, NEW_MAIN));
    expect(hasDialog(m)).toBe(false);
  });

  it("a project drafted for «Nueva sesión» that the engine refuses makes nothing: the form stays with its reason, and «Crear» tries again", async () => {
    const e = await twoEngines();
    e.own.host.projects = [];
    e.own.store.reload();
    const m = await mountWith(e);
    await m.settle();
    setFolderPicker(m.app.client, { pick: async () => "/home/ana/nuevo" });
    m.engines.own.host.failing.set(RpcMethods.ProjectCreate.name, "invalid_params");
    await openForm(m);
    await set(m, "engine", OWN_ENGINE_ID);
    fireEvent.click(one(dialog(m), '[data-action="pick-folder"]'));
    await m.settle();
    fireEvent.click(one(dialog(m), '[data-field="no-project"] [data-action="new-project"]'));
    await m.settle();
    fireEvent.click(projectCreateButton());
    await m.settle();
    // Named after the project, the session carries its name.
    expect(field(m, "name").value).toBe("nuevo");

    await create(m);
    expect(textsOf(dialog(m), ".koe-form-error")).toEqual([es("new_session_invalid_folder")]);
    expect(m.engines.own.store.state.value.projects.size).toBe(0);
    expect(createCalls(m)).toEqual([]);
    expect(textsOf(dialog(m), ".koe-form-note")).toEqual([es("new_session_in_new_project", "nuevo")]);

    m.engines.own.host.failing.delete(RpcMethods.ProjectCreate.name);
    serveProjects(m);
    await create(m);
    expect(projectCalls(m)).toHaveLength(2);
    expect(projectCalls(m)[1]?.mainSession).toEqual({ name: "nuevo", start: true });
    expect(m.app.navigation.state.value.selected).toEqual(sessionRef(OWN_ENGINE_ID, NEW_MAIN));
    expect(hasDialog(m)).toBe(false);
  });

  it("a project drafted for «Nueva sesión» whose picture the engine refuses is made with its session: the form says it, and «Crear» opens the session without another project.create", async () => {
    const PNG = new Uint8Array([0x89, 0x50, 0x4e, 0x47, 0x0d, 0x0a, 0x1a, 0x0a, 9, 9]);
    const e = await twoEngines();
    e.own.host.projects = [];
    e.own.store.reload();
    const m = await mountWith(e);
    await m.settle();
    serveProjects(m);
    const images: unknown[] = [];
    m.engines.own.host.handlers.set(RpcMethods.ProjectSetImage.name, (params) => {
      images.push(params);
      throw new FakeRpcError("invalid_params", "not a picture");
    });
    setFolderPicker(m.app.client, { pick: async () => "/home/ana/nuevo" });
    await openForm(m);
    await set(m, "engine", OWN_ENGINE_ID);
    fireEvent.click(one(dialog(m), '[data-action="pick-folder"]'));
    await m.settle();
    fireEvent.click(one(dialog(m), '[data-field="no-project"] [data-action="new-project"]'));
    await m.settle();
    fireEvent.change(one(projectDialog(), ".koe-new-project-picture-input"), { target: { files: [new File([PNG], "logo.png", { type: "image/png" })] } });
    await m.settle();
    await m.settle();
    fireEvent.click(projectCreateButton());
    await m.settle();
    expect(projectCalls(m)).toEqual([]);

    // «Crear»: the project and its main session are made; the picture is refused and said, the form stays.
    await create(m);
    expect(projectCalls(m)).toHaveLength(1);
    expect(images).toHaveLength(1);
    expect(textsOf(dialog(m), ".koe-form-error")).toEqual([es("project_image_rejected")]);
    expect(m.engines.own.store.state.value.projects.get(NEW_PROJECT)?.mainSessionId).toBe(NEW_MAIN);

    // «Crear» again goes on from there: no second project.create nor set_image, and the session opens.
    await create(m);
    expect(projectCalls(m)).toHaveLength(1);
    expect(images).toHaveLength(1);
    expect(createCalls(m)).toEqual([]);
    expect(m.app.navigation.state.value.selected).toEqual(sessionRef(OWN_ENGINE_ID, NEW_MAIN));
    expect(hasDialog(m)).toBe(false);
  });

  it("«Nuevo proyecto» takes a picture instead of the icon: sent after the project exists; a wrong file or a refusal is said and the project still made", async () => {
    const PNG = new Uint8Array([0x89, 0x50, 0x4e, 0x47, 0x0d, 0x0a, 0x1a, 0x0a, 9, 9]);
    const m = await mountWith();
    serveProjects(m);
    const images: unknown[] = [];
    let refuse = true;
    m.engines.own.host.handlers.set(RpcMethods.ProjectSetImage.name, (params) => {
      images.push(params);
      if (refuse) throw new FakeRpcError("invalid_params", "not a picture");
      return resultFields(RpcMethods.ProjectSetImage, { project: { ...KoeWireFixtures.project(NEW_PROJECT, { name: "otro" }), rootDirectory: "/home/ana/otro" } });
    });
    setFolderPicker(m.app.client, { pick: async () => "/home/ana/nuevo" });
    await openProjectForm(m);
    fireEvent.click(one(projectDialog(), '[data-action="pick-folder"]'));
    await m.settle();
    const input = one(projectDialog(), ".koe-new-project-picture-input") as HTMLInputElement;
    const choose = async (file: File) => {
      fireEvent.change(input, { target: { files: [file] } });
      await m.settle();
      await m.settle();
    };

    // Not a PNG, JPEG or GIF: said at once, nothing chosen, and «Crear» still works.
    await choose(new File(["texto"], "notas.txt", { type: "text/plain" }));
    expect(within(projectDialog()).getByRole("alert").textContent).toBe(es("project_image_rejected"));
    expect(projectDialog().querySelector('[data-field="picture-preview"]')).toBeNull();
    expect(projectCreateButton().disabled).toBe(false);

    await choose(new File([PNG], "logo.png", { type: "image/png" }));
    expect(one(projectDialog(), '[data-field="picture-preview"]').getAttribute("src")).toMatch(/^data:image\/png;base64,/);
    expect(textsOf(projectDialog(), '[data-action="pick-picture"]')).toEqual([es("project_picture_change")]);

    // The icons dim, none marked, and stay there to choose: one takes the picture's place.
    const icons = () => one(projectDialog(), ".koe-new-project-icons");
    expect(icons().dataset["dimmed"]).toBe("true");
    expect(icons().querySelector('[aria-checked="true"]')).toBeNull();
    fireEvent.click(one(projectDialog(), '.koe-new-project-icon[data-symbol="folder.fill"]'));
    await m.settle();
    expect(icons().dataset["dimmed"]).toBeUndefined();
    expect(one(icons(), '[aria-checked="true"]').getAttribute("data-symbol")).toBe("folder.fill");
    expect(projectDialog().querySelector('[data-field="picture-preview"], [data-action="remove-picture"]')).toBeNull();
    expect(textsOf(projectDialog(), '[data-action="pick-picture"]')).toEqual([es("project_picture_select")]);
    await choose(new File([PNG], "logo.png", { type: "image/png" }));

    // The engine refuses it: the project is made, the picture goes and it is said; trying again does not repeat it.
    fireEvent.click(projectCreateButton());
    await m.settle();
    expect(projectCalls(m)).toHaveLength(1);
    expect(images).toHaveLength(1);
    const sent = m.engines.own.host.callsOf(RpcMethods.ProjectSetImage).map((call) => call.paramsOf(RpcMethods.ProjectSetImage));
    expect(sent.map((params) => [params.projectId, [...(params.data ?? [])]])).toEqual([[NEW_PROJECT, [...PNG]]]);
    expect(within(projectDialog()).getByRole("alert").textContent).toBe(es("project_image_rejected"));
    expect(projectDialog().querySelector('[data-field="picture-preview"]')).toBeNull();
    fireEvent.click(projectCreateButton());
    await m.settle();
    expect(projectCalls(m)).toHaveLength(1);
    expect(images).toHaveLength(1);
    expect(createCalls(m)).toEqual([]);
    expect(m.app.navigation.state.value.selected).toEqual(sessionRef(OWN_ENGINE_ID, NEW_MAIN));
    expect(hasProjectDialog()).toBe(false);

    // Taken: sent with set_image right after project.create.
    refuse = false;
    setFolderPicker(m.app.client, { pick: async () => "/home/ana/otro" });
    act(() => newProjectForm(m.app.client).show());
    await m.settle();
    fireEvent.click(one(projectDialog(), '[data-action="pick-folder"]'));
    await m.settle();
    fireEvent.change(one(projectDialog(), ".koe-new-project-picture-input"), { target: { files: [new File([PNG], "logo.png", { type: "image/png" })] } });
    await m.settle();
    await m.settle();
    fireEvent.click(projectCreateButton());
    await m.settle();
    expect(images).toHaveLength(2);
    expect(hasProjectDialog()).toBe(false);
  });

  it("an icon chosen after a picture sends no picture", async () => {
    const PNG = new Uint8Array([0x89, 0x50, 0x4e, 0x47, 0x0d, 0x0a, 0x1a, 0x0a, 9, 9]);
    const m = await mountWith();
    serveProjects(m);
    act(() => newProjectForm(m.app.client).show({ engineId: OWN_ENGINE_ID, folder: "/home/ana/nuevo" }));
    await m.settle();
    fireEvent.change(one(projectDialog(), ".koe-new-project-picture-input"), { target: { files: [new File([PNG], "logo.png", { type: "image/png" })] } });
    await m.settle();
    await m.settle();
    expect(projectDialog().querySelector('[data-field="picture-preview"]')).not.toBeNull();
    fireEvent.click(one(projectDialog(), '.koe-new-project-icon:not([data-symbol="folder.fill"])'));
    await m.settle();
    fireEvent.click(projectCreateButton());
    await m.settle();
    expect(projectCalls(m)).toHaveLength(1);
    expect(projectCalls(m)[0]?.icon).not.toBe("folder.fill");
    expect(m.engines.own.host.callsOf(RpcMethods.ProjectSetImage)).toEqual([]);
  });

  it("«Nuevo proyecto» on a folder that already is a project's root names it and creates nothing", async () => {
    const e = await twoEngines();
    e.own.host.projects = [{ ...KoeWireFixtures.project(P_APP, { name: "koecode app" }), rootDirectory: "/home/ana/koecode" }];
    e.own.store.reload();
    const m = await mountWith(e);
    await m.settle();
    setFolderPicker(m.app.client, { pick: async () => "/home/ana/koecode/" });
    await openProjectForm(m);
    fireEvent.click(one(projectDialog(), '[data-action="pick-folder"]'));
    await m.settle();
    expect(textsOf(projectDialog(), '[data-field="folder-taken"]')).toEqual([es("new_project_folder_taken", "koecode app")]);
    expect(projectCreateButton().disabled).toBe(true);
    expect(projectCalls(m)).toEqual([]);
  });

  it("on a remote engine the root is one of its folders; a refusal keeps the form open with its reason", async () => {
    const m = await mountWith();
    serveProjects(m, "remote", "/srv/api");
    serveFolders(m, "remote", "/srv", { "/srv": ["api"], "/srv/api": [] });
    act(() => newProjectForm(m.app.client).show({ engineId: REMOTE }));
    await m.settle();
    expect(projectCreateButton().disabled).toBe(true);
    await browseTo(m, projectDialog(), "api");
    expect(projectField("folder-path").textContent).toBe("/srv/api");
    expect(projectField("name").value).toBe("api");
    expect(projectCreateButton().disabled).toBe(false);

    // The engine refuses it and says why: its reason, in the app's language; nothing appears as created.
    const detail = textOf("session_action_failed", { error: "not a directory" }, "Could not complete the action: not a directory");
    m.engines.remote.host.handlers.set(RpcMethods.ProjectCreate.name, () => {
      throw new FakeRpcError("invalid_params", "not a directory", { detail });
    });
    fireEvent.click(projectCreateButton());
    await m.settle();
    expect(textsOf(projectDialog(), ".koe-form-error")).toEqual([engineText(detail, "es")]);
    expect([...m.engines.remote.store.state.value.projects.keys()]).toEqual([P_REMOTE]);
    expect(createCalls(m, "remote")).toEqual([]);
    expect(projectField("folder-path").textContent).toBe("/srv/api");

    // Without a reason, the app's own line for a folder the engine does not take.
    m.engines.remote.host.handlers.delete(RpcMethods.ProjectCreate.name);
    m.engines.remote.host.failing.set(RpcMethods.ProjectCreate.name, "invalid_params");
    fireEvent.click(projectCreateButton());
    await m.settle();
    expect(textsOf(projectDialog(), ".koe-form-error")).toEqual([es("new_session_invalid_folder")]);
  });

  it("a refused session.create keeps the form open with the localized reason", async () => {
    const m = await mountWith();
    m.engines.own.host.failing.set(RpcMethods.SessionCreate.name, "internal");
    await openForm(m);
    await create(m);
    expect(textsOf(dialog(m), ".koe-form-error")).toEqual([es("session_action_failed")]);
    expect(m.app.navigation.state.value.selected).toBeNull();
    expect(m.engines.own.store.state.value.sessions.has(FakeHost.NEW_SESSION)).toBe(false);

    // «Crear» again asks for the same session, so one whose answer was lost is not made twice; changed, for another.
    await create(m);
    fireEvent.change(field(m, "name"), { target: { value: "otra" } });
    await create(m);
    const ids = m.engines.own.host.callsOf(RpcMethods.SessionCreate).map((call) => call.paramsOf(RpcMethods.SessionCreate).id);
    expect(ids[1]).toBe(ids[0]);
    expect(ids[2]).not.toBe(ids[1]);
  });

  it("is the shared Dialog with the shared controls: the name takes the focus, Enter creates, Escape cancels, Tab stays inside", async () => {
    const m = await mountWith();
    await openForm(m);
    const form = dialog(m);
    expect(form.classList.contains("koe-ui-dialog")).toBe(true);
    expect(form.getAttribute("aria-modal")).toBe("true");
    // No browser-native widget: every select and field is the shell's.
    for (const select of all(form, '[role="combobox"]')) expect(select.closest(".koe-ui-select")).not.toBeNull();
    for (const input of all(form, 'input:not([aria-hidden="true"])')) expect(input.classList.contains("koe-ui-text-field")).toBe(true);
    // Cancel at the leading edge, «Crear sesión» the default button at the trailing one.
    expect(textsOf(form, ".koe-ui-dialog-footer button")).toEqual([es("cancel"), es("create_session")]);
    // The name first, as on the Mac.
    expect(document.activeElement).toBe(field(m, "name"));

    // Tab from the last control comes back to the first; Shift+Tab from the first goes to the last.
    const controls = all(form, 'input:not([aria-hidden="true"]), button:not([disabled])');
    controls.at(-1)!.focus();
    fireEvent.keyDown(document.activeElement!, { key: "Tab" });
    expect(document.activeElement).toBe(controls[0]);
    fireEvent.keyDown(document.activeElement!, { key: "Tab", shiftKey: true });
    expect(document.activeElement).toBe(controls.at(-1));

    // Escape cancels, without a call.
    act(() => void fireEvent.keyDown(field(m, "name"), { key: "Escape" }));
    await m.settle();
    expect(hasDialog(m)).toBe(false);
    expect(createCalls(m)).toEqual([]);

    // Enter in the name creates the session.
    await openForm(m);
    await set(m, "name", "nueva");
    await act(async () => void fireEvent.keyDown(field(m, "name"), { key: "Enter" }));
    await m.settle();
    expect(createCalls(m)).toHaveLength(1);
    expect(createCalls(m)[0]).toMatchObject({ name: "nueva" });
    expect(hasDialog(m)).toBe(false);
  });

  it("Enter does nothing while «Crear» is disabled", async () => {
    const m = await mountWith();
    setFolderPicker(m.app.client, { pick: async () => null });
    await openProjectForm(m);
    expect(projectCreateButton().disabled).toBe(true);
    act(() => void fireEvent.keyDown(projectField("name"), { key: "Enter" }));
    await m.settle();
    expect(projectCalls(m)).toEqual([]);
    expect(hasProjectDialog()).toBe(true);
  });

  it("cancel closes the form without a call", async () => {
    const m = await mountWith();
    await openForm(m);
    fireEvent.click(one(dialog(m), ".koe-ui-dialog-cancel"));
    await m.settle();
    expect(hasDialog(m)).toBe(false);
    expect(createCalls(m)).toEqual([]);
  });

  it("the draft's fields: what was not chosen is left to the engine", () => {
    const draft: NewSessionDraft = {
      engineId: OWN_ENGINE_ID,
      projectId: P_APP,
      selection: {},
      name: "  ",
      subfolder: " ",
    };
    expect(sessionCreateOptions(draft)).toEqual({ kind: "agent" });
    expect(sessionCreateOptions({ ...draft, name: " api ", subfolder: "src" })).toEqual({ kind: "agent", name: "api", cwd: "src" });
    expect(isAbsolutePath("/srv")).toBe(true);
    expect(isAbsolutePath("C:\\Users\\ana")).toBe(true);
    expect(isAbsolutePath("~/code")).toBe(false);
    expect(folderName("/home/ana/nuevo/")).toBe("nuevo");
    expect(folderName("C:\\code\\api")).toBe("api");
  });

  // ------------------------------------------------------------------ the engine's agent catalogue

  const agent = (id: string, name: string, extra: Partial<CatalogAgent> = {}): CatalogAgent => ({
    id,
    name,
    provider: id === "claude_code" || id === "codex" || id === "opencode" ? id : "acp",
    origin: "included",
    installed: true,
    login: "unchecked",
    ...extra,
  });
  const CATALOG: CatalogAgent[] = [
    agent("claude_code", "Claude Code", { permissionModes: ["default", "acceptEdits", "autoMode", "bypassPermissions"], defaultPermissionMode: "default" }),
    agent("codex", "Codex", { permissionModes: ["default", "autoMode"], defaultPermissionMode: "autoMode", login: "ok" }),
    agent("opencode", "OpenCode", { permissionModes: ["autoMode", "plan"], defaultPermissionMode: "autoMode" }),
    agent("fake-acp", "Fake ACP", { login: "ok" }),
    agent("gemini", "Gemini CLI", { installed: false }),
    agent("grok", "Grok", { login: "required" }),
  ];

  async function mountCatalog(agents: CatalogAgent[] = CATALOG, starting: string | null = "claude_code"): Promise<Mounted> {
    const m = await mountWith();
    for (const engine of ["own", "remote"] as const) {
      m.engines[engine].host.handlers.set(RpcMethods.AgentsList.name, () => resultFields(RpcMethods.AgentsList, { agents }));
      serveStartingAgents(m, engine, starting ?? undefined);
    }
    return m;
  }

  it("lists the engine's installed agents in its order with their names and marks, and creates a session of an ACP agent by its id", async () => {
    const m = await mountCatalog();
    await openForm(m);
    expect(m.engines.own.host.callsOf(RpcMethods.AgentsList).length).toBe(1);
    // Gemini CLI is not installed: not listed (Settings › Agents has it, with how to install it).
    expect(options(m, "provider")).toEqual(["claude_code", "codex", "opencode", "fake-acp", "grok"]);
    expect(optionTexts(field(m, "provider"))).toEqual(["Claude Code", "Codex", "OpenCode", "Fake ACP", es("agent_with_status", "Grok", es("agent_state_signed_out"))]);

    // One not signed in can be chosen, but not used, and the form says why.
    await set(m, "provider", "grok");
    expect(createButton(m).disabled).toBe(true);
    expect(dialog(m).textContent).toContain(es("agent_signed_out_note", "Grok"));

    // An ACP agent: the catalogue's id goes as `agent`.
    await set(m, "provider", "fake-acp");
    expect(createButton(m).disabled).toBe(false);
    await create(m);
    expect(createCalls(m)).toEqual([{ projectId: P_APP, name: "koecode app", kind: "agent", agent: "fake-acp" }]);
  });

  it("an agent that is not installed is not listed, and «Más agentes…» opens Settings › Agents of the form's engine", async () => {
    const m = await mountCatalog([agent("claude_code", "Claude Code", { installed: false }), agent("codex", "Codex", { login: "ok" })], null);
    await openForm(m);
    expect(options(m, "provider")).toEqual(["codex"]);
    // Without one chosen the engine would start none: the form says so, and the one there is can be chosen.
    expect(selectValue(field(m, "provider"))).toBe("");
    expect(createButton(m).disabled).toBe(true);
    expect(dialog(m).textContent).toContain(es("agent_none_available"));
    await set(m, "provider", "codex");
    expect(createButton(m).disabled).toBe(false);

    expect(textsOf(dialog(m), '[data-action="more-agents"]')).toEqual([es("new_session_more_agents")]);
    const engineId = selectValue(field(m, "engine"));
    fireEvent.click(one(dialog(m), '[data-action="more-agents"]'));
    await m.settle();
    expect(hasDialog(m)).toBe(false);
    expect(m.app.navigation.state.value).toMatchObject({ settings: [{ kind: "section", id: "agent" }], settingsEngineId: engineId });
  });

  it("«Nuevo proyecto» shows the engine's default agent of sessions, and the one chosen is the project's, by its id", async () => {
    const m = await mountCatalog();
    serveProjects(m);
    setFolderPicker(m.app.client, { pick: async () => "/home/ana/nuevo" });
    await openProjectForm(m);
    // The installed agents, as «Nueva sesión» lists them, on Claude Code (no agent settings here).
    expect(optionsOf(projectField("provider")).map(([value]) => value)).toEqual(["claude_code", "codex", "opencode", "fake-acp", "grok"]);
    expect(selectValue(projectField("provider"))).toBe("claude_code");
    expect(textsOf(projectDialog(), '[data-action="more-agents"]')).toEqual([es("new_session_more_agents")]);
    fireEvent.click(one(projectDialog(), '[data-action="pick-folder"]'));
    await m.settle();
    pickOption(projectField("provider"), "codex");
    await m.settle();
    fireEvent.click(projectCreateButton());
    await m.settle();
    // The agent chosen is the project's own, which its main session starts on.
    expect(projectCalls(m).map((call) => [call.agent, call.mainSession])).toEqual([["codex", { start: true }]]);
  });

  it("follows agents.changed while open: a chosen agent that stops being available disables «Crear» with the reason; one that goes gives way to the one the engine starts", async () => {
    const m = await mountCatalog();
    await openForm(m);
    await set(m, "provider", "fake-acp");
    act(() => m.engines.own.link.current.emit(KoeWire.event({ type: "agents.changed", agents: [...CATALOG.slice(0, 3), agent("fake-acp", "Fake ACP", { login: "required" }), agent("new-acp", "New ACP")] })));
    await m.settle();
    expect(options(m, "provider")).toEqual(["claude_code", "codex", "opencode", "fake-acp", "new-acp"]);
    expect(createButton(m).disabled).toBe(true);

    // Uninstalled while chosen: it leaves the list, and the one the engine would start takes its place.
    act(() => m.engines.own.link.current.emit(KoeWire.event({ type: "agents.changed", agents: [...CATALOG.slice(0, 3), agent("fake-acp", "Fake ACP", { installed: false })] })));
    await m.settle();
    expect(options(m, "provider")).toEqual(["claude_code", "codex", "opencode"]);
    expect(selectValue(field(m, "provider"))).toBe("claude_code");

    serveStartingAgents(m, "own", undefined);
    act(() => m.engines.own.link.current.emit(KoeWire.event({ type: "agents.changed", agents: [agent("claude_code", "Claude Code", { installed: false }), agent("new-acp", "New ACP")] })));
    await m.settle();
    // Claude Code gone too: the engine would start none by itself, and takes one chosen by hand.
    expect(selectValue(field(m, "provider"))).toBe("");
    expect(createButton(m).disabled).toBe(true);
    await set(m, "provider", "new-acp");
    expect(createButton(m).disabled).toBe(false);
  });

  it("switching engine takes that engine's catalogue and starts over the agent", async () => {
    const m = await mountCatalog();
    m.engines.remote.host.handlers.set(RpcMethods.AgentsList.name, () => resultFields(RpcMethods.AgentsList, { agents: [agent("claude_code", "Claude Code"), agent("codex", "Codex")] }));
    await openForm(m);
    await set(m, "provider", "fake-acp");
    await set(m, "engine", REMOTE);
    expect(options(m, "provider")).toEqual(["claude_code", "codex"]);
    expect(selectValue(field(m, "provider"))).toBe("claude_code");
    await set(m, "provider", "codex");
    await set(m, "engine", OWN_ENGINE_ID);
    expect(selectValue(field(m, "provider"))).toBe("claude_code");
  });

  it("an empty catalogue blocks «Crear» with the reason", async () => {
    const m = await mountCatalog([], null);
    await openForm(m);
    expect(createButton(m).disabled).toBe(true);
    expect(dialog(m).textContent).toContain(es("agent_none_available"));
  });

  it("an agent the app does not know has the generic icon and is never taken as Claude Code", () => {
    const options = agentOptions({ agents: CATALOG });
    // Each agent by the icon of its catalogue id in the common source, the generic one for an id without one: never a
    // symbol or a monogram.
    expect(options.map((o) => iconKey(o.icon))).toEqual(["image", "image", "image", "image", "image", "image"]);
    expect(options.map((o) => o.icon)).toEqual(options.map((o) => agentLogo(o.id)));
    expect(options[2]?.icon).not.toEqual(AGENT_ICONS.get(GENERIC_AGENT_ID));
    expect(options[3]?.icon).toEqual(AGENT_ICONS.get(GENERIC_AGENT_ID));
    expect(options.map((o) => o.status)).toEqual(["available", "available", "available", "available", "not_installed", "signed_out"]);
  });

  // ------------------------------------------------------------------ the engine's agent settings

  const config = (id: string, more: Partial<AgentConfig> = {}): AgentConfig => ({ id, newSession: true, plans: true, ...more });
  const MODELS = [
    { value: "gpt-5", displayName: "GPT-5" },
    { value: "sonnet", displayName: "Sonnet" },
  ];

  async function mountSettings(catalog: CatalogAgent[], settings: AgentSettings, starting: string | undefined): Promise<Mounted> {
    const m = await mountWith();
    for (const engine of ["own", "remote"] as const) {
      m.engines[engine].host.handlers.set(RpcMethods.AgentsList.name, () => resultFields(RpcMethods.AgentsList, { agents: catalog }));
      m.engines[engine].host.handlers.set(RpcMethods.AgentsSettings.name, () => resultFields(RpcMethods.AgentsSettings, { settings }));
      serveStartingAgents(m, engine, starting);
    }
    return m;
  }

  // Configuration A: only Claude Code shown in «Nueva sesión».
  const CONFIG_A: AgentSettings = {
    sessionAgent: "claude_code",
    planAgent: "claude_code",
    coAuthorship: true,
    agents: CATALOG.map((a) => config(a.id, { newSession: a.id === "claude_code" })),
  };
  // Configuration B: «Fake ACP» the default agent, Codex hidden, OpenCode with `plan` and a model saved.
  const CATALOG_B: CatalogAgent[] = CATALOG.map((a) =>
    a.id === "opencode" ? { ...a, defaultPermissionMode: "plan", models: MODELS, defaultModel: "sonnet" } : a.id === "codex" ? { ...a, models: MODELS } : a,
  );
  const CONFIG_B: AgentSettings = {
    sessionAgent: "fake-acp",
    sessionAgentSaved: true,
    planAgent: "claude_code",
    coAuthorship: true,
    agents: [config("claude_code"), config("codex", { newSession: false }), config("opencode", { permissionMode: "plan", model: "sonnet" }), config("fake-acp"), config("gemini"), config("grok")],
  };

  it("with one enabled agent there is no picker, and session.create leaves it to the engine", async () => {
    const m = await mountSettings(CATALOG, CONFIG_A, "claude_code");
    await openForm(m);
    expect(m.engines.own.host.callsOf(RpcMethods.AgentsSettings).length).toBe(1);
    expect(hasField(m, "provider")).toBe(false);
    expect(createButton(m).disabled).toBe(false);
    await create(m);
    expect(createCalls(m)).toEqual([{ projectId: P_APP, name: "koecode app", kind: "agent" }]);
  });

  it("with two or more: the picker without the hidden ones, the default agent shown, and the model of one that has models", async () => {
    const m = await mountSettings(CATALOG_B, CONFIG_B, "fake-acp");
    await openForm(m);
    expect(options(m, "provider")).toEqual(["claude_code", "opencode", "fake-acp", "grok"]);
    expect(selectValue(field(m, "provider"))).toBe("fake-acp");
    expect(hasField(m, "model")).toBe(false);

    await set(m, "provider", "opencode");
    // Its saved model is what «Predeterminado» runs; its mode is the engine's to apply, and the session changes it inside.
    expect(optionTexts(field(m, "model"))).toEqual([es("model_default_named", "Sonnet"), "GPT-5", "Sonnet"]);
    await create(m);
    expect(createCalls(m)).toEqual([{ projectId: P_APP, name: "koecode app", kind: "agent", agent: "opencode" }]);
    expect(m.engines.own.host.callsOf(RpcMethods.AgentsUpdateSettings)).toEqual([]);
  });

  it("with no agent that can start there is no picker, «Crear» is off and the form says why", async () => {
    const m = await mountSettings(
      CATALOG.map((a) => ({ ...a, installed: false })),
      { ...CONFIG_A, sessionAgent: "gemini" },
      undefined,
    );
    await openForm(m);
    expect(hasField(m, "provider")).toBe(false);
    expect(createButton(m).disabled).toBe(true);
    expect(dialog(m).textContent).toContain(es("agent_none_available"));
  });

});

/**
 * «Nueva sesión» and «Nuevo proyecto» on an engine without connection offer nothing of it, explain why
 * (the `engine.offlineExplanation` slot, which the engines feature fills; here a mark with the engine asked about) and
 * never create on another engine.
 */
describe("«Nueva sesión» and «Nuevo proyecto» on an engine without connection", () => {
  /** What the engines feature puts in `engine.offlineExplanation`, as a mark of the engine it was asked about. */
  const explanationFeature = feature("explanation", {
    slots: [slot("engine.offlineExplanation", { id: "mark", order: 10, render: ({ engineId }) => <p data-explanation={engineId}>{engineId}</p> })],
  });

  async function mountOffline(o: { connectRemote?: boolean } = {}): Promise<Mounted> {
    return mountWith(await twoEngines(o), [explanationFeature]);
  }

  async function drop(m: Mounted, engine: "own" | "remote"): Promise<void> {
    await act(async () => m.engines[engine].link.drop());
    await m.settle();
  }

  async function reconnect(m: Mounted, engine: "own" | "remote"): Promise<void> {
    await act(async () => void m.engines[engine].link.connect(engine === "remote" ? { transport: "tcp" } : {}));
    await m.settle();
  }

  const explained = (root: HTMLElement): (string | null)[] => all(root, "[data-explanation]").map((mark) => mark.getAttribute("data-explanation"));
  /** The fields of the engine a form shows (its engine picker aside). */
  const engineFields = (root: HTMLElement): (string | null)[] =>
    all(root, "[data-field], [data-action]")
      .map((e) => e.getAttribute("data-field") ?? e.getAttribute("data-action"))
      .filter((name) => name !== "engine");

  it("the engine picker lists both, the one without connection with its state; the form starts on the connected one with its project and agents", async () => {
    const m = await mountOffline({});
    await drop(m, "remote");
    await openForm(m);
    expect(options(m, "engine")).toEqual([OWN_ENGINE_ID, REMOTE]);
    expect(optionTexts(field(m, "engine"))).toEqual([es("engines_this_computer"), es("engine_status_label", "Servidor", es("engine_notice_failed", es("host_status_unreachable")))]);
    expect(selectValue(field(m, "engine"))).toBe(OWN_ENGINE_ID);
    expect(options(m, "provider")).toEqual(["claude_code", "codex", "opencode"]);
    expect(textsOf(dialog(m), ".koe-form-note")).toEqual([es("new_session_in_project", "koecode app")]);
    expect(explained(dialog(m))).toEqual([]);
  });

  it("choosing the engine without connection takes away its name, folder, agent, «Más agentes…» and «Nuevo proyecto…»: its explanation, «Crear» off, the picker still there", async () => {
    const m = await mountOffline({});
    await openForm(m);
    await set(m, "engine", REMOTE);
    // On the connected engine, its catalogue: the agent and «Más agentes…».
    expect(hasField(m, "name")).toBe(true);
    expect(selectValue(field(m, "provider"))).toBe("claude_code");
    expect(dialog(m).querySelector('[data-action="more-agents"]')).not.toBeNull();
    await drop(m, "remote");
    expect(engineFields(dialog(m))).toEqual([]);
    expect(dialog(m).querySelector('[data-action="more-agents"], [data-action="new-project"]')).toBeNull();
    expect(explained(dialog(m))).toEqual([REMOTE]);
    expect(createButton(m).disabled).toBe(true);
    // The picker stays: back to the connected engine, its fields again.
    expect(hasField(m, "engine")).toBe(true);
    await set(m, "engine", OWN_ENGINE_ID);
    expect(hasField(m, "name")).toBe(true);
    expect(explained(dialog(m))).toEqual([]);
    expect(createButton(m).disabled).toBe(false);
  });

  it("inside a project of an engine without connection the «+» opens that engine's and that project's form, with its explanation", async () => {
    const m = await mountOffline();
    act(() => m.app.navigation.enterProject(REMOTE, P_REMOTE));
    await m.settle();
    await drop(m, "remote");
    fireEvent.click(one(m.container, '.koe-sidebar-header [data-action="new-session"]'));
    await m.settle();
    expect(hasField(m, "engine")).toBe(false);
    expect(explained(dialog(m))).toEqual([REMOTE]);
    expect(createButton(m).disabled).toBe(true);
    fireEvent.keyDown(createButton(m), { key: "Enter" });
    await m.settle();
    expect(createCalls(m)).toEqual([]);

    // When it connects, the form is that project's.
    await reconnect(m, "remote");
    expect(explained(dialog(m))).toEqual([]);
    expect(field(m, "name").value).toBe("backend");
    await create(m);
    expect(createCalls(m, "remote")).toEqual([{ projectId: P_REMOTE, name: "backend", kind: "agent" }]);
    expect(createCalls(m)).toEqual([]);
  });

  it("the engine asked for is never changed for another: not offered, the form starts on none", async () => {
    const m = await mountOffline();
    const state = m.app.client.state.value;
    const engines = sessionFormEngines(state, () => true);
    expect(engines.map((e) => e.engineId)).toEqual([OWN_ENGINE_ID, REMOTE]);
    const own = engines.filter((e) => e.engineId === OWN_ENGINE_ID);
    expect(startingEngine(own, REMOTE, [OWN_ENGINE_ID])).toBeUndefined();
    expect(startingEngine(engines, undefined, [null, REMOTE])?.engineId).toBe(REMOTE);
    expect(startingEngine(engines, undefined, [])?.engineId).toBe(OWN_ENGINE_ID);
    // A connected engine that refuses session.create is not offered.
    expect(sessionFormEngines(state, (engineId) => engineId !== REMOTE).map((e) => e.engineId)).toEqual([OWN_ENGINE_ID]);
  });

  it("the form open with a name and an agent goes to the explanation when its engine drops, and comes back with both when it connects", async () => {
    const m = await mountOffline({});
    await openForm(m);
    await set(m, "engine", REMOTE);
    await set(m, "name", "api nueva");
    await set(m, "provider", "codex");

    await drop(m, "remote");
    expect(hasDialog(m)).toBe(true);
    expect(engineFields(dialog(m))).toEqual([]);
    expect(explained(dialog(m))).toEqual([REMOTE]);
    expect(createButton(m).disabled).toBe(true);

    await reconnect(m, "remote");
    expect(explained(dialog(m))).toEqual([]);
    expect(selectValue(field(m, "engine"))).toBe(REMOTE);
    expect(field(m, "name").value).toBe("api nueva");
    expect(selectValue(field(m, "provider"))).toBe("codex");
    await create(m);
    expect(createCalls(m, "remote")).toEqual([{ projectId: P_REMOTE, name: "api nueva", kind: "agent", agent: "codex" }]);
  });

  it("«Crear» when the engine drops before answering says it could not, in the app's language, and nothing is created on another engine", async () => {
    const m = await mountOffline();
    m.engines.own.host.handlers.set(RpcMethods.SessionCreate.name, () => {
      m.engines.own.link.drop();
      throw CallError.disconnected(RpcMethods.SessionCreate.name, null);
    });
    await openForm(m);
    await create(m);
    expect(hasDialog(m)).toBe(true);
    // The connection dropped on the way: the engine did not do it.
    expect(textsOf(dialog(m), ".koe-form-error")).toEqual([es("session_action_failed")]);
    expect(explained(dialog(m))).toEqual([OWN_ENGINE_ID]);
    expect(createCalls(m, "remote")).toEqual([]);
    expect(m.app.navigation.state.value.selected).toBeNull();
  });

  it("with no engine connected the «+» stays, and «Nueva sesión» opens on the first engine with its explanation", async () => {
    const m = await mountOffline();
    await drop(m, "own");
    await drop(m, "remote");
    await openForm(m);
    expect(selectValue(field(m, "engine"))).toBe(OWN_ENGINE_ID);
    expect(explained(dialog(m))).toEqual([OWN_ENGINE_ID]);
    expect(dialog(m).textContent).not.toContain(es("new_session_no_engine"));
    expect(createButton(m).disabled).toBe(true);
  });

  it("opened on an engine that has not connected yet, the form takes its project when it connects, and «Crear» goes on", async () => {
    const m = await mountOffline({ connectRemote: false });
    // As «Nuevo proyecto…» hands it back, or the «+» inside one of its projects: the form asked for that engine.
    act(() => newSessionForm(m.app.client).show({ engineId: REMOTE }));
    await m.settle();
    expect(selectValue(field(m, "engine"))).toBe(REMOTE);
    expect(explained(dialog(m))).toEqual([REMOTE]);
    expect(createButton(m).disabled).toBe(true);

    await reconnect(m, "remote");
    expect(explained(dialog(m))).toEqual([]);
    expect(textsOf(dialog(m), ".koe-form-note")).toEqual([es("new_session_in_project", "backend")]);
    expect(field(m, "name").value).toBe("backend");
    expect(createButton(m).disabled).toBe(false);
    await create(m);
    expect(createCalls(m, "remote")).toEqual([{ projectId: P_REMOTE, name: "backend", kind: "agent" }]);
  });

  it("an engine that has not connected yet, chosen in the picker, gives its project when it connects; a folder chosen by the user stays", async () => {
    const m = await mountOffline({ connectRemote: false });
    serveFolders(m, "remote", "/srv", { "/srv": ["suelta"], "/srv/suelta": [] });
    await openForm(m);
    await set(m, "engine", REMOTE);
    expect(explained(dialog(m))).toEqual([REMOTE]);
    await reconnect(m, "remote");
    expect(textsOf(dialog(m), ".koe-form-note")).toEqual([es("new_session_in_project", "backend")]);
    expect(createButton(m).disabled).toBe(false);

    // A folder in no project, chosen by the user, is not replaced when the engine's projects change.
    await browseTo(m, dialog(m), "suelta");
    expect(hasField(m, "no-project")).toBe(true);
    await drop(m, "remote");
    await reconnect(m, "remote");
    expect(hasField(m, "no-project")).toBe(true);
    expect(createButton(m).disabled).toBe(true);
  });

  it("«Nuevo proyecto» starts on the colour its engine would give, also when it connects late, and never moves one chosen by hand", async () => {
    const m = await mountOffline({ connectRemote: false });
    // Colours no rule of the app would give: they are the engine's word.
    const next = { own: "orange", remote: "gray" };
    for (const engine of ["own", "remote"] as const) {
      const host = m.engines[engine].host;
      host.handlers.set(RpcMethods.ProjectList.name, () => resultFields(RpcMethods.ProjectList, { projects: host.projects, nextColor: next[engine] }));
    }
    const marked = (): (string | null)[] => all(projectDialog(), '.koe-new-project-swatch[aria-checked="true"]').map((e) => e.getAttribute("data-color"));
    const pickEngine = async (id: string) => {
      pickOption(projectField("engine") as unknown as HTMLSelectElement, id);
      await m.settle();
    };
    const iconColor = () => one(projectDialog(), ".koe-new-project-icons").style.getPropertyValue("--koe-project-color");
    await openProjectForm(m);
    expect(marked()).toEqual(["orange"]);
    expect(iconColor()).toBe("var(--koe-system-orange)");
    await pickEngine(REMOTE);
    expect(explained(projectDialog())).toEqual([REMOTE]);
    await reconnect(m, "remote");
    expect(marked()).toEqual(["gray"]);
    // Asked again each time it connects.
    next.remote = "teal";
    await drop(m, "remote");
    await reconnect(m, "remote");
    expect(marked()).toEqual(["teal"]);

    fireEvent.click(one(projectDialog(), '.koe-new-project-swatch[data-color="green"]'));
    await m.settle();
    expect(iconColor()).toBe("var(--koe-system-green)");
    next.remote = "pink";
    await drop(m, "remote");
    await reconnect(m, "remote");
    expect(marked()).toEqual(["green"]);
    await pickEngine(OWN_ENGINE_ID);
    expect(marked()).toEqual(["green"]);
  });

  it("the colour the engine gives goes in project.create when none was chosen", async () => {
    const m = await mountOffline();
    serveProjects(m);
    const host = m.engines.own.host;
    host.handlers.set(RpcMethods.ProjectList.name, () => resultFields(RpcMethods.ProjectList, { projects: host.projects, nextColor: "yellow" }));
    act(() => newProjectForm(m.app.client).show({ engineId: OWN_ENGINE_ID, folder: "/home/ana/nuevo" }));
    await m.settle();
    fireEvent.click(projectCreateButton());
    await m.settle();
    expect(projectCalls(m).map((call) => call.color)).toEqual(["yellow"]);
  });

  it("«Nuevo proyecto…» from «Nueva sesión» shows the engine's explanation when it drops before creating, and does not move to another engine", async () => {
    const m = await mountOffline({});
    serveFolders(m, "remote", "/srv", { "/srv": ["nuevo"], "/srv/nuevo": [] });
    await openForm(m);
    await set(m, "engine", REMOTE);
    await browseTo(m, dialog(m), "nuevo");
    fireEvent.click(one(dialog(m), '[data-action="new-project"]'));
    await m.settle();
    expect(projectField("folder-path").textContent).toBe("/srv/nuevo");

    await drop(m, "remote");
    expect(explained(projectDialog())).toEqual([REMOTE]);
    expect(engineFields(projectDialog()).filter((name) => name !== "for-session")).toEqual([]);
    expect(projectCreateButton().disabled).toBe(true);
    expect(projectCalls(m)).toEqual([]);

    // Back: the folder chosen is still there.
    await reconnect(m, "remote");
    expect(projectField("folder-path").textContent).toBe("/srv/nuevo");
    expect(projectField("name").value).toBe("nuevo");
  });

  it("choosing the engine without connection in «Nuevo proyecto» takes away the folder, the name, the colour and the icon: its explanation and actions", async () => {
    const m = await mountOffline();
    await drop(m, "remote");
    await openProjectForm(m);
    expect(optionsOf(projectField("engine") as unknown as HTMLSelectElement).map(([value]) => value)).toEqual([OWN_ENGINE_ID, REMOTE]);
    expect(projectDialog().querySelector('[data-field="name"]')).not.toBeNull();
    pickOption(projectField("engine") as unknown as HTMLSelectElement, REMOTE);
    await m.settle();
    expect(engineFields(projectDialog())).toEqual([]);
    expect(projectDialog().querySelector(".koe-new-project-swatches, .koe-new-project-icons")).toBeNull();
    expect(explained(projectDialog())).toEqual([REMOTE]);
    expect(projectCreateButton().disabled).toBe(true);
  });
});
