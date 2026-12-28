/*
 * The work thread as the chat draws it (ThreadViews.tsx), over the app's window and its fake engines: the agent's text
 * without a bubble, the user's without a time or a tick and with a mark only when there is something to say, and the
 * steps in cards (their state, what opens and what starts open: a group to its paths, an edit to today's diff
 * card with a linked path, a command to its output; only failures with output start open). Items without the thread's fields keep today's tool row.
 * Thinking shares the working clock; a finished turn ends with its line, and the user's
 * turn in course with «Trabajando · …» in place of «Procesando…».
 */
import { OWN_ENGINE_ID } from "@koe/koewire-client";
import { type SessionRef, refKey, sessionRef } from "@koe/state";
import { KoeWire, KoeWireFixtures, page } from "@koe/testing";
import { createTexts } from "@koe/texts";
import { type ChatItem, type ChatTool, KoeValue, RpcMethods, type Session } from "@koecode/koewire";
import { act, cleanup, fireEvent } from "@testing-library/react";
import { afterEach, describe, expect, it, vi } from "vitest";
import { OPEN_FILE_TARGET_ID } from "../../shell/src/index";
import { type Mounted, P_WEB, S_APP_2, S_WEB, all, mount, one, textsOf } from "../../shell/test/support";
import { sessionsFeature } from "../src/index";

afterEach(() => {
  cleanup();
  vi.useRealTimers();
  vi.unstubAllGlobals();
});

const es = createTexts("es").t;

const STOPPED = sessionRef(OWN_ENGINE_ID, S_APP_2);
const WEB = sessionRef(OWN_ENGINE_ID, S_WEB);

async function open(m: Mounted, ref: SessionRef): Promise<void> {
  act(() => m.app.navigation.select(ref));
  await m.settle();
}

const chatOf = (m: Mounted, ref: SessionRef): HTMLElement => one(m.container, `.koe-chat[data-ref="${refKey(ref)}"]`);
const sends = (m: Mounted) => m.engines.own.host.callsOf(RpcMethods.SessionSend).map((call) => call.paramsOf(RpcMethods.SessionSend));

const user = (id: string, ts: number, text: string): ChatItem => KoeWire.userItem(id, ts, text, { sessionId: S_APP_2 });
const assistant = (id: string, ts: number, text: string): ChatItem => KoeWire.assistantItem(id, ts, text, { sessionId: S_APP_2 });
function tool(id: string, ts: number, fields: Partial<ChatTool>): ChatItem {
  return { ...KoeWire.item(id, 1, ts, "tool", { sessionId: S_APP_2 }), tool: { toolUseId: id, name: "Tool", state: "succeeded", ...fields } };
}
const diff = (filePath: string, truncated = false) => ({
  filePath,
  isNewFile: false,
  hunks: [{ oldStart: 12, oldLines: 1, newStart: 12, newLines: 2, lines: ["-a", "+b", "+c"] }],
  ...(truncated ? { truncated } : {}),
});

/** The window with STOPPED's chat open on `items`. */
async function chatWith(items: ChatItem[], language: "es" | "en" = "es"): Promise<{ m: Mounted; chat: HTMLElement; step: (id: string) => HTMLElement }> {
  const m = await mount({ features: [sessionsFeature], language });
  m.engines.own.host.history = (sessionId) => (sessionId === S_APP_2 ? page(items) : page([]));
  await open(m, STOPPED);
  const chat = chatOf(m, STOPPED);
  return { m, chat, step: (id) => one(chat, `[data-step="${id}"]`) };
}

/** The line of a step: a button when it opens. */
const lineOf = (step: HTMLElement): HTMLElement => step.querySelector<HTMLElement>(".koe-thread-disclosure") ?? one(step, ".koe-thread-line");

describe("ChatThreadViewsTest", () => {
  it.each(["es", "en"] as const)("keeps each row visible as details open in %s", async (language) => {
    const { chat, step } = await chatWith([
      user("u", 1, "Go"),
      tool("e1", 2, { kind: "edit", diff: diff("a.ts") }),
      tool("e2", 3, { kind: "edit", diff: diff("b.ts") }),
      assistant("a", 4, "Next"),
      tool("r1", 5, { kind: "read", locations: [{ path: "a.ts" }] }),
      tool("r2", 6, { kind: "read", locations: [{ path: "b.ts" }] }),
      tool("f", 7, { kind: "execute", state: "failed" }),
      assistant("b", 8, "Retry"),
      tool("f2", 9, { kind: "execute", state: "failed" }),
      tool("f3", 10, { kind: "execute", state: "failed" }),
      assistant("c", 11, "Last"),
      tool("single", 12, { kind: "execute" }),
    ], language);
    expect(all(chat, ".koe-thread-steps")).toHaveLength(4);
    fireEvent.click(lineOf(step("e1")));
    expect(all(chat, ".koe-thread-steps").map((card) => all(card, ".koe-thread-step").length)).toEqual([2, 2, 2, 1]);
    expect(lineOf(step("e1")).getAttribute("aria-expanded")).toBe("true");
    expect(step("e1").closest("[hidden]")).toBeNull();
  });

  it("the agent's text has no bubble, in the chat's column; the user's bubble has no time and no tick", async () => {
    const { chat } = await chatWith([user("u1", 1_000, "Arregla el login"), assistant("a1", 2_000, "**Hecho**")]);
    const text = one(chat, '[data-entry="a1"]');
    expect(text.classList.contains("koe-chat-text")).toBe(true);
    expect(text.querySelector(".koe-chat-bubble")).toBeNull();
    expect(one(text, ".koe-markdown strong").textContent).toBe("Hecho");
    const prompt = one(chat, '[data-entry="u1"]');
    expect(one(prompt, ".koe-chat-bubble").textContent).toBe("Arregla el login");
    expect(prompt.querySelector(".koe-chat-time")).toBeNull();
    expect(prompt.querySelector(".koe-chat-mark")).toBeNull();
    expect(prompt.querySelector(".koe-chat-footer")).toBeNull();
  });

  it("a prompt's mark says only what there is to say: «En cola», «No enviado» with «Reintentar» (the same message_id, one bubble), «Cancelado»", async () => {
    const m = await mount({ features: [sessionsFeature] });
    await open(m, WEB);
    const markOf = (id: string): HTMLElement[] => all(chatOf(m, WEB), `[data-entry="${id}"] .koe-chat-delivery`);
    const field = one(m.container, `.koe-chat-bar[data-ref="${refKey(WEB)}"] .koe-chat-input`);
    const send = async (text: string): Promise<string> => {
      fireEvent.change(field, { target: { value: text } });
      fireEvent.keyDown(field, { key: "Enter" });
      await m.settle();
      return all(chatOf(m, WEB), '[data-kind="user"]').at(-1)?.dataset.entry ?? "";
    };

    // Refused: «No enviado» in red, with «Reintentar», which sends it again with its id, in the same bubble.
    m.engines.own.host.failing.set(RpcMethods.SessionSend.name, "unavailable");
    const failed = await send("rechazado");
    expect(markOf(failed).map((mark) => [mark.dataset.mark, mark.textContent, mark.dataset.failure])).toEqual([["notSent", es("message_not_sent"), "true"]]);
    expect(textsOf(chatOf(m, WEB), `[data-entry="${failed}"] [data-action="retry"]`)).toEqual([es("retry")]);
    m.engines.own.host.failing.delete(RpcMethods.SessionSend.name);
    fireEvent.click(one(chatOf(m, WEB), `[data-entry="${failed}"] [data-action="retry"]`));
    await m.settle();
    expect(sends(m).map((params) => params.messageId)).toEqual([failed, failed]);
    expect(all(chatOf(m, WEB), '[data-kind="user"]')).toHaveLength(1);
    // Gone out: nothing under it.
    expect(markOf(failed)).toEqual([]);

    // The engine away: «En cola», without a retry.
    act(() => m.engines.own.link.drop());
    await m.settle();
    const queued = await send("luego");
    expect(markOf(queued).map((mark) => [mark.dataset.mark, mark.textContent])).toEqual([["queued", es("message_queued")]]);
    expect(all(chatOf(m, WEB), `[data-entry="${queued}"] [data-action="retry"]`)).toEqual([]);
    act(() => void m.engines.own.link.connect());
    await m.settle();

    // Discarded by the engine: «Cancelado», grey.
    act(() => m.engines.own.link.current.emit(KoeWire.chat(KoeWire.userItem(queued, 5_000, "luego", { sessionId: S_WEB, rev: 2, delivery: "discarded" }))));
    await m.settle();
    expect(markOf(queued).map((mark) => [mark.dataset.mark, mark.textContent, mark.dataset.failure])).toEqual([["cancelled", es("message_cancelled"), undefined]]);
  });

  it("each step is a line with its icon, verb and object: the leading icon announces state", async () => {
    const { step } = await chatWith([
      user("u1", 1_000, "Haz el build"),
      tool("x1", 1_001, { kind: "execute", name: "commandExecution", input: new Map([["command", KoeValue.str("npm run build")]]), state: "running" }),
      tool("e1", 1_002, { kind: "edit", name: "fileChange", state: "running", diff: diff("src/a.ts") }),
      tool("d1", 1_003, { kind: "delete", name: "Delete", locations: [{ path: "src/viejo.ts" }], state: "failed", durationMs: 2_000 }),
      tool("f1", 1_004, { kind: "fetch", input: new Map([["url", KoeValue.str("https://example.com")]]), durationMs: 6_000 }),
    ]);

    const running = step("x1");
    expect(running.dataset.state).toBe("running");
    expect(one(running, ".koe-thread-spoken").textContent).toBe(es("thread_step_running"));
    expect(one(running, ".koe-thread-lead").getAttribute("aria-label")).toBe(es("tool_running"));
    expect(lineOf(running).tagName).toBe("DIV");
    expect(running.querySelector("button, .koe-thread-chevron")).toBeNull();
    expect(one(running, ".koe-thread-lead [data-icon]").dataset.icon).toBe("terminal");
    expect([one(running, ".koe-thread-verb").textContent, one(running, ".koe-thread-object").textContent]).toEqual(["commandExecution", "npm run build"]);

    // An edit in course cannot open, even with its diff.
    const editing = step("e1");
    expect(lineOf(editing).tagName).toBe("DIV");
    expect(editing.querySelector(".koe-chat-diff, .koe-thread-counts")).toBeNull();
    expect(one(editing, ".koe-thread-verb").textContent).toBe("fileChange");

    const failed = step("d1");
    expect(failed.dataset.state).toBe("failed");
    expect(one(failed, ".koe-thread-lead").getAttribute("aria-label")).toBe(es("tool_failed"));
    expect(one(failed, ".koe-thread-exit").textContent).toBe(es("tool_failed"));
    expect(one(failed, ".koe-thread-lead [data-icon]").dataset.icon).toBe("xmark.bin");
    expect([one(failed, ".koe-thread-verb").textContent, one(failed, ".koe-thread-object").textContent, failed.querySelector('[data-field="duration"]')]).toEqual([
      "Delete",
      "viejo.ts",
      null,
    ]);

    const fetched = step("f1");
    expect(one(fetched, ".koe-thread-lead").getAttribute("aria-label")).toBe(es("tool_succeeded"));
    expect(one(fetched, ".koe-thread-lead [data-icon]").dataset.icon).toBe("globe");
    expect(one(fetched, ".koe-thread-object").textContent).toBe("https://example.com");
    // All in one card.
    expect(all(fetched.closest(".koe-thread-steps") as HTMLElement, ".koe-thread-step").map((element) => element.dataset.step)).toEqual(["x1", "e1", "d1", "f1"]);
  });

  it("announces a denied step without offering empty output", async () => {
    const { step } = await chatWith([
      user("u", 1, "Go"),
      tool("denied", 2, { kind: "execute", state: "denied", output: { text: "", truncated: false, exitCode: 0 } }),
    ]);
    const row = step("denied");
    expect(one(row, ".koe-thread-lead").getAttribute("aria-label")).toBe(es("tool_failed"));
    expect(one(row, ".koe-thread-exit").textContent).toBe(es("tool_failed"));
    expect(row.querySelector("button, .koe-thread-detail")).toBeNull();
  });

  it("reads and searches in a row are one step, closed, that opens to the paths with their lines", async () => {
    const { chat, m } = await chatWith([
      user("u1", 1_000, "Mira el código"),
      tool("r1", 1_001, { kind: "read", name: "Read", locations: [{ path: "src/a.ts", line: 12 }] }),
      tool("s1", 1_002, { kind: "search", name: "Grep", input: new Map([["pattern", KoeValue.str("buscarRecetas")]]) }),
      tool("r2", 1_003, { kind: "read", name: "Read", locations: [{ path: "src/b.ts" }] }),
      tool("s2", 1_004, { kind: "search", name: "Glob", input: new Map([["pattern", KoeValue.str("*.ts")]]) }),
    ]);
    const group = one(chat, '[data-row="group"]');
    expect(all(group, ".koe-thread-verb").map((el) => el.textContent)).toEqual(["Read", "Grep", "Glob"]);
    expect(all(group, ".koe-thread-object").map((el) => el.textContent)).toEqual(["2 archivos", "buscarRecetas", "*.ts"]);
    expect(group.querySelector(".koe-thread-files")).toBeNull();
    expect(one(group, ".koe-thread-lead").getAttribute("aria-label")).toBe(es("tool_succeeded"));
    const line = lineOf(group);
    expect(line.getAttribute("aria-expanded")).toBe("false");
    expect(line.title).toBe(es("show_details"));

    fireEvent.click(line);
    expect(line.getAttribute("aria-expanded")).toBe("true");
    expect(all(group, ".koe-thread-files li").map((entry) => [one(entry, ".koe-thread-file-path").textContent, entry.querySelector(".koe-thread-file-detail")?.textContent ?? null])).toEqual([
      ["src/a.ts", es("thread_line", 12)],
      ["buscarRecetas", null],
      ["src/b.ts", null],
      ["*.ts", null],
    ]);
    const navigate = vi.spyOn(m.app, "navigate");
    const names = all(group, "[data-action=open-in-files]");
    expect(names).toHaveLength(2);
    for (const name of names) fireEvent.click(name);
    expect(navigate.mock.calls.map(([request]) => request)).toEqual(
      [{ path: "src/a.ts", line: 12 }, { path: "src/b.ts" }].map((file) => ({
        kind: "target", targetId: OPEN_FILE_TARGET_ID, data: { engineId: OWN_ENGINE_ID, sessionId: S_APP_2, ...file },
      })),
    );
    expect(line.getAttribute("aria-expanded")).toBe("true");
    fireEvent.click(line);
    expect(group.querySelector(".koe-thread-files")).toBeNull();
  });

  it.each(["running", "succeeded", "failed"] as const)("announces a linked edit's %s state once across its icon and controls", async (state) => {
    const { step } = await chatWith([
      user("u", 1, "Go"),
      tool("edit", 2, { kind: "edit", name: "a.ts", state, diff: diff("src/a.ts") }),
    ]);
    const row = step("edit");
    const status = es(`tool_${state}`);
    const line = one(row, ".koe-thread-line");
    const controls = line.querySelectorAll("[role=img], button");
    expect(controls).toHaveLength(state === "running" ? 2 : 3);
    const labels = Array.from(controls, (node) => node.getAttribute("aria-label") ?? "");
    expect(labels.join(" ").split(status)).toHaveLength(2);
    expect(labels[state === "running" ? 0 : 2]).toContain(status);
    if (state === "failed") expect(one(line, ".koe-thread-exit").getAttribute("aria-hidden")).toBe("true");
  });

  it("an edit shows +N −M and opens to today's diff card, headed by its linked path and notice; every edit starts closed, the turn's first too", async () => {
    const { m, step } = await chatWith([
      user("u1", 1_000, "Arregla la búsqueda"),
      tool("e1", 1_001, { kind: "edit", name: "busqueda.ts", diff: diff("src/api/busqueda.ts", true), locations: [{ path: "src/api/busqueda.ts", line: 12 }] }),
      tool("e2", 1_002, { kind: "edit", name: "hosts", diff: diff("/etc/hosts") }),
    ]);
    const first = step("e1");
    expect(textsOf(first, ".koe-thread-counts [data-count]")).toEqual(["+2", "−1"]);
    expect(lineOf(first).getAttribute("aria-expanded")).toBe("false");
    expect(first.querySelector(".koe-chat-diff")).toBeNull();
    const file = one(first, "[data-action=open-in-files]");
    const openFile = vi.spyOn(m.app, "navigate");
    expect(first.querySelector("button button")).toBeNull();
    expect(file.textContent).toBe("busqueda.ts");
    expect(file.getAttribute("aria-label")).toContain(es("thread_open_in_files"));
    expect(lineOf(first).getAttribute("aria-label")).toContain(es("tool_succeeded"));
    file.focus();
    expect(document.activeElement).toBe(file);
    fireEvent.click(file);
    expect(openFile).toHaveBeenCalledWith({ kind: "target", targetId: OPEN_FILE_TARGET_ID, data: { engineId: OWN_ENGINE_ID, sessionId: S_APP_2, path: "src/api/busqueda.ts", line: 12 } });
    expect(lineOf(first).getAttribute("aria-expanded")).toBe("false");
    fireEvent.click(lineOf(first));
    expect(openFile).toHaveBeenCalledTimes(1);
    openFile.mockClear();
    const card = one(first, ".koe-chat-diff");
    expect(one(card, ".koe-chat-diff-name").textContent).toBe("src/api/busqueda.ts");
    // The step's line has the counts: the card's header does not repeat them.
    expect(card.querySelector(".koe-chat-diff-counts")).toBeNull();
    expect(one(card, '[data-field="diff-truncated"]').textContent).toBe(es("thread_diff_truncated"));
    expect(all(card, ".koe-diff-line").map((line) => line.dataset.line)).toEqual(["removed", "added", "added"]);

    // «Abrir en Archivos» goes to the one opener, through the navigation, at the edit's line.
    const navigate = vi.spyOn(m.app, "navigate");
    fireEvent.click(one(card, '[data-action="open-in-files"]'));
    expect(navigate).toHaveBeenCalledWith({ kind: "target", targetId: OPEN_FILE_TARGET_ID, data: { engineId: OWN_ENGINE_ID, sessionId: S_APP_2, path: "src/api/busqueda.ts", line: 12 } });

    // The turn's second edit starts closed too; open, a path outside the session's folder has no «Abrir en Archivos».
    const second = step("e2");
    expect(second.querySelector(".koe-chat-diff")).toBeNull();
    fireEvent.click(lineOf(second));
    expect(one(second, ".koe-chat-diff-name").textContent).toBe("/etc/hosts");
    expect(second.querySelector('[data-action="open-in-files"], [data-field="diff-truncated"]')).toBeNull();
  });

  it("shows elapsed time from the engine timestamp only from ten seconds", async () => {
    vi.useFakeTimers();
    vi.setSystemTime(10999);
    vi.stubGlobal("IntersectionObserver", class {
      private callback: IntersectionObserverCallback;
      constructor(callback: IntersectionObserverCallback) { this.callback = callback; }
      observe() { this.callback([{ isIntersecting: true } as IntersectionObserverEntry], this as unknown as IntersectionObserver); }
      disconnect() {}
    });
    const { step } = await chatWith([user("u", 900, "Test"), tool("x", 1000, { kind: "execute", state: "running" })]);
    const clock = () => step("x").querySelector('[data-field="duration"]')?.textContent;
    expect(clock()).toBeUndefined();
    act(() => { vi.advanceTimersByTime(1); });
    expect(clock()).toBe("10 s");
    act(() => { vi.advanceTimersByTime(1000); });
    expect(clock()).toBe("11 s");
  });

  it("measures overflow again when the header changes width", async () => {
    let measure = () => {};
    vi.stubGlobal("ResizeObserver", class {
      constructor(callback: () => void) { measure = callback; }
      observe() {}
      disconnect() {}
    });
    const { step } = await chatWith([user("u", 900, "Test"), tool("x", 1000, {
      kind: "execute", name: "Bash", input: new Map([["command", KoeValue.str("pwd")]]),
      output: { text: "/project", truncated: false },
    })]);
    const item = step("x");
    fireEvent.click(lineOf(item));
    const label = one(item, ".koe-thread-object");
    Object.defineProperty(label, "scrollWidth", { value: 100 });
    act(() => measure());
    expect(one(item, ".koe-thread-prompt").textContent).toBe("$ pwd");
    Object.defineProperty(label, "clientWidth", { value: 100 });
    act(() => measure());
    expect(item.querySelector(".koe-thread-prompt")).toBeNull();
    expect(one(item, ".koe-chat-detail-text").textContent).toBe("/project");
  });

  it("opens a multiline command even without output", async () => {
    const { step } = await chatWith([user("u", 900, "Test"), tool("x", 1000, { kind: "execute", name: "pwd\nls" })]);
    fireEvent.click(lineOf(step("x")));
    expect(one(step("x"), ".koe-chat-detail-text").textContent).toBe("$ pwd\nls");
  });

  it("a finished command hides its duration, and opens to its output with «Salió con N» and «Últimas N líneas»; only one that failed starts open", async () => {
    const { step } = await chatWith([
      user("u1", 1_000, "Pasa las pruebas"),
      tool("x1", 1_001, {
        kind: "execute",
        name: "npm test",
        input: new Map([["command", KoeValue.str("npm test -- --run")]]),
        durationMs: 8_000,
        output: { text: "ok\n12 passed", truncated: true, exitCode: 0 },
      }),
      tool("x2", 1_002, { kind: "execute", name: "npm run lint", input: new Map([["command", KoeValue.str("npm run lint")]]), state: "failed", output: { text: "1 error", truncated: false, exitCode: 1 } }),
      tool("x3", 1_003, { kind: "execute", name: "ls", input: new Map([["command", KoeValue.str("ls")]]), output: { text: "a.ts", truncated: false } }),
    ]);
    const passed = step("x1");
    expect([one(passed, ".koe-thread-object").textContent, passed.querySelector('[data-field="duration"]')]).toEqual(["npm test -- --run", null]);
    expect(lineOf(passed).getAttribute("aria-expanded")).toBe("false");
    expect(passed.querySelector(".koe-chat-detail-text")).toBeNull();
    fireEvent.click(lineOf(passed));
    expect(passed.querySelector(".koe-thread-prompt")).toBeNull();
    expect(passed.querySelector(".koe-thread-exit")).toBeNull();
    expect(one(passed, ".koe-thread-last-lines").textContent).toBe(es("thread_output_last_lines", 2));
    expect(one(passed, ".koe-chat-detail-text").textContent).toBe("ok\n12 passed");

    expect(lineOf(step("x2")).getAttribute("aria-expanded")).toBe("true");
    expect(one(step("x2"), ".koe-thread-exit").textContent).toBe(es("thread_exit_code", 1));
    // No exit code from the agent: no exit line, and the output still shows.
    expect(lineOf(step("x3")).getAttribute("aria-expanded")).toBe("false");
    fireEvent.click(lineOf(step("x3")));
    expect(step("x3").querySelector(".koe-thread-exit")).toBeNull();
    expect(one(step("x3"), ".koe-chat-detail-text").textContent).toBe("a.ts");

    fireEvent.click(lineOf(passed));
    expect(passed.querySelector(".koe-chat-detail-text")).toBeNull();
    fireEvent.click(lineOf(passed));
    expect(one(passed, ".koe-chat-detail-text").textContent).toBe("ok\n12 passed");
  });

  it("without the thread's fields the row stays as today: a call without kind is today's tool pill; no diff, output or duration, nothing opens; an unknown kind is drawn as other", async () => {
    const { chat, step } = await chatWith([
      user("u1", 1_000, "Lista"),
      tool("b1", 1_001, { name: "Bash", input: new Map([["command", KoeValue.str("ls")]]), detail: { primaryInfo: "ls" } }),
      tool("e1", 1_002, { kind: "edit", name: "a.ts", locations: [{ path: "src/a.ts" }] }),
      tool("x1", 1_003, { kind: "execute", name: "make", input: new Map([["command", KoeValue.str("make")]]) }),
      tool("n1", 1_004, { kind: "a_new_kind" as NonNullable<ChatTool["kind"]>, name: "Bash", input: new Map([["command", KoeValue.str("pwd")]]) }),
      tool("o1", 1_005, { kind: "other", name: "Bash", input: new Map([["command", KoeValue.str("pwd")]]) }),
    ]);
    const old = step("b1");
    expect(old.dataset.row).toBe("call");
    const pill = one(old, '[data-entry="b1"][data-kind="tool"] .koe-chat-tool-pill');
    expect(one(pill, ".koe-chat-tool-name").textContent).toBe("Bash");
    expect(one(pill, ".koe-chat-tool-summary").textContent).toBe("ls");

    for (const id of ["e1", "x1"]) {
      expect(lineOf(step(id)).tagName).toBe("DIV");
      expect(step(id).querySelector('[data-field="duration"], .koe-thread-counts')).toBeNull();
    }
    // An unknown kind looks like `other`: today's icon by its name, no verb, and it does not open.
    const look = (id: string) => [step(id).dataset.row, one(step(id), ".koe-thread-lead [data-icon]").dataset.icon, one(step(id), ".koe-thread-verb").textContent, lineOf(step(id)).tagName];
    expect(look("n1")).toEqual(["tool", "terminal", "Bash", "DIV"]);
    expect(look("n1")).toEqual(look("o1"));
    expect(chat.querySelector('[data-kind="unknown"]')).toBeNull();
  });
});

describe("ChatThreadViewsTest, the thought and the end of a turn", () => {
  const thought = (id: string, ts: number, text: string, durationMs?: number): ChatItem => ({
    ...KoeWire.item(id, 1, ts, "thought", { sessionId: S_APP_2 }),
    thought: { text, ...(durationMs === undefined ? {} : { durationMs }) },
  });
  /** A time of day as the turn's line writes it: the language's short form. */
  const clock = (ms: number) => new Intl.DateTimeFormat("es", { hour: "numeric", minute: "2-digit" }).format(new Date(ms));

  it("uses the same card and clock for thinking, working and a restored unfinished thought", async () => {
    const m = await mount({ features: [sessionsFeature] });
    const start = Date.now() - 64_000;
    const call = { ...tool("x", start, { kind: "execute", name: "test" }), sessionId: S_WEB };
    const openThought = { ...thought("th", start + 1, "private"), sessionId: S_WEB };
    m.engines.own.host.history = () => page([call, openThought]);
    await open(m, WEB);
    const chat = chatOf(m, WEB);
    expect(chat.textContent).not.toContain("Pensando…");
    await emit(m, KoeWire.upsert(web(2, { activity: "working" })));
    const card = one(chat, ".koe-thread-steps");
    const clock = one(card, ".koe-thread-meta");
    expect(clock.textContent).toMatch(/^Pensando… · 1 min/);
    expect(chat.textContent).not.toContain("private");
    expect(chat.textContent).not.toContain("Trabajando");
    await emit(m, KoeWire.chat({ ...openThought, rev: 2, thought: { text: "private", durationMs: 0 } }));
    expect(one(chat, ".koe-thread-steps")).toBe(card);
    expect(one(card, ".koe-thread-meta")).toBe(clock);
    expect(clock.textContent).toMatch(/^Trabajando · 1 min/);
    expect(chat.textContent).not.toContain("private");
  });

  it("a finished turn with files ends with its text and line", async () => {
    const start = 1_000;
    const { chat } = await chatWith([
      user("u1", start, "Arregla la búsqueda"),
      tool("e1", start + 1_000, { kind: "edit", name: "busqueda.ts", diff: diff("src/api/busqueda.ts") }),
      tool("e2", start + 2_000, { kind: "edit", name: "busqueda.ts", diff: diff("src/api/busqueda.ts", true) }),
      tool("r1", start + 3_000, { kind: "read", locations: [{ path: "README.md" }] }),
      assistant("a1", start + 4_000, "Hecho."),
      {
        ...KoeWire.item("f1", 1, start + 241_000, "files", { sessionId: S_APP_2 }),
        files: {
          files: [
            { path: "src/api/busqueda.ts", status: "modified", additions: 4, deletions: 2 },
            { path: "notas.txt", status: "added", additions: 3, deletions: 0 },
          ],
        },
      },
    ]);
    const list = one(chat, ".koe-chat-list");
    const order = Array.from(list.children).map((element) => (element as HTMLElement).dataset.entry ?? (element as HTMLElement).dataset.block);
    expect(order.slice(-2)).toEqual(["a1", "meta"]);
    expect(chat.querySelector("[data-summary]")).toBeNull();

    // Its line, in the caption style: the range, the duration rounded to minutes and its steps (two edits and a read).
    const meta = one(chat, '.koe-thread-meta[data-working="false"]');
    expect(meta.textContent).toBe(es("thread_turn_meta", `${clock(start)}–${clock(start + 241_000)}`, "4 min", 3));
    expect(meta.querySelector(".koe-ui-spinner")).toBeNull();
    expect(chat.querySelector(".koe-chat-processing")).toBeNull();
  });

  /** web main, which the engine says works, with its history. */
  function web(rev: number, changes: Partial<Session> = {}): Session {
    return { ...KoeWireFixtures.session(S_WEB, { name: "web main", projectId: P_WEB, sortOrder: 2, rev }), ...changes };
  }
  async function emit(m: Mounted, ...frames: Parameters<Mounted["engines"]["own"]["link"]["current"]["emit"]>[0][]): Promise<void> {
    act(() => {
      for (const frame of frames) m.engines.own.link.current.emit(frame);
    });
    await m.settle();
  }

  it("uses the ACP provider to show the title alone, including calls without a kind", async () => {
    const m = await mount({ features: [sessionsFeature] });
    const input = new Map([["command", KoeValue.str("npm test")]]);
    m.engines.own.host.history = () => page([
      { ...tool("cmd", 1, { name: "Run tests", kind: "execute", input }), sessionId: S_WEB },
      { ...tool("old", 2, { name: "Check tests", input }), sessionId: S_WEB },
    ]);
    await emit(m, KoeWire.upsert(web(2, { provider: "acp", agent: "gemini" })));
    await open(m, WEB);
    const chat = chatOf(m, WEB);
    expect(one(chat, ".koe-thread-verb").textContent).toBe("Run tests");
    expect(one(chat, ".koe-chat-tool-name").textContent).toBe("Check tests");
    expect(chat.textContent).not.toContain("npm test");
  });

  it("opens a failed tool on update and keeps its reason visible when folded", async () => {
    const m = await mount({ features: [sessionsFeature] });
    const item = KoeWire.item("d", 1, Date.now(), "tool", { sessionId: S_WEB });
    const base = { toolUseId: "d", name: "delete", kind: "delete" } as const;
    m.engines.own.host.history = () => page([{ ...item, tool: { ...base, state: "running" } }]);
    await open(m, WEB);
    await emit(m, KoeWire.chat({ ...item, rev: 2, tool: { ...base, state: "failed", output: { text: "busy", truncated: false, exitCode: 2 } } }));
    const row = one(chatOf(m, WEB), "[data-step=d]");
    expect(one(row, ".koe-chat-detail-text").textContent).toBe("busy");
    fireEvent.click(lineOf(row));
    expect(row.querySelector(".koe-thread-detail")).toBeNull();
    expect(one(row, ".koe-thread-exit").textContent).toBe(es("thread_exit_code", 2));
    fireEvent.click(lineOf(row));
    expect(one(row, ".koe-chat-detail-text").textContent).toBe("busy");
  });

  it("moves the only clock into the active card and keeps rows visible across updates and completion", async () => {
    const m = await mount({ features: [sessionsFeature] });
    const start = Date.now() - 60_000;
    const command = (id: string, offset: number, state: "running" | "succeeded" = "succeeded"): ChatItem => ({
      ...KoeWire.item(id, 1, start + offset, "tool", { sessionId: S_WEB }),
      tool: { toolUseId: id, name: "test", kind: "execute", state },
    });
    m.engines.own.host.history = () => page([
      KoeWire.userItem("u", start, "Go", { sessionId: S_WEB }),
      command("a", 1), command("b", 2),
      KoeWire.assistantItem("text", start + 3, "Next", { sessionId: S_WEB }),
    ]);
    await open(m, WEB);
    await emit(m, KoeWire.upsert(web(2, { activity: "working" })));
    const chat = chatOf(m, WEB);
    expect(one(chat, ".koe-chat-list > .koe-thread-meta").dataset.working).toBe("true");
    await emit(m, KoeWire.chat(command("c", 4)), KoeWire.chat(command("d", 5, "running")));
    const active = one(chat, ".koe-thread-steps:has([data-step=d])");
    const clock = one(active, ".koe-thread-meta");
    await emit(m, KoeWire.chat({ ...command("d", 5), rev: 2 }), KoeWire.chat(command("e", 6)));
    expect(all(chat, ".koe-thread-meta")).toEqual([clock]);
    expect(all(active, ".koe-thread-step")).toHaveLength(3);
    await emit(m, KoeWire.chat(KoeWire.assistantItem("done", start + 7, "Done", { sessionId: S_WEB })), KoeWire.upsert(web(3, { activity: "idle" })));
    expect(all(chat, ".koe-thread-meta")).toHaveLength(1);
    expect(one(chat, ".koe-chat-list > .koe-thread-meta").dataset.working).toBe("false");
  });

  it("while the user's turn works, «Trabajando · 1 min 4 s» with the spinner replaces «Procesando…» and counts each second; not while a permission waits; the engine's own turn keeps its line", async () => {
    const start = Date.UTC(2026, 11, 15, 9, 33);
    vi.useFakeTimers({ toFake: ["Date", "setInterval", "clearInterval"] });
    vi.setSystemTime(start + 64_000);
    const m = await mount({ features: [sessionsFeature] });
    m.engines.own.host.history = (sessionId) =>
      sessionId === S_WEB
        ? page([
            KoeWire.userItem("u1", start, "Pasa las pruebas", { sessionId: S_WEB }),
            { ...KoeWire.item("x1", 1, start + 1_000, "tool", { sessionId: S_WEB }), tool: { toolUseId: "x1", name: "npm test", kind: "execute", state: "running" } },
          ])
        : page([]);
    await open(m, WEB);
    await emit(m, KoeWire.upsert(web(2, { activity: "working" })));
    const chat = chatOf(m, WEB);
    const working = () => all(chat, '.koe-thread-meta[data-working="true"]');
    expect(working()).toHaveLength(1);
    expect(working()[0]?.closest(".koe-thread-steps")).toBeTruthy();
    expect(working()[0]?.textContent).toBe(es("thread_working", "1 min 4 s"));
    expect(working()[0]?.querySelector(".koe-ui-spinner")).toBeTruthy();
    // «Procesando…» is gone.
    expect(chat.querySelector(".koe-chat-processing")).toBeNull();

    act(() => vi.advanceTimersByTime(1_000));
    expect(working()[0]?.textContent).toBe(es("thread_working", "1 min 5 s"));

    // A permission waits: the card says it, not the line.
    await emit(
      m,
      KoeWire.chat({ ...KoeWire.permissionItem("x1", start + 2_000, 1), sessionId: S_WEB }),
      KoeWire.upsert(web(3, { activity: "waiting_permission", pendingPermission: KoeWire.permission("x1") })),
    );
    expect(working()).toEqual([]);
    expect(chat.querySelector(".koe-chat-processing")).toBeNull();

    // The engine's own turn: today's «Trabajando en segundo plano», without a count.
    await emit(m, KoeWire.upsert(web(4, { activity: "working", turnOrigin: "background" })));
    expect(working()).toEqual([]);
    expect(all(chat, ".koe-chat-processing").map((line) => [line.dataset.processing, line.textContent])).toEqual([["background", es("working_in_background")]]);
    expect(one(chat, '[data-processing="background"] .koe-ui-spinner').getAttribute("aria-hidden")).toBe("true");
  });
});
