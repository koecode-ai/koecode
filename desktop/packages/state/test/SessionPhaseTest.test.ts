/* Android's `state/SessionPhaseTest.kt`. */
import { KoeWire, KoeWireFixtures } from "@koe/testing";
import type { SessionStatus } from "@koecode/koewire";
import { describe, expect, it } from "vitest";
import { attention, isInTurn, isProcessing, phase } from "../src/index";

describe("SessionPhaseTest", () => {
  it("aDialogOfTheTerminalIsNoPhaseOfItsOwnWithoutTheEngineSayingItIsABlock", () => {
    // Only `waiting_for` says what a session waits for: the activity an engine keeps for older clients does not.
    expect(phase(KoeWire.session({ status: "starting", activity: "waiting_folder_trust" }))).toBe("starting");
    expect(phase(KoeWire.session({ status: "running" as SessionStatus, activity: "waiting_dialog" }))).toBe("unknown");
    expect(phase({ ...KoeWire.session(), state: "waiting_for_user", waitingFor: { kind: "blocked", signal: "protocol", reason: "startup_dialog" } })).toBe("blocked");
  });

  it("aStartingSessionOtherwiseIsStarting", () => {
    expect(phase(KoeWire.session({ status: "starting" }))).toBe("starting");
  });

  it("anAskUserQuestionWithoutItsQuestionYetIsAQuestionNotAPermission", () => {
    const pending = KoeWireFixtures.permission("AskUserQuestion", "toolu_q", "", false);
    const session = { ...KoeWire.session({ activity: "waiting_permission" }), pendingPermission: pending };
    expect(phase(session)).toBe("has_question");
    expect(attention(session)).toBe("question");
  });

  it("anyOtherPendingToolIsAPermission", () => {
    const pending = KoeWireFixtures.permission("Bash", "toolu_1", "ls", true);
    const session = { ...KoeWire.session({ activity: "waiting_permission" }), pendingPermission: pending };
    expect(phase(session)).toBe("needs_permission");
    expect(attention(session)).toBe("permission");
  });

  it("theInboxAlsoTakesTheTerminalsDialogsAHeldPeerMessageAndAnUnreadAnswerWhileIdle", () => {
    // The folder's trust, a dialog of the terminal or a held message are no reason unless the engine says it waits.
    expect(attention(KoeWire.session({ status: "starting", activity: "waiting_folder_trust" }))).toBeNull();
    expect(attention(KoeWire.session({ activity: "waiting_dialog" }))).toBeNull();
    expect(attention({ ...KoeWire.session(), holdingPeerMessage: true })).toBeNull();
    expect(attention({ ...KoeWire.session(), awaitingReplySince: 5 })).toBe("reply");
    expect(attention({ ...KoeWire.session({ status: "stopped" }), awaitingReplySince: 5 })).toBe("reply");
    // A turn started by something else keeps the flag, but a working session waits for no one.
    expect(attention({ ...KoeWire.session({ activity: "working" }), awaitingReplySince: 5 })).toBeNull();
    // The activity alone says no reason: the engine's `waiting_for` does.
    expect(attention(KoeWire.session({ activity: "waiting_permission" }))).toBeNull();
    expect(attention(KoeWire.session())).toBeNull();
  });

  it("aTurnGoesOnWhileItWaitsForTheUserButIsNotProcessingThen", () => {
    const pending = KoeWireFixtures.permission("Bash", "toolu_1", "ls", true);
    const waiting = { ...KoeWire.session({ activity: "waiting_permission" }), pendingPermission: pending };
    expect(isInTurn(waiting)).toBe(true);
    expect(isProcessing(waiting)).toBe(false);

    const working = KoeWire.session({ activity: "working" });
    expect(isInTurn(working)).toBe(true);
    expect(isProcessing(working)).toBe(true);

    expect(isInTurn(KoeWire.session({ activity: "idle" }))).toBe(false);
    expect(isInTurn(KoeWire.session({ status: "stopped" }))).toBe(false);
  });
});
