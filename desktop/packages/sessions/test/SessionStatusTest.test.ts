/*
 * The state of a session in words: each `status`/`activity`/
 * `turn_origin`/prompt/answer/peer-message state has its own indication, localized in es and en.
 */
import { type Language, createTexts } from "@koe/texts";
import type { Session } from "@koecode/koewire";
import { describe, expect, it } from "vitest";
import { type SessionStatusKind, isBackgroundTurn, sessionStatus, sessionStatusKind } from "../src/sessionStatus";
import { permission, question, session } from "./fixtures";

const texts = (language: Language) => createTexts(language, { onMissing: (key) => expect.fail(`missing text ${key}`) });

/** One session per state of the row and of the status bar. */
const CASES: readonly [SessionStatusKind, Session][] = [
  ["stopped", session("s", { status: "stopped" })],
  ["starting", session("s", { status: "starting" })],
  ["ready", session("s")],
  ["working", session("s", { activity: "working", turnOrigin: "user" })],
  ["working_background", session("s", { activity: "working", turnOrigin: "background" })],
  ["compacting", session("s", { activity: "compacting" })],
  ["subagents", session("s", { activeSubagentIds: ["a1"] })],
  ["permission", session("s", { activity: "waiting_permission", pending: permission() })],
  ["question", session("s", { activity: "waiting_permission", pending: question() })],
  ["blocked", { ...session("s"), state: "waiting_for_user", waitingFor: { kind: "blocked", signal: "protocol" } }],
  ["awaiting_reply", session("s", { awaitingSince: 10 })],
];

describe("sessionStatus", () => {
  it("each state of a session has its own indication", () => {
    for (const [kind, s] of CASES) expect(sessionStatusKind(s), kind).toBe(kind);
    const keys = CASES.map(([, s]) => sessionStatus(s).text);
    expect(new Set(keys).size, keys.join(", ")).toBe(CASES.length);
  });

  it("each indication is localized in Spanish and in English", () => {
    for (const language of ["es", "en"] as const) {
      const t = texts(language).t;
      const words = CASES.map(([, s]) => t(sessionStatus(s).text));
      expect(new Set(words).size, words.join(" | ")).toBe(CASES.length);
      expect(t(sessionStatus(undefined).text)).toBe(language === "es" ? "Sin sesión" : "No session");
    }
  });

  it("a turn the engine opened says «Trabajando en segundo plano», not «Procesando», also while it compacts", () => {
    const es = texts("es").t;
    for (const activity of ["working", "compacting"] as const) {
      const s = session("s", { activity, turnOrigin: "background" });
      expect(es(sessionStatus(s).text)).toBe("Trabajando en segundo plano");
      expect(isBackgroundTurn(s)).toBe(true);
    }
    expect(es(sessionStatus(session("s", { activity: "working" })).text)).toBe(es("processing"));
    expect(isBackgroundTurn(session("s", { activity: "working" }))).toBe(false);
  });

  it("a starting agent says so whatever its activity, and a prompt wins over a held peer message", () => {
    expect(sessionStatusKind(session("s", { status: "starting", activity: "waiting_folder_trust" }))).toBe("starting");
    expect(sessionStatusKind(session("s", { pending: permission(), holdingPeerMessage: true }))).toBe("permission");
    expect(sessionStatusKind(session("s", { status: "stopped", awaitingSince: 3 }))).toBe("awaiting_reply");
  });

  it("each state has the colour of its dot, as the Mac's status bar", () => {
    const colour = (s: Session) => sessionStatus(s).color;
    expect(colour(session("s"))).toBe("green");
    expect(colour(session("s", { activity: "working" }))).toBe("blue");
    expect(colour(session("s", { activity: "compacting" }))).toBe("purple");
    expect(colour(session("s", { pending: permission() }))).toBe("orange");
    expect(colour({ ...session("s"), state: "waiting_for_user", waitingFor: { kind: "blocked", signal: "protocol" } })).toBe("orange");
    expect(colour(session("s", { status: "stopped" }))).toBe("gray");
    expect(sessionStatus(undefined).color).toBe("gray");
  });

  it("a status or activity this app does not know is shown generically", () => {
    const unknownActivity = { ...session("s"), activity: "levitating" } as unknown as Session;
    const unknownStatus = { ...session("s"), status: "hibernating" } as unknown as Session;
    expect(sessionStatusKind(unknownActivity)).toBe("unknown");
    expect(sessionStatusKind(unknownStatus)).toBe("unknown");
    expect(texts("es").t(sessionStatus(unknownActivity).text)).not.toBe("");
  });
});
