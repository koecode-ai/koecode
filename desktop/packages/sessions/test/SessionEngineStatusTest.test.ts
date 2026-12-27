/*
 * The words, the dot and the reason of a session from its engine's one state (`state`, `waiting_for` with `kind`,
 * `signal`, and for a block its `reason` and `retry_at`): every `state` × `waiting_for.kind` × `signal`, every block
 * reason, the case of a session without those fields, and the values this app does not know. The Mac's
 * `SessionEngineStateTests`.
 */
import { type Attention, BLOCK_REASONS, attention, sessionBlock } from "@koe/state";
import { type Language, createTexts } from "@koe/texts";
import type { Session, SessionBlockReason, SessionState, SessionWaitKind, WaitSignal } from "@koecode/koewire";
import { describe, expect, it } from "vitest";
import { type TerminalPrompt, terminalPrompt } from "../src/chatModel";
import { type SessionStatusKind, type StatusColor, isBackgroundTurn, sessionStatus, sessionStatusKind, sessionTint, statusText } from "../src/sessionStatus";
import { question, session } from "./fixtures";

const texts = (language: Language) => createTexts(language, { onMissing: (key) => expect.fail(`missing text ${key}`) });

type Fields = Parameters<typeof session>[1];

/** A session with its engine's `state`. */
function engine(
  state: SessionState | string,
  o: Fields & { kind?: SessionWaitKind | string; signal?: WaitSignal | string; reason?: string; retryAt?: number } = {},
): Session {
  const { kind, signal, reason, retryAt, ...fields } = o;
  return {
    ...session("s", fields),
    state: state as SessionState,
    ...(kind === undefined
      ? {}
      : {
          waitingFor: {
            kind: kind as SessionWaitKind,
            signal: (signal ?? "protocol") as WaitSignal,
            ...(reason === undefined ? {} : { reason: reason as SessionBlockReason }),
            ...(retryAt === undefined ? {} : { retryAt }),
          },
        }),
  };
}

interface Row {
  readonly label: string;
  readonly session: Session;
  readonly kind: SessionStatusKind;
  readonly color: StatusColor;
  readonly attention: Attention | null;
  readonly terminal: TerminalPrompt["reason"] | "none" | "no_reason";
  /** The words, in English and Spanish. */
  readonly en: string;
  readonly es: string;
}

const SIGNALS: readonly WaitSignal[] = ["hook", "protocol", "terminal"];

const WAIT_ROWS: readonly Row[] = SIGNALS.flatMap((signal): Row[] => {
  // A block with no reason this app knows says only «Blocked».
  const blocked = (label: string, reason?: string): Row => ({
    label: `${label}/${signal}`,
    session: engine("waiting_for_user", { kind: "blocked", signal, ...(reason === undefined ? {} : { reason }), activity: "waiting_folder_trust", holdingPeerMessage: true }),
    kind: "blocked",
    color: "orange",
    attention: "blocked",
    terminal: "no_reason",
    en: "Blocked",
    es: "Bloqueada",
  });
  return [
    {
      label: `question/${signal}`,
      // orbit docs: `waiting_permission` kept for older clients, no prompt detail yet.
      session: engine("waiting_for_user", { kind: "question", signal, activity: "waiting_permission" }),
      kind: "question",
      color: "orange",
      attention: "question",
      terminal: "none",
      en: "Waiting for your answer",
      es: "Esperando tu respuesta",
    },
    {
      label: `permission/${signal}`,
      session: engine("waiting_for_user", { kind: "permission", signal, activity: "waiting_permission" }),
      kind: "permission",
      color: "orange",
      attention: "permission",
      terminal: "none",
      en: "Waiting for permission",
      es: texts("es").t("waiting_permission"),
    },
    // A message held for the user to let through.
    {
      label: `permission, held message/${signal}`,
      session: engine("waiting_for_user", { kind: "permission", signal, holdingPeerMessage: true }),
      kind: "permission",
      color: "orange",
      attention: "permission",
      terminal: "none",
      en: "Waiting for permission",
      es: texts("es").t("waiting_permission"),
    },
    blocked("blocked without reason"),
    blocked("blocked, unknown reason", "a_newer_reason"),
    {
      label: `unknown kind/${signal}`,
      session: engine("waiting_for_user", { kind: "a_newer_wait", signal }),
      kind: "waiting",
      color: "orange",
      attention: "waiting",
      terminal: "none",
      en: "Waiting for you",
      es: "Te está esperando",
    },
  ];
});

/** Each reason of a block, in both languages (the Mac's words). */
const REASON_WORDS: Readonly<Record<(typeof BLOCK_REASONS)[number], readonly [string, string]>> = {
  startup_dialog: ["Blocked: startup dialog", "Bloqueada: diálogo de arranque"],
  agent_dialog: ["Blocked: agent dialog", "Bloqueada: diálogo del agente"],
  usage_limit: ["Blocked: out of credits or usage limit", "Bloqueada: sin créditos o límite de uso"],
  credentials: ["Blocked: sign-in required", "Bloqueada: hay que iniciar sesión"],
  network: ["Blocked: No connection to the agent’s service", "Bloqueada: Sin conexión con el servicio del agente"],
  service: ["Blocked: service down", "Bloqueada: servicio caído"],
  agent_exited: ["Blocked: the agent exited", "Bloqueada: el agente se ha cerrado"],
  message_not_delivered: ["Blocked: message not delivered", "Bloqueada: mensaje no entregado"],
  auto_mode_denied: ["Blocked: auto mode denied an action", "Bloqueada: el modo automático le ha rechazado algo"],
  plan_needs_attention: ["Blocked: its plan needs something", "Bloqueada: su plan necesita algo"],
};

const words = (s: Session, language: Language) => statusText(sessionStatus(s), texts(language).t, language);

const STATE_ROWS: readonly Row[] = (
  [
    ["stopped", engine("stopped", { status: "stopped" }), "stopped", "gray", null],
    ["stopped, answer unread", engine("stopped", { status: "stopped", awaitingSince: 5 }), "awaiting_reply", "gray", "reply"],
    ["starting", engine("starting", { status: "starting" }), "starting", "blue", null],
    ["idle", engine("idle"), "ready", "green", null],
    ["idle, subagents", engine("idle", { activeSubagentIds: ["a1"] }), "subagents", "blue", null],
    ["idle, answer unread", engine("idle", { awaitingSince: 5 }), "awaiting_reply", "green", "reply"],
    ["idle, unread with subagents", engine("idle", { awaitingSince: 5, activeSubagentIds: ["a1"] }), "awaiting_reply", "blue", "reply"],
    // The turn is over and its work in the background goes on: the working dot, no answer to read yet.
    ["background work", engine("waiting_for_background", { awaitingSince: 5 }), "background_work", "blue", null],
    ["working", engine("working", { activity: "working", turnOrigin: "user" }), "working", "blue", null],
    ["working, background", engine("working", { activity: "working", turnOrigin: "background" }), "working_background", "blue", null],
    ["compacting", engine("compacting", { activity: "compacting" }), "compacting", "purple", null],
    ["compacting, background", engine("compacting", { activity: "compacting", turnOrigin: "background" }), "working_background", "purple", null],
  ] as const
).map(([label, s, kind, color, reason]) => {
  const view = sessionStatus(s);
  return { label, session: s, kind, color, attention: reason, terminal: "none" as const, en: texts("en").t(view.text), es: texts("es").t(view.text) };
});

describe("a session's state from its engine", () => {
  it("every state × wait kind × signal gives its status kind, colour, reason and terminal note", () => {
    for (const row of [...WAIT_ROWS, ...STATE_ROWS]) {
      expect(sessionStatusKind(row.session), row.label).toBe(row.kind);
      expect(sessionStatus(row.session).color, row.label).toBe(row.color);
      expect(attention(row.session), row.label).toBe(row.attention);
      const note = terminalPrompt(row.session);
      expect(note === null ? "none" : (note.reason ?? "no_reason"), row.label).toBe(row.terminal);
    }
  });

  it("overrides even an absent project dot until recovery", () => {
    for (const color of [undefined, "gray", "orange", "blue", "purple", "green"] as const) {
      expect(sessionTint({ state: "connecting" }, color)).toBe("gray");
      expect(sessionTint({ state: "reconnecting" }, color)).toBe("gray");
      expect(sessionTint({ state: "failed", key: "unreachable", autoRetry: true }, color)).toBe("red");
      expect(sessionTint({ state: "connected" }, color)).toBe(color);
    }
  });

  it("a block says «Blocked» and each reason the engine gives, in the row, the status bar and the list alike", () => {
    for (const reason of BLOCK_REASONS) {
      const s = engine("waiting_for_user", { kind: "blocked", reason, activity: "idle" });
      expect(sessionStatusKind(s), reason).toBe("blocked");
      expect(attention(s), reason).toBe("blocked");
      expect(sessionBlock(s), reason).toEqual({ reason, retryAt: undefined });
      expect(terminalPrompt(s)?.reason, reason).toBe(reason);
      expect(words(s, "en"), reason).toBe(REASON_WORDS[reason][0]);
      expect(words(s, "es"), reason).toBe(REASON_WORDS[reason][1]);
    }
    // A stopped session can be blocked too (`agent_exited`): `waiting_for_user` covers it.
    expect(sessionStatusKind(engine("waiting_for_user", { kind: "blocked", reason: "agent_exited", status: "stopped" }))).toBe("blocked");
  });

  it("with `retry_at`, a block says when the agent can be used again", () => {
    const at = Date.UTC(2026, 11, 4, 15, 30);
    const s = engine("waiting_for_user", { kind: "blocked", reason: "usage_limit", retryAt: at });
    const when = (language: Language) => new Intl.DateTimeFormat(language, { dateStyle: "medium", timeStyle: "short" }).format(new Date(at));
    expect(sessionBlock(s)).toEqual({ reason: "usage_limit", retryAt: at });
    expect(words(s, "en")).toBe(`Blocked: out of credits or usage limit · available again: ${when("en")}`);
    expect(words(s, "es")).toBe(`Bloqueada: sin créditos o límite de uso · disponible de nuevo: ${when("es")}`);
    expect(words(engine("waiting_for_user", { kind: "blocked", retryAt: at }), "es")).toBe(`Bloqueada · disponible de nuevo: ${when("es")}`);
  });

  it("every wait has its words in English and Spanish, and a question never says «Waiting for permission»", () => {
    for (const row of WAIT_ROWS) {
      const key = sessionStatus(row.session).text;
      expect(texts("en").t(key), row.label).toBe(row.en);
      expect(texts("es").t(key), row.label).toBe(row.es);
    }
    for (const signal of SIGNALS) {
      const orbit = engine("waiting_for_user", { kind: "question", signal, activity: "waiting_permission" });
      expect(texts("en").t(sessionStatus(orbit).text)).not.toBe("Waiting for permission");
    }
  });

  it("the other states keep the words and the dot the app has for them today", () => {
    const today: Record<string, Session> = {
      stopped: session("s", { status: "stopped" }),
      "stopped, answer unread": session("s", { status: "stopped", awaitingSince: 5 }),
      starting: session("s", { status: "starting" }),
      idle: session("s"),
      "idle, subagents": session("s", { activeSubagentIds: ["a1"] }),
      "idle, unread with subagents": session("s", { awaitingSince: 5, activeSubagentIds: ["a1"] }),
      "idle, answer unread": session("s", { awaitingSince: 5 }),
      working: session("s", { activity: "working", turnOrigin: "user" }),
      "working, background": session("s", { activity: "working", turnOrigin: "background" }),
      compacting: session("s", { activity: "compacting" }),
      "compacting, background": session("s", { activity: "compacting", turnOrigin: "background" }),
    };
    // The activity has nothing to compare `waiting_for_background` with.
    for (const row of STATE_ROWS.filter((r) => r.label in today)) {
      expect(sessionStatus(row.session), row.label).toEqual(sessionStatus(today[row.label]));
      expect(isBackgroundTurn(row.session), row.label).toBe(isBackgroundTurn(today[row.label]!));
    }
  });

  it("the reason comes only from `state` and `waiting_for`: never from activity, the held message or the folder's trust", () => {
    for (const fields of [{ activity: "waiting_folder_trust" }, { activity: "waiting_dialog" }, { holdingPeerMessage: true }] as const) {
      const old = session("s", fields);
      expect(attention(old)).toBeNull();
      expect(terminalPrompt(old)).toBeNull();
      expect(sessionStatusKind(old)).not.toBe("blocked");
      expect(attention(engine("idle", fields))).toBeNull();
    }
    // Without `state`, only the pending prompt says what it waits for.
    expect(sessionStatusKind(session("s", { activity: "waiting_permission", pending: question() }))).toBe("question");
  });

  it("an unknown state falls back to the agent's activity, and nothing throws", () => {
    const s = engine("a_newer_state", { activity: "working" });
    expect(sessionStatusKind(s)).toBe("working");
    expect(attention(engine("a_newer_state", { activity: "waiting_dialog" }))).toBeNull();
  });
});
