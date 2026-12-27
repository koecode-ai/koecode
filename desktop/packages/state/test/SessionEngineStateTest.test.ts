/*
 * One state per session, from the engine's one classifier (`state`, `waiting_for`, `waiting_since`): every place of the
 * app reads it through `engineState`, with today's reading of `activity` as the fallback for a session without
 * `state`. The Mac's `SessionEngineStateTests`.
 */
import { KoeWire } from "@koe/testing";
import type { Session, SessionActivity, SessionState, SessionWaitKind, WaitSignal } from "@koecode/koewire";
import { describe, expect, it } from "vitest";
import {
  type Attention,
  EngineState,
  type SessionPhase,
  type SessionWaitShown,
  attention,
  engineState,
  engineWait,
  isProcessing,
  phase,
  waitingSince,
} from "../src/index";

/** A session with its engine's `state`, and what it waits for when it waits. */
function withState(state: SessionState | string, o: { kind?: SessionWaitKind | string; signal?: WaitSignal | string; activity?: SessionActivity; since?: number; status?: Session["status"] } = {}): Session {
  const base = KoeWire.session({ activity: o.activity ?? "idle", ...(o.status === undefined ? {} : { status: o.status }) });
  return {
    ...base,
    state: state as SessionState,
    ...(o.kind === undefined ? {} : { waitingFor: { kind: o.kind as SessionWaitKind, signal: (o.signal ?? "protocol") as WaitSignal } }),
    ...(o.since === undefined ? {} : { waitingSince: o.since }),
  };
}

const SIGNALS: readonly WaitSignal[] = ["hook", "protocol", "terminal"];

/** Each `waiting_for.kind` × `signal`: what it shows, its phase and why «Needs you» lists it. */
const WAITS: readonly { kind: SessionWaitKind | string; signal: WaitSignal; activity?: SessionActivity; shown: SessionWaitShown; phase: SessionPhase; attention: Attention }[] = SIGNALS.flatMap((signal) => [
  // orbit docs: the engine keeps `waiting_permission` for older clients; the question is what it waits for.
  { kind: "question", signal, activity: "waiting_permission", shown: "question", phase: "has_question", attention: "question" },
  { kind: "permission", signal, activity: "waiting_permission", shown: "permission", phase: "needs_permission", attention: "permission" },
  { kind: "blocked", signal, activity: "idle", shown: "blocked", phase: "blocked", attention: "blocked" },
  { kind: "blocked", signal, activity: "waiting_folder_trust", shown: "blocked", phase: "blocked", attention: "blocked" },
  { kind: "blocked", signal, activity: "waiting_dialog", shown: "blocked", phase: "blocked", attention: "blocked" },
  { kind: "permission", signal, activity: "idle", shown: "permission", phase: "needs_permission", attention: "permission" },
  { kind: "a_newer_wait", signal, activity: "idle", shown: "other", phase: "idle", attention: "waiting" },
]);

describe("engineState", () => {
  it("every wait kind and signal has its reading, its phase and its reason in «Needs you»", () => {
    for (const w of WAITS) {
      const label = `${w.kind}/${w.signal}/${w.activity}`;
      const session = withState("waiting_for_user", { kind: w.kind, signal: w.signal, activity: w.activity ?? "idle" });
      expect(engineState(session), label).toEqual({ kind: "waiting", wait: w.shown });
      expect(engineWait(session), label).toBe(w.shown);
      expect(phase(session), label).toBe(w.phase);
      expect(attention(session), label).toBe(w.attention);
      expect(isProcessing(session), label).toBe(false);
    }
  });

  it("orbit docs' question never reads as a permission, even with no prompt detail yet", () => {
    const orbit = withState("waiting_for_user", { kind: "question", signal: "hook", activity: "waiting_permission" });
    expect(orbit.pendingPermission).toBeUndefined();
    expect(phase(orbit)).toBe("has_question");
    expect(attention(orbit)).toBe("question");
    // The same session without `state`: its phase reads the activity, but no reason comes from it.
    const { state: _state, waitingFor: _wait, ...older } = orbit;
    expect(phase(older)).toBe("needs_permission");
    expect(attention(older)).toBeNull();
  });

  it("a wait for the user with no kind is a generic wait, and is in «Needs you»", () => {
    const session = withState("waiting_for_user");
    expect(engineWait(session)).toBe("other");
    expect(attention(session)).toBe("waiting");
  });

  it("the other states read as the app has them today", () => {
    const cases: readonly [SessionState, Partial<Session>, SessionPhase, Attention | null, boolean][] = [
      ["stopped", { status: "stopped" }, "stopped", null, false],
      ["stopped", { status: "stopped", awaitingReplySince: 5 }, "awaiting_reply", "reply", false],
      ["starting", { status: "starting" }, "starting", null, false],
      ["idle", {}, "idle", null, false],
      ["idle", { awaitingReplySince: 5 }, "awaiting_reply", "reply", false],
      ["working", { activity: "working" }, "working", null, true],
      ["working", { activity: "working", awaitingReplySince: 5 }, "working", null, true],
      ["compacting", { activity: "compacting" }, "compacting", null, true],
      // The turn is over and its work in the background goes on: neither a turn nor an answer to read.
      ["waiting_for_background", { awaitingReplySince: 5 }, "waiting_for_background", null, false],
    ];
    for (const [state, fields, expectedPhase, expectedAttention, processing] of cases) {
      const session = { ...withState(state), ...fields };
      const label = `${state} ${JSON.stringify(fields)}`;
      expect(engineState(session), label).toEqual({ kind: state });
      expect(phase(session), label).toBe(expectedPhase);
      expect(attention(session), label).toBe(expectedAttention);
      expect(isProcessing(session), label).toBe(processing);
    }
  });

  it("the engine's state wins over the activity it keeps for older clients", () => {
    // The agent still says `working` while the engine already knows it waits on a held message.
    const held = { ...withState("waiting_for_user", { kind: "permission", activity: "working" }), holdingPeerMessage: true };
    expect(attention(held)).toBe("permission");
    expect(isProcessing(held)).toBe(false);
    // The engine says idle: a stale `holding_peer_message` does not make up a wait.
    expect(attention({ ...withState("idle"), holdingPeerMessage: true })).toBeNull();
  });

  it("a session without a state, or with an unknown one, takes no reason from the activity, the folder or a held message", () => {
    for (const session of [KoeWire.session({ activity: "waiting_dialog" }), withState("a_newer_state", { activity: "waiting_folder_trust" })]) {
      expect(engineState(session)).toBeNull();
      expect(phase(session)).toBe("unknown");
      expect(attention(session)).toBeNull();
    }
    expect(attention({ ...withState("a_newer_state"), holdingPeerMessage: true })).toBeNull();
    expect(phase(withState("a_newer_state", { activity: "working" }))).toBe("working");
  });

  it("the wait's date is the engine's, and only while it waits", () => {
    expect(waitingSince(withState("waiting_for_user", { kind: "question", since: 1_000 }))).toBe(1_000);
    expect(waitingSince(withState("idle", { since: 1_000 }))).toBeUndefined();
    expect(waitingSince(KoeWire.session())).toBeUndefined();
  });
});

describe("session.patch with the engine's state", () => {
  it("applies state, waiting_for, waiting_since and queued_messages, and takes them away with unset", () => {
    const listed = new EngineState("engine-1").withSessionList({ sessions: [KoeWire.session({ activity: "working" })] }, 10);
    const asked = listed.reduce(
      KoeWire.patch(2, { activity: "waiting_permission", state: "waiting_for_user", waitingFor: { kind: "question", signal: "hook" }, waitingSince: 1_000, queuedMessages: 4 }),
    );
    const s = asked.sessions.get(KoeWire.S1)!;
    expect(s.state).toBe("waiting_for_user");
    expect(s.waitingFor).toEqual({ kind: "question", signal: "hook" });
    expect(s.waitingSince).toBe(1_000);
    expect(s.queuedMessages).toBe(4);
    expect(attention(s)).toBe("question");

    const answered = asked.reduce(KoeWire.patch(3, { activity: "working", state: "working" }, { unset: ["waiting_for", "waiting_since", "queued_messages"] }));
    const after = answered.sessions.get(KoeWire.S1)!;
    expect(after.waitingFor).toBeUndefined();
    expect(after.waitingSince).toBeUndefined();
    expect(after.queuedMessages).toBeUndefined();
    expect(attention(after)).toBeNull();
    expect(phase(after)).toBe("working");
  });
});

