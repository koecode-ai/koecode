/*
 * The MCP tab painted in the window, against the fake engine with
 * this package's MCP and session domains: the rows, the editor with hidden values, the tools, the
 * restart of the project's sessions, the engine's errors localized, and the read-only tab.
 */
import { FakeEngine, KoeWireFixtures, readParams } from "@koe/testing";
import { type McpServerDefinition, type Project, type RpcMethod, RpcMethods, type Session } from "@koecode/koewire";
import { cleanup, fireEvent, within } from "@testing-library/react";
import { afterEach, describe, expect, it } from "vitest";
import { type FakeMcp, type FakeMcpSeed, type FakeSessionLifecycle, fakeMcp, fakeSessionLifecycle } from "../src/testing";
import { MemoryFiles } from "@koe/shell";
import { type Mounted, all, mountApp, one } from "./support";
import { pickOption } from "./selects";

const P1 = "11111111-1111-4111-8111-111111111111";
const S_MAIN = "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa";
const S_WEB = "bbbbbbbb-bbbb-4bbb-8bbb-bbbbbbbbbbbb";
const S_BUSY = "cccccccc-cccc-4ccc-8ccc-cccccccccccc";
const S_STOPPED = "dddddddd-dddd-4ddd-8ddd-dddddddddddd";
const ROOT = "/home/ana/koecode";
const SECRET = "sk-live-123456";

const stdio = (command: string, args: string[] = [], env?: Record<string, string>): McpServerDefinition => ({ type: "stdio", command, args, ...(env === undefined ? {} : { env: new Map(Object.entries(env)) }) });

function project(): Project {
  return { ...KoeWireFixtures.project(P1, { name: "koecode app", color: "blue" }), icon: "folder.fill", rootDirectory: ROOT, mainSessionId: S_MAIN };
}

function sessions(): Session[] {
  return [
    KoeWireFixtures.session(S_MAIN, { name: "main", projectId: P1, sortOrder: 0 }),
    KoeWireFixtures.session(S_WEB, { name: "web", projectId: P1, sortOrder: 1 }),
    KoeWireFixtures.session(S_BUSY, { name: "ocupada", projectId: P1, sortOrder: 2, activity: "working" }),
    KoeWireFixtures.session(S_STOPPED, { name: "parada", projectId: P1, sortOrder: 3, status: "stopped" }),
  ];
}

/** A user server, a project one waiting for approval, a local one, and a user one customized in the project. */
function seed(): FakeMcpSeed {
  return {
    user: { telemetry: stdio("npx", ["telemetry-mcp"], { TELEMETRY_TOKEN: SECRET }), stripe: { type: "http", url: "https://mcp.stripe.com" } },
    projects: {
      [P1]: {
        folders: [ROOT, `${ROOT}/App`],
        project: { lighthouse: { definition: stdio("node", ["lighthouse.js"]), approval: "pending" } },
        local: { telemetry: stdio("npx", ["telemetry-mcp", "--profile", "client"]), scratch: stdio("uvx", ["scratch"]) },
        differing: new Map([["stripe", [`${ROOT}/App`]]]),
      },
    },
    tools: {
      telemetry: { status: "listed", tools: [{ name: "read_device", description: "Reads a device" }, { name: "write_device" }] },
      stripe: { status: "needs_auth" },
      scratch: { status: "failed", message: "spawn uvx ENOENT" },
    },
  };
}

let mounted: Mounted | null = null;
afterEach(() => {
  cleanup();
  mounted?.stop();
  mounted = null;
});

async function mount(o: { seed?: FakeMcpSeed; files?: MemoryFiles } = {}): Promise<{ m: Mounted; mcp: FakeMcp; life: FakeSessionLifecycle }> {
  const mcp = fakeMcp(o.seed ?? seed());
  const life = fakeSessionLifecycle();
  const engine = new FakeEngine({
    name: "este-equipo",
    projects: [project()],
    sessions: sessions(),
    domains: [mcp, life],
  });
  mounted = await mountApp(engine, o.files === undefined ? {} : { files: o.files });
  return { m: mounted, mcp, life };
}

async function openTab(o: Parameters<typeof mount>[0] = {}) {
  const r = await mount(o);
  await r.m.open(S_MAIN, "mcp");
  return r;
}

const calls = <P,>(m: Mounted, method: RpcMethod<P, unknown>): P[] =>
  m.engine.calls.filter((call) => call.rpc.method === method.name).map((call) => readParams(method, call.rpc.params));
const tab = (m: Mounted) => one(m.container, ".koe-mcp-tab");
/** A server's row; not the dimmed one of a server a local copy replaces. */
const row = (m: Mounted, name: string) => one(m.container, `.koe-mcp-server[data-server="${name}"]:not([data-customized])`);
const names = (m: Mounted) => all(m.container, ".koe-mcp-server:not([data-customized]) .koe-mcp-name").map((e) => e.textContent);
/** The names in each group, the narrowest first; the ones a local copy replaces end their group, marked «(replaced)». */
const groups = (m: Mounted) =>
  Object.fromEntries(
    all(tab(m), ".koe-mcp-section").map((section) => [
      section.getAttribute("data-scope"),
      all(section, ".koe-mcp-server .koe-mcp-name").map((e) => (e.closest("[data-customized]") === null ? e.textContent : `${e.textContent} (replaced)`)),
    ]),
  );
/** The seed's groups: the local copy of telemetry replaces the global one. */
const SEED_GROUPS = { engine: ["scratch", "telemetry"], project: ["lighthouse"], user: ["stripe", "telemetry (replaced)"], built_in: ["koecode"] };
/** The group a server's row is in. */
const scopeOf = (m: Mounted, name: string) => row(m, name).closest(".koe-mcp-section")?.getAttribute("data-scope");
/** A group's «Añadir servidor». */
const addIn = (m: Mounted, scope: "project") => within(one(tab(m), `.koe-mcp-section[data-scope="${scope}"]`)).getByRole("button", { name: "Añadir servidor" });
/** The header's «Añadir servidor», which creates one of the project's own. */
const mainAdd = (m: Mounted) => within(one(tab(m), ".koe-screen-header")).getByRole("button", { name: "Añadir servidor" });
/** Whether a switch or check box is on, from its `aria-checked`: the controls are Base UI buttons. */
const on = (control: Element): boolean => control.getAttribute("aria-checked") === "true";

const toggle = (m: Mounted, name: string) => within(row(m, name)).getAllByRole("switch")[0] as HTMLButtonElement;
const editor = (m: Mounted) => m.getByRole("dialog");

async function click(m: Mounted, element: HTMLElement): Promise<void> {
  fireEvent.click(element);
  await m.settle();
}

/** Opens a row's menu as a real press does: the pointer goes down first, which closes a menu left open. */
async function menu(m: Mounted, name: string): Promise<HTMLElement> {
  const trigger = within(row(m, name)).getByRole("button", { name: "Acciones del servidor" });
  fireEvent.pointerDown(trigger);
  await click(m, trigger);
  return m.getByRole("menu");
}

const menuItems = (menuElement: HTMLElement) => within(menuElement).getAllByRole("menuitem").map((item) => item.textContent);

async function type(m: Mounted, input: HTMLElement, value: string): Promise<void> {
  fireEvent.change(input, { target: { value } });
  await m.settle();
}

describe("the MCP tab", () => {
  it("is a tab of the project", async () => {
    const { m } = await mount();
    await m.open(S_MAIN, "mcp");
    expect(all(m.container, '.koe-session-rail [data-tab="mcp"]').map((t) => t.getAttribute("aria-label"))).toEqual(["MCP"]);
  });

  it("has the project screens' header, then a group per scope from the narrowest, each server with its type, switch, approval and folders that differ", async () => {
    const { m } = await openTab();
    expect(calls(m, RpcMethods.McpConfigGet)).toEqual([{ projectId: P1 }]);
    expect(calls(m, RpcMethods.McpConfigUserServers)).toEqual([{}]);
    const header = one(tab(m), ".koe-screen-header");
    expect(one(header, "h2").textContent).toBe("Servidores MCP");
    expect(one(header, ".koe-screen-header-subtitle").textContent).toBe("Los servidores que reciben las sesiones de este proyecto.");
    expect(header.dataset.guidePage).toBe("mcp");
    expect(all(tab(m), ".koe-mcp-section h3").map((h) => h.textContent)).toEqual([
      "De este proyecto",
      "Del repositorio",
      "Globales, en todos tus proyectos",
      "Integrado",
    ]);
    expect(groups(m)).toEqual(SEED_GROUPS);
    // The whole project by its root folder's name: the session folder inside it is one of its subfolders.
    expect(one(tab(m), ".koe-mcp-explanation").textContent).toBe("Se aplican a todo el proyecto: koecode y sus subcarpetas.");
    // The global one a local copy replaces, dimmed in its group.
    expect(one(tab(m), '[data-scope="user"] [data-customized]').textContent).toBe("telemetryPersonalizado en este proyecto");

    expect(one(row(m, "lighthouse"), ".koe-mcp-note").textContent).toBe("Pendiente de aprobar: actívalo para aprobarlo en este proyecto.");
    expect(on(toggle(m, "lighthouse"))).toBe(false);
    expect(one(row(m, "scratch"), ".koe-mcp-summary").textContent).toBe("uvx scratch");
    // A global server's switch turns it off here only.
    expect(toggle(m, "stripe").getAttribute("aria-label")).toBe("Activarlo o apagarlo solo en este proyecto");
    expect(toggle(m, "lighthouse").getAttribute("aria-label")).toBe("Activar o desactivar este servidor en las sesiones del proyecto");
    expect(one(row(m, "stripe"), ".koe-mcp-type").textContent).toBe("HTTP");
    expect(one(row(m, "stripe"), ".koe-mcp-summary").textContent).toBe("https://mcp.stripe.com");
    expect(one(row(m, "stripe"), ".koe-mcp-differs").getAttribute("aria-label")).toContain(`Distinto en ${ROOT}/App`);
    expect(one(row(m, "telemetry"), ".koe-mcp-note:not(.koe-mcp-local-note)").textContent).toBe("Sustituye al global del mismo nombre.");
    expect(on(toggle(m, "telemetry"))).toBe(true);
    // The rows never show a value of env.
    expect(tab(m).textContent).not.toContain(SECRET);
    expect(one(m.container, '.koe-mcp-server[data-built-in="true"] [data-origin]').textContent).toBe("KoeCode");
  });

  it("offers the actions each origin allows", async () => {
    const { m } = await openTab();
    expect(menuItems(await menu(m, "stripe"))).toEqual(["Personalizar en este proyecto", "Ver herramientas"]);
    expect(menuItems(await menu(m, "lighthouse"))).toEqual(["Personalizar en este proyecto", "Editar", "Eliminar", "Ver herramientas"]);
    expect(menuItems(await menu(m, "scratch"))).toEqual(["Guardar en el proyecto", "Editar", "Eliminar", "Ver herramientas"]);
    expect(menuItems(await menu(m, "telemetry"))).toEqual(["Guardar en el proyecto", "Editar", "Volver al global", "Ver herramientas"]);
  });

  it("the switch calls mcp_config.set_enabled, reads the state again, and offers to restart the running sessions", async () => {
    const { m } = await openTab();
    await click(m, toggle(m, "lighthouse"));
    expect(calls(m, RpcMethods.McpConfigSetEnabled)).toEqual([{ projectId: P1, name: "lighthouse", enabled: true }]);
    expect(calls(m, RpcMethods.McpConfigGet).length).toBe(2);
    expect(on(toggle(m, "lighthouse"))).toBe(true);
    expect(all(row(m, "lighthouse"), ".koe-mcp-note")).toEqual([]);
    const banner = within(tab(m)).getByRole("status");
    expect(banner.textContent).toContain("Los cambios se aplican al reiniciar las sesiones.");
    expect(banner.textContent).toContain("Sesiones abiertas: main, web, ocupada");
  });

  it("«Reiniciar sesiones» closes and starts each running session but the busy ones, which it lists as skipped", async () => {
    const { m, life } = await openTab();
    await click(m, toggle(m, "stripe"));
    await click(m, within(within(tab(m)).getByRole("status")).getByRole("button", { name: "Reiniciar sesiones" }));
    expect(life.order).toEqual([`close:${S_MAIN}`, `start:${S_MAIN}`, `close:${S_WEB}`, `start:${S_WEB}`]);
    expect(within(tab(m)).getByRole("status").textContent).toContain("No se han reiniciado porque están ocupadas: ocupada.");
    await click(m, within(within(tab(m)).getByRole("status")).getByRole("button", { name: "Más tarde" }));
    expect(within(tab(m)).queryByRole("status")).toBeNull();
  });

  it("the restart offer survives a change of tab", async () => {
    const { m } = await openTab();
    await click(m, toggle(m, "stripe"));
    await m.open(S_MAIN, "tasks");
    await m.open(S_WEB, "mcp");
    expect(within(tab(m)).getByRole("status").textContent).toContain("Los cambios se aplican al reiniciar las sesiones.");
  });

  it("adds one of the project's own servers: values hidden until the eye shows them, and mcp_config.save with its scope", async () => {
    const { m, mcp } = await openTab();
    await click(m, mainAdd(m));
    const dialog = editor(m);
    expect(m.getByRole("dialog", { name: "Nuevo servidor MCP" })).toBe(dialog);
    expect(within(dialog).getByRole("button", { name: "Guardar" })).toHaveProperty("disabled", true);
    expect(dialog.textContent).toContain("Ponle un nombre.");
    await type(m, within(dialog).getByLabelText("Nombre", { selector: ".koe-mcp-field input" }), "github");
    expect(dialog.textContent).toContain("Escribe el comando que arranca el servidor.");
    await type(m, within(dialog).getByLabelText("Comando"), "npx");
    await click(m, within(dialog).getByRole("button", { name: "Añadir argumento" }));
    await type(m, within(dialog).getByLabelText("Argumentos 1"), "github-mcp");
    await click(m, within(dialog).getByRole("button", { name: "Añadir variable" }));
    await type(m, one(dialog, ".koe-mcp-key"), "GITHUB_TOKEN");
    const value = within(dialog).getByLabelText("Valor") as HTMLInputElement;
    await type(m, value, SECRET);
    expect(value.type).toBe("password");
    await click(m, within(dialog).getByRole("button", { name: "Mostrar el valor" }));
    expect((within(dialog).getByLabelText("Valor") as HTMLInputElement).type).toBe("text");
    await click(m, within(dialog).getByRole("button", { name: "Ocultar el valor" }));
    expect((within(dialog).getByLabelText("Valor") as HTMLInputElement).type).toBe("password");
    // The project's own store is private: no warning about literal values.
    expect(within(dialog).queryByRole("note")).toBeNull();
    await click(m, within(dialog).getByRole("button", { name: "Guardar" }));

    const [saved] = calls(m, RpcMethods.McpConfigSave);
    expect(saved).toMatchObject({ projectId: P1, scope: "engine", name: "github", definition: { type: "stdio", command: "npx", args: ["github-mcp"] } });
    expect(saved!.originalName).toBeUndefined();
    expect([...saved!.definition.env!]).toEqual([["GITHUB_TOKEN", SECRET]]);
    expect(m.queryByRole("dialog")).toBeNull();
    expect(names(m)).toContain("github");
    expect(mcp.projectConfig(P1).own.has("github")).toBe(true);
  });

  it("a project server warns about a value written literally and suggests ${VAR}", async () => {
    const { m } = await openTab();
    await click(m, addIn(m, "project"));
    const dialog = editor(m);
    expect(dialog.textContent).toContain("Compartido: se guarda en .mcp.json");
    pickOption(within(dialog).getByLabelText("Tipo"), "http");
    await m.settle();
    await type(m, within(dialog).getByLabelText("Nombre", { selector: ".koe-mcp-field input" }), "api");
    expect(dialog.textContent).toContain("Escribe la URL del servidor.");
    await type(m, within(dialog).getByLabelText("URL"), "https://api.example.com/mcp");
    await click(m, within(dialog).getByRole("button", { name: "Añadir cabecera" }));
    await type(m, one(dialog, ".koe-mcp-key"), "Authorization");
    await type(m, within(dialog).getByLabelText("Valor"), "Bearer abc");
    expect(within(dialog).getByRole("note").textContent).toBe(".mcp.json va al repositorio: no escribas ahí valores secretos. Usa ${VARIABLE} en Authorization y define la variable en tu entorno.");
    await type(m, within(dialog).getByLabelText("Valor"), "Bearer ${API_TOKEN}");
    expect(within(dialog).queryByRole("note")).toBeNull();
    await click(m, within(dialog).getByRole("button", { name: "Guardar" }));
    const [saved] = calls(m, RpcMethods.McpConfigSave);
    expect(saved).toMatchObject({ projectId: P1, scope: "project", name: "api", definition: { type: "http", url: "https://api.example.com/mcp" } });
    expect([...saved!.definition.headers!]).toEqual([["Authorization", "Bearer ${API_TOKEN}"]]);
  });

  it("edits a server in its own scope, renaming it with original_name; a name the scope has is refused, localized", async () => {
    const { m } = await openTab();
    await click(m, within(await menu(m, "scratch")).getByRole("menuitem", { name: "Editar" }));
    let dialog = editor(m);
    expect(m.getByRole("dialog", { name: "Editar servidor MCP" })).toBe(dialog);
    const name = within(dialog).getByLabelText("Nombre", { selector: ".koe-mcp-field input" });
    expect((name as HTMLInputElement).value).toBe("scratch");
    await type(m, name, "telemetry");
    await click(m, within(dialog).getByRole("button", { name: "Guardar" }));
    // The engine refuses it (`conflict`): the editor stays, with the reason.
    expect(within(editor(m)).getByRole("alert").textContent).toBe("Ya hay un servidor llamado «telemetry».");
    dialog = editor(m);
    await type(m, within(dialog).getByLabelText("Nombre", { selector: ".koe-mcp-field input" }), "scratchpad");
    await click(m, within(dialog).getByRole("button", { name: "Guardar" }));
    expect(calls(m, RpcMethods.McpConfigSave).at(-1)).toMatchObject({ scope: "local", name: "scratchpad", originalName: "scratch" });
    expect(groups(m)).toEqual({ ...SEED_GROUPS, engine: ["scratchpad", "telemetry"] });

    // A new server with a name its scope has is not even sent.
    const sent = calls(m, RpcMethods.McpConfigSave).length;
    await click(m, addIn(m, "project"));
    dialog = editor(m);
    await type(m, within(dialog).getByLabelText("Nombre", { selector: ".koe-mcp-field input" }), "lighthouse");
    await type(m, within(dialog).getByLabelText("Comando"), "npx");
    await click(m, within(dialog).getByRole("button", { name: "Guardar" }));
    expect(within(editor(m)).getByRole("alert").textContent).toBe("Ya hay un servidor llamado «lighthouse».");
    expect(calls(m, RpcMethods.McpConfigSave).length).toBe(sent);
  });

  it("«Personalizar en este proyecto» makes the local copy and opens the editor on it; «Volver al global» asks first", async () => {
    const { m } = await openTab();
    await click(m, within(await menu(m, "stripe")).getByRole("menuitem", { name: "Personalizar en este proyecto" }));
    expect(calls(m, RpcMethods.McpConfigCustomize)).toEqual([{ projectId: P1, name: "stripe" }]);
    expect(scopeOf(m, "stripe")).toBe("engine");
    expect(groups(m).user).toEqual(["stripe (replaced)", "telemetry (replaced)"]);
    const dialog = editor(m);
    expect(dialog.textContent).toContain("Solo para ti y solo en este proyecto");
    expect((within(dialog).getByLabelText("URL") as HTMLInputElement).value).toBe("https://mcp.stripe.com");
    await click(m, within(dialog).getByRole("button", { name: "Cancelar" }));

    await click(m, within(await menu(m, "stripe")).getByRole("menuitem", { name: "Volver al global" }));
    const confirm = m.getByRole("alertdialog");
    expect(confirm.textContent).toContain("¿Quitar la personalización de «stripe» y volver a usar el servidor global?");
    await click(m, within(confirm).getByRole("button", { name: "Volver al global" }));
    expect(calls(m, RpcMethods.McpConfigRevert)).toEqual([{ projectId: P1, name: "stripe" }]);
    expect(scopeOf(m, "stripe")).toBe("user");

    await click(m, within(await menu(m, "scratch")).getByRole("menuitem", { name: "Eliminar" }));
    await click(m, within(m.getByRole("alertdialog")).getByRole("button", { name: "Eliminar" }));
    expect(calls(m, RpcMethods.McpConfigRemove)).toEqual([{ projectId: P1, scope: "local", name: "scratch" }]);
    expect(names(m)).not.toContain("scratch");
  });

  it("lists a server's tools with their switches, denies one, and «Volver a consultar» asks with refresh", async () => {
    const { m, mcp } = await openTab();
    await click(m, within(await menu(m, "telemetry")).getByRole("menuitem", { name: "Ver herramientas" }));
    expect(calls(m, RpcMethods.McpConfigListTools)).toEqual([{ projectId: P1, name: "telemetry" }]);
    const tools = () => one(row(m, "telemetry"), ".koe-mcp-tools");
    expect(all(tools(), ".koe-mcp-tool-name").map((e) => e.textContent)).toEqual(["read_device", "write_device"]);
    expect(tools().textContent).toContain("Reads a device");
    const write = within(tools()).getByRole("switch", { name: "write_device" }) as HTMLButtonElement;
    expect(on(write)).toBe(true);
    await click(m, write);
    expect(calls(m, RpcMethods.McpConfigSetToolDenied)).toEqual([{ projectId: P1, server: "telemetry", tool: "write_device", denied: true }]);
    expect(on(within(tools()).getByRole("switch", { name: "write_device" }))).toBe(false);
    expect(one(tools(), '.koe-mcp-tool[data-denied="true"] .koe-mcp-tool-name').textContent).toBe("write_device");

    await click(m, within(tools()).getByRole("button", { name: "Volver a consultar" }));
    expect(calls(m, RpcMethods.McpConfigListTools).at(-1)).toEqual({ projectId: P1, name: "telemetry", refresh: true });
    expect(mcp.listings.get("telemetry")).toBe(2);

    await click(m, within(await menu(m, "telemetry")).getByRole("menuitem", { name: "Ocultar herramientas" }));
    expect(all(row(m, "telemetry"), ".koe-mcp-tools")).toEqual([]);
  });

  it("says, localized, why the tools could not be listed", async () => {
    const { m } = await openTab();
    await click(m, within(await menu(m, "stripe")).getByRole("menuitem", { name: "Ver herramientas" }));
    expect(one(row(m, "stripe"), ".koe-mcp-tools").textContent).toContain("No se pueden listar sin autenticación");
    await click(m, within(await menu(m, "scratch")).getByRole("menuitem", { name: "Ver herramientas" }));
    expect(one(row(m, "scratch"), ".koe-mcp-tools-state").textContent).toBe("No se pudieron listar: spawn uvx ENOENT");
    expect(within(one(row(m, "scratch"), ".koe-mcp-tools")).getByRole("button", { name: "Volver a consultar" })).toBeTruthy();
  });

  it("shows the engine's unavailable localized and does not take the change as done", async () => {
    const { m, mcp } = await openTab();
    mcp.failNext(`claude command not found (looked for "claude" in the login shell's PATH)`);
    await click(m, toggle(m, "stripe"));
    expect(m.getByRole("alert").textContent).toContain("El motor no encuentra Claude Code (el comando claude) en su equipo.");
    expect(on(toggle(m, "stripe"))).toBe(true);
    expect(within(tab(m)).queryByRole("status")).toBeNull();
    await click(m, within(m.getByRole("alert")).getByRole("button", { name: "Cerrar" }));

    mcp.failNext("~/.claude.json cannot be read; not changing it: unexpected end of JSON input");
    await click(m, toggle(m, "stripe"));
    expect(m.getByRole("alert").textContent).toContain("El motor no puede leer la configuración de Claude Code (~/.claude.json); no la ha tocado.");

    mcp.failNext("claude mcp add-json: exit status 1: Invalid configuration");
    await click(m, within(await menu(m, "stripe")).getByRole("menuitem", { name: "Personalizar en este proyecto" }));
    expect(m.getByRole("alert").textContent).toContain("Claude Code no aceptó el cambio: claude mcp add-json: exit status 1: Invalid configuration");
    expect(m.queryByRole("dialog")).toBeNull();
    expect(scopeOf(m, "stripe")).toBe("user");
  });

  it("cannot enable a user server switched off in Settings", async () => {
    const {m,mcp} = await mount();
    mcp.off.add("stripe");
    await m.open(S_MAIN,"mcp");
    expect(toggle(m,"stripe").disabled).toBe(true);
    expect(on(toggle(m,"stripe"))).toBe(false);
  });

  it("is read only over TCP (the device role): canCall refuses the writes, nothing is offered, the values come masked", async () => {
    const { m } = await mount();
    const mcp = fakeMcp({ ...seed(), masked: true });
    const remote = new FakeEngine({ name: "servidor" as never, projects: [project()], sessions: sessions(), domains: [mcp, fakeSessionLifecycle()] });
    const remoteId = await m.addRemote(remote);
    expect(m.app.context.canCall(remoteId, RpcMethods.McpConfigGet.name)).toBe(true);
    expect(m.app.context.canCall(remoteId, RpcMethods.McpConfigCustomize.name)).toBe(false);
    await m.open(S_MAIN, "mcp", remoteId);
    expect(groups(m)).toEqual(SEED_GROUPS);
    expect(m.getByRole("note").textContent).toBe("Esta conexión solo puede ver la configuración MCP de este motor: los cambios se hacen desde el equipo del motor.");
    expect(within(tab(m)).queryByRole("button", { name: "Añadir servidor" })).toBeNull();
    // The global ones are still a click away, read only there too.
    expect(within(tab(m)).getByRole("button", { name: "Editar en Ajustes" })).toBeTruthy();
    expect(all(tab(m), '[role="switch"]').every((s) => (s as HTMLButtonElement).disabled)).toBe(true);
    const opened = await menu(m, "telemetry");
    expect(menuItems(opened)).toEqual(["Ver herramientas"]);
    expect(tab(m).textContent).not.toContain("••••");
    // Its tools can be seen, not denied.
    await click(m, within(opened).getByRole("menuitem", { name: "Ver herramientas" }));
    expect(all(one(row(m, "telemetry"), ".koe-mcp-tools"), '[role="switch"]').every((s) => (s as HTMLButtonElement).disabled)).toBe(true);
    const writes = remote.calls.map((call) => call.rpc.method).filter((method) => method.startsWith("mcp_config.") && method !== "mcp_config.get" && method !== "mcp_config.user_servers" && method !== "mcp_config.list_tools");
    expect(writes).toEqual([]);
  });

  it("values masked by the engine keep the tab read only even where the writes could be called", async () => {
    const masked = seed();
    masked.projects![P1]!.local!.scratch = stdio("uvx", ["scratch"], { TOKEN: SECRET });
    const { m } = await openTab({ seed: { ...masked, masked: true } });
    expect(m.getByRole("note").textContent).toContain("Esta conexión solo puede ver la configuración MCP");
    expect(toggle(m, "telemetry").disabled).toBe(true);
    expect(menuItems(await menu(m, "telemetry"))).toEqual(["Ver herramientas"]);
  });

  it("each group says «Ninguno» when empty; a repository server a local copy replaces shows dimmed in its group", async () => {
    const { m } = await openTab({
      seed: {
        user: {},
        projects: { [P1]: { folders: [ROOT], project: { lighthouse: { definition: stdio("node", ["lighthouse.js"]), approval: "approved" } }, local: { lighthouse: stdio("node", ["lighthouse.js", "--dev"]) } } },
      },
    });
    expect(groups(m)).toEqual({ engine: ["lighthouse"], project: ["lighthouse (replaced)"], user: [], built_in: ["koecode"] });
    expect(one(tab(m), '[data-scope="user"] .koe-mcp-none').textContent).toBe("Ninguno");
    expect(one(row(m, "lighthouse"), ".koe-mcp-note:not(.koe-mcp-local-note)").textContent).toBe("Sustituye al del repositorio del mismo nombre.");
    // One folder: no line about the folders.
    expect(all(tab(m), ".koe-mcp-explanation")).toEqual([]);
  });

  it("«Editar en Ajustes» opens Settings › Agentes on the project's engine, where the global ones are edited", async () => {
    const { m } = await openTab();
    await click(m, within(tab(m)).getByRole("button", { name: "Editar en Ajustes" }));
    expect(m.app.navigation.state.value).toMatchObject({ settings: [{ kind: "section", id: "mcp" }] });
  });

  it("an engine that goes away leaves the last state readable and without actions; back, it reads it again", async () => {
    const { m } = await openTab();
    m.engine.dropConnections();
    await m.settle();
    expect(tab(m).getAttribute("data-offline")).toBe("true");
    expect(groups(m)).toEqual(SEED_GROUPS);
    expect(toggle(m, "stripe").disabled).toBe(true);
    const asked = calls(m, RpcMethods.McpConfigGet).length;
    m.connections.wakeUpAll();
    await m.settle();
    expect(tab(m).getAttribute("data-offline")).toBeNull();
    expect(calls(m, RpcMethods.McpConfigGet).length).toBe(asked + 1);
    expect(toggle(m, "stripe").disabled).toBe(false);
  });
});

describe("the MCP tab with the project's own servers", () => {
  /** The project's own (one lacking its key), a local one left in Claude Code's configuration, a repository one and two globals, one of them SSE. */
  function storeSeed(): FakeMcpSeed {
    return {
      user: { events: { type: "sse", url: "https://events.example.com/sse" }, github: { type: "http", url: "https://mcp.example.com/github" } },
      projects: {
        [P1]: {
          folders: [ROOT],
          own: { pagos: { type: "http", url: "https://mcp.stripe.com", headers: new Map([["Authorization", ""]]) }, sentry: stdio("npx", ["@sentry/mcp-server"]) },
          local: { aws: stdio("uvx", ["mcp-proxy-for-aws"], { AWS_PROFILE: "dev" }) },
          project: { lighthouse: { definition: stdio("node", ["lighthouse.js"]), approval: "pending" } },
        },
      },
    };
  }
  const openStore = () => openTab({ seed: storeSeed() });
  const STORE_GROUPS = { engine: ["pagos", "sentry", "aws"], project: ["lighthouse"], user: ["events", "github"], built_in: ["koecode"] };

  it("leads with «De este proyecto», where the header's «Añadir servidor» creates; the local ones say where they are kept; no tip above the groups", async () => {
    const { m } = await openStore();
    expect(all(tab(m), ".koe-mcp-section h3").map((h) => h.textContent)).toEqual(["De este proyecto", "Del repositorio", "Globales, en todos tus proyectos", "Integrado"]);
    expect(groups(m)).toEqual(STORE_GROUPS);
    expect(mainAdd(m).getAttribute("title")).toBe("Solo en este proyecto, para todos sus agentes");
    expect(mainAdd(m).getAttribute("data-variant")).toBe("primary");
    // The first group has no «add» of its own; the repository's keeps its own.
    expect(within(one(tab(m), '[data-scope="engine"]')).queryByRole("button", { name: "Añadir servidor" })).toBeNull();
    expect(addIn(m, "project")).toBeTruthy();
    expect(one(row(m, "aws"), ".koe-mcp-local-note").textContent).toBe("En la configuración de Claude Code de esta carpeta");
    expect(all(row(m, "sentry"), ".koe-mcp-local-note")).toEqual([]);
    // That every agent gets them is behind the first group's «i», not a tip at the top.
    expect(tab(m).textContent).not.toContain("Para todas las sesiones");
    expect(menuItems(await menu(m, "sentry"))).toEqual(["Editar", "Eliminar", "Ver herramientas"]);
    expect(menuItems(await menu(m, "aws"))).toEqual(["Guardar en el proyecto", "Editar", "Eliminar", "Ver herramientas"]);
  });

  it("«Añadir servidor» saves in the project's own store, with no scope to pick", async () => {
    const { m, mcp } = await openStore();
    await click(m, mainAdd(m));
    const dialog = editor(m);
    expect(dialog.textContent).toContain("Solo en este proyecto: lo guarda KoeCode, fuera del repositorio y de la configuración de Claude Code");
    await type(m, within(dialog).getByLabelText("Nombre", { selector: ".koe-mcp-field input" }), "github-web");
    await type(m, within(dialog).getByLabelText("Comando"), "npx");
    await click(m, within(dialog).getByRole("button", { name: "Guardar" }));
    expect(calls(m, RpcMethods.McpConfigSave)).toEqual([{ projectId: P1, scope: "engine", name: "github-web", definition: { type: "stdio", command: "npx", args: [] } }]);
    expect(mcp.projectConfig(P1).own.has("github-web")).toBe(true);
    expect(scopeOf(m, "github-web")).toBe("engine");
  });

  it("a row lacking a value says «Falta un valor», which opens the editor on that value", async () => {
    const { m, mcp } = await openStore();
    const missing = within(row(m, "pagos")).getByRole("button", { name: "Falta un valor" });
    expect(all(row(m, "sentry"), ".koe-mcp-missing")).toEqual([]);
    await click(m, missing);
    const dialog = editor(m);
    expect(m.getByRole("dialog", { name: "Editar servidor MCP" })).toBe(dialog);
    const value = within(dialog).getByLabelText("Valor") as HTMLInputElement;
    expect(document.activeElement).toBe(value);
    expect(value.type).toBe("password");
    await type(m, value, "Bearer rk_live_123");
    await click(m, within(dialog).getByRole("button", { name: "Guardar" }));
    const [saved] = calls(m, RpcMethods.McpConfigSave);
    expect(saved).toMatchObject({ projectId: P1, scope: "engine", name: "pagos" });
    expect([...saved!.definition.headers!]).toEqual([["Authorization", "Bearer rk_live_123"]]);
    expect(mcp.projectConfig(P1).own.get("pagos")?.headers?.get("Authorization")).toBe("Bearer rk_live_123");
    expect(all(row(m, "pagos"), ".koe-mcp-missing")).toEqual([]);
    expect(tab(m).textContent).not.toContain("rk_live_123");
  });

  it("a server some agents skip says so in one line", async () => {
    const { m } = await openStore();
    expect(one(row(m, "events"), ".koe-mcp-skipping").textContent).toBe("Las sesiones de Codex no lo reciben: no admiten servidores SSE.");
    expect(all(row(m, "github"), ".koe-mcp-skipping")).toEqual([]);
  });

  it("«Guardar en el proyecto» is one call to the engine, which moves a local server to the project's own store and drops its local copies", async () => {
    const { m, mcp } = await openStore();
    await click(m, within(await menu(m, "aws")).getByRole("menuitem", { name: "Guardar en el proyecto" }));
    expect(calls(m, RpcMethods.McpConfigSaveToProject)).toEqual([{ projectId: P1, name: "aws" }]);
    expect(calls(m, RpcMethods.McpConfigSave)).toEqual([]);
    expect(calls(m, RpcMethods.McpConfigRemove)).toEqual([]);
    expect([...mcp.projectConfig(P1).own.get("aws")!.env!]).toEqual([["AWS_PROFILE", "dev"]]);
    expect(mcp.projectConfig(P1).local.has("aws")).toBe(false);
    expect(groups(m).engine).toEqual(["aws", "pagos", "sentry"]);
    expect(all(row(m, "aws"), ".koe-mcp-local-note")).toEqual([]);
    expect(within(tab(m)).getByRole("status").textContent).toContain("Los cambios se aplican al reiniciar las sesiones.");
  });

  it("when the local copy cannot be removed, the row stays marked and «Guardar en el proyecto» removes it on a second try", async () => {
    const { m, mcp } = await openStore();
    mcp.failNext("claude mcp remove: exit status 1: Error: something went wrong");
    await click(m, within(await menu(m, "aws")).getByRole("menuitem", { name: "Guardar en el proyecto" }));
    expect(m.getByRole("alert").textContent).toContain("local copy is still in Claude Code's configuration");
    expect(mcp.projectConfig(P1).own.has("aws")).toBe(true);
    expect(mcp.projectConfig(P1).local.has("aws")).toBe(true);
    expect(groups(m).engine).toEqual(["aws", "pagos", "sentry"]);
    expect(one(row(m, "aws"), ".koe-mcp-local-note").textContent).toBe("En la configuración de Claude Code de esta carpeta");
    await click(m, within(await menu(m, "aws")).getByRole("menuitem", { name: "Guardar en el proyecto" }));
    expect(calls(m, RpcMethods.McpConfigSaveToProject)).toEqual([
      { projectId: P1, name: "aws" },
      { projectId: P1, name: "aws" },
    ]);
    expect(mcp.projectConfig(P1).local.has("aws")).toBe(false);
    expect(all(row(m, "aws"), ".koe-mcp-local-note")).toEqual([]);
    expect(menuItems(await menu(m, "aws"))).not.toContain("Guardar en el proyecto");
  });

  it("each «i» keeps its explanation behind it", async () => {
    const { m } = await openStore();
    const info = (scope: string) => one(tab(m), `.koe-mcp-section[data-scope="${scope}"] .koe-mcp-info`);
    expect(info("engine").getAttribute("aria-label")).toBe("Más información");
    await click(m, info("engine"));
    expect(m.getByRole("dialog", { name: "Más información" }).textContent).toBe("Todas las sesiones del proyecto, con cualquier agente, los reciben al arrancar.");
    await click(m, info("engine"));
    await click(m, info("project"));
    expect(m.getByRole("dialog", { name: "Más información" }).textContent).toBe(
      "Vienen del archivo .mcp.json de la raíz del repositorio. Va con el código, así que los comparte todo el que trabaja en él.",
    );
    await click(m, info("project"));
    expect(all(tab(m), ".koe-mcp-info")).toHaveLength(2);
  });

  it("removes one of the project's own from its store", async () => {
    const { m, mcp } = await openStore();
    await click(m, within(await menu(m, "sentry")).getByRole("menuitem", { name: "Eliminar" }));
    await click(m, within(m.getByRole("alertdialog")).getByRole("button", { name: "Eliminar" }));
    expect(calls(m, RpcMethods.McpConfigRemove)).toEqual([{ projectId: P1, scope: "engine", name: "sentry" }]);
    expect(mcp.projectConfig(P1).own.has("sentry")).toBe(false);
  });
});
