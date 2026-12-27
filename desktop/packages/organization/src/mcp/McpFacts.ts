/*
 * The pure facts of the MCP editor (the Mac's `ProjectMCPView`,
 * `MCPServerRowViews`, `MCPServerEditorSheet` and `MCPServersService`): what a server's row says, which
 * actions its origin gets, the editor's draft with its checks, and which sessions a restart touches.
 * Nothing here keeps a copy of the configuration or writes a value anywhere.
 */
import { type ActionProblem, isInTurn, isRunning } from "@koe/state";
import type { TextKey, Translate } from "@koe/texts";
import type { AgentProvider, McpServer, McpServerDefinition, McpServerOrigin, McpToolsStatus, McpTransport, Session } from "@koecode/koewire";

/** KoeCode's own server: passed inline to every session, never written anywhere, so not editable. */
export const BUILT_IN_SERVER_NAME = "koecode";

/** What the engine sends for a secret to a `device`. */
export const MASKED_VALUE = "••••";

/** Where a server is written: the project's own (`engine`) and the three scopes of Claude Code. */
export type McpScope = Extract<McpServerOrigin, "engine" | "user" | "project" | "local">;

/** The text key of an origin's badge; an origin this version does not know shows as it came. */
export function originKey(origin: McpServerOrigin): TextKey | null {
  switch (origin) {
    case "user":
      return "mcp_scope_user";
    case "project":
      return "mcp_scope_project";
    case "local":
      return "mcp_scope_local";
    default:
      return null;
  }
}

/** The text key of a transport; an unknown one reads as a command (stdio), as the engine reads a server without type. */
export function transportKey(transport: McpTransport): TextKey {
  switch (transport) {
    case "http":
      return "mcp_type_http";
    case "sse":
      return "mcp_type_sse";
    default:
      return "mcp_type_stdio";
  }
}

/** Whether a server is reached at a URL (http, sse) rather than started as a command. */
export function isUrlTransport(transport: McpTransport): transport is "http" | "sse" {
  return transport === "http" || transport === "sse";
}

/** What the row shows under the name: the command line or the URL, never env or header values. */
export function summaryOf(definition: McpServerDefinition): string {
  if (isUrlTransport(definition.type)) return definition.url ?? "";
  return [definition.command ?? "", ...(definition.args ?? [])].map(word =>
    word && !/[\s'"\\]/.test(word) ? word : '"' + word.replace(/["\\]/g, '\\$&') + '"'
  ).join(" ");
}

/**
 * The server a local copy replaces in this project (the Mac's `userDefinition`, then `projectDefinition`): the
 * global one when there is a global server of its name, else the repository's. `userNames`, the names of
 * `mcp_config.user_servers`, null while unknown: then only a `.mcp.json` of the name makes it the repository's.
 * Null for a server that replaces nothing.
 */
export function replacedScope(server: McpServer, userNames: ReadonlySet<string> | null): "user" | "project" | null {
  if (!server.overrides) return null;
  if (userNames?.has(server.name) === true) return "user";
  if (server.projectFile !== undefined || userNames !== null) return "project";
  return "user";
}

/**
 * A project's servers in the MCP tab's groups, from the narrowest scope to the widest (the Mac's
 * `MCPServerGroups`). The first group holds the project's own servers and, after them, Claude Code's local ones of
 * the project's folders. A server a local copy replaces keeps a dimmed row in its own group, by its name, so each
 * group says everything it holds. An origin this version does not know goes with the global ones.
 */
export interface McpGroups {
  readonly own: readonly McpServer[];
  readonly project: readonly McpServer[];
  readonly user: readonly McpServer[];
  /** Names of the repository's servers a local one replaces in this project. */
  readonly customizedProject: readonly string[];
  /** Names of the global servers a local one replaces in this project. */
  readonly customizedUser: readonly string[];
}

export function mcpGroups(servers: readonly McpServer[], userNames: ReadonlySet<string> | null): McpGroups {
  const engine: McpServer[] = [];
  const local: McpServer[] = [];
  const project: McpServer[] = [];
  const user: McpServer[] = [];
  const customizedProject: string[] = [];
  const customizedUser: string[] = [];
  for (const server of servers) {
    if (server.origin === "engine") engine.push(server);
    else if (server.origin === "local") {
      local.push(server);
      const replaced = replacedScope(server, userNames);
      if (replaced === "user") customizedUser.push(server.name);
      else if (replaced === "project") customizedProject.push(server.name);
    } else if (server.origin === "project") project.push(server);
    else user.push(server);
  }
  return { own: [...engine, ...local], project, user, customizedProject, customizedUser };
}

/**
 * The note under a row (the Mac's `note(for:)`): what a customization replaces, or a project server not
 * approved. `userNames` as in {@link replacedScope}.
 */
export function noteKey(server: McpServer, userNames: ReadonlySet<string> | null = null): TextKey | null {
  const replaced = replacedScope(server, userNames);
  if (replaced !== null) return replaced === "user" ? "mcp_override_note" : "mcp_override_project_note";
  if (server.origin === "project") {
    if (server.approval === "pending") return "mcp_pending_approval";
    if (server.approval === "rejected") return "mcp_rejected";
  }
  return null;
}

/** Whether the note is a warning (a server waiting for approval). */
export function noteIsWarning(server: McpServer): boolean {
  return server.origin === "project" && server.approval === "pending";
}

/** The actions a row offers by its origin (the Mac's `actionsMenu`). «Ver herramientas» is always there. */
export interface McpRowActions {
  /**
   * «Guardar en el proyecto»: a server of Claude Code's configuration ({@link inClaudeCodeConfig}) becomes one of the
   * project's own, or loses the local copy left under it.
   */
  readonly saveToProject: boolean;
  /** «Personalizar en este proyecto»: a local copy of a user or project server (`mcp_config.customize`). */
  readonly customize: boolean;
  /** «Editar»: the project's own, local and project servers, saved in their own scope. */
  readonly edit: McpScope | null;
  /** «Volver al global»: removes the local copy (`mcp_config.revert`). */
  readonly revert: boolean;
  /** «Eliminar»: one of the project's own, or a local or project server that covers nothing (`mcp_config.remove`). */
  readonly remove: McpScope | null;
}

/**
 * Whether a server is in Claude Code's local configuration of a folder, its values in `~/.claude.json`: a local
 * server, or one of the project's own whose copy is still there (`local_copy`, a «Guardar en el proyecto» whose
 * second part failed). The row says so and offers «Guardar en el proyecto».
 */
export function inClaudeCodeConfig(server: McpServer): boolean {
  return server.origin === "local" || (server.origin === "engine" && server.localCopy === true);
}

export function actionsOf(server: McpServer): McpRowActions {
  const own = server.origin === "engine" || server.origin === "local" || server.origin === "project" ? (server.origin as McpScope) : null;
  return {
    saveToProject: inClaudeCodeConfig(server),
    customize: server.origin === "user" || server.origin === "project",
    edit: own,
    revert: server.overrides,
    remove: server.overrides ? null : own,
  };
}

/** The text key of a listing's status; null for `listed`. An unknown status reads as a failure. */
export function toolsStatusKey(status: McpToolsStatus): TextKey | null {
  switch (status) {
    case "listed":
      return null;
    case "needs_auth":
      return "mcp_tools_need_auth";
    case "not_listable":
      return "mcp_tools_unsupported";
    default:
      return "mcp_tools_failed";
  }
}

/** The product names of the native agents, never translated; the ACP agents have a text of their own. */
const AGENT_NAMES: Readonly<Partial<Record<string, string>>> = { claude_code: "Claude Code", codex: "Codex", opencode: "OpenCode" };

/** An agent as the MCP tab names it; one this version does not know, as it came. */
export function agentName(t: Translate, agent: AgentProvider): string {
  return AGENT_NAMES[agent] ?? (agent === "acp" ? t("mcp_agent_acp") : agent);
}

/**
 * The line of a server some agents do not get although it is on (`agents_skipping`; the Mac's `mcpAgentsSkipping`):
 * who, joined in the app's language, and why when it is its transport (Codex takes no SSE server). Null when every
 * agent gets it.
 */
export function agentsSkippingText(t: Translate, language: string, server: McpServer): string | null {
  const agents = server.agentsSkipping ?? [];
  if (agents.length === 0) return null;
  const names = new Intl.ListFormat(language, { type: "conjunction" }).format(agents.map((agent) => agentName(t, agent)));
  return t(server.definition.type === "sse" ? "mcp_agents_skipping_sse" : "mcp_agents_skipping", names);
}

/**
 * Where the project's servers apply (the Mac's `MCPProjectScope` and `mcpProjectScope`): the whole project, its root
 * folder by name with its subfolders, and by name only the session folders outside it. `folders` as the engine sends
 * them, the root first, with either separator (an engine on Windows). Null with the root alone.
 */
export function projectScopeText(t: Translate, language: string, folders: readonly string[]): string | null {
  if (folders.length <= 1) return null;
  const paths = folders.map((folder) => folder.split(/[\\/]/).filter((part) => part !== ""));
  const root = paths[0] ?? [];
  const name = (path: readonly string[]) => path[path.length - 1] ?? "";
  const outside = paths.slice(1).filter((path) => !root.every((part, index) => path[index] === part)).map(name);
  if (outside.length === 0) return t("mcp_project_scope", name(root));
  return t("mcp_project_scope_outside", name(root), new Intl.ListFormat(language, { type: "conjunction" }).format(outside));
}

/** Whether the engine sent the values masked (`device`): nothing of it can be written back. */
export function isMasked(definition: McpServerDefinition): boolean {
  const masked = (map: ReadonlyMap<string, string> | undefined) => map !== undefined && [...map.values()].some((value) => value === MASKED_VALUE);
  return masked(definition.env) || masked(definition.headers);
}

// --- The editor ---------------------------------------------------------------------------------------

/** A key/value row of `env` or `headers`; `id` keeps a row's focus while it is typed. */
export interface McpPair {
  readonly id: number;
  readonly key: string;
  readonly value: string;
}

/** What the editor holds (the Mac's `MCPEditorRequest` and its fields). */
export interface McpDraft {
  readonly scope: McpScope;
  /** The name of the server being changed; null for a new one. */
  readonly originalName: string | null;
  readonly name: string;
  readonly type: "stdio" | "http" | "sse";
  readonly command: string;
  readonly args: readonly { readonly id: number; readonly value: string }[];
  readonly env: readonly McpPair[];
  readonly url: string;
  readonly headers: readonly McpPair[];
}

let nextRowId = 1;

/** A fresh id for a row of the editor. */
export function rowId(): number {
  return nextRowId++;
}

function pairsOf(map: ReadonlyMap<string, string> | undefined): McpPair[] {
  return [...(map ?? new Map<string, string>()).keys()].sort().map((key) => ({ id: rowId(), key, value: map!.get(key) ?? "" }));
}

export const McpDraft = {
  /** A new server of `scope`, a command by default. */
  empty(scope: McpScope): McpDraft {
    return { scope, originalName: null, name: "", type: "stdio", command: "", args: [], env: [], url: "", headers: [] };
  },

  /** The editor on an existing server, saved in `scope` under its name. */
  of(server: Pick<McpServer, "name" | "definition">, scope: McpScope): McpDraft {
    const d = server.definition;
    return {
      scope,
      originalName: server.name,
      name: server.name,
      type: isUrlTransport(d.type) ? d.type : "stdio",
      command: d.command ?? "",
      args: (d.args ?? []).map((value) => ({ id: rowId(), value })),
      env: pairsOf(d.env),
      url: d.url ?? "",
      headers: pairsOf(d.headers),
    };
  },

  trimmedName(draft: McpDraft): string {
    return draft.name.trim();
  },

  /**
   * Why it cannot be saved, as a text key; null when it can. The name ends up in tool names
   * (`mcp__<name>__<tool>`) and in the CLI's arguments.
   */
  problemKey(draft: McpDraft): TextKey | null {
    const name = McpDraft.trimmedName(draft);
    if (name === "") return "mcp_error_name_required";
    if (!/^[\p{L}\p{N}_.-]+$/u.test(name)) return "mcp_error_name_invalid";
    if (draft.type === "stdio" && draft.command.trim() === "") return "mcp_error_command_required";
    if (draft.type !== "stdio" && draft.url.trim() === "") return "mcp_error_url_required";
    return null;
  },

  /** The definition as it is sent: empty rows dropped, edges trimmed; `extra` absent keeps the server's. */
  definition(draft: McpDraft): McpServerDefinition {
    const map = (pairs: readonly McpPair[]) => {
      const kept = pairs.map((pair) => [pair.key.trim(), pair.value] as const).filter(([key]) => key !== "");
      return kept.length === 0 ? undefined : new Map(kept);
    };
    if (draft.type === "stdio") {
      const env = map(draft.env);
      return { type: "stdio", command: draft.command.trim(), args: draft.args.map((arg) => arg.value).filter((value) => draft.scope === "user" || value !== ""), ...(env === undefined ? {} : { env }) };
    }
    const headers = map(draft.headers);
    return { type: draft.type, url: draft.url.trim(), ...(headers === undefined ? {} : { headers }) };
  },

  /**
   * The keys whose value is written literally, not as `${VAR}`: in a project server (`.mcp.json`, which
   * goes into git) the editor warns about them.
   */
  literalSecretKeys(draft: McpDraft): string[] {
    const pairs = draft.type === "stdio" ? draft.env : draft.headers;
    return pairs.filter((pair) => pair.key.trim() !== "" && pair.value !== "" && !pair.value.includes("${")).map((pair) => pair.key.trim());
  },
};

/** The editor as the tab opens it: the draft, and the key whose value gets the focus (a missing one). */
export interface McpEditorRequest {
  readonly draft: McpDraft;
  readonly focusKey: string | null;
}

/**
 * The editor on a server of the project, saved in its own scope, on its first missing value if it lacks one (the
 * Mac's `MCPEditorRequest.editing`); null for a global server, edited in Settings.
 */
export function editorOn(server: McpServer): McpEditorRequest | null {
  const scope = actionsOf(server).edit;
  return scope === null ? null : { draft: McpDraft.of(server, scope), focusKey: server.missingValues?.[0] ?? null };
}

/** The text key of the note under the editor's title: where it is written. */
export function destinationKey(scope: McpScope): TextKey {
  switch (scope) {
    case "engine":
      return "mcp_destination_engine";
    case "local":
      return "mcp_destination_local";
    case "project":
      return "mcp_destination_project";
    default:
      return "mcp_destination_user";
  }
}

/** Whether a new server would take the name of one the scope already has (the engine would overwrite it). */
export function nameTaken(draft: McpDraft, servers: readonly McpServer[]): boolean {
  const name = McpDraft.trimmedName(draft);
  if (draft.originalName === name) return false;
  const server = servers.find((s) => s.name === name);
  if (server === undefined) return false;
  switch (draft.scope) {
    case "engine":
      return server.origin === "engine";
    case "local":
      return server.origin === "local";
    case "project":
      return server.projectFile !== undefined;
    default:
      return server.origin === "user";
  }
}

// --- Restarting sessions -------------------------------------------------------------------------------

/**
 * The project's sessions a change reaches when they start again (the Mac's `runningSessions`): Claude
 * Code agents whose process runs. Shells and other providers do not read Claude Code's configuration.
 * `projectId` null: every project's (a user server reaches them all, the Mac's `runningSessions(of: nil)`).
 */
export function restartable(sessions: Iterable<Session>, projectId: string | null): Session[] {
  return [...sessions]
    .filter((s) => (projectId === null || s.projectId === projectId) && s.kind === "agent" && (s.provider === undefined || s.provider === "claude_code") && isRunning(s))
    .sort((a, b) => a.sortOrder - b.sortOrder);
}

/** A session in the middle of something (the Mac's `busyReason`): a turn, a question, a permission, subagents. */
export function isBusy(session: Session): boolean {
  return isInTurn(session) || session.pendingPermission !== undefined || session.activeSubagentIds.length > 0;
}

/** Which sessions a restart closes and starts again, and which it skips because they are busy. */
export function restartPlan(sessions: readonly Session[]): { readonly restart: Session[]; readonly skip: Session[] } {
  return { restart: sessions.filter((s) => !isBusy(s)), skip: sessions.filter(isBusy) };
}

// --- Errors ---------------------------------------------------------------------------------------------

/** Why a write was not done: the problem, and the engine's English text when it gave one (never logged). */
export interface McpProblem {
  readonly problem: ActionProblem;
  readonly message?: string;
  /** The name a `conflict` is about. */
  readonly name?: string;
}

/** The engine's `unavailable` causes that have a text of their own, by its English text. */
const UNAVAILABLE_CAUSES: readonly (readonly [RegExp, TextKey])[] = [
  [/claude command not found|claude command could not be run/, "mcp_error_engine_cli_not_found"],
  [/cannot be read|is not a JSON object|does not exist/, "mcp_error_engine_config_unreadable"],
  [/rewritten by another process/, "mcp_error_engine_not_persisted"],
];

/**
 * What to tell of a write the engine did not do, localized: a name another server has, the
 * `claude` command missing, `~/.claude.json` unreadable or overwritten, or Claude Code refusing it (with
 * its own words, as the Mac shows them); any other refusal as the rest of the feature tells it.
 */
export function mcpProblemText(t: Translate, generic: (problem: ActionProblem) => string, found: McpProblem): string {
  const { problem } = found;
  if (problem.kind === "failed" && problem.detail) return generic(problem);
  if (problem.kind === "failed" && problem.code === "conflict" && found.name !== undefined) return t("mcp_error_name_taken", found.name);
  if (problem.kind === "failed" && problem.code === "unavailable" && found.message !== undefined && found.message !== "") {
    const cause = UNAVAILABLE_CAUSES.find(([pattern]) => pattern.test(found.message!));
    return cause === undefined ? t("mcp_error_cli_failed", found.message) : t(cause[1]);
  }
  return generic(problem);
}
