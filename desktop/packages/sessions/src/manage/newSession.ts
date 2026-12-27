/*
 * «Nueva sesión» and «Nuevo proyecto»: which engines can create, the agents each
 * one runs, the names of the permission modes, both forms' drafts and what they send. «Nueva sesión» creates a
 * session in an existing project (`session.create`, the folder the project's root or a subfolder of it), or, in the
 * project «Nuevo proyecto…» drafted for it, that project with this session as its main one (`project.create` with
 * `main_session`); «Nuevo proyecto» creates the project, whose main session the engine makes with it, as the Mac's
 * `MacProjectActions.createProject`. Nothing here paints; `NewSessionDialog.tsx` and `NewProjectDialog.tsx` do.
 */
import { type EngineId, type ReadonlyState, StateValue } from "@koe/koewire-client";
import type { SystemColor, TextKey } from "@koe/shell";
import { ActionResult, CreationId, type CanCall, type ClientDispatcher, type ClientState, type ClientStore, type EngineState, type EngineView, type SessionCreateOptions, type SessionRef } from "@koe/state";
import { DEFAULT_PROJECT_SYMBOL, SYSTEM_COLORS } from "@koe/shell";
import type { HeldListKind } from "@koe/state";
import type { IconSource } from "@koe/shell";
import { agentLogo } from "../agentLogos";
import { type AgentSelection, NO_AGENT_CHOICE, type SentAgent, inAnotherProject } from "./agentForm";
import { folderName, isAbsolutePath, parseFolder, relativeTo } from "./folderPath";
import {
  type AgentProvider,
  type AgentsListParams,
  type AgentsListResult,
  type CatalogAgent,
  type PlanModelOption,
  type Project,
  type ProjectCreateParams,
  type ProjectMainSession,
  RpcMethods,
  type Session,
  type Text,
} from "@koecode/koewire";

// ------------------------------------------------------------------------------------ engines and agents

/** The engines a session can be created on now: connected, and allowed to call `session.create`. In the registry's order. */
export function creatableEngines(state: ClientState, canCall: CanCall): EngineView[] {
  return state.engines.filter((engine) => engine.isConnected && canCall(engine.engineId, RpcMethods.SessionCreate.name));
}

/** The engines a project can be created on now: those that can also call `project.create`. */
export function projectEngines(state: ClientState, canCall: CanCall): EngineView[] {
  return creatableEngines(state, canCall).filter((engine) => canCall(engine.engineId, RpcMethods.ProjectCreate.name));
}

/**
 * The engines «Nueva sesión» offers in its engine picker: those that can create a session now, and those without
 * connection (the form then explains why, and comes back to its fields when the engine connects). Never a connected one
 * that refuses `session.create`. In the registry's order.
 */
export function sessionFormEngines(state: ClientState, canCall: CanCall): EngineView[] {
  return state.engines.filter((engine) => !engine.isConnected || canCall(engine.engineId, RpcMethods.SessionCreate.name));
}

/** The engines «Nuevo proyecto» offers: as {@link sessionFormEngines}, the connected ones also able to call `project.create`. */
export function projectFormEngines(state: ClientState, canCall: CanCall): EngineView[] {
  return sessionFormEngines(state, canCall).filter((engine) => !engine.isConnected || canCall(engine.engineId, RpcMethods.ProjectCreate.name));
}

/**
 * The engine a form starts on, among `engines` (those it offers): the `requested` one when there is one (the open
 * project's, a duplicated session's, the one «Nueva sesión» handed to «Nuevo proyecto»), and none when that one is
 * not offered: the form never moves to another engine in silence. Otherwise the first of `preferred` that is offered
 * (the selected session's), else the first that can create, else the first without connection.
 */
export function startingEngine(
  engines: readonly EngineView[],
  requested: EngineId | undefined,
  preferred: readonly (EngineId | null | undefined)[] = [],
): EngineView | undefined {
  if (requested !== undefined) return engines.find((engine) => engine.engineId === requested);
  for (const engineId of preferred) {
    const engine = engineId == null ? undefined : engines.find((e) => e.engineId === engineId);
    if (engine !== undefined) return engine;
  }
  return engines.find((engine) => engine.isConnected) ?? engines[0];
}

/** The name of each native agent, for a session whose agent the catalogue does not name. */
export const PROVIDER_TEXTS: Readonly<Record<"claude_code" | "codex" | "opencode", TextKey>> = {
  claude_code: "claude_code",
  codex: "provider_codex",
  opencode: "provider_opencode",
};

/** The text key of a native agent's name, or null for one this app does not know (it is never taken as Claude Code). */
export function providerText(provider: AgentProvider): TextKey | null {
  return PROVIDER_TEXTS[provider as keyof typeof PROVIDER_TEXTS] ?? null;
}

/**
 * The one agent → icon mapping of the app, wherever an agent is identified («Nueva sesión», Settings › Agents, a
 * session's agent): by its catalogue id (a native agent's provider is its id), the icon of the monorepo's common
 * source (agentLogos.ts), the generic one for an id the source has none of its own for. By id, not by command: a
 * `user-…` agent that runs an included agent's CLI takes the generic one.
 */
export function agentIcon(id: string): IconSource {
  return agentLogo(id);
}

/** An engine's agent catalogue (`agents.list`), in its order. */
export interface AgentCatalog {
  readonly agents: readonly CatalogAgent[];
}

/** The engine's one catalogue: its key. */
export const AGENT_CATALOG = "engine";

/**
 * An engine's agent catalogue as a held list of its state: `agents.list`, replaced whole by
 * `agents.changed`. Loaded while «Nueva sesión» is on screen.
 */
export const agentCatalogs: HeldListKind<typeof AGENT_CATALOG, AgentsListParams, AgentsListResult, AgentCatalog> = {
  id: "sessions.agentCatalog",
  method: RpcMethods.AgentsList,
  keyOf: () => AGENT_CATALOG,
  params: () => ({}),
  fromResult: (result) => ({ agents: result.agents }),
  reduce(_catalog, frame) {
    const message = frame.message;
    return message.type === "agents.changed" ? { agents: message.agents } : null;
  },
};

/**
 * Whether an agent can start a session now: `available`; `not_installed` (its CLI is not on the engine's machine);
 * `unavailable` (installed, but the engine says why it cannot run it); `signed_out` (it asked to sign in). An agent
 * whose sign-in the engine has not checked yet is available.
 */
export type AgentStatus = "available" | "not_installed" | "unavailable" | "signed_out";

/** One agent of «Nueva sesión»'s picker. */
export interface AgentOption {
  /** The picker's value: the catalogue's id, sent as `session.create.agent`. */
  readonly id: string;
  /** The catalogue's name (never translated). */
  readonly name: string;
  readonly icon: IconSource;
  readonly status: AgentStatus;
  /** The engine's reason when it cannot run it (`CatalogAgent.unavailable`). */
  readonly reason?: Text;
  /** The models it offers, and the one its sessions take when none is chosen, when the engine knows them. */
  readonly models?: readonly PlanModelOption[];
  readonly defaultModel?: string;
}

/** An agent's state from its catalogue entry. */
export function agentStatus(agent: CatalogAgent): AgentStatus {
  if (!agent.installed) return "not_installed";
  if (agent.unavailable !== undefined) return "unavailable";
  return agent.login === "required" ? "signed_out" : "available";
}

/** A catalogue entry as an option of the picker. */
function catalogOption(agent: CatalogAgent): AgentOption {
  return {
    id: agent.id,
    name: agent.name,
    icon: agentIcon(agent.id),
    status: agentStatus(agent),
    ...(agent.unavailable === undefined ? {} : { reason: agent.unavailable }),
    ...(agent.models === undefined ? {} : { models: agent.models }),
    ...(agent.defaultModel === undefined ? {} : { defaultModel: agent.defaultModel }),
  };
}

/** The agents «Nueva sesión» offers on an engine: its catalogue's, in its order. */
export function agentOptions(catalog: AgentCatalog): AgentOption[] {
  return catalog.agents.map(catalogOption);
}

/** The text key of why an agent cannot start a session, or null when it can. */
export function agentStatusKey(status: AgentStatus): TextKey | null {
  switch (status) {
    case "not_installed":
      return "agent_state_not_installed";
    case "unavailable":
      return "agent_state_unavailable";
    case "signed_out":
      return "agent_state_signed_out";
    default:
      return null;
  }
}

// ------------------------------------------------------------------------------------------- folders

/** The project of `state` whose root is `path`, if there is one: «Nuevo proyecto» does not make a second one. */
export function projectOfFolder(state: EngineState, path: string): Project | undefined {
  for (const project of state.projects.values()) {
    if (project.rootDirectory !== undefined && relativeTo(project.rootDirectory, path) === "") return project;
  }
  return undefined;
}

/**
 * The project of `state` that `path` belongs to: the one whose root holds it, the innermost when roots nest, with
 * the folder relative to that root; undefined when it is in none (a session there needs a project first).
 */
export function folderProject(state: EngineState, path: string): { readonly projectId: string; readonly subfolder: string } | undefined {
  let found: { projectId: string; subfolder: string; depth: number } | undefined;
  for (const project of state.projects.values()) {
    const root = project.rootDirectory;
    if (root === undefined || root.trim() === "") continue;
    const subfolder = relativeTo(root, path);
    const depth = parseFolder(root).names.length;
    if (subfolder !== null && (found === undefined || depth > found.depth)) found = { projectId: project.id, subfolder, depth };
  }
  return found === undefined ? undefined : { projectId: found.projectId, subfolder: found.subfolder };
}

// ----------------------------------------------------------------------------------------- «Nueva sesión»

/**
 * What «Nueva sesión» holds. `projectId` null: no folder chosen yet, or one in no project of the engine (the engine
 * keeps sessions per project), and nothing can be created until «Nuevo proyecto…» drafts one with it (`newProject`).
 */
export interface NewSessionDraft {
  readonly engineId: EngineId;
  readonly projectId: string | null;
  /**
   * The folder: relative to the project's root ("" is the root itself), or absolute inside it; without a project, the
   * absolute folder chosen ("" none).
   */
  readonly subfolder: string;
  /** The agent and the model the person chose, if any. */
  readonly selection: AgentSelection;
  readonly name: string;
  /**
   * The project «Nuevo proyecto…» drafted for this session, not on the engine yet: the folder (absolute) is its root
   * or one in it, and «Crear» makes the project with this session as its main one ({@link createSession}).
   */
  readonly newProject?: NewProjectDraft;
}

/**
 * `draft` with `changes`: a drafted project ({@link NewSessionDraft.newProject}) stays only while the folder is in it
 * on its engine; the name, unless `nameTyped`, follows the folder, or is the drafted project's. Another engine starts
 * over the agent and the model; another project shows its own unless the agent was chosen ({@link inAnotherProject}).
 */
export function changedDraft(draft: NewSessionDraft, changes: Partial<NewSessionDraft>, nameTyped: boolean, projects: ReadonlyMap<string, Project> | undefined): NewSessionDraft {
  const { newProject, ...next } = { ...draft, ...changes };
  const keeps = newProject !== undefined && next.projectId === null && next.engineId === newProject.engineId && relativeTo(newProject.folder, next.subfolder) !== null;
  const sameProject = next.projectId === draft.projectId && keeps === (newProject !== undefined);
  const selection = changes.selection ?? (next.engineId !== draft.engineId ? NO_AGENT_CHOICE : sameProject ? draft.selection : inAnotherProject(draft.selection));
  const changed: NewSessionDraft = { ...next, selection, ...(keeps ? { newProject } : {}) };
  if (nameTyped || changes.name !== undefined) return changed;
  if (keeps) return { ...changed, name: newProject.name };
  const project = changed.projectId === null ? undefined : projects?.get(changed.projectId);
  return { ...changed, name: defaultSessionName(project, changed.subfolder) };
}

/** The name a new session takes from its folder, as the Mac's (`NewSessionView`): the folder's last part. */
export function defaultSessionName(project: Project | undefined, subfolder: string): string {
  if (subfolder.trim() !== "") return folderName(subfolder);
  if (project === undefined) return "";
  return project.rootDirectory === undefined || project.rootDirectory.trim() === "" ? project.name : folderName(project.rootDirectory);
}

/**
 * The `session.create` fields of `draft`, besides its project: what was not chosen is left to the engine. `sent` is the
 * agent and the model the person chose (`SessionAgentForm.sent`); without them the engine starts the project's, or its
 * default agent of sessions. No permission mode: a new session takes its agent's (Settings › Agents), as on the Mac,
 * and changes it inside.
 */
export function sessionCreateOptions(draft: NewSessionDraft, sent: SentAgent = {}): SessionCreateOptions {
  const name = draft.name.trim();
  const cwd = draft.subfolder.trim();
  return {
    ...(name === "" ? {} : { name }),
    kind: "agent",
    ...sentFields(sent),
    ...(cwd === "" ? {} : { cwd }),
  };
}

/** `sent` as `session.create` takes it: the agent's id, with its model. */
function sentFields({ agent, model }: SentAgent): Pick<SessionCreateOptions, "agent" | "model"> {
  if (agent === undefined) return {};
  return { agent: agent.id, ...(model === undefined ? {} : { model }) };
}

/**
 * `draft`'s session as the main one of the project it drafted (`project.create`'s `main_session`): its name, its agent
 * and model as `session.create` would take them ({@link sessionCreateOptions}), its folder when it is not the root, and
 * started at once, as «Crear» starts any new session.
 */
export function mainSessionOf(draft: NewSessionDraft, sent: SentAgent = {}): ProjectMainSession {
  const { name } = sessionCreateOptions(draft);
  const cwd = draft.newProject === undefined ? null : relativeTo(draft.newProject.folder, draft.subfolder);
  return {
    ...(name === undefined ? {} : { name }),
    ...sentFields(sent),
    ...(cwd === null || cwd === "" ? {} : { cwd }),
    start: true,
  };
}

/**
 * Why «Crear» cannot be pressed, or null when it can: no folder in a
 * project nor in the project drafted for it; or an agent that is missing or cannot run.
 */
export function createBlocker(draft: NewSessionDraft, { agent }: { readonly agent: AgentOption | undefined }): TextKey | null {
  if (!canCreate(draft)) return "new_session_no_project";
  if (agent === undefined) return "agent_none_available";
  return agentStatusKey(agent.status);
}

/** Whether `draft` has a project, or one drafted for it; the form also asks {@link createBlocker} about its agent. */
export function canCreate(draft: NewSessionDraft): boolean {
  return draft.projectId !== null || draft.newProject !== undefined;
}

/**
 * How a creation ended: the new session, or the step that failed with its result. In a drafted project, what was
 * already done (`progress`), so trying again does not repeat it.
 */
export type CreationResult =
  | { readonly kind: "done"; readonly ref: SessionRef }
  | { readonly kind: "failed"; readonly step: "project" | "image" | "session"; readonly result: ActionResult<unknown>; readonly progress?: ProjectProgress };

/**
 * Creates the session of `draft`: in its project (`session.create`), or, in the project «Nuevo proyecto…» drafted for
 * it, that project with this session as its main one, in one `project.create` ({@link createProject} with
 * {@link mainSessionOf}): the engine makes no other session, and nothing is made when it refuses; before it, the
 * folder's trust (`trust`, {@link settleFolderTrust}), as «Nuevo proyecto» asks it. `progress` skips what an earlier
 * try already did, and `ids`, the form's, keeps one whose answer was lost from being made twice. The state is only
 * what the engine answered: nothing is shown as created before it is.
 */
export async function createSession(
  dispatcher: ClientDispatcher,
  draft: NewSessionDraft,
  trust: FolderTrust,
  sent: SentAgent = {},
  progress: ProjectProgress = {},
  ids: CreationId = new CreationId(),
): Promise<CreationResult> {
  if (draft.newProject !== undefined) {
    const creation = await createProject(dispatcher, draft.newProject, trust, progress, mainSessionOf(draft, sent), ids);
    return creation.kind === "done" ? { kind: "done", ref: creation.ref } : creation;
  }
  if (draft.projectId === null) return { kind: "failed", step: "session", result: ActionResult.notConnected };
  const options = sessionCreateOptions(draft, sent);
  const id = ids.for([draft.engineId, draft.projectId, options]);
  const result = await dispatcher.create(draft.engineId, draft.projectId, { id, ...options });
  if (result.kind !== "done") return { kind: "failed", step: "session", result };
  return { kind: "done", ref: result.value };
}

/** The text key of a folder the engine did not take without saying why (`invalid_params` of `project.create`). */
export function folderRefusalKey(creation: CreationResult | ProjectCreation): TextKey | null {
  if (creation.kind !== "failed" || creation.step !== "project" || creation.result.kind !== "failed") return null;
  const error = creation.result.error;
  return error.kind === "remote" && error.code === "invalid_params" && error.error?.detail === undefined ? "new_session_invalid_folder" : null;
}

/**
 * What «Nueva sesión» opens with. `inProject`: opened inside a project or to duplicate a session, so the project is
 * fixed and the form has no project picker (the Mac's `NewSessionView(projectId:)`). `subfolder` and `name` come
 * with «Duplicar».
 */
export interface NewSessionPreset {
  readonly engineId?: EngineId;
  readonly projectId?: string;
  readonly inProject?: boolean;
  readonly subfolder?: string;
  readonly name?: string;
  /** The duplicated session's agent: the form starts on it while it can run. */
  readonly agent?: string;
  /** What the form held when it went to «Nuevo proyecto» and came back: it goes on as it was. */
  readonly resume?: SessionResume;
  /** The project «Nuevo proyecto…» drafted for this form's session: «Crear» makes both ({@link createSession}). */
  readonly newProject?: NewProjectDraft;
}

/** What «Nueva sesión» keeps while «Nuevo proyecto» is open for it. */
export interface SessionResume {
  readonly selection: AgentSelection;
  /** The folder chosen (absolute), in no project yet: back here it finds the project made with it, if any. */
  readonly folder?: string;
  /** The name the person typed; absent: it follows the folder. */
  readonly name?: string;
}

/** `draft` as {@link SessionResume}: `nameTyped` keeps the name. */
export function resumeOf(draft: NewSessionDraft, nameTyped: boolean): SessionResume {
  const folder = draft.projectId === null ? draft.subfolder.trim() : "";
  return {
    selection: draft.selection,
    ...(folder === "" ? {} : { folder }),
    ...(nameTyped ? { name: draft.name } : {}),
  };
}

/**
 * «Nueva sesión» again with `project`, the one «Nuevo proyecto» drafted for it: the agent and the model chosen there
 * show, the project's now, and without any, those chosen by hand in «Nueva sesión». On another engine it starts over.
 */
export function sessionInNewProject(form: NewSessionPreset, project: NewProjectDraft): NewSessionPreset {
  const { resume } = form;
  if (resume === undefined) return { ...form, engineId: project.engineId, newProject: project };
  const selection = project.agent !== undefined || form.engineId !== project.engineId ? NO_AGENT_CHOICE : inAnotherProject(resume.selection);
  return { ...form, engineId: project.engineId, newProject: project, resume: { ...resume, selection } };
}

/** A form that is open with a preset, or closed (one per app). */
export class FormState<Preset> {
  private readonly open = new StateValue<Preset | null>(null);

  get state(): ReadonlyState<Preset | null> {
    return this.open;
  }

  show(preset: Preset): void {
    this.open.set(preset);
  }

  hide(): void {
    if (this.open.value !== null) this.open.set(null);
  }
}

/** Whether «Nueva sesión» is open, and with what. */
export class NewSessionForm extends FormState<NewSessionPreset> {
  override show(preset: NewSessionPreset = {}): void {
    super.show(preset);
  }
}

/** Whether «Nuevo proyecto» is open, and on which engine. */
export class NewProjectForm extends FormState<NewProjectPreset> {
  override show(preset: NewProjectPreset = {}): void {
    super.show(preset);
  }
}

const sessionForms = new WeakMap<ClientStore, NewSessionForm>();
const projectForms = new WeakMap<ClientStore, NewProjectForm>();

/** «Nueva sesión» of the app whose state is `client`. */
export function newSessionForm(client: ClientStore): NewSessionForm {
  let form = sessionForms.get(client);
  if (form === undefined) {
    form = new NewSessionForm();
    sessionForms.set(client, form);
  }
  return form;
}

/** «Nuevo proyecto» of the app whose state is `client`. */
export function newProjectForm(client: ClientStore): NewProjectForm {
  let form = projectForms.get(client);
  if (form === undefined) {
    form = new NewProjectForm();
    projectForms.set(client, form);
  }
  return form;
}

/**
 * The draft «Nueva sesión» starts with, among `engines` ({@link sessionFormEngines}): on the engine
 * {@link startingEngine} gives (the preset's, else the selected session's, else the first that can create, else the
 * first without connection; none when the preset's is not offered), and its project (the preset's, the selection's or
 * the engine's first). The folder is the project's root (the Mac's `NewSessionView`), and the name the folder's. Back
 * from «Nuevo proyecto», the project it drafted, at its root and named after it; or, when it was cancelled, the folder
 * chosen before, still in no project.
 */
export function initialDraft(
  engines: readonly EngineView[],
  preset: NewSessionPreset,
  selected: SessionRef | null,
  selectedProjectId: string | undefined,
): NewSessionDraft | null {
  const engine = startingEngine(engines, preset.engineId, [selected?.engineId]);
  if (engine === undefined) return null;
  const resume = preset.resume;
  const selection = resume?.selection ?? (preset.agent === undefined ? NO_AGENT_CHOICE : { original: preset.agent });
  const drafted = preset.newProject;
  if (drafted !== undefined && drafted.engineId === engine.engineId) {
    return {
      engineId: engine.engineId,
      projectId: null,
      subfolder: drafted.folder,
      selection,
      name: resume?.name ?? drafted.name,
      newProject: drafted,
    };
  }
  const projects = engine.state.projects;
  const fromSelection = selected?.engineId === engine.engineId ? selectedProjectId : undefined;
  const projectId =
    [preset.projectId, fromSelection].find((id) => id !== undefined && projects.has(id)) ?? projects.keys().next().value ?? null;
  const chosen = resume?.folder === undefined ? undefined : (folderProject(engine.state, resume.folder) ?? { projectId: null, subfolder: resume.folder });
  const subfolder = chosen?.subfolder ?? (preset.projectId === projectId ? (preset.subfolder ?? "") : "");
  const project = chosen === undefined ? projectId : chosen.projectId;
  return {
    engineId: engine.engineId,
    projectId: project,
    subfolder,
    selection,
    name: resume?.name ?? preset.name ?? defaultSessionName(project === null ? undefined : projects.get(project), subfolder),
  };
}

/**
 * «Duplicar» (the Mac's `NewSessionView(duplicateFrom:)`): the same project and folder, the session's `agent`, and
 * «<name> (copia)» (`copyName`, already in the app's language).
 */
export function duplicatePreset(engineId: EngineId, session: Session, project: Project | undefined, copyName: string, agent: string | null): NewSessionPreset {
  const root = project?.rootDirectory;
  const inside = root === undefined || session.fullPath === "" ? null : relativeTo(root, session.fullPath);
  const subfolder = inside ?? (session.path.startsWith("~") || isAbsolutePath(session.path) ? "" : session.path);
  return {
    engineId,
    inProject: true,
    name: copyName,
    ...(agent === null ? {} : { agent }),
    ...(session.projectId === undefined ? {} : { projectId: session.projectId }),
    ...(subfolder === "" || subfolder === "." ? {} : { subfolder }),
  };
}

// ---------------------------------------------------------------------------------------- «Nuevo proyecto»

/**
 * What «Nuevo proyecto» opens with: an engine, or nothing. `forSession`: opened from «Nueva sesión» (an engine with
 * no project yet, or the person wanted a new one there); it makes nothing and goes back to that form with the project
 * drafted, which «Crear» there makes with the session it was opened for as its main one.
 */
export interface NewProjectPreset {
  readonly engineId?: EngineId;
  /** The root folder it starts with: the folder «Nueva sesión» chose, which is in no project yet. */
  readonly folder?: string;
  readonly forSession?: NewSessionPreset;
}

/** What «Nuevo proyecto» holds. */
export interface NewProjectDraft {
  readonly engineId: EngineId;
  /** The root folder: absolute on the engine's machine. */
  readonly folder: string;
  readonly name: string;
  /** The one chosen, or the one the engine would give; absent, the engine gives its own. */
  readonly color?: string;
  readonly icon: string;
  /** The project's own agent and its model, when they were chosen: what its sessions start on. */
  readonly agent?: string;
  readonly model?: string;
  /** The picture chosen for it (PNG, JPEG or GIF): sent with `project.set_image` once the project exists. */
  readonly image?: Uint8Array;
}

/** The name of each of a project's colours ({@link SYSTEM_COLORS}), in the project's menu and in «Nuevo proyecto». */
export const PROJECT_COLOR_TEXT: Readonly<Record<SystemColor, TextKey>> = {
  blue: "engine_color_blue",
  purple: "engine_color_purple",
  pink: "engine_color_pink",
  red: "project_color_red",
  orange: "engine_color_orange",
  yellow: "project_color_yellow",
  green: "project_color_green",
  teal: "engine_color_teal",
  gray: "project_color_gray",
};

/**
 * The draft «Nuevo proyecto» starts with, among `engines` ({@link projectFormEngines}), on the engine
 * {@link startingEngine} gives (the preset's, and none when it is not offered; else the first that can create, else
 * the first without connection): the preset's folder (named after it) or none, the default icon. Its colour is not here: the engine says it (`project.list`'s `next_color`).
 */
export function initialProjectDraft(engines: readonly EngineView[], preset: NewProjectPreset): NewProjectDraft | null {
  const engine = startingEngine(engines, preset.engineId);
  if (engine === undefined) return null;
  const folder = preset.folder ?? "";
  return { engineId: engine.engineId, folder, name: folder === "" ? "" : folderName(folder), icon: DEFAULT_PROJECT_SYMBOL };
}

/**
 * The project whose root `draft`'s folder already is, if any («Nuevo proyecto» does not make a second one);
 * `created`, the project an earlier try of this form made, does not count.
 */
export function takenBy(draft: NewProjectDraft, state: EngineState, created?: string): Project | undefined {
  const folder = draft.folder.trim();
  if (folder === "") return undefined;
  const project = projectOfFolder(state, folder);
  return project === undefined || project.id === created ? undefined : project;
}

/** Whether «Crear» can be pressed: an absolute folder that is no other project's root, and a name. */
export function canCreateProject(draft: NewProjectDraft, state: EngineState, created?: string): boolean {
  const folder = draft.folder.trim();
  return folder !== "" && isAbsolutePath(folder) && draft.name.trim() !== "" && takenBy(draft, state, created) === undefined;
}

/**
 * Who answers «¿Confías en esta carpeta?» before a project is made ({@link settleFolderTrust}): whether this client
 * may ask the engine about it (`canCall`), and the user's answer on a folder (`ask`: true trusts it), which the form
 * making the project shows (`useFolderTrustQuestion`).
 */
export interface FolderTrust {
  readonly canCall: CanCall;
  readonly ask: (folder: string) => Promise<boolean>;
}

/**
 * Whether «Nuevo proyecto» asks if the user trusts `folder` before making the project: the engine keeps the user's
 * trust in folders (`folder_trust.status`) and has no answer for this one. False when this client cannot ask it (the
 * engine only lets its own computer's apps) or the engine cannot say: then nothing
 * is asked, and an agent that needs it asks the user itself.
 */
export async function asksFolderTrust(dispatcher: ClientDispatcher, canCall: CanCall, engineId: EngineId, folder: string): Promise<boolean> {
  if (!canCall(engineId, RpcMethods.FolderTrustStatus.name)) return false;
  const status = await dispatcher.request(engineId, RpcMethods.FolderTrustStatus, { path: folder.trim() });
  return status.kind === "done" && status.value.decision === "undecided";
}

/**
 * The user's answer on `folder`, kept by the engine (`folder_trust.set`), which tells each agent of the project's
 * sessions before they start. A refusal does not stop the project: its agents ask the user themselves.
 */
export async function answerFolderTrust(dispatcher: ClientDispatcher, engineId: EngineId, folder: string, trusted: boolean): Promise<void> {
  await dispatcher.request(engineId, RpcMethods.FolderTrustSet, { path: folder.trim(), trusted });
}

/**
 * Before a project is made at `folder` (so before its main session starts, whose agent gets the answer at its start):
 * when the engine has no answer for the folder, the user's ({@link FolderTrust.ask}), kept by the engine. Only
 * {@link createProject} calls it, right before its one `project.create`, for «Nuevo proyecto» and for «Nueva sesión»
 * with a drafted project alike.
 */
export async function settleFolderTrust(dispatcher: ClientDispatcher, trust: FolderTrust, engineId: EngineId, folder: string): Promise<void> {
  if (!(await asksFolderTrust(dispatcher, trust.canCall, engineId, folder))) return;
  const trusted = await trust.ask(folder.trim());
  await answerFolderTrust(dispatcher, engineId, folder, trusted);
}

/**
 * What a project creation already got, so trying again after a refusal does not repeat it: the project, with the main
 * session the engine made with it (the two come in one `project.create`, so one is never there without the other), and
 * whether its picture was set (or there was none to set).
 */
export type ProjectProgress =
  | { readonly projectId?: undefined; readonly session?: undefined; readonly image?: boolean }
  | { readonly projectId: string; readonly session: SessionRef; readonly image?: boolean };

/** How a project creation ended: the project and its main session, or the step that failed and what was done. */
export type ProjectCreation =
  | { readonly kind: "done"; readonly projectId: string; readonly ref: SessionRef }
  | { readonly kind: "failed"; readonly step: "project" | "image"; readonly result: ActionResult<unknown>; readonly progress: ProjectProgress };

/**
 * «Nuevo proyecto» (the Mac's `MacProjectActions.createProject`): `project.create` with the root, name, colour,
 * icon, and agent and model when they were chosen, and its main session (`mainSession`: by default the engine's, at the root and named after the project,
 * started so that it opens, as the Mac's «New project» asks, `ProjectMainSession.newProject`), which the engine makes
 * with it, never this app; then its picture (`project.set_image`)
 * when one was chosen. «Nueva sesión» sends its own session as `mainSession` ({@link createSession}). Before the
 * `project.create`, and so before the main session starts, the user's trust in the folder when the engine has no answer
 * for it (`trust`, {@link settleFolderTrust}). A main session whose agent does not start leaves the project made: the
 * session says why. `progress` skips what an earlier try already did, and `ids` keeps one whose answer was lost from
 * being made twice.
 */
export async function createProject(
  dispatcher: ClientDispatcher,
  draft: NewProjectDraft,
  trust: FolderTrust,
  progress: ProjectProgress = {},
  mainSession: ProjectMainSession = { start: true },
  ids: CreationId = new CreationId(),
): Promise<ProjectCreation> {
  let projectId: string;
  let ref: SessionRef;
  if (progress.projectId === undefined) {
    await settleFolderTrust(dispatcher, trust, draft.engineId, draft.folder);
    const params: ProjectCreateParams = {
      name: draft.name.trim(),
      rootDirectory: draft.folder.trim(),
      ...(draft.color === undefined ? {} : { color: draft.color }),
      icon: draft.icon,
      ...(draft.agent === undefined ? {} : { agent: draft.agent }),
      ...(draft.model === undefined ? {} : { model: draft.model }),
      mainSession,
    };
    const created = await dispatcher.createProject(draft.engineId, { id: ids.for([draft.engineId, params]), ...params });
    if (created.kind !== "done") return { kind: "failed", step: "project", result: created, progress };
    projectId = created.value.project.id;
    ref = created.value.mainSession;
  } else {
    projectId = progress.projectId;
    ref = progress.session;
  }
  if (progress.image !== true && draft.image !== undefined) {
    const image = await dispatcher.request(draft.engineId, RpcMethods.ProjectSetImage, { projectId, data: draft.image });
    if (image.kind !== "done") return { kind: "failed", step: "image", result: image, progress: { projectId, session: ref } };
  }
  return { kind: "done", projectId, ref };
}
