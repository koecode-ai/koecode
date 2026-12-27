/*
 * The knowledge base painted in the window, against the fake engine
 * with this package's knowledge domain: the list of the Contexto tab after the pinned context, the
 * reader, the editor and «Añadir», and Koe's Conocimiento tab with the engine's global entries.
 */
import { FakeEngine, KoeWireFixtures, readParams } from "@koe/testing";
import { type KnowledgeEntry, type Project, type RpcMethod, RpcMethods, type Session } from "@koecode/koewire";
import { act, cleanup, fireEvent, within } from "@testing-library/react";
import { afterEach, describe, expect, it, vi } from "vitest";
import { KnowledgeDraft } from "../src/index";
import { type FakeKnowledge, type FakeKnowledgeDoc, fakeKnowledge, fakeProject } from "../src/testing";
import { type Mounted, all, mountApp, one, textsOf } from "./support";

const P1 = "11111111-1111-4111-8111-111111111111";
const S_MAIN = "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa";
const S_OTHER = "bbbbbbbb-bbbb-4bbb-8bbb-bbbbbbbbbbbb";
const S_KOE = "cccccccc-cccc-4ccc-8ccc-cccccccccccc";
const K1 = "6b0e0000-0000-4000-8000-0000000000a1";
const K2 = "6b0e0000-0000-4000-8000-0000000000a2";
const G1 = "6b0e0000-0000-4000-8000-0000000000b1";
const NOW = Date.UTC(2026, 10, 16, 12);

function entry(id: string, o: Partial<KnowledgeEntry> = {}): KnowledgeEntry {
  return {
    id,
    kind: "procedure",
    slug: "publicar-una-version",
    title: "Publicar una versión",
    description: "Cuándo y cómo se publica",
    tags: [],
    createdAt: NOW - 86_400_000,
    updatedAt: NOW - 3 * 3600_000,
    author: "user",
    reviewed: true,
    ...o,
  };
}

const doc = (e: KnowledgeEntry, body = "", files: readonly string[] = []): FakeKnowledgeDoc => ({ entry: e, body, files });

function project(o: Partial<Project> = {}): Project {
  return { ...KoeWireFixtures.project(P1, { name: "koecode app", color: "blue" }), icon: "folder.fill", rootDirectory: "/home/ana/koecode", mainSessionId: S_MAIN, context: "Qué es", ...o };
}

function sessions(): Session[] {
  return [
    KoeWireFixtures.session(S_MAIN, { name: "main", projectId: P1, sortOrder: 0 }),
    KoeWireFixtures.session(S_OTHER, { name: "web", projectId: P1, sortOrder: 1 }),
    { ...KoeWireFixtures.session(S_KOE, { name: "Koe", sortOrder: 2 }), role: "orchestrator" },
  ];
}

function seed(): Record<string, FakeKnowledgeDoc[]> {
  return {
    [P1]: [
      doc(entry(K1, { tags: ["release", "app"] }), "# Pasos\n\n1. **Subir** la versión", ["checklist.md", "notas/firmas.txt"]),
      doc(entry(K2, { kind: "note", slug: "por-que-tauri", title: "por qué Tauri", description: "La decisión y su porqué", author: "session", authorSession: "web", reviewed: false, updatedAt: NOW - 60_000 }), "Porque **sí**."),
    ],
    global: [doc(entry(G1, { slug: "estilo", title: "Estilo de los commits", description: "Cómo se escriben", author: "orchestrator", reviewed: false }), "Sin Co-Authored-By.")],
  };
}

let mounted: Mounted | null = null;
let knowledge: FakeKnowledge;
afterEach(() => {
  vi.useRealTimers();
  cleanup();
  mounted?.stop();
  mounted = null;
});

async function mount(): Promise<Mounted> {
  knowledge = fakeKnowledge(seed());
  const engine = new FakeEngine({
    name: "este-equipo",
    projects: [project()],
    sessions: sessions(),
    domains: [knowledge, fakeProject()],
    clock: () => Date.now(),
  });
  vi.useFakeTimers({ toFake: ["Date"], now: NOW });
  mounted = await mountApp(engine);
  return mounted;
}

const calls = <P,>(m: Mounted, method: RpcMethod<P, unknown>): P[] =>
  m.engine.calls.filter((call) => call.rpc.method === method.name).map((call) => readParams(method, call.rpc.params));
const detail = (m: Mounted) => one(m.container, ".koe-knowledge-detail");
const row = (m: Mounted, id: string) => one(m.container, `.koe-knowledge-entry[data-entry="${id}"]`);
const button = (container: HTMLElement, name: string) => within(container).getByRole("button", { name });
const field = (m: Mounted, name: string) => within(detail(m)).getByLabelText(name) as HTMLInputElement;

async function click(m: Mounted, element: HTMLElement): Promise<void> {
  fireEvent.click(element);
  await m.settle();
}

async function type(m: Mounted, element: HTMLElement, value: string): Promise<void> {
  fireEvent.change(element, { target: { value } });
  await m.settle();
}

async function select(m: Mounted, id: string): Promise<void> {
  await click(m, within(row(m, id)).getByRole("button"));
}

async function addNew(m: Mounted, kind: "Nuevo procedimiento" | "Nueva nota"): Promise<void> {
  await click(m, button(m.container, "Añadir"));
  await click(m, within(document.body).getByRole("menuitem", { name: kind }));
}

describe("the knowledge base of the Contexto tab", () => {
  it("lists the project's entries after the context: kind, title, description, tags, the dot, author and date", async () => {
    const m = await mount();
    await m.open(S_MAIN, "context");
    expect(calls(m, RpcMethods.KnowledgeList)).toEqual([{ scope: "project", projectId: P1 }]);
    // The context first, then the entries by title, case ignored.
    expect(all(m.container, ".koe-knowledge-row").map((li) => li.getAttribute("data-pinned") ?? li.getAttribute("data-entry"))).toEqual(["true", K2, K1]);
    expect(textsOf(m.container, ".koe-knowledge-entry .koe-knowledge-row-name")).toEqual(["por qué Tauri", "Publicar una versión"]);

    const note = row(m, K2);
    expect(one(note, ".koe-knowledge-kind").getAttribute("aria-label")).toBe("Nota");
    expect(one(note, ".koe-knowledge-row-summary").textContent).toBe("La decisión y su porqué");
    expect(one(note, ".koe-knowledge-unreviewed").getAttribute("aria-label")).toBe("Sin revisar");
    expect(one(note, ".koe-knowledge-byline").textContent).toBe("web · hace 1 minuto");
    const procedure = row(m, K1);
    expect(one(procedure, ".koe-knowledge-kind").getAttribute("aria-label")).toBe("Procedimiento");
    expect(one(procedure, ".koe-knowledge-tags").textContent).toBe("release, app");
    expect(all(procedure, ".koe-knowledge-unreviewed")).toEqual([]);
    expect(one(procedure, ".koe-knowledge-byline").textContent).toBe("Tú · hace 3 horas");
    expect(all(m.container, ".koe-knowledge-footnote")).toEqual([]);

    // Another client's changes arrive by events: a new entry in its place, a removed one gone.
    await act(async () => {
      knowledge.upsert(P1, doc(entry("6b0e0000-0000-4000-8000-0000000000a3", { slug: "arrancar", title: "Arrancar el motor", author: "orchestrator", updatedAt: NOW }), "x"));
      m.engine.emit({ type: "knowledge.removed", scope: "project", projectId: P1, entryId: K2 });
    });
    await m.settle();
    expect(textsOf(m.container, ".koe-knowledge-entry .koe-knowledge-row-name")).toEqual(["Arrancar el motor", "Publicar una versión"]);
    expect(one(m.container, ".koe-knowledge-entry .koe-knowledge-byline").textContent).toBe("Koe · ahora");
    expect(calls(m, RpcMethods.KnowledgeList).length).toBe(1);
  });

  it("reads an entry: kind, skill, tags, last change, the body of knowledge.get and its files", async () => {
    const m = await mount();
    await m.open(S_MAIN, "context");
    await select(m, K1);
    expect(calls(m, RpcMethods.KnowledgeGet)).toEqual([{ scope: "project", projectId: P1, entryId: K1 }]);
    const d = detail(m);
    expect(one(d, "h3").textContent).toBe("Publicar una versión");
    expect(one(d, ".koe-knowledge-detail-summary").textContent).toBe("Cuándo y cómo se publica");
    expect(one(d, ".koe-knowledge-kind-badge").textContent).toBe("Procedimiento");
    expect(one(d, ".koe-knowledge-skill").textContent).toBe("/project:publicar-una-version");
    expect(one(d, ".koe-knowledge-tags").textContent).toBe("release, app");
    expect(one(d, ".koe-knowledge-change").textContent).toBe("Cambiada hace 3 horas por ti");
    expect(one(d, ".koe-knowledge-document h1").textContent).toBe("Pasos");
    expect(one(d, ".koe-knowledge-document strong").textContent).toBe("Subir");
    expect(textsOf(d, ".koe-knowledge-files li")).toEqual(["checklist.md", "notas/firmas.txt"]);
    expect(all(d, ".koe-knowledge-review")).toEqual([]);
    expect(row(m, K1).getAttribute("aria-current")).toBe("true");
  });

  it("marks an unreviewed entry as reviewed, turns it into a procedure, and deletes it after asking", async () => {
    const m = await mount();
    await m.open(S_MAIN, "context");
    await select(m, K2);
    expect(one(detail(m), ".koe-knowledge-kind-badge").textContent).toBe("Nota");
    expect(all(detail(m), ".koe-knowledge-skill")).toEqual([]);
    expect(one(detail(m), ".koe-knowledge-change").textContent).toBe("Cambiada hace 1 minuto por la sesión «web»");
    expect(one(detail(m), ".koe-knowledge-review").textContent).toContain("La escribió la sesión «web» y aún no la has revisado.");

    await click(m, button(detail(m), "Marcar como revisada"));
    expect(calls(m, RpcMethods.KnowledgeMarkReviewed)).toEqual([{ scope: "project", projectId: P1, entryId: K2 }]);
    expect(all(detail(m), ".koe-knowledge-review")).toEqual([]);
    expect(all(row(m, K2), ".koe-knowledge-unreviewed")).toEqual([]);

    await click(m, button(detail(m), "Más acciones"));
    await click(m, within(document.body).getByRole("menuitem", { name: "Convertir en procedimiento" }));
    expect(calls(m, RpcMethods.KnowledgeSetKind)).toEqual([{ scope: "project", projectId: P1, entryId: K2, kind: "procedure" }]);
    expect(one(detail(m), ".koe-knowledge-kind-badge").textContent).toBe("Procedimiento");
    expect(one(detail(m), ".koe-knowledge-skill").textContent).toBe("/project:por-que-tauri");

    await click(m, button(detail(m), "Más acciones"));
    await click(m, within(document.body).getByRole("menuitem", { name: "Eliminar" }));
    const confirm = within(document.body).getByRole("alertdialog", { name: "¿Eliminar «por qué Tauri»?" });
    expect(confirm.textContent).toContain("Se moverá a la Papelera y los agentes dejarán de verla.");
    await click(m, within(confirm).getByRole("button", { name: "Cancelar" }));
    expect(calls(m, RpcMethods.KnowledgeDelete)).toEqual([]);
    await click(m, button(detail(m), "Más acciones"));
    await click(m, within(document.body).getByRole("menuitem", { name: "Eliminar" }));
    await click(m, within(within(document.body).getByRole("alertdialog")).getByRole("button", { name: "Eliminar" }));
    expect(calls(m, RpcMethods.KnowledgeDelete)).toEqual([{ scope: "project", projectId: P1, entryId: K2 }]);
    expect(all(m.container, `.koe-knowledge-entry[data-entry="${K2}"]`)).toEqual([]);
    // Back to the pinned context.
    expect(one(m.container, ".koe-context-pane")).toBeTruthy();
  });

  it("adds a procedure with knowledge.save and selects it; an error of the engine is said in place", async () => {
    const m = await mount();
    await m.open(S_MAIN, "context");
    await addNew(m, "Nuevo procedimiento");
    expect(one(m.container, ".koe-knowledge-new-row .koe-knowledge-row-name").textContent).toBe("Nuevo procedimiento");
    expect(one(m.container, ".koe-knowledge-new-row .koe-knowledge-row-summary").textContent).toBe("Sin guardar");
    expect(one(detail(m), "h3").textContent).toBe("Nuevo procedimiento");
    expect(button(detail(m), "Guardar").hasAttribute("disabled")).toBe(true);

    await type(m, field(m, "Título"), "Arrancar el motor");
    expect(one(detail(m), ".koe-knowledge-help").textContent).toContain("/project:arrancar-el-motor");
    await type(m, field(m, "Descripción"), "Cuando no responde");
    await type(m, field(m, "Etiquetas"), "motor,  linux , ");
    expect(button(detail(m), "Guardar").hasAttribute("disabled")).toBe(true);
    await type(m, field(m, "Contenido (Markdown)"), "Primero **esto**.");
    // A slug another entry has: the engine refuses it and the editor stays, with why.
    await type(m, field(m, "Identificador"), "publicar-una-version");
    await click(m, button(detail(m), "Guardar"));
    expect(calls(m, RpcMethods.KnowledgeSave)).toEqual([
      { id: expect.any(String) as string, scope: "project", projectId: P1, kind: "procedure", slug: "publicar-una-version", title: "Arrancar el motor", description: "Cuando no responde", tags: ["motor", "linux"], body: "Primero **esto**." },
    ]);
    expect(within(detail(m)).getByRole("alert").textContent).toBe("Ha cambiado mientras tanto. Vuelve a intentarlo.");
    expect(field(m, "Título").value).toBe("Arrancar el motor");

    await type(m, field(m, "Identificador"), "");
    await click(m, button(detail(m), "Guardar"));
    expect(calls(m, RpcMethods.KnowledgeSave)[1]).toEqual({ id: expect.any(String) as string, scope: "project", projectId: P1, kind: "procedure", title: "Arrancar el motor", description: "Cuando no responde", tags: ["motor", "linux"], body: "Primero **esto**." });
    const saved = knowledge.docs(P1).find((d) => d.entry.title === "Arrancar el motor")!;
    expect(row(m, saved.entry.id).getAttribute("aria-current")).toBe("true");
    expect(all(m.container, ".koe-knowledge-new-row")).toEqual([]);
    expect(one(detail(m), ".koe-knowledge-document strong").textContent).toBe("esto");
    expect(one(detail(m), ".koe-knowledge-skill").textContent).toBe("/project:arrancar-el-motor");
  });

  it("edits an entry sending only what changed, warns of a change made meanwhile with «Usar la nueva», and asks before discarding", async () => {
    const m = await mount();
    await m.open(S_MAIN, "context");
    await select(m, K1);
    await click(m, button(detail(m), "Editar"));
    expect(one(detail(m), "h3").textContent).toBe("Editar entrada");
    expect(field(m, "Etiquetas").value).toBe("release, app");
    expect(field(m, "Identificador").value).toBe("publicar-una-version");
    expect(within(detail(m)).getByRole("radio", { name: "Procedimiento" }).getAttribute("aria-checked")).toBe("true");
    await type(m, field(m, "Título"), "Publicar");
    expect(all(row(m, K1), ".koe-knowledge-editing").length).toBe(1);

    // An agent saves it meanwhile.
    await act(async () => {
      knowledge.upsert(P1, doc(entry(K1, { title: "Publicar (v2)", updatedAt: Date.now(), author: "orchestrator", reviewed: false }), "Cuerpo nuevo"));
    });
    await m.settle();
    expect(within(detail(m)).getByRole("alert").textContent).toContain("Esta entrada ha cambiado mientras la editabas.");
    expect(field(m, "Título").value).toBe("Publicar");
    await click(m, button(detail(m), "Usar la nueva"));
    expect(field(m, "Título").value).toBe("Publicar (v2)");
    expect(field(m, "Contenido (Markdown)").value).toBe("Cuerpo nuevo");
    expect(within(detail(m)).queryByRole("alert")).toBeNull();

    // Going to another item with changes asks first; «Seguir editando» keeps them.
    await type(m, field(m, "Descripción"), "Otra descripción");
    await select(m, K2);
    const confirm = within(document.body).getByRole("alertdialog", { name: "¿Descartar los cambios?" });
    await click(m, within(confirm).getByRole("button", { name: "Seguir editando" }));
    expect(field(m, "Descripción").value).toBe("Otra descripción");

    await click(m, within(detail(m)).getByRole("radio", { name: "Nota" }));
    await click(m, button(detail(m), "Guardar"));
    // Neither the slug nor the body changed: they are not sent.
    expect(calls(m, RpcMethods.KnowledgeSave)).toEqual([{ scope: "project", projectId: P1, entryId: K1, kind: "note", title: "Publicar (v2)", description: "Otra descripción", tags: [] }]);
    expect(one(detail(m), ".koe-knowledge-kind-badge").textContent).toBe("Nota");
    expect(one(detail(m), ".koe-knowledge-detail-summary").textContent).toBe("Otra descripción");

    // Cancelar with changes asks; «Descartar» leaves the stored entry.
    await click(m, button(detail(m), "Editar"));
    await type(m, field(m, "Título"), "Tirar esto");
    await click(m, button(detail(m), "Cancelar"));
    await click(m, within(within(document.body).getByRole("alertdialog")).getByRole("button", { name: "Descartar" }));
    expect(one(detail(m), "h3").textContent).toBe("Publicar (v2)");
    expect(calls(m, RpcMethods.KnowledgeSave).length).toBe(1);
  });

  it("keeps an entry's unsaved changes across tabs and sessions of the project", async () => {
    const m = await mount();
    await m.open(S_MAIN, "context");
    await addNew(m, "Nueva nota");
    await type(m, field(m, "Título"), "A medias");
    await m.open(S_MAIN, "tasks");
    await m.open(S_OTHER, "context");
    expect(field(m, "Título").value).toBe("A medias");
    expect(within(detail(m)).getByRole("radio", { name: "Nota" }).getAttribute("aria-checked")).toBe("true");
    expect(one(m.container, ".koe-knowledge-new-row .koe-knowledge-row-name").textContent).toBe("A medias");
  });
});

describe("Koe's Conocimiento tab", () => {
  it("is only on Koe's session, with the global knowledge of its engine and the same reader and editor", async () => {
    const m = await mount();
    await m.open(S_MAIN, "agent");
    expect(all(m.container, '.koe-session-rail [data-tab="knowledge"]')).toEqual([]);
    await m.open(S_KOE, "agent");
    expect(all(m.container, '.koe-session-rail [data-tab="knowledge"]').map((tab) => tab.getAttribute("aria-label"))).toEqual(["Conocimiento"]);
    // Koe has no project: no Contexto.
    expect(all(m.container, '.koe-session-rail [data-tab="context"]')).toEqual([]);

    await m.open(S_KOE, "knowledge");
    // The project screens' header: its symbol, title and line, and its page of the guide.
    const header = one(m.container, ".koe-knowledge-tab .koe-screen-header");
    expect(one(header, "h2").textContent).toBe("Conocimiento global");
    expect(header.dataset.guidePage).toBe("knowledge");
    expect(calls(m, RpcMethods.KnowledgeList)).toEqual([{ scope: "global" }]);
    expect(textsOf(m.container, ".koe-knowledge-entry .koe-knowledge-row-name")).toEqual(["Estilo de los commits"]);
    // No pinned row: the first entry is read.
    expect(all(m.container, '.koe-knowledge-row[data-pinned]')).toEqual([]);
    expect(one(detail(m), ".koe-knowledge-skill").textContent).toBe("/global:estilo");
    expect(one(detail(m), ".koe-knowledge-review").textContent).toContain("La escribió Koe y aún no la has revisado.");

    await addNew(m, "Nueva nota");
    await type(m, field(m, "Título"), "Idioma");
    await type(m, field(m, "Descripción"), "Siempre en español");
    await type(m, field(m, "Contenido (Markdown)"), "Textos localizados.");
    await click(m, button(detail(m), "Guardar"));
    expect(calls(m, RpcMethods.KnowledgeSave)).toEqual([{ id: expect.any(String) as string, scope: "global", kind: "note", title: "Idioma", description: "Siempre en español", tags: [], body: "Textos localizados." }]);
    expect(knowledge.docs("global").map((d) => d.entry.title)).toEqual(["Estilo de los commits", "Idioma"]);
    expect(knowledge.docs(P1).length).toBe(2);
  });
});

describe("the knowledge draft", () => {
  it("derives the slug from the title as the engine does", () => {
    expect(KnowledgeDraft.slugFrom("Publicar una versión")).toBe("publicar-una-version");
    expect(KnowledgeDraft.slugFrom("  ¿Por qué Tauri?  ")).toBe("por-que-tauri");
    expect(KnowledgeDraft.slugFrom("a".repeat(70))).toBe("a".repeat(64));
  });
});
