/*
 * The MCP servers of a project on its engine (the Mac's `EngineMCPConfigSource` and the restart of
 * `MCPServersService`). KoeWire has no event for MCP: the state is read when the tab opens, when the engine
 * comes back, and again after each write. It lives while the tab is on screen and is never stored;
 * only whether the project's sessions need a restart outlives the tab ({@link mcpRestart}).
 */
import { StateValue } from "@koe/koewire-client";
import { actionProblem, type ActionResult } from "@koe/state";
import { type McpConfigGetResult, type McpConfigListToolsResult, type McpServer, type RpcMethod, RpcMethods, type Session } from "@koecode/koewire";
import { McpDraft, type McpProblem, nameTaken, restartPlan, isBusy } from "./McpFacts";

/** How the model calls the engine: the app's dispatcher (`canCall` first, then the engine). */
export interface McpCalls {
  request<P, R>(engineId: string, method: RpcMethod<P, R>, params: P): Promise<ActionResult<R>>;
}

/** The tools of one server, listed on demand. */
export interface McpToolsView {
  readonly loading: boolean;
  readonly result?: McpConfigListToolsResult;
  readonly problem?: McpProblem;
}

export interface McpView {
  /** The engine's last answer to `mcp_config.get`; null until the first one. */
  readonly config: McpConfigGetResult | null;
  /**
   * The names of the global servers (`mcp_config.user_servers`), read with the configuration to tell what a
   * customization replaces; null while not known.
   */
  readonly userNames: ReadonlySet<string> | null;
  /** Whether the first read ended (well or not). */
  readonly loaded: boolean;
  /** A write in flight: the rows are disabled meanwhile. */
  readonly working: boolean;
  /** Why the last read or write was not done. */
  readonly problem: McpProblem | null;
  /** The servers whose tools are shown, by name. */
  readonly expanded: ReadonlySet<string>;
  readonly tools: ReadonlyMap<string, McpToolsView>;
}

/** Whether the project's sessions need a restart to get the changes, and who was skipped last time. */
export interface McpRestartState {
  readonly pending: boolean;
  readonly restarting: boolean;
  /** Names of the sessions the last restart skipped because they were busy. */
  readonly skipped: readonly string[];
}

const NO_RESTART: McpRestartState = { pending: false, restarting: false, skipped: [] };
const restarts = new WeakMap<object, Map<string, StateValue<McpRestartState>>>();

/** The restart state of a project, per engine, for as long as the app runs; `owner` is the app's client. */
export function mcpRestart(owner: object, engineId: string, projectId: string): StateValue<McpRestartState> {
  let byProject = restarts.get(owner);
  if (byProject === undefined) {
    byProject = new Map();
    restarts.set(owner, byProject);
  }
  const key = `${engineId}/${projectId}`;
  let state = byProject.get(key);
  if (state === undefined) {
    state = new StateValue(NO_RESTART);
    byProject.set(key, state);
  }
  return state;
}

function problemOf(result: ActionResult<unknown>, name?: string): McpProblem | null {
  const problem = actionProblem(result);
  if (problem === null) return null;
  const message = result.kind === "failed" ? result.error.error?.message : undefined;
  return { problem, ...(message === undefined ? {} : { message }), ...(name === undefined ? {} : { name }) };
}

/**
 * `session.close` and `session.start` of each of `sessions` but the busy ones, one after the other; the busy
 * ones are listed as skipped and keep the restart pending, as does a failure, which is answered.
 */
async function restartSessions(calls: McpCalls, engineId: string, sessions: readonly Session[], state: StateValue<McpRestartState>, current?: (id: string) => Session | undefined): Promise<McpProblem | null> {
  const { restart, skip } = restartPlan(sessions);
  state.set({ pending: true, restarting: true, skipped: [] });
  let problem: McpProblem | null = null;
  for (const session of restart) {
    // Another session can start a turn while an earlier one restarts.
    if (current) {
      const now = current(session.id);
      if (!now || now.status !== "running" || isBusy(now)) continue;
    }
    const closed = await calls.request(engineId, RpcMethods.SessionClose, { sessionId: session.id });
    const started = closed.kind === "done" ? await calls.request(engineId, RpcMethods.SessionStart, { sessionId: session.id }) : closed;
    problem ??= problemOf(started);
  }
  state.set({ pending: skip.length > 0 || problem !== null, restarting: false, skipped: skip.map((s) => s.name) });
  return problem;
}

export class ProjectMcpModel {
  readonly view = new StateValue<McpView>({ config: null, userNames: null, loaded: false, working: false, problem: null, expanded: new Set(), tools: new Map() });

  private readonly calls: McpCalls;
  readonly engineId: string;
  readonly projectId: string;
  readonly restart: StateValue<McpRestartState>;

  constructor(calls: McpCalls, engineId: string, projectId: string, restart: StateValue<McpRestartState>) {
    this.calls = calls;
    this.engineId = engineId;
    this.projectId = projectId;
    this.restart = restart;
  }

  private patch(change: Partial<McpView>): void {
    this.view.set({ ...this.view.value, ...change });
  }

  /** The servers of the last answer. */
  get servers(): readonly McpServer[] {
    return this.view.value.config?.servers ?? [];
  }

  /**
   * `mcp_config.get`, with the global servers' names (`mcp_config.user_servers`, read quietly: without them a
   * customization is placed by its `.mcp.json`). A failure keeps what was shown and says why.
   */
  async load(): Promise<McpProblem | null> {
    const [result, users] = await Promise.all([
      this.calls.request(this.engineId, RpcMethods.McpConfigGet, { projectId: this.projectId }),
      this.calls.request(this.engineId, RpcMethods.McpConfigUserServers, {}),
    ]);
    if (users.kind === "done") this.patch({ userNames: new Set(users.value.servers.map((server) => server.name)) });
    if (result.kind === "done") {
      this.patch({ config: result.value, loaded: true });
      return null;
    }
    const problem = problemOf(result);
    this.patch({ loaded: true, problem });
    return problem;
  }

  dismissProblem(): void {
    this.patch({ problem: null });
  }

  /**
   * A change in the engine, then the state read again (there is no event). A refusal is shown and not taken
   * as done; what the engine did before failing is read anyway. Done, the project's sessions need a restart.
   */
  private async write<P>(method: RpcMethod<P, unknown>, params: P, name?: string): Promise<McpProblem | null> {
    this.patch({ working: true, problem: null });
    const result = await this.calls.request(this.engineId, method, params);
    const problem = problemOf(result, name);
    if (problem === null) this.restart.set({ ...this.restart.value, pending: true });
    await this.load();
    this.patch({ working: false, ...(problem === null ? {} : { problem }) });
    return problem;
  }

  setEnabled(server: McpServer, enabled: boolean): Promise<McpProblem | null> {
    return this.write(RpcMethods.McpConfigSetEnabled, { projectId: this.projectId, name: server.name, enabled });
  }

  /**
   * «Guardar en el proyecto», one call: the engine saves the server among the project's own, with its name,
   * definition and switch, and removes its local copies (`mcp_config.save_to_project`). The project's own wins over
   * it already, so the project's sessions get the same server all the while. When the copies cannot be removed the
   * server comes back marked `localCopy`, and the same call removes them.
   */
  saveToProject(server: McpServer): Promise<McpProblem | null> {
    return this.write(RpcMethods.McpConfigSaveToProject, { projectId: this.projectId, name: server.name }, server.name);
  }

  /** A local copy of a user or project server; the editor opens on it next. */
  customize(server: McpServer): Promise<McpProblem | null> {
    return this.write(RpcMethods.McpConfigCustomize, { projectId: this.projectId, name: server.name });
  }

  /** A customization goes back to the global server; one of the project's own, a local or a project server is deleted. */
  revertOrRemove(server: McpServer): Promise<McpProblem | null> {
    if (server.overrides) return this.write(RpcMethods.McpConfigRevert, { projectId: this.projectId, name: server.name });
    const scope = server.origin === "engine" || server.origin === "local" ? server.origin : "project";
    return this.write(RpcMethods.McpConfigRemove, { projectId: this.projectId, scope, name: server.name });
  }

  /**
   * The editor's server, in its scope (`mcp_config.save`). A new one with a name its scope has is refused
   * here, as on the Mac: the engine would overwrite it.
   */
  async save(draft: McpDraft): Promise<McpProblem | null> {
    const name = McpDraft.trimmedName(draft);
    if (nameTaken(draft, this.servers)) return { problem: { kind: "failed", code: "conflict" }, name };
    const original = draft.originalName !== null && draft.originalName !== name ? { originalName: draft.originalName } : {};
    const scope = { ...(draft.scope === "user" ? {} : { projectId: this.projectId }), scope: draft.scope };
    return this.write(RpcMethods.McpConfigSave, { ...scope, name, ...original, definition: McpDraft.definition(draft) }, name);
  }

  setToolDenied(server: McpServer, tool: string, denied: boolean): Promise<McpProblem | null> {
    return this.write(RpcMethods.McpConfigSetToolDenied, { projectId: this.projectId, server: server.name, tool, denied });
  }

  /** «Ver herramientas» / «Ocultar herramientas»: listed the first time they are shown. */
  toggleTools(name: string): void {
    const expanded = new Set(this.view.value.expanded);
    if (expanded.delete(name)) {
      this.patch({ expanded });
      return;
    }
    expanded.add(name);
    this.patch({ expanded });
    if (this.view.value.tools.get(name)?.result === undefined) void this.listTools(name, false);
  }

  /** `mcp_config.list_tools`; «Actualizar» asks with `refresh`. */
  async listTools(name: string, refresh: boolean): Promise<void> {
    if (this.view.value.tools.get(name)?.loading === true) return;
    const set = (entry: McpToolsView) => this.patch({ tools: new Map(this.view.value.tools).set(name, entry) });
    set({ ...this.view.value.tools.get(name), loading: true });
    const result = await this.calls.request(this.engineId, RpcMethods.McpConfigListTools, { projectId: this.projectId, name, ...(refresh ? { refresh: true } : {}) });
    const problem = problemOf(result);
    set(result.kind === "done" ? { loading: false, result: result.value } : { loading: false, ...(problem === null ? {} : { problem }) });
  }

  /**
   * «Reiniciar sesiones»: `session.close` and `session.start` of each running session of the project,
   * one after the other, except the busy ones, which are listed as skipped and keep the restart pending.
   */
  async restartSessions(sessions: readonly Session[]): Promise<void> {
    const problem = await restartSessions(this.calls, this.engineId, sessions, this.restart);
    if (problem !== null) this.patch({ problem });
  }

  /** «Más tarde». */
  dismissRestart(): void {
    this.restart.set(NO_RESTART);
  }
}

/** The key of {@link mcpRestart} for the user's servers, which reach every project of the engine. */
export const USER_SERVERS_RESTART = "user";

export interface UserMcpView {
  readonly pending: readonly string[];
  /** The engine's last answer to `mcp_config.user_servers`; null until the first one. */
  readonly servers: readonly McpServer[] | null;
  readonly loaded: boolean;
  readonly working: boolean;
  readonly problem: McpProblem | null;
}

/**
 * The user's servers of one engine (the Mac's `UserMCPServersSection` over `MCPServersService`):
 * `mcp_config.user_servers`, and `mcp_config.save` / `mcp_config.remove` with `scope: user` and no project.
 * As in the project's tab, every write is followed by the list read again (KoeWire has no MCP event), and a
 * write done leaves the engine's running sessions to restart.
 */
export class UserMcpModel {
  readonly view = new StateValue<UserMcpView>({ pending: [], servers: null, loaded: false, working: false, problem: null });

  private readonly calls: McpCalls;
  readonly engineId: string;
  readonly restart: StateValue<McpRestartState>;

  constructor(calls: McpCalls, engineId: string, restart: StateValue<McpRestartState>) {
    this.calls = calls;
    this.engineId = engineId;
    this.restart = restart;
  }

  private patch(change: Partial<UserMcpView>): void {
    this.view.set({ ...this.view.value, ...change });
  }

  get servers(): readonly McpServer[] {
    return this.view.value.servers ?? [];
  }

  private revision = 0;

  /** `mcp_config.user_servers`. A failure keeps what was shown and says why. */
  async load(): Promise<McpProblem | null> {
    const revision = ++this.revision;
    const result = await this.calls.request(this.engineId, RpcMethods.McpConfigUserServers, {});
    if (revision !== this.revision) return null;
    if (result.kind === "done") {
      this.patch({ servers: result.value.servers, pending: result.value.pendingSessionIds ?? [], loaded: true, problem: null });
      return null;
    }
    const problem = problemOf(result);
    this.patch({ loaded: true, problem });
    return problem;
  }

  dismissProblem(): void {
    this.patch({ problem: null });
  }

  private async write<P>(method: RpcMethod<P, unknown>, params: P, name: string): Promise<McpProblem | null> {
    this.patch({ working: true, problem: null });
    const result = await this.calls.request(this.engineId, method, params);
    const problem = problemOf(result, name);
    await this.load();
    this.patch({ working: false, ...(problem === null ? {} : { problem }) });
    return problem;
  }

  async parse(text: string) {
    const result = await this.calls.request(this.engineId, RpcMethods.McpConfigParse, { text });
    return result.kind === "done" ? { servers: result.value.servers } : { problem: problemOf(result)! };
  }

  toggle(server: McpServer): Promise<McpProblem | null> {
    return this.write(RpcMethods.McpConfigSetUserEnabled, { name: server.name, enabled: !server.enabled }, server.name);
  }

  /** The editor's user server; a new one with the name of another user server is refused here, as on the Mac. */
  async save(draft: McpDraft): Promise<McpProblem | null> {
    const name = McpDraft.trimmedName(draft);
    if (nameTaken({ ...draft, scope: "user" }, this.servers)) return { problem: { kind: "failed", code: "conflict" }, name };
    const original = draft.originalName !== null && draft.originalName !== name ? { originalName: draft.originalName } : {};
    return this.write(RpcMethods.McpConfigSave, { scope: "user" as const, name, ...original, definition: McpDraft.definition(draft) }, name);
  }

  remove(name: string): Promise<McpProblem | null> {
    return this.write(RpcMethods.McpConfigRemove, { scope: "user" as const, name }, name);
  }

  async restartSessions(sessions: readonly Session[], current: (id: string) => Session | undefined): Promise<void> {
    const problem = await restartSessions(this.calls, this.engineId, sessions, this.restart, current);
    await this.load();
    if (problem !== null) this.patch({ problem });
  }
}
