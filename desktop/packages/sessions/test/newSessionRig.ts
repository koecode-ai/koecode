/*
 * «Nueva sesión» and «Nuevo proyecto» for their tests: the app's window with two fake engines, the two forms as
 * the user finds them (their fields, their buttons, the «+» menu) and the calls each engine's double got.
 */
import { type AgentSettings, type CatalogAgent, RpcMethods } from "@koecode/koewire";
import { FakeRpcError, KoeWire, KoeWireFixtures, readParams, resultFields } from "@koe/testing";
import { createTexts } from "@koe/texts";
import { fireEvent } from "@testing-library/react";
import { expect } from "vitest";
import type { Feature } from "../../shell/src/index";
import { type Mounted, type TwoEngines, mount, one, twoEngines } from "../../shell/test/support";
import { sessionsFeature, textOf } from "../src/index";
import { optionsOf, pickOption } from "./selects";

export const es = createTexts("es").t;
export const NEW_PROJECT = "44444444-4444-4444-8444-444444444444";
/** The main session the engine makes with project «nuevo». */
export const NEW_MAIN = "55555555-5555-4555-8555-555555555555";

const nativeAgent = (id: "claude_code" | "codex" | "opencode", name: string): CatalogAgent => ({ id, name, provider: id, origin: "included", installed: true, login: "ok" });
/** What {@link serveAgents} gives each engine unless a test says: the three native agents. */
const AGENTS: readonly CatalogAgent[] = [nativeAgent("claude_code", "Claude Code"), nativeAgent("codex", "Codex"), nativeAgent("opencode", "OpenCode")];

/** Both engines have the native agents, all shown in «Nueva sesión», and start on Claude Code. */
export function serveAgents(m: Mounted): void {
  const settings: AgentSettings = { sessionAgent: "claude_code", planAgent: "claude_code", coAuthorship: true, agents: AGENTS.map(({ id }) => ({ id, newSession: true, plans: true })) };
  for (const engine of ["own", "remote"] as const) {
    m.engines[engine].host.handlers.set(RpcMethods.AgentsList.name, () => resultFields(RpcMethods.AgentsList, { agents: [...AGENTS] }));
    m.engines[engine].host.handlers.set(RpcMethods.AgentsSettings.name, () => resultFields(RpcMethods.AgentsSettings, { settings }));
    serveStartingAgents(m, engine, "claude_code");
  }
}

/** The window over `engines` (two of them unless a test makes its own), with their agents served; `features` besides the sessions'. */
export async function mountWith(engines?: TwoEngines, features: readonly Feature[] = []): Promise<Mounted> {
  const m = await mount({ features: [sessionsFeature, ...features], engines: engines ?? (await twoEngines()) });
  serveAgents(m);
  return m;
}

// The form is the shell's Dialog, drawn in the overlay layer at the end of the document.
export const dialog = (_m: Mounted): HTMLElement => one(document.body, ".koe-new-session");
export const hasDialog = (_m: Mounted): boolean => document.body.querySelector(".koe-new-session") !== null;
export const field = (m: Mounted, name: string): HTMLInputElement & HTMLSelectElement => one(dialog(m), `[data-field="${name}"]`) as HTMLInputElement & HTMLSelectElement;
export const hasField = (m: Mounted, name: string): boolean => dialog(m).querySelector(`[data-field="${name}"]`) !== null;
export const options = (m: Mounted, name: string): string[] => optionsOf(field(m, name)).map(([value]) => value);
export const createButton = (m: Mounted): HTMLButtonElement => one(dialog(m), ".koe-ui-dialog-primary") as HTMLButtonElement;

/** The top-level «+» opens its menu; `item` is «Nueva sesión» or «Nuevo proyecto». */
export async function openMenu(m: Mounted): Promise<void> {
  fireEvent.click(one(m.container, '.koe-sidebar-header [data-action="new-menu"]'));
  await m.settle();
}

export async function chooseItem(m: Mounted, action: "new-session" | "new-project"): Promise<void> {
  fireEvent.click(one(document.body, `[role="menu"] [data-action="${action}"]`));
  await m.settle();
}

export async function openForm(m: Mounted): Promise<void> {
  await openMenu(m);
  await chooseItem(m, "new-session");
}

export const projectDialog = (): HTMLElement => one(document.body, ".koe-new-project");
export const hasProjectDialog = (): boolean => document.body.querySelector(".koe-new-project") !== null;
export const projectField = (name: string): HTMLInputElement => one(projectDialog(), `[data-field="${name}"]`) as HTMLInputElement;
export const projectCreateButton = (): HTMLButtonElement => one(projectDialog(), ".koe-ui-dialog-primary") as HTMLButtonElement;

export async function openProjectForm(m: Mounted): Promise<void> {
  await openMenu(m);
  await chooseItem(m, "new-project");
}

export function updateCalls(m: Mounted, engine: "own" | "remote" = "own") {
  return m.engines[engine].host.callsOf(RpcMethods.ProjectUpdate).map((call) => call.paramsOf(RpcMethods.ProjectUpdate));
}

/**
 * The double answers `project.create` as the engine: project «nuevo» on `root` with the main session it makes with it,
 * the one `main_session` asks for (named after the project when it names none), started when it asks.
 */
export function serveProjects(m: Mounted, engine: "own" | "remote" = "own", root = "/home/ana/nuevo"): void {
  const host = m.engines[engine].host;
  const project = { ...KoeWireFixtures.project(NEW_PROJECT, { name: "nuevo" }), rootDirectory: root, mainSessionId: NEW_MAIN };
  host.handlers.set(RpcMethods.ProjectCreate.name, (params) => {
    const asked = readParams(RpcMethods.ProjectCreate, params).mainSession ?? {};
    const main = { ...KoeWire.session({ id: NEW_MAIN, projectId: NEW_PROJECT, name: asked.name ?? "nuevo" }), status: asked.start === true ? ("starting" as const) : ("stopped" as const) };
    return resultFields(RpcMethods.ProjectCreate, { project, session: main });
  });
}

/**
 * `engine` says the agent a new session starts on: `agent`, and in each project its own, unless it is one of
 * `passedOver`, which cannot run. No `agent`: none can.
 */
export function serveStartingAgents(m: Mounted, engine: "own" | "remote", agent: string | undefined, passedOver: readonly string[] = []): void {
  m.engines[engine].host.handlers.set(RpcMethods.AgentsStarting.name, () =>
    resultFields(RpcMethods.AgentsStarting, {
      ...(agent === undefined ? {} : { agent }),
      projects: [...m.engines[engine].store.state.value.projects.values()].map((project) => {
        const starts = project.agent === undefined || passedOver.includes(project.agent) ? agent : project.agent;
        return { projectId: project.id, ...(starts === undefined ? {} : { agent: starts }) };
      }),
    }),
  );
}

export function startCalls(m: Mounted, engine: "own" | "remote" = "own") {
  return m.engines[engine].host.callsOf(RpcMethods.SessionStart).map((call) => call.paramsOf(RpcMethods.SessionStart));
}

export async function set(m: Mounted, name: string, value: string): Promise<void> {
  const control = field(m, name);
  // The shell's Select is a Base UI combobox button: the user picks in its list.
  if (control.getAttribute("role") === "combobox") pickOption(control, value);
  else fireEvent.change(control, { target: { value } });
  await m.settle();
}

export async function create(m: Mounted): Promise<void> {
  fireEvent.click(createButton(m));
  await m.settle();
}

export function createCalls(m: Mounted, engine: "own" | "remote" = "own") {
  return m.engines[engine].host.callsOf(RpcMethods.SessionCreate).map((call) => withoutId(call.paramsOf(RpcMethods.SessionCreate)));
}

/** What a creation asks for, without the id the form gives it. */
function withoutId<T extends { readonly id?: string }>(params: T): Omit<T, "id"> {
  const { id, ...rest } = params;
  expect(id).toMatch(/^[0-9a-f-]{36}$/);
  return rest;
}

export function projectCalls(m: Mounted, engine: "own" | "remote" = "own") {
  return m.engines[engine].host.callsOf(RpcMethods.ProjectCreate).map((call) => withoutId(call.paramsOf(RpcMethods.ProjectCreate)));
}


/** `engine` lists the folders of `tree` (path → names of those inside; `[name, project]` for a project's root), from `home`. */
export function serveFolders(m: Mounted, engine: "own" | "remote", home: string, tree: Readonly<Record<string, readonly (string | readonly [string, string])[]>>): void {
  m.engines[engine].host.handlers.set(RpcMethods.FoldersList.name, (params) => {
    const path = readParams(RpcMethods.FoldersList, params).path ?? home;
    const inside = tree[path];
    if (inside === undefined) throw new FakeRpcError("not_found", "no such folder", { detail: textOf("folder_not_found", { path }, `The folder ${path} does not exist`) });
    const parent = path === "/" ? undefined : path.slice(0, Math.max(path.lastIndexOf("/"), 1));
    return resultFields(RpcMethods.FoldersList, {
      path,
      ...(parent === undefined ? {} : { parent }),
      folders: inside.map((entry) => (typeof entry === "string" ? { name: entry } : { name: entry[0], projectId: entry[1] })),
    });
  });
}

export const folderDialog = (): HTMLElement => one(document.body, ".koe-folder-browser");
export const hasFolderDialog = (): boolean => document.body.querySelector(".koe-folder-browser") !== null;
/** The paths `engine` was asked to list. */
export const listedFolders = (m: Mounted, engine: "own" | "remote" = "remote") => m.engines[engine].host.callsOf(RpcMethods.FoldersList).map((call) => call.paramsOf(RpcMethods.FoldersList).path);

/** Opens the folder browser of the form on screen, enters `names` one after another and uses the last one. */
export async function browseTo(m: Mounted, form: HTMLElement, ...names: string[]): Promise<void> {
  fireEvent.click(one(form, '[data-action="pick-folder"]'));
  await m.settle();
  for (const name of names) {
    fireEvent.click(one(folderDialog(), `[data-folder="${name}"]`));
    await m.settle();
  }
  fireEvent.click(one(folderDialog(), ".koe-ui-dialog-primary"));
  await m.settle();
}
