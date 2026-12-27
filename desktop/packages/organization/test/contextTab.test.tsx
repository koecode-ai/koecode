/*
 * The Contexto tab painted in the window, against the
 * fake engine with this package's project and knowledge domains: the screen's header with its «?», no project card
 * and no explanations (4c2f90af), and the pinned context with its editor.
 */
import { FakeEngine, KoeWireFixtures, readParams } from "@koe/testing";
import { type Project, type RpcMethod, RpcMethods, type Session } from "@koecode/koewire";
import { act, cleanup, fireEvent, within } from "@testing-library/react";
import { afterEach, describe, expect, it, vi } from "vitest";
import { fakeKnowledge, fakeProject } from "../src/testing";
import { type Mounted, all, mountApp, one } from "./support";

const P1 = "11111111-1111-4111-8111-111111111111";
const S_MAIN = "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa";
const S_OTHER = "bbbbbbbb-bbbb-4bbb-8bbb-bbbbbbbbbbbb";
const S_LOOSE = "cccccccc-cccc-4ccc-8ccc-cccccccccccc";
const ROOT = "/home/ana/koecode";

function project(o: Partial<Project> = {}): Project {
  return { ...KoeWireFixtures.project(P1, { name: "koecode app", color: "blue" }), icon: "folder.fill", rootDirectory: ROOT, mainSessionId: S_MAIN, ...o };
}

function sessions(): Session[] {
  return [
    KoeWireFixtures.session(S_MAIN, { name: "main", projectId: P1, sortOrder: 0 }),
    KoeWireFixtures.session(S_OTHER, { name: "web", projectId: P1, sortOrder: 1, status: "stopped" }),
    KoeWireFixtures.session(S_LOOSE, { name: "suelta", sortOrder: 2 }),
  ];
}

let mounted: Mounted | null = null;
afterEach(() => {
  cleanup();
  mounted?.stop();
  mounted = null;
});

async function mount(o: { project?: Project; now?: number } = {}): Promise<Mounted> {
  const engine = new FakeEngine({
    name: "este-equipo",
    projects: [o.project ?? project()],
    sessions: sessions(),
    domains: [fakeKnowledge(), fakeProject()],
    ...(o.now === undefined ? {} : { clock: () => o.now! }),
  });
  mounted = await mountApp(engine);
  return mounted;
}

const calls = <P,>(m: Mounted, method: RpcMethod<P, unknown>): P[] =>
  m.engine.calls.filter((call) => call.rpc.method === method.name).map((call) => readParams(method, call.rpc.params));
const pane = (m: Mounted) => one(m.container, ".koe-context-pane");
const button = (container: HTMLElement, name: string) => within(container).getByRole("button", { name });

async function click(m: Mounted, element: HTMLElement): Promise<void> {
  fireEvent.click(element);
  await m.settle();
}

describe("the Contexto tab", () => {
  it("is in the sessions of a project, on an engine with the project's context or knowledge", async () => {
    const m = await mount();
    await m.open(S_MAIN, "agent");
    expect(all(m.container, '.koe-session-rail [data-tab="context"]').map((tab) => tab.getAttribute("aria-label"))).toEqual(["Contexto"]);
    await m.open(S_LOOSE, "agent");
    expect(all(m.container, '.koe-session-rail [data-tab="context"]')).toEqual([]);
  });

  it("heads the tab with the screen's title and «?» only: no project card, no explanations, no footnote", async () => {
    const m = await mount();
    await m.open(S_MAIN, "context");
    const screen = one(m.container, ".koe-context-tab > .koe-screen-header");
    expect(one(screen, "h2").textContent).toBe("Contexto");
    expect(screen.dataset.guidePage).toBe("knowledge");
    // The project is customized from its row in the sidebar.
    expect(all(m.container, ".koe-project-header")).toEqual([]);
    expect(within(m.container).queryByRole("button", { name: "Personalizar" })).toBeNull();
    expect(all(m.container, ".koe-context-explanation, .koe-knowledge-footnote")).toEqual([]);
    expect(m.container.textContent).not.toContain("Se añade a las instrucciones");
    expect(m.container.textContent).not.toContain("pestaña «Conocimiento» de Koe");
    // No entries: «Sin entradas» and «Añadir», nothing more.
    expect(one(m.container, ".koe-knowledge-list-empty").textContent).toBe("Sin entradas");
    expect(button(one(m.container, ".koe-knowledge-section-title"), "Añadir")).toBeTruthy();
  });

  it("pins the context first, in Markdown, with its last change", async () => {
    const now = Date.UTC(2026, 10, 16, 12);
    const m = await mount({
      project: project({ context: "# Qué es\n\nUna **app**.", contextUpdatedAt: now - 2 * 3600_000, contextUpdatedBy: "session", contextUpdatedBySession: S_OTHER }),
    });
    vi.useFakeTimers({ toFake: ["Date"], now });
    try {
      await m.open(S_MAIN, "context");
      const rows = all(m.container, ".koe-knowledge-list > li");
      expect(rows[0]?.getAttribute("data-pinned")).toBe("true");
      expect(one(rows[0]!, ".koe-knowledge-row-summary").textContent).toBe("Qué es el proyecto. Se carga entero en cada sesión.");
      expect(one(pane(m), ".koe-context-document h1").textContent).toBe("Qué es");
      expect(one(pane(m), ".koe-context-document strong").textContent).toBe("app");
      expect(one(pane(m), ".koe-context-change").textContent).toBe("Cambiado hace 2 horas por la sesión «web»");
    } finally {
      vi.useRealTimers();
    }
  });

  it("edits the context with Guardar, says how many running sessions keep the old one, and shows who changed it", async () => {
    const m = await mount({ project: project({ context: "Antes" }) });
    await m.open(S_MAIN, "context");
    await click(m, button(pane(m), "Editar"));
    const editor = within(pane(m)).getByRole("textbox", { name: "Contexto del proyecto" });
    expect((editor as HTMLTextAreaElement).value).toBe("Antes");
    expect(button(pane(m), "Guardar").hasAttribute("disabled")).toBe(true);
    fireEvent.change(editor, { target: { value: "  Después  " } });
    await m.settle();
    expect(one(pane(m), ".koe-context-count").textContent).toBe("7 / 8000 caracteres");
    await click(m, button(pane(m), "Guardar"));
    expect(calls(m, RpcMethods.ProjectSetContext)).toEqual([{ projectId: P1, context: "  Después  " }]);
    // Only the main session runs.
    expect(within(pane(m)).getByRole("status").textContent).toBe("Guardado. Una sesión abierta sigue con el contexto anterior hasta que se cierre y se vuelva a abrir.");
    expect(one(pane(m), ".koe-context-document").textContent).toBe("Después");
    expect(one(pane(m), ".koe-context-change").textContent).toBe("Cambiado ahora por ti");
  });

  it("keeps a draft across tabs and sessions, warns of a change made meanwhile, and asks before discarding", async () => {
    const m = await mount({ project: project({ context: "Uno" }) });
    await m.open(S_MAIN, "context");
    await click(m, button(pane(m), "Editar"));
    fireEvent.change(within(pane(m)).getByRole("textbox"), { target: { value: "Uno y dos" } });
    await m.settle();
    expect(all(m.container, ".koe-context-row .koe-knowledge-editing").length).toBe(1);

    await m.open(S_MAIN, "tasks");
    await m.open(S_OTHER, "context");
    expect((within(pane(m)).getByRole("textbox") as HTMLTextAreaElement).value).toBe("Uno y dos");

    // Koe changes it meanwhile.
    await act(async () => {
      m.engine.upsertProject({ ...project({ context: "Tres" }), rev: 5, contextUpdatedBy: "orchestrator", contextUpdatedAt: Date.now() });
    });
    await m.settle();
    expect(within(pane(m)).getByRole("alert").textContent).toContain("El contexto ha cambiado mientras lo editabas.");
    expect(one(pane(m), ".koe-context-change").textContent).toBe("Cambiado ahora por Koe");

    await click(m, button(pane(m), "Cancelar"));
    const confirm = within(document.body).getByRole("alertdialog", { name: "¿Descartar los cambios?" });
    await click(m, within(confirm).getByRole("button", { name: "Seguir editando" }));
    expect((within(pane(m)).getByRole("textbox") as HTMLTextAreaElement).value).toBe("Uno y dos");
    await click(m, button(pane(m), "Usar el nuevo"));
    expect((within(pane(m)).getByRole("textbox") as HTMLTextAreaElement).value).toBe("Tres");
    // Without changes, Cancelar asks nothing.
    await click(m, button(pane(m), "Cancelar"));
    expect(within(document.body).queryByRole("alertdialog")).toBeNull();
    expect(one(pane(m), ".koe-context-document").textContent).toBe("Tres");
    expect(calls(m, RpcMethods.ProjectSetContext)).toEqual([]);
  });

  it("invites to write a context the project does not have, and offers no edit without its engine", async () => {
    const m = await mount({ project: project() });
    await m.open(S_MAIN, "context");
    expect(one(pane(m), ".koe-context-empty-title").textContent).toBe("Este proyecto aún no tiene contexto");
    // The icon, the title and «Escribir el contexto»: no paragraph.
    expect(pane(m).textContent).not.toContain("Admite Markdown");
    expect(one(m.container, ".koe-context-row .koe-knowledge-row-summary").textContent).toBe("Sin escribir");
    await click(m, button(pane(m), "Escribir el contexto"));
    fireEvent.change(within(pane(m)).getByRole("textbox"), { target: { value: "# Nuevo" } });
    await click(m, button(pane(m), "Guardar"));
    expect(one(pane(m), ".koe-context-document h1").textContent).toBe("Nuevo");
    // Nobody else runs: no word of other sessions.
    expect(within(pane(m)).getByRole("status").textContent).toBe("Guardado. Una sesión abierta sigue con el contexto anterior hasta que se cierre y se vuelva a abrir.");
    m.stop();
    cleanup();

    const readOnly = await mount({ project: project({ context: "Solo leer" }) });
    await readOnly.open(S_MAIN, "context");
    expect(button(pane(readOnly), "Editar").hasAttribute("disabled")).toBe(false);
    readOnly.engine.dropConnections();
    await readOnly.settle();
    expect(button(pane(readOnly), "Editar").hasAttribute("disabled")).toBe(true);
  });
});
