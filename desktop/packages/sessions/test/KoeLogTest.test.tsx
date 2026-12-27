/*
 * «Lo que hizo Koe», opened from an engine's Koe band: `autonomy_log.list` by pages with «Ver más»
 * asking for the page before the oldest item, each item with its kind, outcome, reason and «Revisar», and the filter
 * by project; «No estaba de acuerdo» with a comment and «Ir a la sesión»; only the engine of the
 * band. Koe's entries: what Koe wrote with its reason, the user's answers, an item resolved without the user, and an
 * old plan integrated on its own. Over the app's window with two fake engines and the double of `src/testing/`.
 */
import { OWN_ENGINE_ID } from "@koe/koewire-client";
import { sessionRef } from "@koe/state";
import { createTexts } from "@koe/texts";
import { type AutonomyLogItem, RpcMethods } from "@koecode/koewire";
import { act, cleanup, fireEvent } from "@testing-library/react";
import { afterEach, describe, expect, it } from "vitest";
import { type Mounted, REMOTE, SHARED, all, mount, one, textsOf, twoEngines } from "../../shell/test/support";
import { logDays, logOrigin, logTitle, mergePages, nextBefore, sessionsFeature, timeOf } from "../src/index";
import { AUTONOMY_PAGE, KoeEngineDouble, autonomyItem, koeSession } from "../src/testing";
import { OWN_KOE, REMOTE_KOE, addKoe, click, installKoe } from "./koeRig";
import { optionTexts, pickOption } from "./selects";

const started: (() => void)[] = [];

afterEach(() => {
  for (const stop of started.splice(0)) stop();
  cleanup();
});

const es = createTexts("es").t;
const M = RpcMethods;
const P1 = "a1a1a1a1-0000-4000-8000-0000000000a1";
const P2 = "a2a2a2a2-0000-4000-8000-0000000000a2";
/** 16 Nov 2026, 12:00 local time. */
const NOON = new Date(2026, 10, 16, 12, 0).getTime();
const HOUR = 60 * 60 * 1000;

interface Rig {
  readonly m: Mounted;
  readonly own: KoeEngineDouble;
  readonly remote: KoeEngineDouble;
}

/** Two engines with Koe on both; `prepare` sets their doubles' logs. */
async function rig(prepare: (own: KoeEngineDouble, remote: KoeEngineDouble) => void): Promise<Rig> {
  const engines = await twoEngines();
  const own = installKoe(engines.own);
  const remote = installKoe(engines.remote);
  prepare(own, remote);
  const m = await mount({ features: [sessionsFeature], engines });
  started.push(m.app.start());
  await m.settle();
  await addKoe(m, own, koeSession(OWN_KOE));
  await addKoe(m, remote, koeSession(REMOTE_KOE));
  return { m, own, remote };
}

const band = (m: Mounted, engineId: string): HTMLElement => one(m.container, `.koe-band[data-engine="${engineId}"]`);

/** Opens «Lo que hizo Koe» from engine `engineId`'s band. */
async function openLog(m: Mounted, engineId: string): Promise<HTMLElement> {
  // Shift+F10 opens the band's menu, as its «⋯» does.
  fireEvent.keyDown(band(m, engineId), { key: "F10", shiftKey: true });
  await m.settle();
  // The band's menu and the log are the shell's Menu and Dialog, drawn in the overlay layer at the end of the document.
  fireEvent.click(one(document.body, `.koe-band-actions[data-engine="${engineId}"] [role="menuitem"][data-action="log"]`));
  await m.settle();
  return one(document.body, ".koe-koe-log");
}

const log = (_m: Mounted): HTMLElement => one(document.body, ".koe-koe-log");
const itemIds = (m: Mounted): string[] => all(log(m), ".koe-log-item").map((item) => item.dataset.itemId ?? "");
const item = (m: Mounted, id: string): HTMLElement => one(log(m), `.koe-log-item[data-item-id="${id}"]`);

/** `n` items, an hour apart from noon backwards, ids `i0`… */
function items(n: number, o: (i: number) => Partial<AutonomyLogItem> = () => ({})): AutonomyLogItem[] {
  return Array.from({ length: n }, (_, i) => autonomyItem(`i${i}`, NOON - i * HOUR, o(i)));
}

describe("«Lo que hizo Koe» by pages", () => {
  it("asks for the first page, then «Ver más» asks for the one before the oldest item shown, in order and each once", async () => {
    const { m } = await rig((_, remote) => {
      remote.log = items(AUTONOMY_PAGE + 30);
    });
    const dialog = await openLog(m, REMOTE);
    expect(dialog.dataset.engine).toBe(REMOTE);
    const lists = () => m.engines.remote.host.callsOf(M.AutonomyLogList).map((call) => call.paramsOf(M.AutonomyLogList));
    expect(lists()).toEqual([{}]);
    expect(itemIds(m)).toEqual(Array.from({ length: AUTONOMY_PAGE }, (_, i) => `i${i}`));

    await click(m, one(log(m), '[data-action="load-more"]'));
    expect(lists()[1]).toEqual({ before: NOON - (AUTONOMY_PAGE - 1) * HOUR });
    expect(itemIds(m)).toEqual(Array.from({ length: AUTONOMY_PAGE + 30 }, (_, i) => `i${i}`));
    // Nothing older: no «Ver más».
    expect(log(m).querySelector('[data-action="load-more"]')).toBeNull();
    // By day, newest first: the day headings are the days of the items.
    expect(all(log(m), ".koe-log-day").length).toBe(logDays(items(AUTONOMY_PAGE + 30)).length);
  });

  it("paints each item with its kind, title and origin, «Revisar» when it needs a look, and its outcome and reason when opened", async () => {
    const { m } = await rig((_, remote) => {
      remote.log = [
        autonomyItem("del", NOON, {
          kind: "delegation",
          outcome: "sent",
          sessionId: SHARED,
          sessionName: "remote api",
          projectId: P1,
          projectName: "backend",
          text: "Sigue con la tarea",
          reason: "Terminó su turno",
          needsLook: true,
        }),
        autonomyItem("wake", NOON - HOUR, { kind: "wake", wakeEventCount: 3, wakeSessions: ["api", "web"], needsLook: false }),
        autonomyItem("pause", NOON - 2 * HOUR, { kind: "pause", paused: true }),
      ];
    });
    await openLog(m, REMOTE);
    expect(all(log(m), ".koe-log-item").map((row) => [row.dataset.kind, row.dataset.needsLook])).toEqual([
      ["delegation", "true"],
      ["wake", "false"],
      ["pause", "false"],
    ]);
    expect(textsOf(log(m), ".koe-log-title")).toEqual([es("autonomy_log_delegation", "remote api"), es("autonomy_log_wake", "3"), es("autonomy_log_paused")]);
    expect(textsOf(item(m, "del"), ".koe-log-look")).toEqual([es("autonomy_log_look")]);
    expect(item(m, "wake").querySelector(".koe-log-look")).toBeNull();
    // A delegation's origin is its project (the title has its session) and its time.
    expect(textsOf(item(m, "del"), ".koe-log-origin")).toEqual([`backend · ${timeOf(NOON, "es")}`]);

    // Closed, no detail; opened, its outcome, message and reason.
    expect(item(m, "del").querySelector(".koe-log-detail")).toBeNull();
    await click(m, one(item(m, "del"), ".koe-log-item-head"));
    expect(textsOf(item(m, "del"), ".koe-log-outcome")).toEqual([es("autonomy_log_outcome_sent")]);
    expect(textsOf(item(m, "del"), ".koe-log-text")).toEqual(["Sigue con la tarea"]);
    expect(textsOf(item(m, "del"), ".koe-log-reason")).toEqual([es("autonomy_log_reason", "Terminó su turno")]);
    expect(all(item(m, "del"), ".koe-log-actions button").map((b) => b.dataset.action)).toEqual(["go-to-session", "disagree"]);
    // A pause cannot be disagreed with.
    await click(m, one(item(m, "pause"), ".koe-log-item-head"));
    expect(all(item(m, "pause"), ".koe-log-actions button")).toEqual([]);
    await click(m, one(item(m, "wake"), ".koe-log-item-head"));
    expect(textsOf(item(m, "wake"), ".koe-log-wake-sessions")).toEqual(["api, web"]);
  });

  it("filters by project when there is more than one, and says when there is nothing", async () => {
    const { m } = await rig((_, remote) => {
      remote.log = items(4, (i) => (i % 2 === 0 ? { projectId: P1, projectName: "zeta" } : { projectId: P2, projectName: "alfa" }));
    });
    await openLog(m, REMOTE);
    const filter = one(log(m), '.koe-log-filter [role="combobox"]');
    expect(optionTexts(filter)).toEqual([es("autonomy_log_all_projects"), "alfa", "zeta"]);
    pickOption(filter, P1);
    await m.settle();
    expect(itemIds(m)).toEqual(["i0", "i2"]);
    pickOption(filter, "");
    await m.settle();
    expect(itemIds(m)).toEqual(["i0", "i1", "i2", "i3"]);

    // The own engine's Koe did nothing: it says so, without a filter.
    fireEvent.click(one(log(m), ".koe-ui-dialog-primary"));
    await m.settle();
    await openLog(m, OWN_ENGINE_ID);
    expect(textsOf(log(m), ".koe-log-empty")).toEqual([es("autonomy_log_empty")]);
    expect(log(m).querySelector(".koe-log-filter")).toBeNull();
  });

  it("a page that cannot be read says so and can be asked again", async () => {
    const { m, remote } = await rig((_, remote) => {
      remote.log = items(2);
    });
    m.engines.remote.host.failing.set(M.AutonomyLogList.name, "internal");
    await openLog(m, REMOTE);
    expect(textsOf(log(m), '[data-note="list-failed"]')).toEqual([es("session_action_failed")]);
    expect(log(m).querySelector(".koe-log-empty")).toBeNull();
    m.engines.remote.host.failing.delete(M.AutonomyLogList.name);
    await click(m, one(log(m), '[data-action="load-more"]'));
    expect(itemIds(m)).toEqual(["i0", "i1"]);
    expect(remote.log).toHaveLength(2);
  });
});

describe("the actions of an item", () => {
  it("«No estaba de acuerdo» asks for a comment and sends it with autonomy_log.disagree; a refusal keeps it", async () => {
    const { m, remote } = await rig((_, remote) => {
      remote.log = [autonomyItem("d1", NOON, { sessionName: "api" })];
    });
    await openLog(m, REMOTE);
    await click(m, one(item(m, "d1"), ".koe-log-item-head"));
    await click(m, one(item(m, "d1"), '[data-action="disagree"]'));
    const form = one(item(m, "d1"), ".koe-log-disagree");
    expect(textsOf(form, ".koe-log-disagree-message")).toEqual([es("autonomy_log_disagree_message")]);
    const send = one(form, '[data-action="send-disagree"]') as HTMLButtonElement;
    expect(send.disabled).toBe(true);
    const field = one(form, "textarea") as HTMLTextAreaElement;
    expect(field.placeholder).toBe(es("autonomy_log_disagree_placeholder"));

    // Refused: said, and the comment stays.
    m.engines.remote.host.failing.set(M.AutonomyLogDisagree.name, "internal");
    fireEvent.change(field, { target: { value: "  Habría esperado a la revisión  " } });
    await click(m, send);
    expect(textsOf(item(m, "d1"), ".koe-log-disagree [role='alert']")).toEqual([es("session_action_failed")]);
    expect((one(item(m, "d1"), ".koe-log-disagree textarea") as HTMLTextAreaElement).value).toBe("  Habría esperado a la revisión  ");

    m.engines.remote.host.failing.delete(M.AutonomyLogDisagree.name);
    await click(m, one(item(m, "d1"), '[data-action="send-disagree"]'));
    expect(remote.disagreements).toEqual([{ itemId: "d1", comment: "Habría esperado a la revisión" }]);
    expect(item(m, "d1").querySelector(".koe-log-disagree")).toBeNull();
  });

  it("is the shared Dialog: Close has the focus, Enter on an item opens it, Escape gives up a comment first and then closes", async () => {
    const { m } = await rig((_, remote) => {
      remote.log = [autonomyItem("d1", NOON, { sessionName: "api" })];
    });
    await openLog(m, REMOTE);
    const dialog = log(m);
    expect(dialog.classList.contains("koe-ui-dialog")).toBe(true);
    expect(dialog.getAttribute("aria-modal")).toBe("true");
    // One button in the footer: Close, the default action, with the focus.
    expect(textsOf(dialog, ".koe-ui-dialog-footer button")).toEqual([es("close")]);
    expect(document.activeElement).toBe(one(dialog, ".koe-ui-dialog-primary"));

    // Enter on an item's row opens it (the row handles Enter, not the dialog).
    const head = one(item(m, "d1"), ".koe-log-item-head");
    head.focus();
    act(() => void fireEvent.keyDown(head, { key: "Enter" }));
    await m.settle();
    expect(head.getAttribute("aria-expanded")).toBe("true");
    expect(document.body.querySelector(".koe-koe-log")).not.toBeNull();

    // A comment being written: Escape gives it up and keeps the log open, with the focus in the comment first.
    await click(m, one(item(m, "d1"), '[data-action="disagree"]'));
    const field = one(item(m, "d1"), ".koe-log-disagree textarea");
    expect(document.activeElement).toBe(field);
    act(() => void fireEvent.keyDown(field, { key: "Escape" }));
    await m.settle();
    expect(item(m, "d1").querySelector(".koe-log-disagree")).toBeNull();
    expect(document.body.querySelector(".koe-koe-log")).not.toBeNull();

    // Then Escape closes the log.
    act(() => void fireEvent.keyDown(document.activeElement ?? document.body, { key: "Escape" }));
    await m.settle();
    expect(document.body.querySelector(".koe-koe-log")).toBeNull();
  });

  it("«Ir a la sesión» selects the item's session on its engine and closes the log; a session no longer there is not offered", async () => {
    const { m } = await rig((_, remote) => {
      remote.log = [
        autonomyItem("known", NOON, { sessionId: SHARED, sessionName: "remote api" }),
        autonomyItem("gone", NOON - HOUR, { sessionId: "99999999-0000-4000-8000-000000000099", sessionName: "old" }),
      ];
    });
    await openLog(m, REMOTE);
    await click(m, one(item(m, "gone"), ".koe-log-item-head"));
    expect(item(m, "gone").querySelector('[data-action="go-to-session"]')).toBeNull();
    await click(m, one(item(m, "known"), ".koe-log-item-head"));
    await click(m, one(item(m, "known"), '[data-action="go-to-session"]'));
    expect(m.app.navigation.state.value.selected).toEqual(sessionRef(REMOTE, SHARED));
    expect(document.body.querySelector(".koe-koe-log")).toBeNull();
  });
});

describe("Koe's entries", () => {
  it("paints what Koe wrote with its reason, the user's answer and an item resolved without the user", async () => {
    const { m } = await rig((_, remote) => {
      remote.log = [
        autonomyItem("wrote", NOON, { kind: "delegation", outcome: "verified", sessionId: SHARED, sessionName: "web", text: "Sigue con los tests", reason: "Terminó su turno sin dudas" }),
        autonomyItem("answered", NOON - HOUR, { kind: "decision", decisionStatus: "answered", text: "¿Integro el plan 3?", answer: "Sí — después de la revisión" }),
        autonomyItem("resolved", NOON - 2 * HOUR, { kind: "decision", decisionStatus: "resolved", text: "Plan 3 · Pagos: paso parado" }),
      ];
    });
    await openLog(m, REMOTE);
    expect(textsOf(log(m), ".koe-log-title")).toEqual([
      es("autonomy_log_delegation", "web"),
      es("autonomy_log_decision_answered", "¿Integro el plan 3?"),
      es("autonomy_log_decision_resolved", "Plan 3 · Pagos: paso parado"),
    ]);
    for (const id of ["wrote", "answered"]) await click(m, one(item(m, id), ".koe-log-item-head"));

    // What Koe wrote and why, with «Ir a la sesión» and «No estaba de acuerdo».
    expect(textsOf(item(m, "wrote"), ".koe-log-text")).toEqual(["Sigue con los tests"]);
    expect(textsOf(item(m, "wrote"), ".koe-log-reason")).toEqual([es("autonomy_log_reason", "Terminó su turno sin dudas")]);
    expect(textsOf(item(m, "wrote"), ".koe-log-outcome")).toEqual([es("autonomy_log_outcome_verified")]);
    expect(all(item(m, "wrote"), ".koe-log-actions button").map((b) => b.dataset.action)).toEqual(["go-to-session", "disagree"]);
    // The user's answer.
    expect(textsOf(item(m, "answered"), ".koe-log-answer")).toEqual([es("autonomy_log_answer", "Sí — después de la revisión")]);
  });

  it("reads an old plan Koe integrated on its own as such, to disagree with", async () => {
    const { m } = await rig((_, remote) => {
      remote.log = [autonomyItem("plan", NOON - HOUR, { kind: "action", outcome: "done", text: "3 · Pagos" })];
    });
    await openLog(m, REMOTE);
    expect(textsOf(log(m), ".koe-log-title")).toEqual([es("autonomy_log_plan_integrated", "3 · Pagos")]);
    await click(m, one(item(m, "plan"), ".koe-log-item-head"));
    expect(all(item(m, "plan"), ".koe-log-actions button").map((b) => b.dataset.action)).toEqual(["disagree"]);
  });
});

describe("a project's context changed by its main session", () => {
  const before = ["# Pagos", "", "Stack: Go y Postgres.", "Tests con testcontainers.", "No tocar la API pública.", "Despliegue: Fly.", "Revisión: Koe.", "Idioma: inglés."].join("\n");
  const after = ["# Pagos", "", "Stack: Go y Postgres.", "Tests con testcontainers.", "No tocar la API pública.", "Despliegue: Fly.", "Revisión: Koe.", "Idioma: inglés en el código, español en la app."].join("\n");

  it("says who changed it, and shows the lines removed and added with the rest folded until «Ver todo»", async () => {
    const { m } = await rig((_, remote) => {
      remote.log = [
        autonomyItem("ctx", NOON, { kind: "project_context", projectId: P1, projectName: "pagos", sessionId: SHARED, sessionName: "pagos", contextBefore: before, contextAfter: after }),
        autonomyItem("new", NOON - HOUR, { kind: "project_context", projectId: P1, projectName: "pagos", sessionName: "pagos", contextBefore: "", contextAfter: "Usa pnpm.\n" }),
        autonomyItem("cleared", NOON - 2 * HOUR, { kind: "project_context", projectId: P1, projectName: "pagos", sessionName: "pagos", contextBefore: "Usa pnpm.", contextAfter: "" }),
      ];
    });
    await openLog(m, REMOTE);
    expect(textsOf(log(m), ".koe-log-title")).toEqual([0, 1, 2].map(() => es("autonomy_log_project_context", "pagos", "pagos")));
    for (const id of ["ctx", "new", "cleared"]) await click(m, one(item(m, id), ".koe-log-item-head"));

    const lines = (id: string) => all(item(m, id), ".koe-log-context-line").map((line) => [line.dataset.line, line.querySelector(".koe-log-context-text")?.textContent ?? line.textContent]);
    // Two kept lines around the change; the five before them folded.
    expect(lines("ctx")).toEqual([
      ["skip", es("autonomy_log_context_folded", 5)],
      ["same", "Despliegue: Fly."],
      ["same", "Revisión: Koe."],
      ["removed", "Idioma: inglés."],
      ["added", "Idioma: inglés en el código, español en la app."],
    ]);
    expect(all(item(m, "ctx"), ".koe-log-context-note")).toEqual([]);
    expect(one(item(m, "ctx"), '[data-line="added"] .koe-log-context-mark').getAttribute("aria-label")).toBe(es("autonomy_log_context_added"));
    await click(m, one(item(m, "ctx"), '[data-action="context-all"]'));
    expect(lines("ctx").map(([kind]) => kind)).toEqual(["same", "same", "same", "same", "same", "same", "same", "removed", "added"]);
    expect(all(item(m, "ctx"), '[data-action="context-all"]')).toEqual([]);
    // Who changed it can be visited, and the user can disagree.
    expect(all(item(m, "ctx"), ".koe-log-actions button").map((b) => b.dataset.action)).toEqual(["go-to-session", "disagree"]);

    // A first context, and a cleared one, say so.
    expect(textsOf(item(m, "new"), ".koe-log-context-note")).toEqual([es("autonomy_log_context_was_empty")]);
    expect(lines("new")).toEqual([["added", "Usa pnpm."]]);
    expect(textsOf(item(m, "cleared"), ".koe-log-context-note")).toEqual([es("autonomy_log_context_cleared")]);
    expect(lines("cleared")).toEqual([["removed", "Usa pnpm."]]);
  });
});

describe("one Koe per engine", () => {
  it("the log opened from one engine's band shows only that engine's", async () => {
    const { m } = await rig((own, remote) => {
      own.log = [autonomyItem("own-1", NOON, { sessionName: "own session" })];
      remote.log = [autonomyItem("remote-1", NOON, { sessionName: "remote session" })];
    });
    await openLog(m, REMOTE);
    expect(itemIds(m)).toEqual(["remote-1"]);
    expect(m.engines.own.host.callsOf(M.AutonomyLogList)).toEqual([]);
    fireEvent.click(one(log(m), ".koe-ui-dialog-primary"));
    await m.settle();
    await openLog(m, OWN_ENGINE_ID);
    expect(itemIds(m)).toEqual(["own-1"]);
    expect(m.engines.remote.host.callsOf(M.AutonomyLogList)).toHaveLength(1);
  });
});

describe("the wording of an item (the Mac's `AutonomyLogView`)", () => {
  const title = (o: Partial<AutonomyLogItem>) => logTitle(autonomyItem("x", NOON, o), es);

  it("says each kind as the Mac", () => {
    expect(title({ kind: "decision", decisionStatus: "answered", text: "¿Integro?" })).toBe(es("autonomy_log_decision_answered", "¿Integro?"));
    expect(title({ kind: "decision", text: "¿Integro?" })).toBe(es("autonomy_log_decision_posted", "¿Integro?"));
    expect(title({ kind: "delegation", outcome: "imitation" })).toBe(es("autonomy_log_imitation", es("peer_message_unknown_session")));
    expect(title({ kind: "delegation", outcome: "refused", sessionName: "api" })).toBe(es("autonomy_log_delegation_refused", "api"));
    expect(title({ kind: "action", outcome: "done", text: "3 · Plan" })).toBe(es("autonomy_log_plan_integrated", "3 · Plan"));
    expect(title({ kind: "action", outcome: "refused", text: "3 · Plan" })).toBe(es("autonomy_log_plan_integrate_refused", "3 · Plan"));
    expect(title({ kind: "pause", paused: false })).toBe(es("autonomy_log_resumed"));
    // A kind this app does not know: its text.
    expect(title({ kind: "future" as AutonomyLogItem["kind"], text: "Algo nuevo" })).toBe("Algo nuevo");
  });

  it("joins the origin without repeating a name, and pages without repeating an item", () => {
    expect(logOrigin(autonomyItem("x", NOON, { kind: "wake", projectName: "API", sessionName: "api" }), "es")).toBe(`API · ${timeOf(NOON, "es")}`);
    const a = autonomyItem("a", NOON);
    const b = autonomyItem("b", NOON - HOUR);
    expect(mergePages([a, b], [b, autonomyItem("c", NOON - 2 * HOUR)]).map((i) => i.id)).toEqual(["a", "b", "c"]);
    expect(nextBefore([a, b])).toBe(NOON - HOUR);
    expect(nextBefore([])).toBeUndefined();
  });
});
