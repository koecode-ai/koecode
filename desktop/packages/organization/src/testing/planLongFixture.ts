/*
 * A long plan made of steps, invented, as the engine sends it (the Mac's `PlanLongFixture.swift`): more than forty
 * steps in five blocks, one of them a construction its agent split, two blocks at once and a review that needed a
 * correction, with titles and texts as long as the real ones. For what only a long plan shows: the folding, the
 * widths and the header's figures. Each step carries what `plan.step` gives of it, which the fake engine lists without.
 * Nothing here ships in the app.
 */
import { KoeValue, type Plan, type PlanContract, type PlanOwnerKind, type PlanStep, type PlanStepVerdict } from "@koecode/koewire";

/** `running`: an agent at work, and a contract that waits to be approved. `completed`: all done, its branch still to integrate. */
export type LongPlanMoment = "running" | "completed";

export const LONG_PLAN_ID = "00000000-0000-1000-8000-00000000a002";
/** The contract that waits in `running`, and the review that did not pass. */
export const LONG_PLAN_CONTRACT = 36;
export const LONG_PLAN_FAILED_REVIEW = 13;

const TABLET_BLOCK = 28;
const WEB_BLOCK = 35;
/** When the plan started, in minutes ago. */
const START = 620;
const WEB_TITLE = "Bloque 4 · La web, con la misma búsqueda y las mismas colecciones";

/** The id of the step `number`. */
export function longStepId(number: number): string {
  return `00000000-0000-1000-8000-0000000001${String(number).padStart(2, "0")}`;
}

export function longPlan(moment: LongPlanMoment, o: { projectId: string; now?: number; owner?: PlanOwnerKind }): Plan {
  const now = o.now ?? Date.now();
  const at = (minutesAgo: number) => now - minutesAgo * 60_000;
  const steps = longSteps(moment, at);
  const agents = steps.reduce((sum, step) => sum + (step.metrics?.agents ?? 0), 0);
  const done = moment === "completed";
  return {
    id: LONG_PLAN_ID,
    projectId: o.projectId,
    number: 21,
    title: "La biblioteca, en todos los dispositivos",
    goal:
      "Que la biblioteca de recetas se lea igual en el teléfono, la tableta y la web: las mismas colecciones, la misma " +
      "búsqueda y las mismas fotos, también sin conexión. Cada plataforma conserva sus gestos y su aspecto, y nada de " +
      "lo que hoy guarda una persona se pierde al pasar de una versión a otra.",
    status: done ? "completed" : "needs_attention",
    createdAt: at(700),
    startedAt: at(START),
    ...(done ? { finishedAt: at(20) } : {}),
    steps,
    run: {
      branch: "plan/21-biblioteca-en-todos-los-dispositivos",
      worktrees: [{ repoRoot: "/Proyectos/recetas", path: "/Planes/21/recetas" }],
      owner: o.owner ?? "user",
      lanes: [TABLET_BLOCK, WEB_BLOCK].map((number) => ({
        componentId: longStepId(number),
        repoRoot: "/Proyectos/recetas",
        path: `/Planes/21/recetas-${number}`,
        branch: `plan/21-biblioteca-${number}`,
        integrationPath: "/Planes/21/recetas",
      })),
    },
    spend: {
      agents,
      usage: { wallClockMs: agents * 23 * 60_000, turns: agents * 58, inputTokens: 0, outputTokens: 0, costMicroUsd: agents * 2_140_000, models: ["claude-opus-5-5"] },
      tokens: { agents, input: agents * 310_000, output: agents * 61_000, cacheRead: agents * 2_400_000, cacheWrite: agents * 140_000 },
    },
  };
}

const CONTRACT: PlanContract = {
  criteria: [
    { text: "Las colecciones salen en el mismo orden en los tres dispositivos", check: "La prueba «orden de las colecciones»" },
    { text: "La búsqueda da los mismos resultados con y sin conexión", check: "La tabla común de búsquedas" },
    { text: "Una foto ya vista se enseña sin conexión", check: "Abrir diez recetas, quitar la red y volver a abrirlas" },
    { text: "Nada de lo guardado se pierde al actualizar desde la versión anterior", check: "La prueba de migración, con datos de las tres últimas versiones" },
  ],
};

const FAILED_VERDICT: PlanStepVerdict = {
  criteria: [
    { met: true, evidence: "«orden de las colecciones» pasa en las dos plataformas." },
    { met: false, evidence: "La tabla común da 41 de 43: «ñoquis» y «crème» no encuentran nada sin conexión." },
    { met: true, evidence: "Diez recetas abiertas y vueltas a abrir sin red." },
    { met: false, evidence: "Desde la versión 3.1 se pierden las notas de las recetas compartidas." },
  ],
  findings: [
    { kind: "blocking", text: "La búsqueda sin conexión distingue las tildes: «ñoquis» no encuentra nada." },
    { kind: "blocking", text: "La migración desde la 3.1 no copia las notas de las recetas compartidas." },
    { kind: "note", text: "La lista vuelve arriba al girar la tableta." },
  ],
};

const PASSED_VERDICT: PlanStepVerdict = {
  criteria: CONTRACT.criteria.map(() => ({ met: true, evidence: "La prueba pasa en las dos plataformas." })),
  findings: [
    { kind: "note", text: "El índice ocupa 3 MB con mil recetas: vale, convendría medirlo con diez mil." },
    { kind: "note", text: "La lista vuelve arriba al girar la tableta." },
  ],
};

/** `from` and `to`: minutes ago. A step with neither has not started; with no `to` it is at work. */
interface Span {
  readonly from?: number | undefined;
  readonly to?: number | undefined;
  readonly agents?: number;
}

function longSteps(moment: LongPlanMoment, at: (minutesAgo: number) => number): PlanStep[] {
  const completed = moment === "completed";
  const steps: PlanStep[] = [];

  const add = (number: number, title: string, parent: number | undefined, o: Span & Partial<PlanStep> = {}): void => {
    const { from, to, agents = 1, ...own } = o;
    // What has not finished at work finishes one after another in the completed plan.
    const began = from ?? (completed ? Math.max(160 - number * 2, 40) : undefined);
    const ended = to ?? (completed && began !== undefined ? began - 12 : undefined);
    const kind = own.kind ?? "work";
    const hasContract = own.hasContract ?? false;
    steps.push({
      id: longStepId(number),
      number,
      ...(parent === undefined ? {} : { parentId: longStepId(parent) }),
      title,
      kind,
      mode: "serial",
      dependsOn: [],
      checkpoint: kind === "contract",
      planner: false,
      workspace: false,
      auto: false,
      hasContract,
      status: ended !== undefined ? "done" : began !== undefined ? "running" : "pending",
      ...(began === undefined ? {} : { startedAt: at(began) }),
      ...(ended === undefined ? {} : { finishedAt: at(ended) }),
      brief:
        `Haz lo que pide «${title}» contra el contrato de su bloque. Lee antes el traspaso del paso anterior, no toques lo ` +
        "que es de otro bloque y deja cada pieza en su commit, con su prueba.",
      ...(hasContract || kind === "contract" ? { contract: CONTRACT } : {}),
      ...(kind === "work" && !hasContract && ended !== undefined
        ? {
            deliverable: "Los commits de la pieza, con la comprobación rápida en verde.",
            handoff: {
              done: "La pieza está hecha, con sus pruebas, en dos commits.",
              deviations: "Las fotos grandes se piden al abrirlas y no al listar: el contrato no lo decía.",
              doubts: "La primera carga con más de mil recetas solo se ha medido en un teléfono.",
              next: "La caché se vacía al cerrar la sesión.",
            },
          }
        : {}),
      ...own,
      // Nobody chose its agent or its model: a block has none to launch.
      ...(agents === 0 ? {} : { launch: { agent: "claude_code" } }),
      ...(began === undefined || agents === 0
        ? {}
        : {
            metrics: {
              ...own.metrics,
              agents,
              agent: "claude_code",
              tokens: { agents, input: 310_000, output: 61_000, cacheRead: 2_400_000, cacheWrite: 140_000 },
            },
            ...(ended === undefined
              ? {}
              : { usage: { wallClockMs: (began - ended) * 60_000, turns: 58, inputTokens: 0, outputTokens: 0, costMicroUsd: 2_140_000, models: ["claude-opus-5-5"] } }),
          }),
    });
  };
  const block = (number: number, title: string, parent?: number, o: Span & Partial<PlanStep> = {}) => add(number, title, parent, { hasContract: true, ...o, agents: 0 });
  const contract = (number: number, parent: number, o: Span & Partial<PlanStep> = {}) => add(number, "Análisis y contrato", parent, { kind: "contract", ...o });
  const review = (number: number, parent: number, o: Span & { title?: string; round?: number; of?: number; blocking?: number; notes?: number } = {}) => {
    const { title = "Revisión", round = 1, of, blocking = 0, notes = 2, ...span } = o;
    add(number, title, parent, {
      kind: "review",
      ...span,
      ...(of === undefined ? {} : { auto: true, reviewId: longStepId(of) }),
      ...(span.to === undefined && !completed ? {} : { metrics: { agents: 1, round, findings: { blocking, notes, preexisting: 0 } }, verdict: blocking > 0 ? FAILED_VERDICT : PASSED_VERDICT }),
    });
  };
  const pieces = (titles: readonly (readonly [number, string])[], parent: number, from: number, each: number, done: number) => {
    titles.forEach(([number, title], index) => {
      const began = from - index * each;
      add(number, title, parent, { addedBy: longStepId(parent), ...(index <= done ? { from: began } : {}), ...(index < done ? { to: began - each } : {}) });
    });
  };

  block(1, "Bloque 1 · El servidor guarda la biblioteca y sus cambios", undefined, { from: START, to: 395 });
  contract(2, 1, { from: START, to: 606 });
  add(3, "Construcción", 1, { from: 604, to: 455, agents: 2 });
  pieces(
    [
      [4, "Servidor: colecciones compartidas y su orden"],
      [5, "Servidor: la sincronización por partes, con lo que cambió en cada dispositivo"],
      [6, "Servidor: índice de búsqueda que no distingue tildes"],
      [7, "Servidor: las fotos en tres tamaños"],
      [8, "Servidor: documentación y datos de prueba"],
    ],
    3,
    600,
    28,
    5,
  );
  review(9, 1, { from: 453, to: 395 });
  block(10, "Bloque 2 · El teléfono lee la biblioteca sin conexión", undefined, { from: 394, to: 175 });
  contract(11, 10, { from: 394, to: 381 });
  add(12, "Construcción", 10, { from: 380, to: 270 });
  pieces(
    [
      [14, "Teléfono: la base local y la migración desde la versión anterior"],
      [15, "Teléfono: colecciones y favoritos"],
      [16, "Teléfono: la búsqueda sin conexión"],
      [17, "Teléfono: las fotos ya vistas"],
      [21, "Teléfono: compartir una colección"],
      [22, "Teléfono: lo que cambió en dos sitios a la vez"],
      [23, "Teléfono: la primera carga, con su avance"],
      [24, "Teléfono: accesibilidad y letra grande"],
      [25, "Teléfono: textos en los dos idiomas"],
    ],
    12,
    378,
    11,
    9,
  );
  review(LONG_PLAN_FAILED_REVIEW, 10, { from: 269, to: 248, blocking: 2, notes: 1 });
  add(18, "Corregir lo que encontró la revisión #13", 10, { from: 247, to: 214, auto: true, reviewId: longStepId(LONG_PLAN_FAILED_REVIEW) });
  review(19, 10, { title: "Revisar la corrección de lo que encontró #13", from: 213, to: 175, round: 2, of: LONG_PLAN_FAILED_REVIEW });
  // The engine's status of what holds the stopped contract.
  const holdsStop: Partial<PlanStep> = completed ? {} : { status: "stopped" };
  block(20, "La tableta y la web a la vez", undefined, { from: 174, to: completed ? 70 : undefined, mode: "parallel", hasContract: false, ...holdsStop });
  block(TABLET_BLOCK, "Bloque 3 · La tableta, con la lista y la receta a la vez", 20, { from: 174, to: completed ? 80 : undefined, workspace: true });
  contract(29, TABLET_BLOCK, { from: 174, to: 160 });
  add(30, "Construcción", TABLET_BLOCK, { from: 158, to: completed ? 80 : undefined });
  pieces(
    [
      [31, "Tableta: la lista y la receta en dos columnas"],
      [32, "Tableta: arrastrar una receta a una colección"],
      [33, "Tableta: atajos de teclado y puntero"],
    ],
    30,
    155,
    completed ? 25 : 62,
    completed ? 3 : 2,
  );
  review(34, TABLET_BLOCK);
  block(WEB_BLOCK, WEB_TITLE, 20, { from: 174, to: completed ? 70 : undefined, workspace: true, ...holdsStop });
  contract(LONG_PLAN_CONTRACT, WEB_BLOCK, {
    from: 174,
    to: completed ? 160 : undefined,
    ...(completed
      ? {}
      : {
          status: "stopped",
          stop: {
            reason: "approval",
            text: {
              code: "plan_stop_contract_written",
              args: new Map([
                ["number", KoeValue.int(WEB_BLOCK)],
                ["title", KoeValue.str(WEB_TITLE)],
                ["criteria", KoeValue.int(CONTRACT.criteria.length)],
              ]),
              text: `It wrote the contract of step #${WEB_BLOCK}, which waits for approval. Criteria: ${CONTRACT.criteria.length}.`,
            },
            at: at(152),
            approval: "contract",
            answers: ["as_is", "text"],
          },
        }),
  });
  add(37, "Construcción", WEB_BLOCK);
  review(38, WEB_BLOCK);
  block(39, "Bloque 5 · Coherencia entre plataformas, guía y capturas", undefined, completed ? { from: 82, to: 60 } : {});
  contract(40, 39);
  add(41, "Planificar los retoques de cada plataforma", 39, { planner: true });
  add(42, "Capturas de los tres dispositivos, en claro y oscuro", 39);
  review(43, 39);
  add(44, "Notas de la versión", undefined, completed ? { from: 40 } : {});
  return steps;
}
