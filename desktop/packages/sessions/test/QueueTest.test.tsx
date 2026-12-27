/*
 * The messages waiting for a session: the queue's summary,
 * and the line above the chat's text field folded and unfolded, over the app's window and its fake engines. The queue
 * is read when the chat opens and after a reconnection, and follows `session.queue_changed` with no call between the
 * events.
 */
import { OWN_ENGINE_ID } from "@koe/koewire-client";
import { type SessionRef, refKey, sessionQueues, sessionRef } from "@koe/state";
import { KoeWire } from "@koe/testing";
import { createTexts } from "@koe/texts";
import { type QueueEntry, type QueueWaiting, RpcMethods, type Session } from "@koecode/koewire";
import { act, cleanup, fireEvent } from "@testing-library/react";
import { afterEach, describe, expect, it } from "vitest";
import { type Mounted, SHARED, S_WEB, all, mount, one, textsOf, twoEngines } from "../../shell/test/support";
import { chatQueueSummary, queueSummary, queueWaitsFor, sessionsFeature, timeOf } from "../src/index";

afterEach(cleanup);

const en = createTexts("en").t;
const es = createTexts("es").t;

const WEB = sessionRef(OWN_ENGINE_ID, S_WEB);
const MAIN = sessionRef(OWN_ENGINE_ID, SHARED);
const LIGHTHOUSE = { kind: "session", sessionId: SHARED, name: "lighthouse api" } as const;
const T0 = 1_764_362_040_000;

/** orbit docs' queue: four messages of lighthouse api, the first waiting for the user's answer. */
const ORBIT: readonly QueueEntry[] = [1, 2, 3, 4].map((n) =>
  KoeWire.queueEntry(`q${n}`, { sender: LIGHTHOUSE, queuedAt: T0 + n * 60_000, excerpt: `Página ${n}: ¿la revisas antes de publicar?`, waiting: n === 1 ? "user" : "behind" }),
);

async function open(m: Mounted, ref: SessionRef): Promise<void> {
  act(() => m.app.navigation.select(ref));
  await m.settle();
}

const chatOf = (m: Mounted, ref: SessionRef): HTMLElement => one(m.container, `.koe-chat[data-ref="${refKey(ref)}"]`);
const lineOf = (m: Mounted, ref: SessionRef): HTMLElement | null => chatOf(m, ref).querySelector<HTMLElement>(".koe-chat-queue");
const lineText = (m: Mounted, ref: SessionRef): string | null => lineOf(m, ref)?.querySelector('[data-field="queue-line"]')?.textContent ?? null;
const queueCalls = (m: Mounted) => m.engines.own.host.callsOf(RpcMethods.SessionQueue).map((call) => call.paramsOf(RpcMethods.SessionQueue).sessionId);
const unfold = (m: Mounted, ref: SessionRef) => act(() => void fireEvent.click(one(chatOf(m, ref), ".koe-chat-queue-line")));
const rowsOf = (m: Mounted, ref: SessionRef) =>
  all(chatOf(m, ref), ".koe-chat-queue-entry").map((row) => ({
    id: row.dataset.entry,
    sender: textsOf(row, '[data-field="sender"]')[0],
    queuedAt: textsOf(row, '[data-field="queued-at"]')[0],
    excerpt: textsOf(row, '[data-field="excerpt"]')[0],
    waitsFor: textsOf(row, '[data-field="waits-for"]')[0] ?? null,
  }));

/** The engine's queue of S_WEB is now `entries`, and the session's count with it (its next `rev`); told to nobody. */
function engineQueue(m: Mounted, entries: readonly QueueEntry[]): Session {
  const host = m.engines.own.host;
  host.queues = new Map([[S_WEB, entries]]);
  const session = host.sessions.find((s) => s.id === S_WEB) as Session;
  const { queuedMessages: _, ...rest } = session;
  const next: Session = entries.length > 0 ? { ...rest, rev: session.rev + 1, queuedMessages: entries.length } : { ...rest, rev: session.rev + 1 };
  host.sessions = host.sessions.map((s) => (s.id === S_WEB ? next : s));
  return next;
}

/** The engine's queue of S_WEB changes as the engine tells it: the whole queue, then the session with its count. */
function queueChanges(m: Mounted, entries: readonly QueueEntry[]): void {
  const next = engineQueue(m, entries);
  act(() => {
    m.engines.own.link.current.emit(KoeWire.event({ type: "session.queue_changed", sessionId: S_WEB, entries }));
    m.engines.own.link.current.emit(KoeWire.event({ type: "session.upsert", session: next }));
  });
}

async function mountWithQueue(entries: readonly QueueEntry[] = ORBIT, koe = false): Promise<Mounted> {
  const engines = await twoEngines();
  engines.own.host.queues = new Map([[S_WEB, entries]]);
  engines.own.host.sessions = engines.own.host.sessions.map((s) =>
    s.id === S_WEB ? { ...s, queuedMessages: entries.length, ...(koe ? { role: "orchestrator" as const, name: "Koe" } : {}) } : s,
  );
  engines.own.store.reload();
  const m = await mount({ features: [sessionsFeature], engines });
  await m.settle();
  return m;
}

describe("QueueTest: the summary", () => {
  const entry = (id: string, o: Parameters<typeof KoeWire.queueEntry>[1] = {}) => KoeWire.queueEntry(id, o);

  it("names the distinct senders in delivery order, at most two, then an ellipsis; one entry in the singular", () => {
    const three = [
      entry("a", { sender: { kind: "session", name: "Billing" } }),
      entry("b", { sender: { kind: "koe", name: "Koe" }, kind: "koe" }),
      entry("c", { sender: { kind: "engine" }, kind: "notice" }),
    ];
    expect(queueSummary(three, 3, en, "en").line).toBe("3 messages waiting: from Billing, Koe…");
    expect(queueSummary(three.slice(0, 1), 1, en, "en").line).toBe("1 message waiting: from Billing");
    expect(queueSummary(three.slice(0, 1), 1, es, "es").line).toBe("1 mensaje esperando: de Billing");
    // Two entries of the same sender name it once.
    expect(queueSummary([three[0]!, three[0]!], 2, en, "en").line).toBe("2 messages waiting: from Billing");
  });

  it("is hidden with nothing waiting, and past the 50 entries the session's count is the larger one", () => {
    expect(queueSummary([], 0, en, "en")).toEqual({ count: 0, line: null, rows: [] });
    expect(queueSummary([], 4, en, "en").line).toBeNull();
    expect(queueSummary(ORBIT, 72, en, "en").line).toBe("72 messages waiting: from lighthouse api");
    expect(queueSummary(ORBIT, undefined, en, "en").count).toBe(4);
  });

  it("reads Koe, the engine and the user as senders, and keeps an unknown kind", () => {
    const rows = queueSummary(
      [
        entry("k", { sender: { kind: "koe", sessionId: SHARED, name: "Koe (manager)" }, kind: "koe" }),
        entry("n", { sender: { kind: "engine" }, kind: "notice" }),
        entry("u", { sender: { kind: "user" }, kind: "user" }),
        entry("o", { sender: { kind: "koe", name: "Koe" }, kind: "koe" }),
        entry("x", { sender: { kind: "robot" as never, name: "Robot" }, kind: "telegram" as never, excerpt: "beep" }),
        entry("s", { sender: { kind: "session" } }),
      ],
      6,
      es,
      "es",
    ).rows;
    expect(rows.map((row) => row.sender)).toEqual(["Koe", "KoeCode", "Tú", "Koe", "Robot", "Otra sesión"]);
    expect(rows[4]?.excerpt).toBe("beep");
  });

  it("gives each value the first entry waits for its own phrase, none for an unknown one, and none for the others", () => {
    const values: QueueWaiting[] = ["user", "turn_end", "safe_point", "user_typing", "starting", "behind", "held"];
    const phrases = values.map((waiting) => queueSummary([entry("a", { waiting }), entry("b", { waiting })], 2, en, "en").rows.map((row) => row.waitsFor));
    expect(phrases.map(([first]) => first)).toEqual([
      "Goes when you answer",
      "Goes when the session ends its turn",
      "Goes in at the turn's next pause",
      "Goes when you stop typing or speaking",
      "Goes when the session has started",
      "Goes after the messages before it",
      "Held while Koe is paused",
    ]);
    expect(new Set(phrases.map(([first]) => first)).size).toBe(values.length);
    expect(phrases.every(([, second]) => second === null)).toBe(true);
    expect(queueSummary([entry("a", { waiting: "tomorrow" as never })], 1, en, "en").rows[0]?.waitsFor).toBeNull();
    for (const waiting of values) expect(queueWaitsFor(waiting, es)).not.toBe(queueWaitsFor(waiting, en));
  });

  it("in Koe's session leaves out the engine's notices and counts only what it shows; any other session keeps them", () => {
    const mixed = [
      entry("n1", { sender: { kind: "engine" }, kind: "notice", excerpt: "Resumen" }),
      entry("m1", { sender: { kind: "session", name: "Billing" }, kind: "session" }),
      entry("n2", { sender: { kind: "engine" }, kind: "notice", excerpt: "Plan terminado" }),
      entry("u1", { sender: { kind: "user" }, kind: "user" }),
    ];
    const koe = chatQueueSummary({ canRead: true, entries: mixed, queuedMessages: 4, koe: true }, en, "en");
    expect(koe.count).toBe(2);
    expect(koe.line).toBe("2 messages waiting: from Billing, You");
    expect(koe.rows.map((row) => row.id)).toEqual(["m1", "u1"]);
    // Only notices: nothing to show.
    expect(chatQueueSummary({ canRead: true, entries: [mixed[0]!, mixed[2]!], queuedMessages: 2, koe: true }, en, "en")).toEqual({ count: 0, line: null, rows: [] });
    // Another session: unchanged, with the session's own count.
    const other = chatQueueSummary({ canRead: true, entries: mixed, queuedMessages: 4, koe: false }, en, "en");
    expect(other).toEqual(queueSummary(mixed, 4, en, "en"));
    expect(other.rows.map((row) => row.id)).toEqual(["n1", "m1", "n2", "u1"]);
  });

  it("shows an excerpt as the engine gave it, clipped or not", () => {
    const clipped = "Revisa la página 42, que tiene tres ejemplos con la ruta cambiada y…";
    expect(queueSummary([entry("a", { excerpt: clipped })], 1, en, "en").rows[0]?.excerpt).toBe(clipped);
  });
});

describe("QueueTest: the line above the chat bar", () => {
  it("orbit docs: the line, unfolded in delivery order, then four deliveries from 4 to 0 with no call between them", async () => {
    const m = await mountWithQueue();
    await open(m, WEB);
    expect(queueCalls(m)).toEqual([S_WEB]);
    expect(lineText(m, WEB)).toBe("4 mensajes esperando: de lighthouse api");
    // Folded by default.
    expect(all(chatOf(m, WEB), ".koe-chat-queue-entry")).toEqual([]);
    // The chat's last line, below the prompt cards: the session's chat bar follows it at the tab's foot.
    const queue = lineOf(m, WEB) as HTMLElement;
    expect(queue.nextElementSibling).toBeNull();

    unfold(m, WEB);
    expect(one(chatOf(m, WEB), ".koe-chat-queue-line").getAttribute("aria-expanded")).toBe("true");
    expect(rowsOf(m, WEB)).toEqual(
      ORBIT.map((entry, index) => ({
        id: entry.id,
        sender: "lighthouse api",
        queuedAt: timeOf(entry.queuedAt, "es"),
        excerpt: entry.excerpt,
        waitsFor: index === 0 ? "Se envía cuando respondas" : null,
      })),
    );

    // The user answered: the engine delivers them one by one.
    const counts: (string | null)[] = [];
    for (let left = 3; left >= 0; left--) {
      queueChanges(m, ORBIT.slice(4 - left).map((entry, index) => (index === 0 ? { ...entry, waiting: "turn_end" } : entry)));
      await m.settle();
      counts.push(lineText(m, WEB));
      if (left > 0) expect(rowsOf(m, WEB).map((row) => row.id)).toEqual(ORBIT.slice(4 - left).map((entry) => entry.id));
    }
    expect(counts).toEqual(["3 mensajes esperando: de lighthouse api", "2 mensajes esperando: de lighthouse api", "1 mensaje esperando: de lighthouse api", null]);
    expect(lineOf(m, WEB)).toBeNull();
    expect(queueCalls(m)).toEqual([S_WEB]);

    // A new queue comes back folded.
    queueChanges(m, ORBIT.slice(0, 1));
    await m.settle();
    expect(lineText(m, WEB)).toBe("1 mensaje esperando: de lighthouse api");
    expect(lineOf(m, WEB)?.dataset.expanded).toBe("false");
  });

  it("folds when the session leaves the screen, lets its queue go, and reads it again when it comes back", async () => {
    const m = await mountWithQueue();
    await open(m, WEB);
    unfold(m, WEB);
    expect(rowsOf(m, WEB)).toHaveLength(4);

    await open(m, MAIN);
    expect(m.engines.own.store.state.value.heldList(sessionQueues, S_WEB)).toBeUndefined();
    // While it is not on screen the engine's queue changes; its events are not kept.
    queueChanges(m, ORBIT.slice(2));
    await m.settle();

    await open(m, WEB);
    expect(queueCalls(m)).toEqual([S_WEB, SHARED, S_WEB]);
    expect(lineText(m, WEB)).toBe("2 mensajes esperando: de lighthouse api");
    expect(lineOf(m, WEB)?.dataset.expanded).toBe("false");
  });

  it("after a reconnection the queue is read again and nothing stale stays", async () => {
    const m = await mountWithQueue();
    await open(m, WEB);
    expect(lineText(m, WEB)).toBe("4 mensajes esperando: de lighthouse api");

    act(() => m.engines.own.link.drop());
    await m.settle();
    engineQueue(m, ORBIT.slice(3));
    act(() => void m.engines.own.link.connect());
    await m.settle();
    expect(queueCalls(m)).toEqual([S_WEB, S_WEB]);
    expect(lineText(m, WEB)).toBe("1 mensaje esperando: de lighthouse api");

    act(() => m.engines.own.link.drop());
    await m.settle();
    engineQueue(m, []);
    act(() => void m.engines.own.link.connect());
    await m.settle();
    expect(lineOf(m, WEB)).toBeNull();
  });

  it("Koe's chat: the line counts and lists no notice of the engine to Koe", async () => {
    const queue = [
      KoeWire.queueEntry("n1", { sender: { kind: "engine" }, kind: "notice", excerpt: "Resumen de la tarde" }),
      KoeWire.queueEntry("m1", { sender: LIGHTHOUSE, excerpt: "¿Reviso el pedido?" }),
      KoeWire.queueEntry("n2", { sender: { kind: "engine" }, kind: "notice", excerpt: "El plan 3 terminó" }),
    ];
    const m = await mountWithQueue(queue, true);
    await open(m, WEB);
    expect(lineText(m, WEB)).toBe("1 mensaje esperando: de lighthouse api");
    expect(lineOf(m, WEB)?.dataset.count).toBe("1");
    unfold(m, WEB);
    expect(rowsOf(m, WEB).map((row) => row.id)).toEqual(["m1"]);

    // Only notices left: no line.
    queueChanges(m, [queue[0]!, queue[2]!]);
    await m.settle();
    expect(lineOf(m, WEB)).toBeNull();
  });

  it("another session's chat keeps the notices in its line", async () => {
    const queue = [KoeWire.queueEntry("n1", { sender: { kind: "engine" }, kind: "notice", excerpt: "Aviso" }), KoeWire.queueEntry("m1", { sender: LIGHTHOUSE })];
    const m = await mountWithQueue(queue);
    await open(m, WEB);
    expect(lineText(m, WEB)).toBe("2 mensajes esperando: de KoeCode, lighthouse api");
  });

  it("Koe's message in the list: a clipped excerpt as given", async () => {
    const m = await mountWithQueue([
      KoeWire.queueEntry("o1", { sender: { kind: "koe", name: "Koe" }, kind: "koe", excerpt: "Sube la beta a producción…", waiting: "turn_end" }),
    ]);
    await open(m, WEB);
    expect(lineText(m, WEB)).toBe("1 mensaje esperando: de Koe");
    unfold(m, WEB);
    const row = one(chatOf(m, WEB), ".koe-chat-queue-entry");
    expect(row.querySelector('[data-field="order"], [data-field="lapses"]')).toBeNull();
    expect(textsOf(row, '[data-field="excerpt"]')).toEqual(["Sube la beta a producción…"]);
    expect(textsOf(row, '[data-field="waits-for"]')).toEqual(["Se envía cuando la sesión acabe su turno"]);
  });
});
