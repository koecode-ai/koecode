/*
 * The desktop's own checks of the translated types, with no Kotlin original: what TypeScript writes by hand that
 * Kotlin gets from its enums and data classes (Kotlin's equalities are in VoiceTypesTest), and the bounded history
 * that the controllers' tests only reach through them.
 */
import { describe, expect, it } from "vitest";
import {
  PcmClip,
  TransitionLog,
  VoiceContext,
  VoiceEffect,
  voiceEffectCategory,
  voiceEffectIsAsync,
  VoiceEvent,
  voiceEventCategory,
  VoiceSessionSnapshot,
  VoiceState,
} from "../../src/index";
import { FakeClock } from "../../testFixtures/index";

describe("TranslatedTypesTest", () => {
  it("the nine states keep Swift's raw values, order and predicates", () => {
    expect(VoiceState.entries.map(String)).toEqual([
      "inactive",
      "initializing",
      "listeningReady",
      "capturing",
      "transcribing",
      "waitingForAgent",
      "speaking",
      "awaitingPermission",
      "error",
    ]);
    const where = (predicate: (s: VoiceState) => boolean) => VoiceState.entries.filter(predicate).map(String);
    expect(where((s) => s.isVadActive)).toEqual(["listeningReady", "capturing", "awaitingPermission"]);
    expect(where((s) => s.isVadPaused)).toEqual(["initializing", "transcribing", "waitingForAgent", "speaking"]);
    expect(where((s) => s.canTtsSpeak)).toEqual(["speaking", "awaitingPermission", "error"]);
    expect(where((s) => !s.isActive)).toEqual(["inactive", "error"]);
    expect(where((s) => s.canReceiveUserInput)).toEqual(["listeningReady", "capturing", "awaitingPermission"]);
    expect(where((s) => s.isProcessing)).toEqual(["initializing", "transcribing", "waitingForAgent"]);
    expect(where((s) => s.userHasFloor)).toEqual(["listeningReady", "capturing", "transcribing"]);
    expect(VoiceState.Speaking.debugDescription).toBe("VoiceConversationState.speaking [VAD: paused, TTS: can speak]");
    expect(VoiceState.Inactive.debugDescription).toBe("VoiceConversationState.inactive [VAD: off, TTS: idle]");
  });

  it("categories and the async effects are Swift's", () => {
    expect(voiceEventCategory(VoiceEvent.UserCancelled)).toBe("USER");
    expect(voiceEventCategory(VoiceEvent.TtsFailed("x"))).toBe("SVC");
    expect(voiceEventCategory(VoiceEvent.ToolFinished("Bash"))).toBe("AGENT");
    expect(voiceEventCategory(VoiceEvent.RetryRequested)).toBe("SYS");
    expect(voiceEffectCategory(VoiceEffect.PlayReadyTone)).toBe("AUDIO");
    expect(voiceEffectCategory(VoiceEffect.NotifyLiveActivity("speaking", null))).toBe("UI");
    const asyncEffects = [
      VoiceEffect.InitializeServices,
      VoiceEffect.TranscribeAudio(new PcmClip([])),
      VoiceEffect.SpeakResponse("hola"),
      VoiceEffect.SpeakPermissionPrompt("Bash", false),
      VoiceEffect.PlayReadyTone,
    ];
    expect(asyncEffects.every(voiceEffectIsAsync)).toBe(true);
    expect(voiceEffectIsAsync(VoiceEffect.StopTts)).toBe(false);
  });

  it("a context is immutable, and its description is Swift's", () => {
    const context = VoiceContext.Initial.withSession("0123456789abcdef", true).withPermission(true, "Bash", "toolu_1");
    expect(VoiceContext.Initial.agentSessionId).toBeNull();
    expect(context.transitionCount).toBe(2);
    expect(context.toString()).toBe("Context[session:01234567, ready, permission:Bash]");
    expect(context.copy({ isSuspended: true })).toEqual(new VoiceContext({ ...context, isSuspended: true }));
    expect(context.incrementTransition().transitionCount).toBe(3);
    expect(VoiceSessionSnapshot.None.pendingPermissionAllowAlways).toBe(true);
    expect(VoiceSessionSnapshot.of({ isMicMuted: true })).toEqual({ ...VoiceSessionSnapshot.None, isMicMuted: true });
  });

  it("the history keeps the newest records, stamped by the controller's clock", () => {
    const clock = new FakeClock(5);
    const log = new TransitionLog<string, string, string>(clock, 2, 1);
    log.recordTransition("a", "b", "e1", ["x"]);
    clock.timeMs = 7;
    log.recordTransition("b", "c", "e2", []);
    log.recordTransition("c", "a", "e3", ["y", "z"]);
    log.recordIgnored("a", "i1");
    log.recordIgnored("a", "i2");
    expect(log.transitions).toEqual([
      { timestampMs: 7, fromState: "b", toState: "c", event: "e2", effects: [] },
      { timestampMs: 7, fromState: "c", toState: "a", event: "e3", effects: ["y", "z"] },
    ]);
    expect(log.ignored).toEqual([{ timestampMs: 7, state: "a", event: "i2" }]);
    expect(new TransitionLog(clock).maxTransitions).toBe(100);
    expect(new TransitionLog(clock).maxIgnored).toBe(50);
  });
});
