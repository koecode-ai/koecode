/*
 * The MCP configuration of the fake engine: `mcp_config.*`, with Claude Code's scopes resolved as
 * the engine resolves them (engine/internal/domain/mcpconfig):
 * - a name can be one of the project's own, a user server, a project server (a
 *   `.mcp.json`, approved or not) and a local server of the project; the project's own wins, then local, then an
 *   approved project server, then the user's, then an unapproved project one;
 * - each server says the keys whose value is empty (`missing_values`) and the agents that skip it
 *   (`agents_skipping`: Codex takes no SSE server);
 * - a server is enabled when it is not disabled for the project and, for a project server, it is approved;
 * - writes answer `not_found`, `invalid_params` and `conflict` as the engine does. KoeWire has no event for MCP:
 *   the client reads `mcp_config.get` again after each write.
 * With `masked` the values of `env` and `headers` go out as `••••` and `extra` does not (the `device` role).
 * {@link FakeMcp.failNext} makes the next write fail (`unavailable`, with the engine's English text); in
 * `mcp_config.save_to_project` it fails the second part, as when `claude mcp remove` fails: the server is the
 * project's own and its local copy stays, marked `local_copy`.
 *
 * `fakeSessionLifecycle` adds `session.close` and `session.start` (the restart of the MCP tab), each publishing
 * `session.upsert`. The tests give both to `new FakeEngine({ domains: [...] })`; nothing here ships.
 */
import { type FakeDomain, type FakeEngineContext, type FakeMethodHandler, FakeRpcError, fakeMethod } from "@koe/testing";
import { type McpApproval, type McpServer, type McpServerDefinition, type McpServerOrigin, type McpTool, type McpToolsStatus, RpcMethods, type Session } from "@koecode/koewire";

/** What the engine sends for a secret to a `device`. */
export const MASK = "••••";

/** A project's MCP configuration in the fake: its folders (the root first) and what its root has. */
export interface FakeMcpProject {
  folders: string[];
  /** The project's own servers. */
  own: Map<string, McpServerDefinition>;
  local: Map<string, McpServerDefinition>;
  /** The `.mcp.json` servers: their definition, file and approval at the root. */
  project: Map<string, { definition: McpServerDefinition; file: string; approval: McpApproval }>;
  disabled: Set<string>;
  /** `<server>__<tool>`, as in `mcp__<server>__<tool>`. */
  denied: Set<string>;
  /** Folders the tests say differ from the root, by server. */
  differing: Map<string, string[]>;
}

/** What `mcp_config.list_tools` answers for a server. */
export interface FakeToolListing {
  readonly status: McpToolsStatus;
  readonly tools?: readonly McpTool[];
  readonly message?: string;
}

export interface FakeMcpSeed {
  user?: Record<string, McpServerDefinition>;
  projects?: Record<
    string,
    {
      folders?: string[];
      own?: Record<string, McpServerDefinition>;
      local?: Record<string, McpServerDefinition>;
      project?: Record<string, { definition: McpServerDefinition; file?: string; approval?: McpApproval }>;
      disabled?: Iterable<string>;
      denied?: Iterable<string>;
      differing?: Iterable<readonly [string, string[]]>;
    }
  >;
  /** By server name. */
  tools?: Record<string, FakeToolListing>;
  masked?: boolean;
}

/** Case-insensitive, then byte-wise, as the engine sorts names. */
function byName(a: string, b: string): number {
  const x = a.toLowerCase();
  const y = b.toLowerCase();
  return x === y ? (a < b ? -1 : a > b ? 1 : 0) : x < y ? -1 : 1;
}

/** The fake engine's MCP configuration; its maps are the tests' to read and change. */
export class FakeMcp implements FakeDomain {
  readonly id = "mcp_config";
  readonly methods: Readonly<Record<string, FakeMethodHandler>>;
  preview: McpServer[] = [];
  pendingSessionIds: string[] = [];
  readonly off = new Set<string>();
  readonly user = new Map<string, McpServerDefinition>();
  readonly projects = new Map<string, FakeMcpProject>();
  readonly tools = new Map<string, FakeToolListing>();
  /** How many times `list_tools` reached each server (a kept result does not count). */
  readonly listings = new Map<string, number>();
  masked: boolean;
  private failure: string | null = null;
  private readonly kept = new Map<string, FakeToolListing>();

  constructor(seed: FakeMcpSeed = {}) {
    this.masked = seed.masked ?? false;
    for (const [name, definition] of Object.entries(seed.user ?? {})) this.user.set(name, definition);
    for (const [projectId, p] of Object.entries(seed.projects ?? {})) {
      const config = this.projectConfig(projectId, p.folders ?? [`/home/ana/${projectId.slice(0, 8)}`]);
      for (const [name, definition] of Object.entries(p.own ?? {})) config.own.set(name, definition);
      for (const [name, definition] of Object.entries(p.local ?? {})) config.local.set(name, definition);
      for (const [name, s] of Object.entries(p.project ?? {})) config.project.set(name, { definition: s.definition, file: s.file ?? `${config.folders[0]}/.mcp.json`, approval: s.approval ?? "approved" });
      for (const name of p.disabled ?? []) config.disabled.add(name);
      for (const rule of p.denied ?? []) config.denied.add(rule);
      for (const [name, folders] of p.differing ?? []) config.differing.set(name, folders);
    }
    for (const [name, listing] of Object.entries(seed.tools ?? {})) this.tools.set(name, listing);

    const M = RpcMethods;
    this.methods = {
      [M.McpConfigGet.name]: fakeMethod(M.McpConfigGet, ({ projectId }, ctx) => {
        const config = this.of(projectId, ctx);
        if (config instanceof FakeRpcError) return config;
        return { folders: config.folders, servers: this.effective(config) };
      }),
      [M.McpConfigParse.name]: fakeMethod(M.McpConfigParse, () => this.preview.length ? { servers: this.preview } :
        new FakeRpcError("invalid_params", "invalid input", {detail:{code:"mcp_paste_invalid",text:"Invalid input"}})),
      [M.McpConfigUserServers.name]: fakeMethod(M.McpConfigUserServers, () => ({
        pendingSessionIds: this.pendingSessionIds,
        servers: [...this.user.keys()].sort(byName).map((name) => this.out({ name, origin: "user", definition: this.user.get(name)!, ...FakeMcp.derivedFields(this.user.get(name)!), enabled: !this.off.has(name), disabled: false, overrides: false })),
      })),
      [M.McpConfigSetUserEnabled.name]: fakeMethod(M.McpConfigSetUserEnabled, ({name, enabled}) => {
        const failure = this.takeFailure();
        if (failure) return failure;
        if (enabled) this.off.delete(name);
        else this.off.add(name);
        return {};
      }),
      [M.McpConfigSetEnabled.name]: fakeMethod(M.McpConfigSetEnabled, ({ projectId, name, enabled }, ctx) =>
        this.write(projectId, ctx, name, (config) => {
          if (enabled) {
            config.disabled.delete(name);
            const shared = config.project.get(name);
            if (shared !== undefined && config.local.get(name) === undefined) shared.approval = "approved";
          } else config.disabled.add(name);
        }),
      ),
      [M.McpConfigCustomize.name]: fakeMethod(M.McpConfigCustomize, ({ projectId, name }, ctx) =>
        this.write(projectId, ctx, name, (config) => {
          const server = this.effective(config).find((s) => s.name === name)!;
          config.local.set(name, this.stored(config, name, server.origin) ?? server.definition);
        }),
      ),
      [M.McpConfigRevert.name]: fakeMethod(M.McpConfigRevert, ({ projectId, name }, ctx) =>
        this.write(projectId, ctx, name, (config) => {
          config.local.delete(name);
        }),
      ),
      [M.McpConfigRemove.name]: fakeMethod(M.McpConfigRemove, ({ projectId, scope, name }, ctx) => {
        if ((scope === "user") !== (projectId === undefined)) return new FakeRpcError("invalid_params", "project_id does not match scope");
        if (scope === "user") {
          const failed = this.takeFailure();
          if (failed !== null) return failed;
          if (!this.user.delete(name)) return new FakeRpcError("not_found", `no user MCP server ${name}`);
          return {};
        }
        return this.write(projectId!, ctx, null, (config) => {
          const removed = scope === "engine" ? config.own.delete(name) : scope === "local" ? config.local.delete(name) : config.project.delete(name);
          if (!removed) return new FakeRpcError("not_found", `no ${scope} MCP server ${name}`);
          return undefined;
        });
      }),
      [M.McpConfigSave.name]: fakeMethod(M.McpConfigSave, ({ projectId, scope, name, originalName, definition }, ctx) => {
        if (name.trim() === "") return new FakeRpcError("invalid_params", "name: empty");
        if ((scope === "user") !== (projectId === undefined)) return new FakeRpcError("invalid_params", "project_id does not match scope");
        const original = originalName ?? name;
        const save = (servers: Map<string, McpServerDefinition>): FakeRpcError | undefined => {
          if (original !== name && servers.has(name)) return new FakeRpcError("conflict", `a ${scope} MCP server ${name} already exists`);
          const before = servers.get(original);
          servers.delete(original);
          servers.set(name, { ...definition, ...(definition.extra === undefined && before?.extra !== undefined ? { extra: before.extra } : {}) });
          return undefined;
        };
        if (scope === "user") return this.takeFailure() ?? save(this.user) ?? {};
        return this.write(projectId!, ctx, null, (config) => {
          if (scope === "engine") return save(config.own);
          if (scope === "local") return save(config.local);
          const shared = new Map([...config.project].map(([n, s]) => [n, s.definition]));
          const refused = save(shared);
          if (refused !== undefined) return refused;
          const file = config.project.get(original)?.file ?? `${config.folders[0]}/.mcp.json`;
          config.project.delete(original);
          config.project.set(name, { definition: shared.get(name)!, file, approval: "approved" });
          return undefined;
        });
      }),
      [M.McpConfigSaveToProject.name]: fakeMethod(M.McpConfigSaveToProject, ({ projectId, name }, ctx) => {
        const config = this.of(projectId, ctx);
        if (config instanceof FakeRpcError) return config;
        if (!this.effective(config).some((s) => s.name === name)) return new FakeRpcError("not_found", `no MCP server ${name}`);
        const local = config.local.get(name);
        if (local === undefined) return new FakeRpcError("invalid_params", `MCP server ${name} has no local copy in the project`);
        if (!config.own.has(name)) config.own.set(name, local);
        const failed = this.takeFailure();
        if (failed !== null) {
          return new FakeRpcError("unavailable", `MCP server ${name} is the project's own now, but its local copy is still in Claude Code's configuration (save it to the project again to remove it): ${failed.message}`);
        }
        config.local.delete(name);
        return {};
      }),
      [M.McpConfigSetToolDenied.name]: fakeMethod(M.McpConfigSetToolDenied, ({ projectId, server, tool, denied }, ctx) =>
        this.write(projectId, ctx, server, (config) => {
          if (denied) config.denied.add(`${server}__${tool}`);
          else config.denied.delete(`${server}__${tool}`);
        }),
      ),
      [M.McpConfigListTools.name]: fakeMethod(M.McpConfigListTools, ({ projectId, name, refresh }, ctx) => {
        let denied = new Set<string>();
        if (projectId !== undefined) {
          const config = this.of(projectId, ctx);
          if (config instanceof FakeRpcError) return config;
          if (!this.effective(config).some((s) => s.name === name)) return new FakeRpcError("not_found", `no MCP server ${name}`);
          denied = config.denied;
        } else if (!this.user.has(name)) return new FakeRpcError("not_found", `no user MCP server ${name}`);
        const key = `${projectId ?? ""}/${name}`;
        let listing = refresh === true ? undefined : this.kept.get(key);
        if (listing === undefined) {
          listing = this.tools.get(name) ?? { status: "listed", tools: [] };
          this.kept.set(key, listing);
          this.listings.set(name, (this.listings.get(name) ?? 0) + 1);
        }
        const tools = listing.tools?.map((tool) => (projectId === undefined ? tool : { ...tool, denied: denied.has(`${name}__${tool.name}`) }));
        return { status: listing.status, ...(tools === undefined ? {} : { tools }), ...(listing.message === undefined ? {} : { message: listing.message }) };
      }),
    };
  }

  /** The configuration of a project, made empty with `folders` when it has none. */
  projectConfig(projectId: string, folders: string[] = [`/home/ana/${projectId.slice(0, 8)}`]): FakeMcpProject {
    let config = this.projects.get(projectId);
    if (config === undefined) {
      config = { folders, own: new Map(), local: new Map(), project: new Map(), disabled: new Set(), denied: new Set(), differing: new Map() };
      this.projects.set(projectId, config);
    }
    return config;
  }

  /** The next write fails `unavailable` with `message` (the engine's English text), as when `claude` fails. */
  failNext(message: string): void {
    this.failure = message;
  }

  /** The servers in effect at the project's root (`mcp_config.get`), sorted by name. */
  effective(config: FakeMcpProject): McpServer[] {
    const names = new Set([...config.own.keys(), ...this.user.keys(), ...config.local.keys(), ...config.project.keys()]);
    return [...names].sort(byName).map((name) => {
      const user = this.user.get(name);
      const shared = config.project.get(name);
      const local = config.local.get(name);
      const own = config.own.get(name);
      let origin: McpServerOrigin;
      let definition: McpServerDefinition;
      if (own !== undefined) [origin, definition] = ["engine", own];
      else if (local !== undefined) [origin, definition] = ["local", local];
      else if (shared !== undefined && shared.approval === "approved") [origin, definition] = ["project", shared.definition];
      else if (user !== undefined) [origin, definition] = ["user", user];
      else [origin, definition] = ["project", shared!.definition];
      const disabled = config.disabled.has(name);
      const deniedTools = [...config.denied].filter((rule) => rule.startsWith(`${name}__`)).map((rule) => rule.slice(name.length + 2));
      const differing = config.differing.get(name);
      return this.out({
        name,
        origin,
        definition,
        ...(origin === "user" && this.off.has(name) ? {disabledByUser: true} : {}),
        enabled: !(origin === "user" && this.off.has(name)) && !disabled && (origin !== "project" || shared?.approval === "approved"),
        disabled,
        ...(shared === undefined ? {} : { approval: shared.approval, projectFile: shared.file }),
        overrides: origin === "local" && (user !== undefined || shared !== undefined),
        ...(origin === "engine" && local !== undefined ? { localCopy: true } : {}),
        ...(deniedTools.length === 0 ? {} : { deniedTools }),
        ...(differing === undefined || differing.length === 0 ? {} : { differingFolders: differing }),
        ...FakeMcp.derivedFields(definition),
      });
    });
  }

  /** What the engine adds to a server: the keys without a value, and Codex for an SSE one. */
  private static derivedFields(definition: McpServerDefinition): Pick<McpServer, "missingValues" | "agentsSkipping"> {
    const empty = [...(definition.env ?? new Map()), ...(definition.headers ?? new Map())].filter(([, value]) => value === "").map(([key]) => key);
    const missing = [...new Set(empty)].sort();
    return { ...(missing.length === 0 ? {} : { missingValues: missing }), ...(definition.type === "sse" ? { agentsSkipping: ["codex"] } : {}) };
  }

  /** The definition stored for `name` in `origin`, before any mask. */
  private stored(config: FakeMcpProject, name: string, origin: McpServerOrigin): McpServerDefinition | undefined {
    if (origin === "engine") return config.own.get(name);
    if (origin === "local") return config.local.get(name);
    if (origin === "project") return config.project.get(name)?.definition;
    return this.user.get(name);
  }

  /** `server` as it travels: with {@link masked}, `env` and `headers` values as `••••` and no `extra`. */
  private out(server: McpServer): McpServer {
    if (!this.masked) return server;
    const mask = (map: ReadonlyMap<string, string> | undefined) => (map === undefined ? undefined : new Map([...map.keys()].map((key) => [key, MASK])));
    const { extra: _, env, headers, ...definition } = server.definition;
    const maskedEnv = mask(env);
    const maskedHeaders = mask(headers);
    return { ...server, definition: { ...definition, ...(maskedEnv === undefined ? {} : { env: maskedEnv }), ...(maskedHeaders === undefined ? {} : { headers: maskedHeaders }) } };
  }

  private of(projectId: string, ctx: FakeEngineContext): FakeMcpProject | FakeRpcError {
    if (ctx.state.project(projectId) === undefined) return new FakeRpcError("not_found", `no project ${projectId}`);
    return this.projectConfig(projectId);
  }

  private takeFailure(): FakeRpcError | null {
    const message = this.failure;
    this.failure = null;
    return message === null ? null : new FakeRpcError("unavailable", message);
  }

  /** A write to a project: `not_found` for an unknown project or server (`name`), then the change. */
  private write(projectId: string, ctx: FakeEngineContext, name: string | null, change: (config: FakeMcpProject) => FakeRpcError | undefined | void): object | FakeRpcError {
    const config = this.of(projectId, ctx);
    if (config instanceof FakeRpcError) return config;
    if (name !== null && !this.effective(config).some((s) => s.name === name)) return new FakeRpcError("not_found", `no MCP server ${name}`);
    const failed = this.takeFailure();
    if (failed !== null) return failed;
    return change(config) ?? {};
  }
}

/** The fake engine's MCP configuration. */
export function fakeMcp(seed: FakeMcpSeed = {}): FakeMcp {
  return new FakeMcp(seed);
}

/**
 * `session.close` and `session.start` of the fake engine: the session goes `stopped`, then `running` and
 * `idle`, each change told with `session.upsert`. {@link order} keeps the calls as `close:<id>`, `start:<id>`.
 */
export class FakeSessionLifecycle implements FakeDomain {
  readonly id = "session_lifecycle";
  readonly methods: Readonly<Record<string, FakeMethodHandler>>;
  readonly order: string[] = [];

  constructor() {
    const M = RpcMethods;
    const change = (ctx: FakeEngineContext, sessionId: string, to: (s: Session) => Session) => {
      const session = ctx.state.session(sessionId);
      if (session === undefined) return new FakeRpcError("not_found", `no session ${sessionId}`);
      ctx.engine.upsertSession({ ...to(session), rev: session.rev + 1 });
      return {};
    };
    this.methods = {
      [M.SessionClose.name]: fakeMethod(M.SessionClose, ({ sessionId }, ctx) => {
        this.order.push(`close:${sessionId}`);
        return change(ctx, sessionId, (s) => ({ ...s, status: "stopped", activity: "idle" }));
      }),
      [M.SessionStart.name]: fakeMethod(M.SessionStart, ({ sessionId }, ctx) => {
        this.order.push(`start:${sessionId}`);
        return change(ctx, sessionId, (s) => ({ ...s, status: "running", activity: "idle" }));
      }),
    };
  }
}

export function fakeSessionLifecycle(): FakeSessionLifecycle {
  return new FakeSessionLifecycle();
}
