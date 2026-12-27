/* Android's `fsm/VoiceTypesTest.kt`: what the translated types do not get from Swift's value semantics. */
import { describe, expect, it } from "vitest";
import {
  PcmClip,
  VoiceContext,
  VoiceEffect,
  voiceEffectEquals,
  VoiceEvent,
  voiceEventEquals,
  voiceEventShortName,
  voiceEffectShortName,
  VoiceState,
} from "../../src/index";

describe("VoiceTypesTest", () => {
  it("audioClipsCompareByContent", () => {
    expect(new PcmClip([1, 2]).equals(new PcmClip([1, 2]))).toBe(true);
    expect(new PcmClip([1]).hashCode()).toBe(new PcmClip([1]).hashCode());
    expect(new PcmClip([1]).equals(new PcmClip([2]))).toBe(false);
    expect(voiceEventEquals(VoiceEvent.SpeechEnded(new PcmClip([1])), VoiceEvent.SpeechEnded(new PcmClip([1])))).toBe(true);
    expect(voiceEffectEquals(VoiceEffect.TranscribeAudio(new PcmClip([1])), VoiceEffect.TranscribeAudio(new PcmClip([1])))).toBe(
      true,
    );
    // The same through toEqual (the equality tester of testFixtures/setup.ts).
    expect(new PcmClip([1, 2])).toEqual(new PcmClip([1, 2]));
    expect(new PcmClip([1])).not.toEqual(new PcmClip([2]));
    expect(new PcmClip([1], 16_000)).not.toEqual(new PcmClip([1], 24_000));
    expect(VoiceEvent.SpeechEnded(new PcmClip([1]))).toEqual(VoiceEvent.SpeechEnded(new PcmClip([1])));
  });

  it("toolFinishedIgnoresItsPayloadLikeSwift", () => {
    expect(voiceEventEquals(VoiceEvent.ToolFinished("Bash", "a"), VoiceEvent.ToolFinished("Edit", null))).toBe(true);
    expect(voiceEventEquals(VoiceEvent.ToolStarted("Bash"), VoiceEvent.ToolStarted("Edit"))).toBe(false);
    expect(VoiceEvent.ToolFinished("Bash", "a")).toEqual(VoiceEvent.ToolFinished("Edit", null));
    expect(VoiceEvent.ToolStarted("Bash")).not.toEqual(VoiceEvent.ToolStarted("Edit"));
  });

  it("busyIsOnAndNotIdleListening", () => {
    expect(VoiceState.entries.filter((state) => state.isBusy)).toEqual([
      VoiceState.Initializing,
      VoiceState.Capturing,
      VoiceState.Transcribing,
      VoiceState.WaitingForAgent,
      VoiceState.Speaking,
      VoiceState.AwaitingPermission,
    ]);
  });

  it("heldRepliesKeepTheNewestThirty", () => {
    let context = VoiceContext.Initial;
    for (let i = 0; i < VoiceContext.MAX_HELD_RESPONSES + 5; i++) context = context.withHeldResponse(`r${i}`);
    expect(context.heldResponses).toHaveLength(VoiceContext.MAX_HELD_RESPONSES);
    expect(context.heldResponses[0]).toBe("r5");
    expect(context.heldResponses.at(-1)).toBe("r34");
    expect(context.transitionCount).toBe(35);
  });

  it("backgroundTurnEndQueuesItsFinalReplyAndDropDoesNot", () => {
    const started = VoiceContext.Initial.withBackgroundTurnStarted().withBackgroundTurnResponse("a").withBackgroundTurnResponse("b");
    const ended = started.withBackgroundTurnEnded();
    expect(ended.heldResponses).toEqual(["b"]);
    expect(ended.isBackgroundTurn).toBe(false);
    const dropped = started.withBackgroundTurnDropped();
    expect(dropped.heldResponses).toEqual([]);
    expect(dropped.isBackgroundTurn).toBe(false);
    // No background turn: the same context, counter included.
    expect(ended.withBackgroundTurnDropped()).toBe(ended);
  });

  it("shortNames", () => {
    expect(voiceEventShortName(VoiceEvent.UserRespondedPermission(true, true, null))).toBe("user.permission(always)");
    expect(voiceEventShortName(VoiceEvent.UserRespondedPermission(false, true, null))).toBe("user.permission(no)");
    expect(voiceEventShortName(VoiceEvent.PermissionAnswerSent(true, null))).toBe("user.permissionSent(yes)");
    expect(voiceEventShortName(VoiceEvent.ToolFinished("Bash"))).toBe("agent.toolEnd(Bash)");
    expect(voiceEffectShortName(VoiceEffect.SpeakPermissionPrompt("Bash", true))).toBe("speakPermission");
    expect(VoiceState.ListeningReady.toString()).toBe("listeningReady");
  });
});
