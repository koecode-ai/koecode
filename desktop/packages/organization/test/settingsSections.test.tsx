/*
 * This package's sections in the shell's Settings registry, painted in the window
 * against the fake engine: user MCP servers in Settings, and Appearance in General, a
 * setting of this computer, applied at once and remembered between launches.
 */
import { MemoryFiles, composeApp, coreFeature, type Feature } from "@koe/shell";
import { FakeEngine, KoeWireFixtures, readParams } from "@koe/testing";
import { type McpServerDefinition, type Project, type RpcMethod, RpcMethods, type Session } from "@koecode/koewire";
import { act, cleanup, fireEvent, within } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it } from "vitest";
import { APPEARANCE_SECTION_ID, USER_MCP_SECTION_ID, WindowTheme, organizationFeature } from "../src/index";
import { type FakeMcp, type FakeMcpSeed, fakeMcp, fakeSessionLifecycle } from "../src/testing";
import { type Mounted, all, mountApp, one } from "./support";

const P1 = "11111111-1111-4111-8111-111111111111";
const P2 = "22222222-2222-4222-8222-222222222222";
const S_A = "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa";
const S_B = "bbbbbbbb-bbbb-4bbb-8bbb-bbbbbbbbbbbb";
const S_BUSY = "cccccccc-cccc-4ccc-8ccc-cccccccccccc";
const SECRET = "sk-live-123456";

const stdio = (command: string, args: string[] = [], env?: Record<string, string>): McpServerDefinition => ({
  type: "stdio",
  command,
  args,
  ...(env === undefined ? {} : { env: new Map(Object.entries(env)) }),
});

function projects(): Project[] {
  return [KoeWireFixtures.project(P1, { name: "koecode" }), KoeWireFixtures.project(P2, { name: "web" })];
}

/** Running agents in two projects (a user server reaches them all), one of them busy. */
function sessions(): Session[] {
  return [
    KoeWireFixtures.session(S_A, { name: "app", projectId: P1, sortOrder: 0 }),
    KoeWireFixtures.session(S_B, { name: "web", projectId: P2, sortOrder: 1 }),
    KoeWireFixtures.session(S_BUSY, { name: "ocupada", projectId: P2, sortOrder: 2, activity: "working" }),
  ];
}

function seed(): FakeMcpSeed {
  return { user: { telemetry: stdio("npx", ["telemetry-mcp"], { TELEMETRY_TOKEN: SECRET }), stripe: { type: "http", url: "https://mcp.stripe.com" } } };
}

let mounted: Mounted | null = null;
const themesSet: string[] = [];
const realWindowTheme = WindowTheme.set;
beforeEach(() => {
  themesSet.length = 0;
  WindowTheme.set = (theme) => {
    themesSet.push(theme);
    return Promise.resolve();
  };
  document.documentElement.style.colorScheme = "";
  delete document.documentElement.dataset["theme"];
});
afterEach(() => {
  cleanup();
  mounted?.stop();
  mounted = null;
  WindowTheme.set = realWindowTheme;
});

async function mount(o: { seed?: FakeMcpSeed; files?: MemoryFiles } = {}): Promise<{ m: Mounted; mcp: FakeMcp }> {
  const mcp = fakeMcp(o.seed ?? seed());
  const engine = new FakeEngine({
    name: "este-equipo",
    projects: projects(),
    sessions: sessions(),
    domains: [mcp, fakeSessionLifecycle()],
  });
  mounted = await mountApp(engine, o.files === undefined ? {} : { files: o.files });
  return { m: mounted, mcp };
}

async function settings(m: Mounted, category: "general" | "mcp", engineId?: string): Promise<void> {
  act(() => void m.app.navigate({ kind: "settings", category, ...(engineId === undefined ? {} : { engineId }) }));
  await m.settle();
}

async function click(m: Mounted, element: HTMLElement): Promise<void> {
  fireEvent.click(element);
  await m.settle();
}

async function type(m: Mounted, input: HTMLElement, value: string): Promise<void> {
  fireEvent.change(input, { target: { value } });
  await m.settle();
}

const calls = <P,>(m: Mounted, method: RpcMethod<P, unknown>): P[] =>
  m.engine.calls.filter((call) => call.rpc.method === method.name).map((call) => readParams(method, call.rpc.params));
const section = (m: Mounted, id: string) => one(m.container, `section[data-section="${id}"]`);
const mcpSection = (m: Mounted) => section(m, USER_MCP_SECTION_ID);
const names = (m: Mounted) => all(mcpSection(m), "[data-server]").map((el) => el.getAttribute("data-server"));
const row = (m: Mounted, name: string) => one(mcpSection(m), `[data-server="${name}"]`);

describe("User MCP settings", () => {
  it("has a separate category and hides the picker for one engine", async () => {
    // @koe/sessions' sections stand in with the orders its package gives them.
    const e2: Feature = {
      id: "sessions",
      settingsSections: [
        { id: "agents.list", category: "agent", order: 10, title: "agents_settings_title", scope: "engine", render: () => null },
        { id: "agents.co-authorship", category: "agent", order: 25, title: "agents_co_authorship", scope: "engine", render: () => null },
      ],
    };
    const composition = composeApp([coreFeature, e2, organizationFeature]);
    // «Servidores MCP» is a category of its own (9816f309, item 11).
    expect(composition.settingsSections.filter((s) => s.category === "agent").map((s) => [s.id, s.scope])).toEqual([
      ["agents.list", "engine"],
      ["agents.co-authorship", "engine"],
    ]);
    expect(composition.settingsSections.filter((s) => s.category === "mcp").map((s) => [s.id, s.scope])).toEqual([[USER_MCP_SECTION_ID, "engine"]]);

    const { m } = await mount();
    await settings(m, "mcp");
    const column = one(m.container, "main[data-category] .koe-ui-settings-page-column");
    expect([...column.children].filter((c) => !c.classList.contains("koe-screen-header")).map((c) => (c as HTMLElement).dataset["section"])).toEqual([
      USER_MCP_SECTION_ID,
    ]);
    expect(column.querySelector("[data-settings-engine]")).toBeNull();
    expect(mcpSection(m).getAttribute("data-scope")).toBe("engine");
    // Named as its pane: the pane's header says it, the section does not again; it is still named for a screen reader.
    expect(mcpSection(m).querySelector(".koe-ui-form-group-title")?.textContent).toContain("Servidores MCP en ");
    expect(mcpSection(m).getAttribute("aria-label")).toBe("Servidores MCP");
  });

  it("switches only the user server, reloading the real value after a failure", async () => {
    const { m, mcp } = await mount();
    await settings(m, "mcp");
    expect(names(m)).toEqual(["koecode", "stripe", "telemetry"]);
    expect(mcpSection(m).textContent).not.toContain(SECRET);
    const toggle = () => within(row(m, "stripe")).getByRole("switch");
    await click(m, toggle());
    expect(calls(m, RpcMethods.McpConfigSetUserEnabled)).toEqual([{ name: "stripe", enabled: false }]);
    mcp.failNext("failed");
    await click(m, toggle());
    expect(toggle().getAttribute("aria-checked")).toBe("false");
    expect(within(mcpSection(m)).getByRole("alert")).toBeTruthy();
  });

  it("restarts only pending idle sessions, leaving busy sessions pending", async () => {
    const { m, mcp } = await mount();
    mcp.pendingSessionIds = [S_A, S_BUSY];
    await settings(m, "mcp");
    await click(m, m.getByRole("button", { name: "Reiniciar sesiones…" }));
    mcp.pendingSessionIds = [S_BUSY];
    await click(m, m.getByRole("button", { name: "Reiniciar" }));
    expect(calls(m, RpcMethods.SessionClose)).toEqual([{ sessionId: S_A }]);
    expect(calls(m, RpcMethods.SessionStart)).toEqual([{ sessionId: S_A }]);
    expect(m.getByRole("button", { name: "Reiniciar sesiones…" })).toHaveProperty("disabled", true);
  });

  it("offers every preview and saves only the chosen draft after review", async () => {
    const { m, mcp } = await mount();
    mcp.preview = ["docs", "books"].map((name) => ({
      name,
      origin: "user",
      definition: stdio("npx", ["my files", ""]),
      enabled: true,
      disabled: false,
      overrides: false,
    }));
    await settings(m, "mcp");
    await click(m, m.getByRole("button", { name: "Añadir MCP…" }));
    await type(m, one(document.body, "[data-mcp-paste]"), "sample");
    await click(m, m.getByRole("button", { name: "Continuar" }));
    expect(calls(m, RpcMethods.McpConfigParse)).toEqual([{ text: "sample" }]);
    expect(calls(m, RpcMethods.McpConfigSave)).toEqual([]);
    await click(m, all(document.body, "[data-mcp-choices] [data-navigates]")[1]!);
    await click(m, m.getByRole("button", { name: "Añadir" }));
    expect(calls(m, RpcMethods.McpConfigSave)[0]).toMatchObject({ name: "books", scope: "user", definition: { args: ["my files", ""] } });
    const remaining = all(document.body, "[data-mcp-choices] [data-navigates]");
    expect(remaining).toHaveLength(1);
    await click(m, remaining[0]!);
    await click(m, m.getByRole("button", { name: "Añadir" }));
    expect(calls(m, RpcMethods.McpConfigSave)).toHaveLength(2);
    expect(calls(m, RpcMethods.McpConfigParse)).toHaveLength(1);
  });

  it("requires replacement credentials before saving a different host", async () => {
    const { m, mcp } = await mount({ seed: { user: { docs: { type: "http", url: "https://first.example/mcp", headers: new Map([["Token", SECRET]]) } } } });
    mcp.preview = [
      { name: "docs", origin: "user", definition: { type: "http", url: "https://second.example/mcp" }, enabled: true, disabled: false, overrides: false },
    ];
    await settings(m, "mcp");
    await click(m, within(row(m, "docs")).getByRole("button"));
    await type(m, one(document.body, "[data-mcp-line]"), "https://second.example/mcp");
    await act(async () => {
      await new Promise((resolve) => setTimeout(resolve, 300));
    });
    await m.settle();
    expect(m.getByRole("button", { name: "Guardar" })).toHaveProperty("disabled", true);
    expect(m.getByLabelText("Valor")).toHaveProperty("value", "");
    await type(m, m.getByLabelText("Valor"), "replacement");
    await click(m, m.getByRole("button", { name: "Guardar" }));
    expect(mcp.user.get("docs")?.headers?.get("Token")).toBe("replacement");
  });

  it("edits a server (renaming it with original_name), refuses a name another user server has, and deletes one after asking", async () => {
    const { m, mcp } = await mount();
    await settings(m, "mcp");
    await click(m, within(row(m, "telemetry")).getByRole("button"));
    let dialog = m.getByRole("dialog");
    // The values come from the engine and stay hidden.
    expect((within(dialog).getByLabelText("Valor") as HTMLInputElement).type).toBe("password");
    await type(m, within(dialog).getByLabelText("Nombre", { selector: ".koe-mcp-field input" }), "stripe");
    await click(m, within(dialog).getByRole("button", { name: "Guardar" }));
    expect(within(dialog).getByRole("alert").textContent).toBe("Ya hay un servidor llamado «stripe».");
    expect(calls(m, RpcMethods.McpConfigSave)).toEqual([]);
    await type(m, within(dialog).getByLabelText("Nombre", { selector: ".koe-mcp-field input" }), "telemetry-2");
    await click(m, within(dialog).getByRole("button", { name: "Guardar" }));
    expect(calls(m, RpcMethods.McpConfigSave)[0]).toMatchObject({ scope: "user", name: "telemetry-2", originalName: "telemetry" });
    expect(names(m)).toEqual(["koecode", "stripe", "telemetry-2"]);
    expect(mcp.user.get("telemetry-2")?.env?.get("TELEMETRY_TOKEN")).toBe(SECRET);

    await click(m, within(row(m, "stripe")).getByRole("button"));
    await click(m, within(m.getByRole("dialog")).getByRole("button", { name: "Eliminar" }));
    dialog = m.getByRole("alertdialog");
    expect(dialog.textContent).toContain("¿Eliminar «stripe»?");
    await click(m, within(dialog).getByRole("button", { name: "Eliminar" }));
    expect(calls(m, RpcMethods.McpConfigRemove)).toEqual([{ scope: "user", name: "stripe" }]);
    expect(names(m)).toEqual(["koecode", "telemetry-2"]);
  });

  it("edits a linked engine without revealing or dropping its masked values", async () => {
    const { m } = await mount();
    const remoteMcp = fakeMcp({ ...seed(), masked: true });
    const remote = new FakeEngine({ name: "studio" as never, domains: [remoteMcp] });
    const id = await m.addRemote(remote);
    await settings(m, "mcp", id);
    await click(m, within(row(m, "telemetry")).getByRole("button"));
    expect(m.getByLabelText("Valor")).toHaveProperty("value", "");
    expect(m.getByLabelText("Valor")).toHaveProperty("placeholder", "••••");
    await type(m, one(document.body, ".koe-mcp-field input"), "new-name");
    await click(m, m.getByRole("button", { name: "Guardar" }));
    const saved = remote.calls.find((c) => c.rpc.method === RpcMethods.McpConfigSave.name);
    expect(saved).toBeDefined();
    const params = readParams(RpcMethods.McpConfigSave, saved!.rpc.params);
    expect(params).toMatchObject({ name: "new-name", originalName: "telemetry", scope: "user" });
    expect(params.definition.env?.get("TELEMETRY_TOKEN")).toBe("••••");
  });

  it("withdraws actions while offline and reloads on reconnect", async () => {
    const { m } = await mount();
    await settings(m, "mcp");
    m.engine.dropConnections();
    await m.settle();
    expect(names(m)).toEqual([]);
    m.connections.wakeUpAll();
    await m.settle();
    expect(names(m)).toContain("stripe");
  });
});

describe("«Apariencia» in Settings › General", () => {
  const options = (m: Mounted) => within(section(m, APPEARANCE_SECTION_ID)).getAllByRole("radio");
  const checked = (m: Mounted) => options(m).find((o) => o.getAttribute("aria-checked") === "true")?.textContent;

  it("is a section of this computer, not under the engine picker: Sistema, Claro, Oscuro, Oscuro by default", async () => {
    const { m } = await mount();
    expect(document.documentElement.style.colorScheme).toBe("dark");
    expect(themesSet).toEqual(["dark"]);
    await settings(m, "general");
    expect(section(m, APPEARANCE_SECTION_ID).getAttribute("data-scope")).toBe("app");
    expect(m.container.querySelector("[data-settings-engine]")).toBeNull();
    expect(one(section(m, APPEARANCE_SECTION_ID), ".koe-ui-form-group-title").textContent).toBe("Apariencia");
    expect(options(m).map((o) => o.textContent)).toEqual(["Sistema", "Claro", "Oscuro"]);
    expect(checked(m)).toBe("Oscuro");
  });

  it("applies the choice at once, to the page and the window's frame, and remembers it between launches", async () => {
    const files = new MemoryFiles();
    const { m } = await mount({ files });
    await settings(m, "general");
    const asked = m.engine.calls.length;
    await click(m, within(section(m, APPEARANCE_SECTION_ID)).getByRole("radio", { name: "Claro" }));
    expect(checked(m)).toBe("Claro");
    expect(document.documentElement.style.colorScheme).toBe("light");
    expect(document.documentElement.dataset["theme"]).toBe("light");
    await click(m, within(section(m, APPEARANCE_SECTION_ID)).getByRole("radio", { name: "Sistema" }));
    expect(document.documentElement.style.colorScheme).toBe("light dark");
    expect(themesSet).toEqual(["dark", "light", "system"]);
    // No engine is asked: it is a setting of this computer.
    expect(m.engine.calls.length).toBe(asked);
    m.stop();
    cleanup();
    mounted = null;

    // Another launch over the same app data.
    document.documentElement.style.colorScheme = "";
    themesSet.length = 0;
    const again = await mount({ files });
    expect(document.documentElement.style.colorScheme).toBe("light dark");
    expect(themesSet).toEqual(["system"]);
    await settings(again.m, "general");
    expect(checked(again.m)).toBe("Sistema");
  });
});
