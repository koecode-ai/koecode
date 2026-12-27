/*
 * The pure facts of the MCP editor and the scopes of the fake engine's MCP domain,
 * which follow the engine's (engine/internal/domain/mcpconfig/effective.go).
 */
import { FakeEngine, KoeWireFixtures } from "@koe/testing";
import type { Translate } from "@koe/texts";
import type { McpServer, McpServerDefinition, Session } from "@koecode/koewire";
import { describe, expect, it } from "vitest";
import { McpDraft, actionsOf, agentsSkippingText, destinationKey, editorOn, isMasked, mcpGroups, mcpProblemText, nameTaken, noteKey, projectScopeText, replacedScope, restartPlan, restartable, summaryOf, toolsStatusKey } from "../src/mcp/McpFacts";
import { fakeMcp } from "../src/testing";

const P1 = "11111111-1111-4111-8111-111111111111";
const cmd = (command: string, args: string[] = []): McpServerDefinition => ({ type: "stdio", command, args });
const server = (o: Partial<McpServer> & Pick<McpServer, "name" | "origin">): McpServer => ({ definition: cmd("npx"), enabled: true, disabled: false, overrides: false, ...o });

describe("McpFacts", () => {
  it("each origin gets its actions", () => {
    expect(actionsOf(server({ name: "a", origin: "user" }))).toEqual({ saveToProject: false, customize: true, edit: null, revert: false, remove: null });
    expect(actionsOf(server({ name: "a", origin: "project" }))).toEqual({ saveToProject: false, customize: true, edit: "project", revert: false, remove: "project" });
    expect(actionsOf(server({ name: "a", origin: "local" }))).toEqual({ saveToProject: true, customize: false, edit: "local", revert: false, remove: "local" });
    expect(actionsOf(server({ name: "a", origin: "local", overrides: true }))).toEqual({ saveToProject: true, customize: false, edit: "local", revert: true, remove: null });
  });

  it("the project's own servers are edited and removed in its store, and one with a local copy left can be saved again", () => {
    expect(actionsOf(server({ name: "a", origin: "engine" }))).toEqual({ saveToProject: false, customize: false, edit: "engine", revert: false, remove: "engine" });
    expect(actionsOf(server({ name: "a", origin: "engine", localCopy: true })).saveToProject).toBe(true);
    expect(actionsOf(server({ name: "a", origin: "engine", localCopy: true })).remove).toBe("engine");
    expect(destinationKey("engine")).toBe("mcp_destination_engine");
    expect(nameTaken({ ...McpDraft.empty("engine"), name: "a" }, [server({ name: "a", origin: "engine" })])).toBe(true);
    expect(nameTaken({ ...McpDraft.empty("engine"), name: "a" }, [server({ name: "a", origin: "local" })])).toBe(false);
  });

  it("«Falta un valor» opens the editor in the server's own scope on its first missing value; a global one is edited in Settings", () => {
    const stripe = server({ name: "stripe", origin: "engine", definition: { type: "http", url: "https://mcp.stripe.com", headers: new Map([["Authorization", ""]]) }, missingValues: ["Authorization"] });
    const request = editorOn(stripe)!;
    expect(request.focusKey).toBe("Authorization");
    expect([request.draft.scope, request.draft.originalName, request.draft.type, request.draft.url]).toEqual(["engine", "stripe", "http", "https://mcp.stripe.com"]);
    expect(request.draft.headers.map((h) => [h.key, h.value])).toEqual([["Authorization", ""]]);
    expect(editorOn(server({ name: "a", origin: "local" }))).toMatchObject({ draft: { scope: "local" }, focusKey: null });
    expect(editorOn(server({ name: "a", origin: "user", missingValues: ["K"] }))).toBeNull();
  });

  it("names the agents that skip a server, and why when it is SSE", () => {
    const t: Translate = (key: string, ...args: readonly (string | number)[]) => (args.length === 0 ? key : `${key}(${args.join("|")})`);
    expect(agentsSkippingText(t, "es", server({ name: "a", origin: "user" }))).toBeNull();
    expect(agentsSkippingText(t, "es", server({ name: "a", origin: "user", definition: { type: "sse", url: "https://e/sse" }, agentsSkipping: ["codex"] }))).toBe("mcp_agents_skipping_sse(Codex)");
    expect(agentsSkippingText(t, "es", server({ name: "a.b", origin: "user", agentsSkipping: ["opencode", "codex", "acp"] }))).toBe("mcp_agents_skipping(OpenCode, Codex y mcp_agent_acp)");
    expect(agentsSkippingText(t, "en", server({ name: "a.b", origin: "user", agentsSkipping: ["claude_code", "codex"] }))).toBe("mcp_agents_skipping(Claude Code and Codex)");
  });

  it("says the servers apply to the whole project by its root's name, and names only the folders outside it", () => {
    const t: Translate = (key: string, ...args: readonly (string | number)[]) => (args.length === 0 ? key : `${key}(${args.join("|")})`);
    expect(projectScopeText(t, "es", ["/home/ana/web"])).toBeNull();
    expect(projectScopeText(t, "es", ["/home/ana/web", "/home/ana/web/api", "/home/ana/web/app/"])).toBe("mcp_project_scope(web)");
    // A sibling whose name starts like the root's is outside it.
    expect(projectScopeText(t, "es", ["/home/ana/web", "/home/ana/web/api", "/srv/infra", "/home/ana/website"])).toBe("mcp_project_scope_outside(web|infra y website)");
    // An engine on Windows, with backslashes.
    expect(projectScopeText(t, "en", ["C:\\Users\\ana\\web", "C:\\Users\\ana\\web\\api", "D:\\infra"])).toBe("mcp_project_scope_outside(web|infra)");
  });

  it("the note says customized, pending or rejected", () => {
    expect(noteKey(server({ name: "a", origin: "local", overrides: true }))).toBe("mcp_override_note");
    expect(noteKey(server({ name: "a", origin: "project", approval: "pending" }))).toBe("mcp_pending_approval");
    expect(noteKey(server({ name: "a", origin: "project", approval: "rejected" }))).toBe("mcp_rejected");
    expect(noteKey(server({ name: "a", origin: "user", approval: "pending" }))).toBeNull();
  });

  it("a customization replaces the global server of its name, else the repository's; unknown globals go by the .mcp.json", () => {
    const copy = server({ name: "a", origin: "local", overrides: true, projectFile: "/p/.mcp.json" });
    expect(replacedScope(copy, new Set(["a"]))).toBe("user");
    expect(replacedScope(copy, new Set())).toBe("project");
    expect(replacedScope(copy, null)).toBe("project");
    expect(replacedScope(server({ name: "a", origin: "local", overrides: true }), null)).toBe("user");
    expect(replacedScope(server({ name: "a", origin: "local" }), new Set(["a"]))).toBeNull();
    expect(noteKey(copy, new Set())).toBe("mcp_override_project_note");
  });

  it("groups the servers from the narrowest scope, each replaced one by its name in its own group", () => {
    const groups = mcpGroups(
      [
        server({ name: "aws", origin: "engine" }),
        server({ name: "g", origin: "user" }),
        server({ name: "r", origin: "project" }),
        server({ name: "mine", origin: "local" }),
        server({ name: "gc", origin: "local", overrides: true }),
        server({ name: "rc", origin: "local", overrides: true, projectFile: "/p/.mcp.json" }),
        server({ name: "new", origin: "managed" as McpServer["origin"] }),
      ],
      new Set(["g", "gc"]),
    );
    // The project's own first, then Claude Code's local ones.
    expect(groups.own.map((s) => s.name)).toEqual(["aws", "mine", "gc", "rc"]);
    expect(groups.project.map((s) => s.name)).toEqual(["r"]);
    expect(groups.user.map((s) => s.name)).toEqual(["g", "new"]);
    expect(groups.customizedUser).toEqual(["gc"]);
    expect(groups.customizedProject).toEqual(["rc"]);
  });

  it("the summary is the command line or the URL, never a value", () => {
    expect(summaryOf({ ...cmd("npx", ["-y", "srv"]), env: new Map([["K", "secret"]]) })).toBe("npx -y srv");
    expect(summaryOf({ type: "http", url: "https://x/mcp", headers: new Map([["A", "secret"]]) })).toBe("https://x/mcp");
    expect(toolsStatusKey("listed")).toBeNull();
    expect(toolsStatusKey("needs_auth")).toBe("mcp_tools_need_auth");
    expect(toolsStatusKey("not_listable")).toBe("mcp_tools_unsupported");
    expect(toolsStatusKey("failed")).toBe("mcp_tools_failed");
  });

  it("the draft checks the name, the command or the URL, and sends trimmed rows", () => {
    let draft = McpDraft.empty("local");
    expect(McpDraft.problemKey(draft)).toBe("mcp_error_name_required");
    draft = { ...draft, name: "bad name" };
    expect(McpDraft.problemKey(draft)).toBe("mcp_error_name_invalid");
    draft = { ...draft, name: " good-1.x_y " };
    expect(McpDraft.problemKey(draft)).toBe("mcp_error_command_required");
    draft = { ...draft, command: " npx ", args: [{ id: 1, value: "a" }, { id: 2, value: "" }], env: [{ id: 3, key: " K ", value: "v" }, { id: 4, key: "", value: "x" }] };
    expect(McpDraft.problemKey(draft)).toBeNull();
    const definition = McpDraft.definition(draft);
    expect(definition).toMatchObject({ type: "stdio", command: "npx", args: ["a"] });
    expect([...definition.env!]).toEqual([["K", "v"]]);
    expect(definition.extra).toBeUndefined();
    const http = { ...McpDraft.empty("project"), name: "h", type: "http" as const };
    expect(McpDraft.problemKey(http)).toBe("mcp_error_url_required");
    expect(McpDraft.definition({ ...http, url: "https://h" })).toEqual({ type: "http", url: "https://h" });
  });

  it("a draft opened on a server keeps its rows, the values sorted by key", () => {
    const draft = McpDraft.of({ name: "s", definition: { ...cmd("node", ["x.js"]), env: new Map([["B", "2"], ["A", "1"]]) } }, "project");
    expect(draft.originalName).toBe("s");
    expect(draft.env.map((p) => [p.key, p.value])).toEqual([["A", "1"], ["B", "2"]]);
    expect(draft.args.map((a) => a.value)).toEqual(["x.js"]);
  });

  it("literal values are those without ${", () => {
    const draft = { ...McpDraft.empty("project"), env: [{ id: 1, key: "A", value: "literal" }, { id: 2, key: "B", value: "${B}" }, { id: 3, key: "C", value: "" }] };
    expect(McpDraft.literalSecretKeys(draft)).toEqual(["A"]);
  });

  it("a new name the scope has is taken; renaming to its own name is not", () => {
    const servers = [server({ name: "loc", origin: "local" }), server({ name: "shared", origin: "user", projectFile: "/p/.mcp.json" }), server({ name: "usr", origin: "user" })];
    expect(nameTaken({ ...McpDraft.empty("local"), name: "loc" }, servers)).toBe(true);
    expect(nameTaken({ ...McpDraft.empty("local"), name: "usr" }, servers)).toBe(false);
    expect(nameTaken({ ...McpDraft.empty("project"), name: "shared" }, servers)).toBe(true);
    expect(nameTaken({ ...McpDraft.empty("user"), name: "usr" }, servers)).toBe(true);
    expect(nameTaken({ ...McpDraft.of(servers[0]!, "local") }, servers)).toBe(false);
  });

  it("a restart reaches the running Claude Code agents of the project and skips the busy ones", () => {
    const s = (id: string, o: Parameters<typeof KoeWireFixtures.session>[1], extra: Partial<Session> = {}): Session => ({ ...KoeWireFixtures.session(id, { projectId: P1, ...o }), ...extra });
    const sessions = [
      s("a", { name: "a", sortOrder: 1 }),
      s("b", { name: "b", sortOrder: 0, activity: "working" }),
      s("c", { name: "c", status: "stopped" }),
      s("d", { name: "d" }, { kind: "shell" }),
      s("e", { name: "e" }, { provider: "opencode" }),
      s("f", { name: "f", projectId: "other" }),
      s("g", { name: "g", sortOrder: 2 }, { activeSubagentIds: ["x"] }),
      s("h", { name: "h", sortOrder: 3, pending: KoeWireFixtures.permission("Bash", "t1", "ls", false) }),
    ];
    const running = restartable(sessions, P1);
    expect(running.map((x) => x.name)).toEqual(["b", "a", "g", "h"]);
    const plan = restartPlan(running);
    expect(plan.restart.map((x) => x.name)).toEqual(["a"]);
    expect(plan.skip.map((x) => x.name)).toEqual(["b", "g", "h"]);
  });

  it("the engine's errors are told localized", () => {
    const t: Translate = (key: string, ...args: readonly (string | number)[]) => [key, ...args].join("|");
    const generic = (p: { kind: string }) => `generic:${p.kind}`;
    const failed = (code: "conflict" | "unavailable" | "not_found", message?: string, name?: string) => ({ problem: { kind: "failed" as const, code }, ...(message === undefined ? {} : { message }), ...(name === undefined ? {} : { name }) });
    expect(mcpProblemText(t, generic, failed("conflict", "a local MCP server x already exists", "x"))).toBe("mcp_error_name_taken|x");
    expect(mcpProblemText(t, generic, failed("unavailable", 'claude command not found (looked for "claude")'))).toBe("mcp_error_engine_cli_not_found");
    expect(mcpProblemText(t, generic, failed("unavailable", "~/.claude.json cannot be read; not changing it: x"))).toBe("mcp_error_engine_config_unreadable");
    expect(mcpProblemText(t, generic, failed("unavailable", "~/.claude.json was rewritten by another process twice; the change did not stick"))).toBe("mcp_error_engine_not_persisted");
    expect(mcpProblemText(t, generic, failed("unavailable", "claude mcp add-json: exit 1"))).toBe("mcp_error_cli_failed|claude mcp add-json: exit 1");
    expect(mcpProblemText(t, generic, failed("unavailable"))).toBe("generic:failed");
    expect(mcpProblemText(t, generic, failed("not_found", "no MCP server x"))).toBe("generic:failed");
    expect(mcpProblemText(t, generic, { problem: { kind: "unavailable" } })).toBe("generic:unavailable");
  });

  it("masked values are told apart", () => {
    expect(isMasked({ ...cmd("x"), env: new Map([["K", "••••"]]) })).toBe(true);
    expect(isMasked({ type: "http", url: "u", headers: new Map([["A", "••••"]]) })).toBe(true);
    expect(isMasked({ ...cmd("x"), env: new Map([["K", "v"]]) })).toBe(false);
  });
});

describe("fakeMcp", () => {
  const project = KoeWireFixtures.project(P1, { name: "p" });
  const engine = () => new FakeEngine({ projects: [project] });

  it("resolves the scopes as the engine: local, then an approved project server, then the user's, then an unapproved project one", () => {
    const mcp = fakeMcp({
      user: { a: cmd("user-a"), b: cmd("user-b"), c: cmd("user-c") },
      projects: { [P1]: { local: { a: cmd("local-a") }, project: { b: { definition: cmd("proj-b"), approval: "approved" }, c: { definition: cmd("proj-c"), approval: "pending" }, d: { definition: cmd("proj-d"), approval: "rejected" } }, disabled: ["b"] } },
    });
    engine();
    const servers = mcp.effective(mcp.projectConfig(P1));
    const by = (name: string) => servers.find((s) => s.name === name)!;
    expect(servers.map((s) => s.name)).toEqual(["a", "b", "c", "d"]);
    expect([by("a").origin, by("a").definition.command, by("a").overrides, by("a").enabled]).toEqual(["local", "local-a", true, true]);
    expect([by("b").origin, by("b").definition.command, by("b").disabled, by("b").enabled]).toEqual(["project", "proj-b", true, false]);
    expect([by("c").origin, by("c").definition.command, by("c").approval, by("c").enabled]).toEqual(["user", "user-c", "pending", true]);
    expect([by("d").origin, by("d").approval, by("d").enabled]).toEqual(["project", "rejected", false]);
  });

  it("the project's own wins over every scope and says what it lacks and who skips it", () => {
    const mcp = fakeMcp({
      user: { a: cmd("user-a"), s: { type: "sse", url: "https://e/sse" } },
      projects: { [P1]: { own: { a: { ...cmd("own-a"), env: new Map([["TOKEN", ""], ["MODE", "x"]]) } }, local: { a: cmd("local-a") } } },
    });
    const servers = mcp.effective(mcp.projectConfig(P1));
    const by = (name: string) => servers.find((s) => s.name === name)!;
    expect([by("a").origin, by("a").definition.command, by("a").overrides, by("a").missingValues]).toEqual(["engine", "own-a", false, ["TOKEN"]]);
    expect(by("s").agentsSkipping).toEqual(["codex"]);
  });

  it("masks env and header values and drops extra for a device", () => {
    const mcp = fakeMcp({ user: { a: { ...cmd("x"), env: new Map([["K", "v"]]), extra: new Map([["timeout", 5]]) as unknown as NonNullable<McpServerDefinition["extra"]> } }, masked: true });
    const [a] = mcp.effective(mcp.projectConfig(P1));
    expect([...a!.definition.env!]).toEqual([["K", "••••"]]);
    expect(a!.definition.extra).toBeUndefined();
  });
});
