/*
 * A question its engine routed to Koe first (`pending_permission.route: koe`) is Koe's until it hands it on: the
 * session is not in «Te necesitan», nor picked by «Siguiente sesión que te necesita», nor marked in the sidebar for
 * it. Routed to the user, absent (an engine that does not route) or a value this app does not know: the
 * user's, as today. A permission is always the user's.
 */
import { KoeWire, KoeWireFixtures } from "@koe/testing";
import type { PendingPermission, QuestionRoute, Session } from "@koecode/koewire";
import { describe, expect, it } from "vitest";
import { ASK_USER_QUESTION_TOOL, attention, isRoutedToKoe, koeNoteOf } from "../src/index";


function asks(route?: QuestionRoute | string, note?: string): PendingPermission {
  return {
    requestId: "request-q",
    toolUseId: "toolu_q",
    tool: ASK_USER_QUESTION_TOOL,
    message: KoeWireFixtures.permissionMessage(""),
    allowAlways: false,
    question: { questions: [{ question: "Which fixture?", options: [{ label: "staging" }, { label: "production" }] }], currentIndex: 0, answers: [] },
    ...(route === undefined ? {} : { route: route as QuestionRoute, routedAt: 1_000 }),
    ...(note === undefined ? {} : { koeNote: note }),
  };
}

/** orbit docs waiting on `pending`, from an engine that says what it waits for (`engine`) or an older one. */
function orbit(pending: PendingPermission, engine = true): Session {
  const base = { ...KoeWire.session({ activity: "waiting_permission" }), id: "s-orbit", pendingPermission: pending };
  if (!engine) return base;
  const kind = pending.question !== undefined ? "question" : "permission";
  return { ...base, state: "waiting_for_user", waitingFor: { kind, signal: "hook" }, waitingSince: 2_000 };
}

describe("QuestionRouteTest", () => {
  it("a question routed to Koe needs no one; handed on, it is in", () => {
    for (const engine of [true, false]) {
      const atKoe = orbit(asks("koe"), engine);
      expect(attention(atKoe)).toBeNull();

      const handed = orbit(asks("user", "staging"), engine);
      expect(attention(handed)).toBe("question");
    }
  });

  it("no route or one this app does not know is the user's", () => {
    expect(attention(orbit(asks(), false))).toBe("question");
    expect(attention(orbit(asks("someone_else")))).toBe("question");
    expect(isRoutedToKoe(asks("someone_else"))).toBe(false);
  });

  it("a permission is always the user's, whatever its route says", () => {
    const permission = { ...KoeWireFixtures.permission("Bash", "toolu_1", "rm -rf build/", true), route: "koe" as QuestionRoute };
    expect(isRoutedToKoe(permission)).toBe(false);
    expect(attention(orbit(permission))).toBe("permission");
  });

  it("Koe's note: trimmed, none when blank", () => {
    expect(koeNoteOf(asks("user", "  staging  "))).toBe("staging");
    expect(koeNoteOf(asks("user", "   "))).toBeNull();
    expect(koeNoteOf(asks("user"))).toBeNull();
  });
});
