/*
 * The models of the work thread's rows (src/chat/threadRows.ts): what each row says and whether it opens, in Spanish,
 * the same texts and formats as the Apple apps' ChatThreadRowsTests, and the same rows again in English. The blocks
 * come from the rule (threadBlocks), as the chat builds them.
 */
import { readFileSync } from "node:fs";
import { resolve } from "node:path";
import type { ChatEntry, PermissionEntry, ToolEntry } from "@koe/state";
import { createTexts } from "@koe/texts";
import { type ChatPermission, type ChatTool, type Diff, KoeValue, type PermissionOption, PermissionOptionKind, type Text } from "@koecode/koewire";
import { describe, expect, it } from "vitest";
import { type ThreadBlock, type ThreadStep, threadBlocks } from "../src/chat/chatThread";
import {
  ThreadFormat,
  answeredPermissionRow,
  canFoldNotice,
  permissionAnswerText,
  stepStateLabel,
  subjectOf,
  threadCounts,
  threadDeliveryMark,
  threadPermissionButtons,
  threadPermissionPrompt,
  threadPlanBar,
  threadProcessingLine,
  threadStepLook,
  threadStepRow,
  threadTurnLine,
  threadTurnLineShown,
} from "../src/chat/threadRows";

const t = createTexts("es").t;
const S = "0b6f3c6e-6a43-4d8e-9a43-3f1d2c7a9e01";
const base = (id: string, ts: number) => ({ id, sessionId: S, rev: 1, ts });
const engineText = (text: Text) => text.text ?? "";

function call(id: string, fields: Partial<ChatTool>, ts = 1_000): ToolEntry {
  return { ...base(id, ts), kind: "tool", tool: { toolUseId: id, name: fields.name ?? "Tool", state: "succeeded", ...fields } };
}
const user = (id: string, ts: number): ChatEntry => ({ ...base(id, ts), kind: "user", text: "hola", voice: false, delivery: "delivered", deviceName: undefined });
function permission(id: string, fields: Partial<ChatPermission>, ts = 1_000): PermissionEntry {
  return { ...base(id, ts), kind: "permission", permission: { requestId: `request-${id}`, tool: "Bash", message: { text: "¿Ejecutar?" } as Text, ...fields } };
}
const diff = (fields: Partial<Diff> = {}): Diff => ({
  filePath: "src/api/busqueda.ts",
  isNewFile: false,
  hunks: [{ oldStart: 12, oldLines: 2, newStart: 12, newLines: 3, lines: [" a", "-b", "+c", "+d"] }],
  ...fields,
});

/** The one step of the blocks of `entries`. */
function onlyStep(entries: ChatEntry[], working = false): ThreadStep {
  const steps = threadBlocks(entries, working).flatMap((block) => (block.block === "steps" ? block.steps : []));
  expect(steps).toHaveLength(1);
  return steps[0] as ThreadStep;
}
const rowOf = (...entries: ChatEntry[]) => threadStepRow(t, onlyStep(entries));

describe("the icon and verb of each kind", () => {
  it.each([
    ["read", false, false, "doc.text", "Leyó"],
    ["search", false, false, "magnifyingglass", "Buscó"],
    ["edit", false, false, "pencil", "Editó"],
    ["edit", true, false, "doc.badge.plus", "Creó"],
    ["edit", false, true, "pencil", "Editando"],
    ["execute", false, false, "terminal", "Ejecutó"],
    ["execute", false, true, "terminal", "Ejecutando"],
    ["delete", false, false, "xmark.bin", "Eliminó"],
    ["move", false, false, "arrow.right.doc.on.clipboard", "Movió"],
    ["fetch", false, false, "globe", "Consultó"],
    ["think", false, false, "doc.text", null],
    ["switch_mode", false, false, "doc.text", null],
    ["other", false, false, "doc.text", null],
    ["a_new_kind", false, false, "doc.text", null],
    [undefined, false, false, "doc.text", null],
  ] as const)("%s (new file %s, running %s): %s and %s", (kind, isNewFile, running, icon, verb) => {
    // The call is named Read: without a verb, its icon is today's by name.
    expect(threadStepLook(t, kind, "Read", isNewFile, running)).toMatchObject({ icon, verb });
  });

  it("a call without a verb keeps today's icon by its own name", () => {
    expect(threadStepLook(t, "other", "Bash").icon).toBe("terminal");
    expect(threadStepLook(t, undefined, "mcp__github__search").icon).toBe("powerplug");
  });
});

describe("the formats", () => {
  // The same entries as the Apple apps' testDurations and Android's durationsAndRangesAreWrittenAsApplesAre.
  it.each([
    [400, false, "<1 s"],
    [6_000, false, "6 s"],
    [64_000, false, "1 min 4 s"],
    [120_000, false, "2 min"],
    [3_600_000, false, "1 h"],
    [3_720_000, false, "1 h 2 min"],
    [260_000, true, "4 min"],
    [45_000, true, "45 s"],
    [90_000, true, "2 min"],
  ] as const)("%i ms (rounded %s) is «%s»", (ms, rounded, shown) => {
    expect(ThreadFormat.duration(ms, rounded)).toBe(shown);
  });

  it("a range has an en dash, or one time when both are equal; only a relative path is inside the session's folder", () => {
    expect(ThreadFormat.range("9:33", "9:37")).toBe("9:33–9:37");
    expect(ThreadFormat.range("9:33", "9:33")).toBe("9:33");
    expect(["src/a.ts", "a.ts"].map(ThreadFormat.projectPath)).toEqual(["src/a.ts", "a.ts"]);
    expect(["/etc/hosts", "~/x", "C:\\x\\y.ts", "C:/x", "\\\\srv\\x", ""].map(ThreadFormat.projectPath)).toEqual([null, null, null, null, null, null]);
    for (const path of ["../x", "a/../b", "a\\..\\b", ".", " ", "a/"]) expect(ThreadFormat.projectPath(path)).toBeNull();
    expect(ThreadFormat.fileName("src\\api\\b.ts")).toBe("b.ts");
  });
});

describe("a group of reads and searches", () => {
  it("uses the ACP location for the compact label", () => {
    const row = rowOf(call("r", { kind: "read", name: "Viewing /project/a.ts", locations: [{ path: "/project/a.ts" }] }));
    expect(row).toMatchObject({ row: "group", acpTitle: "a.ts" });
  });
  const read = (id: string, path: string, line?: number) => call(id, { kind: "read", name: path, locations: [{ path, ...(line === undefined ? {} : { line }) }] });
  const search = (id: string, query: string) => call(id, { kind: "search", name: `${query} en src`, input: new Map([["pattern", KoeValue.str(query)]]) });

  it("one read", () => {
    const row = rowOf(read("r1", "src/a.ts", 12));
    expect(row).toMatchObject({ row: "group", title: "Leyó 1 archivo", detail: null, opens: true, opensByDefault: false, state: "succeeded" });
    expect(row.row === "group" && row.entries).toEqual([{ id: "r1", isSearch: false, file: { path: "src/a.ts", line: 12 }, text: "src/a.ts", detail: "línea 12" }]);
  });

  it("three reads and one search, and three reads with several searches", () => {
    expect(rowOf(read("r1", "a.ts"), search("s1", "buscarRecetas"), read("r2", "b.ts"), read("r3", "c.ts"))).toMatchObject({
      title: "Leyó 3 archivos",
      detail: "y buscó «buscarRecetas»",
      icon: "doc.text",
    });
    expect(rowOf(read("r1", "a.ts"), search("s1", "x"), search("s2", "y"))).toMatchObject({ title: "Leyó 1 archivo", detail: "y buscó 2 veces" });
  });

  it("searches only, one or several", () => {
    expect(rowOf(search("s1", "TODO"))).toMatchObject({ title: "Buscó «TODO»", detail: null, icon: "magnifyingglass" });
    expect(rowOf(search("s1", "a"), search("s2", "b"))).toMatchObject({ title: "Buscó 2 veces", detail: null });
  });

  it("a failed read is a step of its own, with its verb", () => {
    const row = rowOf(call("r1", { kind: "read", name: "x.ts", state: "failed", locations: [{ path: "src/x.ts" }] }));
    expect(row).toMatchObject({ row: "tool", object: "x.ts", state: "failed", look: { verb: "Leyó" }, opens: false });
  });
});

describe("an edit", () => {
  it("finished with its diff: +N −M, it opens but starts closed, the turn's first too; «Abrir en Archivos» at its line", () => {
    const row = rowOf(call("e1", { kind: "edit", name: "busqueda.ts", diff: diff(), locations: [{ path: "src/api/busqueda.ts", line: 12 }] }));
    expect(row).toMatchObject({
      row: "edit",
      name: "busqueda.ts",
      path: "src/api/busqueda.ts",
      file: { path: "src/api/busqueda.ts", line: 12 },
      additions: 2,
      deletions: 1,
      counts: { added: "+2", removed: "−1" },
      truncatedNotice: null,
      opens: true,
      opensByDefault: false,
      look: { verb: "Editó", icon: "pencil" },
    });
  });

  it("never borrows a line from another path", () => {
    const locations = [{ path: "other.ts", line: 99 }];
    expect(rowOf(call("e", { kind: "edit", diff: diff(), locations }))).toMatchObject({ file: { line: null } });
    expect(rowOf(call("e", { kind: "edit", diff: diff(), locations: [...locations, { path: "./src//api/busqueda.ts", line: 7 }] }))).toMatchObject({ file: { line: 7 } });
  });

  it("a cut diff has its notice; a new file says «Creó»; an absolute path has no «Abrir en Archivos»", () => {
    expect(rowOf(call("e1", { kind: "edit", diff: diff({ truncated: true }) }))).toMatchObject({ truncatedNotice: t("thread_diff_truncated") });
    expect(rowOf(call("e1", { kind: "edit", diff: diff({ isNewFile: true, filePath: "src/nuevo.ts" }) }))).toMatchObject({ name: "nuevo.ts", look: { verb: "Creó", icon: "doc.badge.plus" } });
    expect(rowOf(call("e1", { kind: "edit", diff: diff({ filePath: "/etc/hosts" }) }))).toMatchObject({ file: null, opens: true });
  });

  it("in course it says «Editando» and cannot open, even with its diff; without a diff it does not open", () => {
    expect(rowOf(call("e1", { kind: "edit", state: "running", diff: diff() }))).toMatchObject({ look: { verb: "Editando" }, state: "running", counts: null, opens: false, opensByDefault: false });
    expect(rowOf(call("e1", { kind: "edit", locations: [{ path: "a.ts" }] }))).toMatchObject({ additions: null, deletions: null, counts: null, opens: false });
  });

  it("the counts: «+N» unless only lines were removed, «−M» only when some were", () => {
    expect([threadCounts(16, 0), threadCounts(3, 1), threadCounts(0, 4), threadCounts(0, 0)]).toEqual([
      { added: "+16", removed: null },
      { added: "+3", removed: "−1" },
      { added: null, removed: "−4" },
      { added: "+0", removed: null },
    ]);
  });
});

describe("a command", () => {
  const bash = (output: ChatTool["output"], fields: Partial<ChatTool> = {}) =>
    call("x1", { kind: "execute", name: "npm test", input: new Map([["command", KoeValue.str("npm test -- --run")]]), durationMs: 8_000, ...(output === undefined ? {} : { output }), ...fields });

  it("exit 0: silent, whole command, it opens but starts closed", () => {
    expect(rowOf(bash({ text: "ok\nok", truncated: false, exitCode: 0 }))).toMatchObject({
      row: "command",
      command: "npm test -- --run",
      prompt: "$ npm test -- --run",
      failure: null,
      lastLines: null,
      output: "ok\nok",
      opens: true,
      opensByDefault: false,
      look: { verb: "Ejecutó" },
    });
  });

  it("exit 1 is red; a signal wins over the code; a cut output says its last lines; no code, no exit line", () => {
    expect(rowOf(bash({ text: "FAIL", truncated: false, exitCode: 1 }, { state: "failed" }))).toMatchObject({ failure: "Salió con 1", state: "failed", opensByDefault: true });
    expect(rowOf(bash({ text: "", truncated: false, exitCode: 143, signal: "SIGTERM" }, { state: "failed" }))).toMatchObject({ opens: false, failure: t("thread_exit_signal", "SIGTERM") });
    expect(rowOf(bash({ text: "a\nb\nc", truncated: true, exitCode: 0 }))).toMatchObject({ lastLines: t("thread_output_last_lines", 3) });
    expect(rowOf(bash({ text: "listo", truncated: false }))).toMatchObject({ failure: null, opens: true });
  });

  it("in course: «Ejecutando», no duration and it does not open; finished without output it does not open", () => {
    expect(rowOf(bash(undefined, { state: "running" }))).toMatchObject({ look: { verb: "Ejecutando" }, state: "running", opens: false, opensByDefault: false });
    expect(rowOf(bash({ text: " \n\t", truncated: false, exitCode: 0 }, { state: "failed" }))).toMatchObject({ failure: t("tool_failed"), opens: false });
    expect(rowOf(call("d", { kind: "delete", state: "denied" }))).toMatchObject({ failure: t("tool_failed"), opens: false });
    expect(rowOf(call("e", { kind: "edit", state: "failed", output: { text: "error", truncated: false } }))).toMatchObject({ failure: t("tool_failed"), opensByDefault: true });
    expect(rowOf(bash(undefined))).toMatchObject({ opens: false, opensByDefault: false });
  });

  it("keeps tool names stable while the translated verb changes", () => {
    for (const running of [true, false]) {
      expect(threadStepLook(t, "execute", "commandExecution", false, running).name).toBe("commandExecution");
      expect(threadStepLook(t, "edit", "fileChange", true, running).name).toBe("fileChange");
      expect(threadStepLook(t, "other", "mcp__koe__list_tasks").name).toBe("koe · list_tasks");
    }
  });

  it.each(["WebSearch", "webSearch"])("shows the query of %s", (name) => {
    const web = call("web", { name, kind: "fetch", input: new Map([["query", KoeValue.str("swift concurrency")]]) });
    expect(rowOf(web)).toMatchObject({ look: { name } });
    expect(subjectOf(web)).toBe("swift concurrency");
  });

  it("an array command is joined; without one, the call's name", () => {
    expect(subjectOf(call("x", { kind: "execute", name: "Ejecutar", input: new Map([["command", KoeValue.arr([KoeValue.str("go"), KoeValue.str("test")])]]) }))).toBe("go test");
    expect(subjectOf(call("x", { kind: "execute", name: "npm install" }))).toBe("npm install");
  });
});

describe("other steps", () => {
  it("delete, move and fetch say their verb and object", () => {
    expect(rowOf(call("d", { kind: "delete", locations: [{ path: "src/viejo.ts" }], durationMs: 300 }))).toMatchObject({ row: "tool", object: "viejo.ts", look: { verb: "Eliminó" } });
    expect(rowOf(call("f", { kind: "fetch", input: new Map([["url", KoeValue.str("https://example.com")]]) }))).toMatchObject({ object: "https://example.com", look: { verb: "Consultó", icon: "globe" } });
  });

  it("a call without kind is today's tool row; other, think and switch_mode have no verb and today's icon", () => {
    const old = call("b", { name: "Bash", input: new Map([["command", KoeValue.str("ls")]]), diff: diff() });
    expect(rowOf(old)).toEqual({ row: "call", id: "b", entry: old, answer: null });
    expect(rowOf(call("o", { kind: "other", name: "Bash", input: new Map([["command", KoeValue.str("ls")]]) }))).toMatchObject({ row: "tool", object: "ls", look: { icon: "terminal", verb: null }, opens: false });
  });

  it("an answered permission shows the localized option kind, else the outcome's button; closed shows nothing", () => {
    const options: PermissionOption[] = [
      { optionId: "a", kind: "allow_once", name: "Permitir una vez" },
      { optionId: "r", kind: "reject_once" },
      { optionId: "c", kind: PermissionOptionKind.of("custom"), name: "Review" },
    ];
    expect(permissionAnswerText(t, permission("p", { outcome: "allowed", options, optionId: "c" }))).toBe("Review");
    expect(permissionAnswerText(t, permission("p", { outcome: "allowed", options, optionId: "a" }))).toBe(t("allow"));
    expect(permissionAnswerText(t, permission("p", { outcome: "denied", options, optionId: "r" }))).toBe(t("deny"));
    expect(permissionAnswerText(t, permission("p", { outcome: "allowed_always" }))).toBe(t("always"));
    expect(permissionAnswerText(t, permission("p", { outcome: "closed" }))).toBeNull();
    const step = rowOf(call("x1", { kind: "execute", output: { text: "", truncated: false, exitCode: 0 } }), permission("perm-x1", { toolUseId: "x1", outcome: "allowed", options, optionId: "a" }));
    expect(step).toMatchObject({ row: "command", answer: t("allow") });
    expect(answeredPermissionRow(t, permission("p", { outcome: "denied" }), engineText)).toMatchObject({ object: "¿Ejecutar?", state: "failed", answer: t("deny"), look: { icon: "terminal", verb: null } });
  });

  it("an answered permission without its call says what the agent asked through the engine's texts, and its tool's name without them", () => {
    const step: ThreadStep = { step: "permission", id: "p", entry: permission("p", { outcome: "allowed" }) };
    expect(threadStepRow(t, step, engineText)).toMatchObject({ row: "tool", object: "¿Ejecutar?", answer: t("allow") });
    expect(threadStepRow(t, step)).toMatchObject({ row: "tool", object: "Bash" });
  });

  it("a step's state is named for accessibility: in course, done or failed", () => {
    expect((["running", "succeeded", "failed"] as const).map((state) => stepStateLabel(t, state))).toEqual([t("tool_running"), t("tool_succeeded"), t("tool_failed")]);
  });
});

describe("the same rows in English", () => {
  // The same models with the English catalogue: what each row says comes from it, never from Spanish in the code.
  const en = createTexts("en").t;
  const rowIn = (...entries: ChatEntry[]) => threadStepRow(en, onlyStep(entries));
  const read = (id: string, path: string, line?: number) => call(id, { kind: "read", name: path, locations: [{ path, ...(line === undefined ? {} : { line }) }] });
  const search = (id: string, query: string) => call(id, { kind: "search", name: `${query} in src`, input: new Map([["pattern", KoeValue.str(query)]]) });
  const bash = (output: ChatTool["output"], fields: Partial<ChatTool> = {}) =>
    call("x1", { kind: "execute", name: "npm test", input: new Map([["command", KoeValue.str("npm test -- --run")]]), durationMs: 8_000, ...(output === undefined ? {} : { output }), ...fields });

  it("the verbs of each kind", () => {
    expect(
      ([["read"], ["search"], ["edit"], ["edit", true], ["edit", false, true], ["execute"], ["execute", false, true], ["delete"], ["move"], ["fetch"]] as const).map(
        ([kind, isNewFile, running]) => threadStepLook(en, kind, "Read", isNewFile ?? false, running ?? false).verb,
      ),
    ).toEqual(["Read", "Searched", "Edited", "Created", "Editing", "Ran", "Running", "Deleted", "Moved", "Fetched"]);
  });

  it("grouped reads and searches: one read with its line, several reads with one or several searches, searches only", () => {
    const one = rowIn(read("r1", "src/a.ts", 12));
    expect(one).toMatchObject({ row: "group", title: "Read 1 file", detail: null });
    expect(one.row === "group" && one.entries).toEqual([{ id: "r1", isSearch: false, file: { path: "src/a.ts", line: 12 }, text: "src/a.ts", detail: "line 12" }]);
    expect(rowIn(read("r1", "a.ts"), search("s1", "findRecipes"), read("r2", "b.ts"), read("r3", "c.ts"))).toMatchObject({ title: "Read 3 files", detail: "and searched «findRecipes»" });
    expect(rowIn(read("r1", "a.ts"), search("s1", "x"), search("s2", "y"))).toMatchObject({ title: "Read 1 file", detail: "and searched 2 times" });
    expect(rowIn(search("s1", "TODO"))).toMatchObject({ title: "Searched «TODO»", detail: null });
    expect(rowIn(search("s1", "a"), search("s2", "b"))).toMatchObject({ title: "Searched 2 times", detail: null });
  });

  it("a step's state is named in English: in course, done or failed", () => {
    expect((["running", "succeeded", "failed"] as const).map((state) => stepStateLabel(en, state))).toEqual(["Running", "Done", "Failed"]);
  });

  it("an edit says «Edited» with its counts, «Created» for a new file, «Editing» in course, and its cut diff's notice", () => {
    expect(rowIn(call("e1", { kind: "edit", diff: diff(), locations: [{ path: "src/api/busqueda.ts", line: 12 }] }))).toMatchObject({ look: { verb: "Edited" }, counts: { added: "+2", removed: "−1" } });
    expect(rowIn(call("e1", { kind: "edit", diff: diff({ isNewFile: true }) }))).toMatchObject({ look: { verb: "Created" } });
    expect(rowIn(call("e1", { kind: "edit", state: "running", diff: diff() }))).toMatchObject({ look: { verb: "Editing" }, counts: null });
    expect(rowIn(call("e1", { kind: "edit", diff: diff({ truncated: true }) }))).toMatchObject({ truncatedNotice: "The diff is cut: only its start is shown" });
  });

  it("the failure's reason: «Exited with N» with its code, the signal, and the common text without a code; never «Exited with 0»", () => {
    expect(rowIn(bash({ text: "FAIL", truncated: false, exitCode: 1 }, { state: "failed" }))).toMatchObject({ failure: "Exited with 1", state: "failed", opensByDefault: true, look: { verb: "Ran" } });
    expect(rowIn(bash({ text: "", truncated: false, exitCode: 143, signal: "SIGTERM" }, { state: "failed" }))).toMatchObject({ failure: "Ended by SIGTERM", opens: false });
    expect(rowIn(bash({ text: "", truncated: false, exitCode: 0 }, { state: "failed" }))).toMatchObject({ failure: "Failed", opens: false });
    expect(rowIn(bash({ text: "", truncated: false }, { state: "failed" }))).toMatchObject({ failure: "Failed" });
    expect(rowIn(call("e", { kind: "edit", state: "failed", output: { text: "error", truncated: false } }))).toMatchObject({ failure: "Failed", opensByDefault: true });
    expect(rowIn(bash({ text: "ok", truncated: false, exitCode: 0 }))).toMatchObject({ failure: null });
    expect(rowIn(bash({ text: "a\nb\nc", truncated: true, exitCode: 0 }))).toMatchObject({ lastLines: "Last 3 lines" });
    expect(rowIn(bash(undefined, { state: "running" }))).toMatchObject({ look: { verb: "Running" } });
  });

  it("a rejection: the step fails with the common text, and an answered permission says the outcome's button", () => {
    expect(rowIn(call("d", { kind: "delete", state: "denied", locations: [{ path: "src/old.ts" }] }))).toMatchObject({ failure: "Failed", state: "failed", look: { verb: "Deleted" } });
    expect(answeredPermissionRow(en, permission("p", { outcome: "denied" }), engineText)).toMatchObject({ state: "failed", answer: "Deny" });
    expect(permissionAnswerText(en, permission("p", { outcome: "allowed_always" }))).toBe("Always");
  });

  it("the turn's thinking and working labels", () => {
    const time = (ms: number) => `${Math.floor(ms / 60_000)}:00`;
    expect(threadTurnLine(en, { start: 0, end: 0, steps: 0, working: true, thinking: true }, 64_000, time).text).toBe("Thinking… · 1 min 4 s");
    expect(threadTurnLine(en, { start: 0, end: 0, steps: 0, working: true, thinking: false }, 64_000, time)).toEqual({ isWorking: true, text: "Working · 1 min 4 s" });
    expect(threadTurnLine(en, { start: 0, end: 241_000, steps: 9, working: false, thinking: false }, 0, time).text).toBe("0:00–4:00 · 4 min · 9 steps");
    expect(threadTurnLine(en, { start: 0, end: 6_000, steps: 1, working: false, thinking: false }, 0, time).text).toBe("0:00 · 6 s · 1 step");
  });
});

describe("the other blocks", () => {
  describe("the plan bar", () => {
    const plan = (id: string, rev: number, entries: { content: string; status: string; priority?: string }[], ts = 2): ChatEntry =>
      ({ ...base(id, ts), rev, kind: "plan", plan: { entries } }) as ChatEntry;
    const five = [
      { content: "Localizar", status: "completed" },
      { content: "Paginar", status: "in_progress", priority: "high" },
      { content: "Cargar más", status: "pending" },
      { content: "Probar", status: "blocked" },
    ];

    it("shows the last turn's newest plan while it works, with «N de M», the step in course and «Prioridad alta»", () => {
      const bar = threadPlanBar(t, [user("u", 1), plan("plan-1", 2, five)], true);
      expect(bar).toMatchObject({ id: "plan-1", title: t("thread_plan_title"), done: 1, total: 4, fraction: 0.25, progress: t("thread_plan_progress", 1, 4), current: "Paginar" });
      expect(bar?.entries.map((entry) => [entry.state, entry.stateLabel, entry.priority])).toEqual([
        ["done", t("tool_succeeded"), null],
        ["inProgress", t("tool_running"), t("thread_plan_high_priority")],
        ["pending", t("pending"), null],
        // A status this app does not know counts as pending and keeps its name.
        ["pending", "blocked", null],
      ]);
    });

    it("a new revision of the same id changes it in place; another turn's plan, a finished turn and an empty plan", () => {
      const done = five.map((entry) => ({ ...entry, status: "completed" }));
      expect(threadPlanBar(t, [user("u", 1), plan("plan-1", 2, done)], true)).toMatchObject({ id: "plan-1", done: 4, current: null });
      expect(threadPlanBar(t, [user("u", 1), plan("plan-1", 1, five), user("u2", 5)], true)).toBeNull();
      expect(threadPlanBar(t, [user("u", 1), plan("plan-1", 1, five)], false)).toBeNull();
      expect(threadPlanBar(t, [user("u", 1), plan("plan-1", 1, [])], true)).toMatchObject({ total: 0, fraction: 0 });
    });
  });

  it("the turn's line: «Trabajando · …» while it works, from its start with a fixed clock; the range, rounded time and steps once finished", () => {
    const time = (ms: number) => `${Math.floor(ms / 60_000)}:00`;
    expect(threadTurnLine(t, { start: 0, end: 0, steps: 0, working: true, thinking: false }, 64_000, time)).toEqual({ isWorking: true, text: t("thread_working", "1 min 4 s") });
    expect(threadTurnLine(t, { start: 0, end: 0, steps: 0, working: true, thinking: false }, 0, time)).toEqual({ isWorking: true, text: t("thread_working", "1 s") });
    expect(threadTurnLine(t, { start: 0, end: 241_000, steps: 9, working: false, thinking: false }, 0, time)).toEqual({ isWorking: false, text: "0:00–4:00 · 4 min · 9 pasos" });
    expect(threadTurnLine(t, { start: 0, end: 6_000, steps: 1, working: false, thinking: false }, 0, time).text).toBe("0:00 · 6 s · 1 paso");
  });

  it("the turn's line as the chat shows it: in course only while the session processes; a finished one always", () => {
    const time = (ms: number) => `${Math.floor(ms / 60_000)}:00`;
    const working = { start: 0, end: 0, steps: 0, working: true, thinking: false };
    expect(threadTurnLineShown(t, working, true, 64_000, time)).toEqual({ isWorking: true, text: t("thread_working", "1 min 4 s") });
    // Waiting for the user on a question: no count.
    expect(threadTurnLineShown(t, working, false, 64_000, time)).toBeNull();
    expect(threadTurnLineShown(t, { start: 0, end: 120_000, steps: 2, working: false, thinking: false }, false, 0, time)?.text).toBe("0:00–2:00 · 2 min · 2 pasos");
  });

  it("the chat's own processing line: none for the user's turn the thread counts; today's for the engine's own turn and for a thread without the turn", () => {
    const turn = [user("u", 1), call("x", { kind: "execute", state: "running" }, 2)];
    expect(threadProcessingLine(threadBlocks(turn, true), true, false)).toBeNull();
    expect(threadProcessingLine(threadBlocks(turn, false), true, true)).toBe("background");
    expect(threadProcessingLine(threadBlocks([], true), true, false)).toBe("user");
    expect(threadProcessingLine(threadBlocks(turn, true), false, false)).toBeNull();
  });

  it("the delivery mark says something only when there is something to say", () => {
    expect(threadDeliveryMark(t, "sending", true)).toBeNull();
    expect(threadDeliveryMark(t, "received", true)).toBeNull();
    expect(threadDeliveryMark(t, "delivered", false)).toBeNull();
    expect(threadDeliveryMark(t, "sending", false)).toMatchObject({ mark: "queued", text: t("message_queued"), retryTitle: null });
    expect(threadDeliveryMark(t, "failed", true)).toMatchObject({ mark: "notSent", text: t("message_not_sent"), retryTitle: t("retry"), isFailure: true });
    expect(threadDeliveryMark(t, "discarded", true)).toMatchObject({ mark: "cancelled", text: t("message_cancelled") });
  });

  it("the permission card's title by its call, and its buttons: the agent's names in order, or Permitir, Siempre, Rechazar", () => {
    const pending = (entries: ChatEntry[]) => threadBlocks(entries, true).find((block) => block.block === "permission") as Extract<ThreadBlock, { block: "permission" }>;
    const bash = call("x1", { kind: "execute", state: "running", input: new Map([["command", KoeValue.str("npm install -D msw")]]) });
    expect(threadPermissionPrompt(t, pending([bash, permission("p", { toolUseId: "x1" })]), engineText)).toMatchObject({ title: t("thread_permission_run_command"), command: "npm install -D msw", prompt: "$ npm install -D msw" });
    const edit = call("e1", { kind: "edit", state: "running", diff: diff({ isNewFile: true }) });
    expect(threadPermissionPrompt(t, pending([edit, permission("p", { toolUseId: "e1" })]), engineText)).toMatchObject({ title: t("thread_permission_create_file"), diff: diff({ isNewFile: true }), prompt: null });
    expect(threadPermissionPrompt(t, pending([permission("p", { tool: "WebFetch" })]), engineText)).toMatchObject({ title: t("permission_required"), tool: "WebFetch", message: "¿Ejecutar?" });

    const named: PermissionOption[] = [
      { optionId: "a", kind: "allow_once", name: "Permitir una vez" },
      { optionId: "s", kind: "allow_always", name: "Permitir siempre" },
      { optionId: "r", kind: "reject_once", name: "Rechazar" },
    ];
    expect(threadPermissionButtons(t, named, false).map((button) => [button.title, button.style, button.option.optionId])).toEqual([
      ["Permitir una vez", "primary", "a"],
      ["Permitir siempre", "plain", "s"],
      ["Rechazar", "reject", "r"],
    ]);
    expect(threadPermissionButtons(t, undefined, true).map((button) => [button.title, button.style, button.option.kind])).toEqual([
      [t("allow"), "primary", "allow_once"],
      [t("always"), "plain", "allow_always"],
      [t("deny"), "reject", "reject_once"],
    ]);
    expect(threadPermissionButtons(t, [], false).map((button) => button.option.kind)).toEqual(["allow_once", "reject_once"]);
  });
});

it("uses the shared project paths for Files", () => {
  const table = resolve(import.meta.dirname, "../../../../assets/chat-thread/paths.json");
  const paths = JSON.parse(readFileSync(table, "utf8")) as Record<string, string | null>;
  for (const [path, expected] of Object.entries(paths)) {
    const row = rowOf(call("e", { kind: "edit", diff: diff({ filePath: path }) }));
    expect(row, path).toMatchObject({ file: expected === null ? null : { path: expected } });
  }
});

it("offers disclosure for long or multiline KoeCode notices", () => {
  const table = resolve(import.meta.dirname, "../../../../assets/chat-thread/notices.json");
  const notices = JSON.parse(readFileSync(table, "utf8")) as Record<string, boolean>;
  for (const [text, expected] of Object.entries(notices)) expect(canFoldNotice(text), text).toBe(expected);
});
