/*
 * The recipes search in three variants and Claude Code's thumbnail session, each in three moments.
 *
 * The content is the Apple apps' (apple/Shared/Models/DemoThread.swift), written as the engine's KoeWire chat items in
 * their JSON and read with the client's codec: the fake engine serves them through `chat.history`, so the app turns
 * them into entries with `ChatEntry.from`, the one conversion of the live chat and the history. Everything in it is
 * invented.
 */
import { OWN_ENGINE_ID } from "@koe/koewire-client";
import { type Language, languageOf } from "@koe/texts";
import { KoeWireFixtures } from "@koe/testing";
import { ChatItem, PendingPermission, type Session, jsonRead } from "@koecode/koewire";
import { SAMPLE_NOW } from "./clock";
import type { ScreenContext } from "./harness";
import type { SampleWorld } from "./sample";
import type { ScreenEntry } from "./screens";

export type ThreadAgent = "acp" | "failure" | "long" | "claude";
export type ThreadMoment = "working" | "permission" | "done";

export const THREAD_AGENTS: readonly ThreadAgent[] = ["acp", "failure", "long", "claude"];
export const THREAD_MOMENTS: readonly ThreadMoment[] = ["working", "permission", "done"];

/** The project of the thread's sessions, and its one session, whose agent each screen sets. */
export const RECIPES = "0b17a2c4-6666-4c1e-8a11-0000000000f6";
export const RECIPES_MAIN = "5e55a000-0000-4000-8000-000000000020";
export const RECIPES_ROOT = "/home/sam/code/recetas";

/**
 * When the moment's turn starts. The finished turn runs from 9:33 to 9:37 of the sample's day (the harness runs in
 * UTC); a turn at work started 62 s ago, so its line reads «Trabajando · 1 min 2 s»; the turn waiting on its
 * permission started before its last item, so nothing of it is in the future.
 */
export function turnStart(moment: ThreadMoment): number {
  const day = new Date(SAMPLE_NOW);
  switch (moment) {
    case "done":
      return Date.UTC(day.getUTCFullYear(), day.getUTCMonth(), day.getUTCDate(), 9, 33, 0);
    case "working":
      return SAMPLE_NOW - 62_000;
    case "permission":
      return SAMPLE_NOW - 140_000;
  }
}

/** A chat item as the engine sends it, `at` seconds after the turn's start, in KoeWire's JSON. */
interface Item {
  readonly at: number;
  readonly json: Record<string, unknown>;
}

/** A diff as KoeWire's `Diff`: each hunk's ranges and its unified lines. */
interface DiffSpec {
  readonly file: string;
  readonly isNew?: boolean;
  readonly hunks: readonly [number, number, number, number, readonly string[]][];
}

const additions = (diff: DiffSpec) => diff.hunks.flatMap((h) => h[4]).filter((l) => l.startsWith("+")).length;
const deletions = (diff: DiffSpec) => diff.hunks.flatMap((h) => h[4]).filter((l) => l.startsWith("-")).length;

function diffJSON(diff: DiffSpec): Record<string, unknown> {
  return {
    file_path: diff.file,
    is_new_file: diff.isNew ?? false,
    truncated: false,
    hunks: diff.hunks.map(([oldStart, oldLines, newStart, newLines, lines]) => ({ old_start: oldStart, old_lines: oldLines, new_start: newStart, new_lines: newLines, lines })),
  };
}

const user = (id: string, at: number, text: string): Item => ({ at, json: { id, kind: "user", user: { text, voice: false, delivery: "delivered" } } });
const assistant = (id: string, at: number, text: string): Item => ({ at, json: { id, kind: "assistant", assistant: { text } } });
const thought = (id: string, at: number, ms: number, text: string): Item => ({ at, json: { id, kind: "thought", thought: { text, duration_ms: ms } } });
const plan = (at: number, entries: readonly Record<string, unknown>[]): Item => ({ at, json: { id: "plan-1", kind: "plan", plan: { entries } } });

interface ToolSpec {
  readonly name: string;
  readonly kind: string;
  readonly state?: string;
  readonly input?: Record<string, unknown>;
  readonly locations?: readonly string[];
  readonly line?: number;
  readonly output?: { text: string; exit_code?: number };
  readonly ms?: number;
  readonly diff?: DiffSpec;
}

function tool(id: string, at: number, spec: ToolSpec): Item {
  const json: Record<string, unknown> = { tool_use_id: id, name: spec.name, input: spec.input ?? {}, state: spec.state ?? "succeeded", kind: spec.kind };
  if (spec.locations !== undefined) json["locations"] = spec.locations.map((path) => (spec.line === undefined ? { path } : { path, line: spec.line }));
  if (spec.output !== undefined) json["output"] = { truncated: false, ...spec.output };
  if (spec.ms !== undefined) json["duration_ms"] = spec.ms;
  if (spec.diff !== undefined) json["diff"] = diffJSON(spec.diff);
  return { at, json: { id, kind: "tool", tool: json } };
}

/** The request to run `command`, as the engine words it, in the chat item and in the session's pending permission. */
const runMessage = (command: string) => ({ code: "permission_run", args: { command }, text: command });

function permission(id: string, at: number, toolName: string, toolUseId: string, command: string, options: readonly Record<string, unknown>[], chosen?: string): Item {
  const json: Record<string, unknown> = { request_id: `request-${id}`, tool: toolName, tool_use_id: toolUseId, options, message: runMessage(command) };
  if (chosen !== undefined) {
    json["outcome"] = "allowed";
    json["option_id"] = chosen;
  }
  return { at, json: { id, kind: "permission", permission: json } };
}

function files(at: number, changes: readonly [string, string, DiffSpec][]): Item {
  return {
    at,
    json: { id: "files-1", kind: "files", files: { files: changes.map(([path, status, diff]) => ({ path, status, additions: additions(diff), deletions: deletions(diff) })) } },
  };
}

/** The language's version of a text: the sessions speak the user's language, as the Apple apps' demo does. */
type Say = (es: string, en: string) => string;
const sayIn =
  (language: Language): Say =>
  (es, en) =>
    language === "es" ? es : en;

// --- The ACP session ------------------------------------------------------------------------------

const SEARCH = "src/api/busqueda.ts";
const LIST = "src/components/ListaBusqueda.tsx";
const SEARCH_TEST = "src/api/busqueda.test.ts";

const ACP_SEARCH_DIFF: DiffSpec = {
  file: SEARCH,
  hunks: [
    [
      12,
      6,
      12,
      12,
      [
        " export async function buscarRecetas(",
        "-  texto: string",
        "+  texto: string,",
        "+  cursor?: string,",
        "+  limite = 20",
        " ): Promise<PaginaRecetas> {",
        "-  const resultados = await db.recetas.buscar(texto)",
        "-  return { recetas: resultados }",
        "+  const resultados = await db.recetas.buscar(texto, {",
        "+    despuesDe: cursor,",
        "+    limite: limite + 1,",
        "+  })",
        "+  const hayMas = resultados.length > limite",
        "+  return { recetas: resultados.slice(0, limite), siguiente: hayMas ? resultados[limite - 1].id : undefined }",
        " }",
      ],
    ],
  ],
};

const ACP_LIST_DIFF: DiffSpec = {
  file: LIST,
  hunks: [
    [8, 2, 8, 2, ["-  const { recetas } = useBusqueda(texto)", "+  const { recetas, cargarMas, cargando } = useBusqueda(texto)", " "]],
    [
      41,
      1,
      41,
      8,
      [
        "-  return <FlatList data={recetas} renderItem={Tarjeta} />",
        "+  return (",
        "+    <FlatList",
        "+      data={recetas}",
        "+      renderItem={Tarjeta}",
        "+      onEndReached={cargarMas}",
        "+      ListFooterComponent={cargando ? <Cargando /> : null}",
        "+    />",
        "+  )",
      ],
    ],
  ],
};

const ACP_TEST_DIFF: DiffSpec = {
  file: SEARCH_TEST,
  isNew: true,
  hunks: [
    [
      0,
      0,
      1,
      18,
      [
        "+import { buscarRecetas } from './busqueda'",
        "+import { servidorDePrueba } from '../pruebas/servidor'",
        "+",
        "+test('devuelve 20 recetas y un cursor', async () => {",
        "+  servidorDePrueba.conRecetas(400)",
        "+  const pagina = await buscarRecetas('tarta')",
        "+  expect(pagina.recetas).toHaveLength(20)",
        "+  expect(pagina.siguiente).toBeDefined()",
        "+})",
        "+",
        "+test('la última página no tiene cursor', async () => {",
        "+  servidorDePrueba.conRecetas(30)",
        "+  const primera = await buscarRecetas('tarta')",
        "+  const segunda = await buscarRecetas('tarta', primera.siguiente)",
        "+  expect(segunda.recetas).toHaveLength(10)",
        "+  expect(segunda.siguiente).toBeUndefined()",
        "+})",
        "+",
      ],
    ],
  ],
};

const ACP_TEST_OUTPUT = [
  "> recetas@2.4.0 test",
  "> vitest run busqueda",
  "",
  " ✓ src/api/busqueda.test.ts (3)",
  " ✓ src/components/ListaBusqueda.test.tsx (3)",
  "",
  " Test Files  2 passed (2)",
  "      Tests  6 passed (6)",
  "   Duration  1.82s",
].join("\n");

const ACP_INSTALL = "npm install --save-dev msw";

function acpOptions(say: Say): Record<string, unknown>[] {
  return [
    { option_id: "allow_once", kind: "allow_once", name: say("Permitir una vez", "Allow once") },
    { option_id: "allow_always", kind: "allow_always", name: say("Permitir siempre «npm install»", "Always allow «npm install»") },
    { option_id: "reject_once", kind: "reject_once", name: say("Rechazar", "Reject") },
  ];
}

function acpPlan(moment: ThreadMoment, say: Say): Record<string, unknown>[] {
  const steps = [
    say("Localizar la consulta de búsqueda", "Find the search query"),
    say("Paginar el endpoint con cursor", "Paginate the endpoint with a cursor"),
    say("Cargar más al final de la lista", "Load more at the end of the list"),
    say("Añadir una prueba", "Add a test"),
    say("Pasar las pruebas", "Run the tests"),
  ];
  const done = moment === "working" ? 1 : moment === "permission" ? 3 : 5;
  return steps.map((content, index) => ({
    content,
    status: index < done ? "completed" : index === done ? "in_progress" : "pending",
    ...(index === 1 ? { priority: "high" } : {}),
  }));
}

function command(id: string, at: number, name: string, text: string, exit = 0, ms = 6_000): Item {
  return tool(id, at, { name, kind: "execute", state: exit === 0 ? "succeeded" : "failed", input: { command: name }, output: { text, exit_code: exit }, ms });
}

function edit(id: string, at: number, file: string, before: string, after: string): Item {
  return tool(id, at, { name: file, kind: "edit", locations: [file], line: 12, ms: 1_000, diff: { file, hunks: [[12, 1, 12, 1, ["-" + before, "+" + after]]] } });
}

function filterItems(say: Say): Item[] {
  const hook = "src/hooks/useFiltros.ts", bar = "src/components/BarraFiltros.tsx", doc = "docs/busqueda.md";
  return [
    assistant("filters", 213, say("Ahora miro por qué se pierden los filtros al cambiar de página.", "I'll check why changing pages loses the filters.")),
    tool("f1", 214, { name: hook, kind: "read", locations: [hook], ms: 40 }),
    tool("f2", 215, { name: bar, kind: "read", locations: [bar], ms: 35 }),
    tool("f3", 216, { name: "useFiltros", kind: "search", input: { pattern: "useFiltros" }, ms: 120 }),
    assistant("url", 217, say("Paso el filtro a la dirección de la página para poder compartir el enlace.", "I'll put the filter in the URL so the link can be shared.")),
    edit("f4", 218, hook, "const [f] = useState({})", "const [params] = useSearchParams()"),
    edit("f5", 219, "src/lib/filtros.ts", "return {}", "return { dieta: params.get('dieta') }"),
    edit("f6", 220, bar, "cambiar(e.target.value)", "cambiar('dieta', e.target.value)"),
    command("f7", 221, "npm run typecheck", "src/components/BarraFiltros.tsx(31,24): error TS2554\nExpected 1 arguments, but got 2.", 2),
    assistant("signature", 222, say("Corrijo la firma del hook y paso las pruebas de la lista.", "I'll fix the hook signature and run the list tests.")),
    edit("f8", 223, hook, "const cambiar = f => setParams(f)", "const cambiar = (k, v) => setParams({ [k]: v })"),
    command("f9", 224, "npm run typecheck", "Found 0 errors."),
    command("f10", 225, "npm test -- filtros busqueda", "7 passed"),
    assistant("docs", 226, say("Todo en verde. Compruebo la dirección antigua y lo documento.", "All green. I'll check the old URL and document it.")),
    tool("f11", 227, { name: doc, kind: "read", locations: [doc], ms: 40 }),
    edit("f12", 228, doc, "/recetas", "/recetas?dieta=vegana"),
    command("f13", 229, "curl -s localhost:5173/recetas?pagina=2 | head -5", "<!doctype html>", 0, 1_000),
    command("f14", 230, "git diff --stat", "7 files changed", 0, 1_000),
  ];
}

function acpItems(agent: ThreadAgent, moment: ThreadMoment, say: Say): Item[] {
  const items: Item[] = [
    user("u1", 0, say("La búsqueda de recetas se cuelga con muchos resultados. Pagínala y añade una prueba.", "The recipe search hangs with many results. Paginate it and add a test.")),
    thought(
      "t1",
      5,
      6_000,
      say(
        "La búsqueda devuelve todo de una vez. Antes de tocar nada quiero ver la consulta del API y cómo pinta la lista los resultados; si el componente ya admite scroll infinito, basta con paginar el endpoint.",
        "The search returns everything at once. Before touching anything I want to see the API's query and how the list draws the results; if the component already supports infinite scroll, paginating the endpoint is enough.",
      ),
    ),
    plan(12, acpPlan(moment, say)),
    tool("r1", 14, { name: SEARCH, kind: "read", locations: [SEARCH], ms: 40 }),
    tool("s1", 15, { name: "buscarRecetas en src", kind: "search", input: { pattern: "buscarRecetas" }, ms: 120 }),
    tool("r2", 16, { name: LIST, kind: "read", locations: [LIST], ms: 35 }),
    tool("r3", 17, { name: "src/hooks/useBusqueda.ts", kind: "read", locations: ["src/hooks/useBusqueda.ts"], ms: 30 }),
    assistant(
      "a1",
      40,
      say(
        "La consulta pide las 400 recetas de golpe y la lista las pinta todas. Voy a paginar el endpoint con un cursor de 20 en 20 y a pedir la página siguiente al llegar al final de la lista.",
        "The query asks for all 400 recipes at once and the list draws them all. I'll paginate the endpoint with a cursor, 20 at a time, and ask for the next page at the end of the list.",
      ),
    ),
  ];
  if (moment === "working") {
    items.push(tool("e1", 52, { name: SEARCH, kind: "edit", state: "running", locations: [SEARCH], line: 12, diff: ACP_SEARCH_DIFF }));
    return items;
  }
  items.push(
    tool("e1", 52, { name: SEARCH, kind: "edit", locations: [SEARCH], line: 12, ms: 60, diff: ACP_SEARCH_DIFF }),
    tool("e2", 80, { name: LIST, kind: "edit", locations: [LIST], line: 8, ms: 50, diff: ACP_LIST_DIFF }),
    tool("e3", 110, { name: SEARCH_TEST, kind: "edit", locations: [SEARCH_TEST], ms: 45, diff: ACP_TEST_DIFF }),
  );
  const options = acpOptions(say);
  if (moment === "permission") {
    items.push(
      tool("x1", 130, { name: ACP_INSTALL, kind: "execute", state: "running", input: { command: ACP_INSTALL } }),
      permission("p1", 131, ACP_INSTALL, "x1", ACP_INSTALL, options),
    );
    return items;
  }
  items.push(
    tool("x1", 130, { name: ACP_INSTALL, kind: "execute", input: { command: ACP_INSTALL }, output: { text: "added 18 packages, and audited 642 packages in 3s\n\nfound 0 vulnerabilities", exit_code: 0 }, ms: 3_100 }),
    permission("p1", 131, ACP_INSTALL, "x1", ACP_INSTALL, options, "allow_once"),
  );
  if (agent === "failure") {
    items.push(
      command("x0", 190, "npm test -- busqueda", "ListaBusqueda.test.tsx\nTypeError: cargarMas is not a function\n1 failed | 5 passed", 1),
      assistant("fix", 198, say("El hook todavía no devuelve `cargarMas`. Lo corrijo y repito las pruebas.", "The hook doesn't return `cargarMas` yet. I'll fix it and rerun the tests.")),
      edit("e4", 204, "src/hooks/useBusqueda.ts", "return { recetas }", "return { recetas, cargarMas }"),
    );
  }
  items.push(command("x2", 212, "npm test -- busqueda", ACP_TEST_OUTPUT, 0, 8_000));
  if (agent === "long") items.push(...filterItems(say));
  items.push(
    assistant(
      "a2",
      240,
      say(
        "Listo. La búsqueda pide ahora 20 recetas por página y la lista carga la siguiente al llegar al final, así que con 400 resultados ya no se cuelga. He añadido `busqueda.test.ts` con tres casos y las 6 pruebas pasan. ¿Quieres que lo suba a una rama?",
        "Done. The search now asks for 20 recipes a page and the list loads the next one at its end, so it no longer hangs with 400 results. I added `busqueda.test.ts` with three cases and the 6 tests pass. Shall I push it to a branch?",
      ),
    ),
    files(241, [
      [SEARCH, "modified", ACP_SEARCH_DIFF],
      [LIST, "modified", ACP_LIST_DIFF],
      [SEARCH_TEST, "added", ACP_TEST_DIFF],
    ]),
  );
  return items;
}

// --- The Claude Code session -------------------------------------------------------------------------------------

const CARD = "src/components/TarjetaReceta.tsx";
const PHOTOS = "src/api/fotos.ts";

const CLAUDE_PHOTOS_DIFF: DiffSpec = {
  file: PHOTOS,
  hunks: [
    [1, 2, 1, 4, ["+import sharp from 'sharp'", "+", " import { almacen } from './almacen'", " "]],
    [
      14,
      4,
      16,
      6,
      [
        " export async function guardarFoto(receta: Receta, foto: Buffer) {",
        "   const url = await almacen.subir(`fotos/${receta.id}.jpg`, foto)",
        "-  return { foto_url: url }",
        "+  const miniatura = await sharp(foto).resize(400).webp({ quality: 80 }).toBuffer()",
        "+  const miniaturaUrl = await almacen.subir(`miniaturas/${receta.id}.webp`, miniatura)",
        "+  return { foto_url: url, miniatura_url: miniaturaUrl }",
        " }",
      ],
    ],
  ],
};

const CLAUDE_CARD_DIFF: DiffSpec = {
  file: CARD,
  hunks: [[22, 3, 22, 3, ["     <img", "-      src={receta.foto_url}", "+      src={receta.miniatura_url ?? receta.foto_url}", "       alt={receta.titulo}"]]],
};

const CLAUDE_TEST_OUTPUT = [
  "> recetas@2.4.0 test",
  "> vitest run fotos",
  "",
  " ✓ src/api/fotos.test.ts (4)",
  " ✓ src/components/TarjetaReceta.test.tsx (2)",
  "",
  " Test Files  2 passed (2)",
  "      Tests  6 passed (6)",
  "   Duration  1.24s",
].join("\n");

const CLAUDE_INSTALL = "npm install sharp";

/** Claude Code's options as the engine gives them: its own ids, no names. */
const CLAUDE_OPTIONS: readonly Record<string, unknown>[] = [
  { option_id: "allow_once", kind: "allow_once" },
  { option_id: "allow_always", kind: "allow_always" },
  { option_id: "reject_once", kind: "reject_once" },
];

function claudePlan(moment: ThreadMoment, say: Say): Record<string, unknown>[] {
  const steps = [
    say("Ver cómo se cargan las fotos", "See how the photos load"),
    say("Generar una miniatura al subir la foto", "Make a thumbnail on upload"),
    say("Usar la miniatura en la tarjeta", "Use the thumbnail in the card"),
    say("Instalar sharp y pasar las pruebas", "Install sharp and run the tests"),
  ];
  const done = moment === "working" ? 1 : moment === "permission" ? 3 : 4;
  return steps.map((content, index) => ({ content, status: index < done ? "completed" : index === done ? "in_progress" : "pending" }));
}

function claudeItems(moment: ThreadMoment, say: Say): Item[] {
  // Claude Code's input names the files by their absolute path; the engine gives the locations, diffs and files
  // inside the session's folder relative to it (KoeWire).
  const path = (relative: string) => `${RECIPES_ROOT}/${relative}`;
  const items: Item[] = [
    user("u1", 0, say("Las fotos de la lista de recetas tardan mucho en salir. ¿Puedes usar miniaturas?", "The photos in the recipe list take ages to show up. Can you use thumbnails?")),
    // Claude Code often keeps its thinking to itself: a thought without text.
    thought("t1", 3, 4_000, ""),
    plan(8, claudePlan(moment, say)),
    tool("r1", 10, { name: "Read", kind: "read", input: { file_path: path(CARD) }, locations: [CARD], ms: 30 }),
    tool("s1", 11, { name: "Grep", kind: "search", input: { pattern: "foto_url", path: path("src") }, locations: ["src"], ms: 90 }),
    tool("r2", 12, { name: "Read", kind: "read", input: { file_path: path(PHOTOS) }, locations: [PHOTOS], ms: 25 }),
    assistant(
      "a1",
      30,
      say(
        "Cada tarjeta descarga la foto original, de unos 3 MB. Voy a generar una miniatura de 400 px al subir la foto y a usarla en la lista.",
        "Every card downloads the original photo, about 3 MB. I'll make a 400 px thumbnail when the photo is uploaded and use it in the list.",
      ),
    ),
  ];
  const photosInput = { file_path: path(PHOTOS), old_string: "export async function guardarFoto(", new_string: "import sharp from 'sharp'\n\nexport async function guardarFoto(" };
  if (moment === "working") {
    items.push(tool("e1", 45, { name: "Edit", kind: "edit", state: "running", input: photosInput, locations: [PHOTOS] }));
    return items;
  }
  const cardInput = { file_path: path(CARD), old_string: "src={receta.foto_url}", new_string: "src={receta.miniatura_url ?? receta.foto_url}" };
  items.push(
    tool("e1", 45, { name: "Edit", kind: "edit", input: photosInput, locations: [PHOTOS], ms: 40, diff: CLAUDE_PHOTOS_DIFF }),
    tool("e2", 70, { name: "Edit", kind: "edit", input: cardInput, locations: [CARD], ms: 35, diff: CLAUDE_CARD_DIFF }),
  );
  const installInput = { command: CLAUDE_INSTALL, description: "Install sharp" };
  if (moment === "permission") {
    items.push(tool("x1", 90, { name: "Bash", kind: "execute", state: "running", input: installInput }), permission("p1", 91, "Bash", "x1", CLAUDE_INSTALL, CLAUDE_OPTIONS));
    return items;
  }
  items.push(
    // Bash's result has no exit status: the output alone.
    tool("x1", 90, { name: "Bash", kind: "execute", input: installInput, output: { text: "added 7 packages, and audited 649 packages in 4s\n\nfound 0 vulnerabilities" }, ms: 4_200 }),
    permission("p1", 91, "Bash", "x1", CLAUDE_INSTALL, CLAUDE_OPTIONS, "allow_once"),
    tool("x2", 150, { name: "Bash", kind: "execute", input: { command: "npm test -- fotos", description: "Run the photo tests" }, output: { text: CLAUDE_TEST_OUTPUT }, ms: 5_400 }),
    assistant(
      "a2",
      240,
      say(
        "Hecho: al subir una foto se guarda también una miniatura de 400 px en WebP, y la tarjeta la usa si existe. Cada tarjeta baja ahora unos 30 KB en vez de 3 MB. Las pruebas de fotos pasan.",
        "Done: uploading a photo now also saves a 400 px WebP thumbnail, and the card uses it when there is one. Each card now downloads about 30 KB instead of 3 MB. The photo tests pass.",
      ),
    ),
    files(241, [
      [PHOTOS, "modified", CLAUDE_PHOTOS_DIFF],
      [CARD, "modified", CLAUDE_CARD_DIFF],
    ]),
  );
  return items;
}

// --- KoeWire ---------------------------------------------------------------------------------------------------

function itemsOf(agent: ThreadAgent, moment: ThreadMoment, language: Language): Item[] {
  const say = sayIn(language);
  return agent === "claude" ? claudeItems(moment, say) : acpItems(agent, moment, say);
}

/** The session's chat in `moment`: the items read with the client's codec, as `chat.history` serves them. */
export function threadChat(agent: ThreadAgent, moment: ThreadMoment, language: Language): ChatItem[] {
  const start = turnStart(moment);
  return itemsOf(agent, moment, language).map((item) =>
    ChatItem.fromValue(jsonRead(JSON.stringify({ ...item.json, session_id: RECIPES_MAIN, rev: 1, ts: start + item.at * 1000 }))),
  );
}

/** The permission the session waits on in the `permission` moment, as the engine's session keeps the request. */
export function threadPending(agent: ThreadAgent, language: Language): PendingPermission {
  const item = itemsOf(agent, "permission", language).find((i) => i.json["kind"] === "permission");
  const request = item?.json["permission"] as Record<string, unknown>;
  return PendingPermission.fromValue(
    jsonRead(JSON.stringify({ request_id: request["request_id"], tool_use_id: request["tool_use_id"], tool: request["tool"], message: request["message"], allow_always: true, options: request["options"] })),
  );
}

/** The session in `moment`: its agent, and working, waiting on its permission or resting. */
function recipesSession(agent: ThreadAgent, moment: ThreadMoment, language: Language): Session {
  const base = KoeWireFixtures.session(RECIPES_MAIN, {
    name: language === "es" ? "recetas" : "recipes",
    projectId: RECIPES,
    path: "~/code/recetas",
    fullPath: RECIPES_ROOT,
    sortOrder: 0,
    activity: moment === "working" ? "working" : moment === "permission" ? "waiting_permission" : "idle",
    pending: moment === "permission" ? threadPending(agent, language) : undefined,
    awaitingSince: moment === "permission" ? turnStart(moment) + 131_000 : undefined,
  });
  return agent !== "claude" ? { ...base, provider: "acp", agent: "gemini" } : { ...base, provider: "claude_code" };
}

/** The sample world with «Recetas» and its session in `moment`. */
export function threadWorld(world: SampleWorld, agent: ThreadAgent, moment: ThreadMoment, language: Language): void {
  world.projects.push({ ...KoeWireFixtures.project(RECIPES, { name: "Recetas", color: "orange" }), icon: "folder.fill", rootDirectory: RECIPES_ROOT, mainSessionId: RECIPES_MAIN });
  world.sessions.push(recipesSession(agent, moment, language));
  world.chat = [...world.chat, ...threadChat(agent, moment, language)];
}

/** The language of the page's texts (`?lang=`, as main.tsx reads it): the sessions speak it. */
function pageLanguage(): Language {
  return languageOf(new URLSearchParams(window.location.search).get("lang") ?? "en");
}

/** What each moment's screen waits for before the shot. */
const READY: Record<ThreadMoment, string> = {
  working: '.koe-thread-meta[data-working="true"]',
  permission: ".koe-thread-permission [data-option]",
  done: '.koe-thread-meta[data-working="false"]',
};

/**
 * The session's chat (its agent's terminal open on no device), at its end, settled. At work, the plan bar is unfolded
 * to its entries (the ACP one's «Prioridad alta»); waiting on the permission, it stays folded under the card.
 */
async function threadChatTab(ctx: ScreenContext, moment: ThreadMoment): Promise<void> {
  ctx.app.dispatcher.chooseAgentTerminal({ engineId: OWN_ENGINE_ID, sessionId: RECIPES_MAIN }, false);
  await ctx.openSession(RECIPES_MAIN, "agent");
  await ctx.waitFor(`.koe-panel-body ${READY[moment]}`);
  if (moment !== "done") await ctx.waitFor(".koe-thread-plan-bar");
  if (moment === "working") {
    await ctx.click(".koe-thread-plan-line");
    await ctx.waitFor('.koe-thread-plan-bar[data-open="true"] .koe-thread-plan-list');
  }
  await ctx.settle();
}

/** The screens: `chat-thread-<acp|failure|long|claude>-<working|permission|done>`. */
export const CHAT_THREAD_SCREENS: readonly ScreenEntry[] = THREAD_AGENTS.flatMap((agent) =>
  THREAD_MOMENTS.map(
    (moment): ScreenEntry => ({
      name: `chat-thread-${agent}-${moment}`,
      sample: (world) => threadWorld(world, agent, moment, pageLanguage()),
      open: (ctx) => threadChatTab(ctx, moment),
    }),
  ),
);
