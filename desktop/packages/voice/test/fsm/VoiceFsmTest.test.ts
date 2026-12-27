/*
 * Android's `fsm/VoiceFsmTest.kt`, itself the translation of the iPhone's `apple/macOSTests/VoiceFSMTests.swift`: the
 * same tests, in the same order, with the same events and the same checks on state, context and effects. Each one
 * names its Kotlin test and its Swift origin in a comment above it. The Swift setup sequences repeated inline are
 * VoiceFsmRig's `goTo…` helpers, which send exactly the same events.
 */
import { beforeEach, describe, expect, it } from "vitest";
import { VoiceContext, VoiceEffect, VoiceEvent, VoiceState } from "../../src/index";
import { permission, speechEnded, VoiceFsmRig } from "../../testFixtures/index";

const {
  CancelAgentOperation,
  ConfigureVadForPermission,
  ConfigureVadNormal,
  InitializeServices,
  MarkMessageSent,
  MarkProcessingStarted,
  PauseVad,
  PlayReadyTone,
  PlaySentTone,
  PlayToolTone,
  ResumeVad,
  SendPermissionResponse,
  SendToAgent,
  ShowError,
  SpeakCompactingMessage,
  SpeakResponse,
  StartProcessingFeedback,
  StartVad,
  StopAllServices,
  StopProcessingFeedback,
  StopTts,
} = VoiceEffect;
const {
  AgentCompactingFinished,
  AgentCompactingStarted,
  AgentProcessingFinished,
  AgentProcessingStarted,
  AgentResponseReceived,
  BackgroundTurnStarted,
  HeldResponsesFlushDue,
  InitializationFailed,
  ReadyToneCompleted,
  RetryRequested,
  ServicesReady,
  SessionEnded,
  SessionResumed,
  SessionSuspended,
  SpeechStarted,
  ToolStarted,
  TranscriptionCompleted,
  TranscriptionFailed,
  TtsFinishedSpeaking,
  TtsStartedSpeaking,
  UserActivatedVoice,
  UserCancelled,
  UserDeactivatedVoice,
  UserPromptSubmitted,
  UserRespondedPermission,
  UserSkippedTts,
} = VoiceEvent;

describe("VoiceFsmTest", () => {
  let rig: VoiceFsmRig;

  beforeEach(() => {
    rig = new VoiceFsmRig();
  });

  // Activation

  it("activation flow", () => {
    // Starts inactive.
    expect(rig.state).toBe(VoiceState.Inactive);

    // Turning voice on.
    expect(rig.send(UserActivatedVoice)).toBe(true);
    expect(rig.state).toBe(VoiceState.Initializing);
    expect(rig.effects).toContainEqual(InitializeServices);
    expect(rig.state).toBe(VoiceState.Initializing);

    // Services ready: stays initializing and plays the tone.
    expect(rig.send(ServicesReady)).toBe(true);
    expect(rig.state).toBe(VoiceState.Initializing);
    expect(rig.effects).toContainEqual(PlayReadyTone);

    // The tone ends: listeningReady with the VAD on.
    rig.clearEffects();
    rig.send(ReadyToneCompleted);
    expect(rig.state).toBe(VoiceState.ListeningReady);
    expect(rig.effects).toContainEqual(StartVad);
    expect(rig.effects).toContainEqual(ResumeVad);
  });

  it("deactivation from any state", () => {
    rig.goToListeningReady();
    expect(rig.state).toBe(VoiceState.ListeningReady);

    expect(rig.send(UserDeactivatedVoice)).toBe(true);
    expect(rig.state).toBe(VoiceState.Inactive);
    expect(rig.effects).toContainEqual(StopAllServices);
  });

  // Speech capture

  it("speech capture flow", () => {
    rig.goToListeningReady();
    rig.clearEffects();

    expect(rig.send(SpeechStarted)).toBe(true);
    expect(rig.state).toBe(VoiceState.Capturing);

    expect(rig.send(speechEnded(1, 2))).toBe(true);
    expect(rig.state).toBe(VoiceState.Transcribing);

    expect(rig.effects).toContainEqual(PauseVad);
    expect(rig.effects.some((effect) => effect.kind === "TranscribeAudio")).toBe(true);
  });

  it("a discarded speech listens again, in silence", () => {
    rig.goToCapturing();
    rig.clearEffects();
    expect(rig.send(VoiceEvent.SpeechDiscarded)).toBe(true);
    expect(rig.state).toBe(VoiceState.ListeningReady);
    expect(rig.effects).toEqual([]);
    // Only capturing waits for it.
    expect(rig.send(VoiceEvent.SpeechDiscarded)).toBe(false);
  });

  it("a discarded answer to a permission listens for it again", () => {
    expect(rig.goToAwaitingPermission("Bash")).toBe(true);
    rig.send(VoiceEvent.SpeechStarted);
    rig.clearEffects();
    expect(rig.send(VoiceEvent.SpeechDiscarded)).toBe(true);
    expect(rig.state).toBe(VoiceState.AwaitingPermission);
    expect(rig.effects).toEqual([]);
  });

  it("a discarded dictation reads the permission it held back", () => {
    rig.goToCapturing();
    rig.send(permission("Bash"));
    expect(rig.state).toBe(VoiceState.Capturing);
    rig.clearEffects();
    expect(rig.send(VoiceEvent.SpeechDiscarded)).toBe(true);
    expect(rig.state).toBe(VoiceState.Speaking);
    expect(rig.effects.some((effect) => effect.kind === "SpeakPermissionPrompt")).toBe(true);
  });

  it("an utterance lost to the mute or to another app leaves the permission it held back read", () => {
    const { AudioRecovered, UserToggledMute } = VoiceEvent;
    for (const [reach, lost] of [
      ["goToCapturing", UserToggledMute],
      ["goToCapturing", AudioRecovered],
    ] as const) {
      rig = new VoiceFsmRig();
      rig[reach]();
      rig.send(permission("Bash"));
      rig.clearEffects();
      expect(rig.send(lost)).toBe(true);
      expect(rig.state).toBe(VoiceState.Speaking);
      expect(rig.effects).toEqual([PauseVad, ConfigureVadForPermission, VoiceEffect.SpeakPermissionPrompt("Bash", true)]);
    }
  });

  it("no permission is read while a call has the audio, wherever it arrives: it waits and is read once the audio is back", () => {
    for (const reach of ["goToListeningReady", "goToCapturing", "goToTranscribing", "goToWaitingForAgent", "goToSpeaking"] as const) {
      for (const permissionFirst of [true, false]) {
        rig = new VoiceFsmRig();
        rig[reach]();
        if (permissionFirst) rig.send(permission("Bash"));
        rig.interruptAudio();
        if (!permissionFirst) rig.send(permission("Bash"));
        if (rig.state === VoiceState.Transcribing) rig.send(TranscriptionCompleted("sí"));
        // The reply that was being read ends, or was cut.
        if (rig.state === VoiceState.Speaking) rig.send(VoiceEvent.TtsCut);
        expect(rig.state).toBe(VoiceState.AwaitingPermission);
        expect(rig.context.permissionPrompt).toBe("unheard");
        rig.clearEffects();

        rig.recoverAudio();
        expect(rig.state).toBe(VoiceState.Speaking);
        expect(rig.effects).toEqual([PauseVad, ConfigureVadForPermission, VoiceEffect.SpeakPermissionPrompt("Bash", true)]);
        rig.send(TtsFinishedSpeaking);
        expect(rig.context.permissionPrompt).toBe("heard");
      }
    }
  });

  it("a prompt that did not sound to its end is not heard: what is said next has it read again", () => {
    for (const cut of [VoiceEvent.TtsCut, VoiceEvent.TtsFailed("x")]) {
      rig = new VoiceFsmRig();
      rig.goToListeningReady();
      rig.send(permission("Bash"));
      expect(rig.context.permissionPrompt).toBe("reading");
      rig.clearEffects();
      rig.send(cut);
      expect(rig.effects).toEqual([PlayReadyTone]);
      rig.send(ReadyToneCompleted);
      rig.send(SpeechStarted);
      rig.send(speechEnded());
      rig.clearEffects();
      rig.send(TranscriptionCompleted("sí"));
      expect(rig.state).toBe(VoiceState.Speaking);
      expect(rig.effects).toEqual([
        VoiceEffect.KeepDictation("sí"),
        PauseVad,
        ConfigureVadForPermission,
        VoiceEffect.SpeakPermissionPrompt("Bash", true),
      ]);
    }
  });

  it("a prompt the user skips is not read again: they silenced it, and the answer is listened for", () => {
    rig.goToListeningReady();
    rig.send(permission("Bash"));
    rig.clearEffects();
    rig.send(VoiceEvent.UserSkippedTts);
    expect(rig.state).toBe(VoiceState.AwaitingPermission);
    expect(rig.effects.some((effect) => effect.kind === "SpeakPermissionPrompt")).toBe(false);
    expect(rig.context.permissionPrompt).toBe("heard");
  });

  it("muting a transcribed answer leaves the permission pending", () => {
    rig.goToAwaitingPermission("Bash");
    rig.send(SpeechStarted);
    rig.send(speechEnded());
    rig.send(VoiceEvent.UserToggledMute);
    rig.clearEffects();
    expect(rig.send(TranscriptionCompleted("sí"))).toBe(true);
    expect(rig.state).toBe(VoiceState.AwaitingPermission);
    expect(rig.context.isWaitingPermission).toBe(true);
    expect(rig.effects.some((effect) => effect.kind === "ProcessPermissionTranscription")).toBe(false);
  });

  it("an answer lost to the mute or to another app is still waited for", () => {
    const { AudioInterrupted, AudioRecovered, UserToggledMute } = VoiceEvent;
    for (const [lost, effects] of [
      [UserToggledMute, [PauseVad]],
      [AudioInterrupted, [PauseVad]],
      [AudioRecovered, [PauseVad, ResumeVad]],
    ] as const) {
      rig = new VoiceFsmRig();
      rig.goToAwaitingPermission("Bash");
      rig.send(SpeechStarted);
      rig.clearEffects();
      expect(rig.send(lost)).toBe(true);
      expect(rig.state).toBe(VoiceState.AwaitingPermission);
      expect(rig.context.isWaitingPermission).toBe(true);
      expect(rig.effects).toEqual(effects);
    }
  });

  it("a dictation under way when a permission arrives never answers it", () => {
    for (const end of [TranscriptionCompleted("sí"), VoiceEvent.TranscriptionFailed("x")]) {
      rig = new VoiceFsmRig();
      rig.goToTranscribing();
      rig.send(permission("Bash"));
      rig.clearEffects();

      expect(rig.send(end)).toBe(true);
      expect(rig.state).toBe(VoiceState.Speaking);
      // It is kept, and the prompt read after it.
      const kept = end.kind === "TranscriptionCompleted" ? [VoiceEffect.KeepDictation("sí")] : [];
      expect(rig.effects).toEqual([...kept, PauseVad, ConfigureVadForPermission, VoiceEffect.SpeakPermissionPrompt("Bash", true)]);
    }
  });

  it("with the speaker muted a permission that arrived mid-dictation is listened for, not answered by it", () => {
    rig.goToTranscribing();
    rig.isSpeakerMuted = true;
    rig.send(permission("Bash"));
    rig.clearEffects();

    expect(rig.send(TranscriptionCompleted("sí"))).toBe(true);
    expect(rig.state).toBe(VoiceState.AwaitingPermission);
    expect(rig.effects).toEqual([VoiceEffect.KeepDictation("sí"), PauseVad, ConfigureVadForPermission, VoiceEffect.ResumeVad]);
  });

  it("the answer to a prompt that another replaced is no message either", () => {
    rig.goToAwaitingPermission("Bash");
    rig.send(SpeechStarted);
    rig.send(VoiceEvent.PermissionCleared);
    rig.send(permission("Write"));
    rig.send(speechEnded());
    rig.clearEffects();
    expect(rig.send(TranscriptionCompleted("sí"))).toBe(true);
    expect(rig.effects).toEqual([PauseVad, ConfigureVadForPermission, VoiceEffect.SpeakPermissionPrompt("Write", true)]);
  });

  it("a prompt that reaches the agent while it asks does not take its permission for answered", () => {
    for (const muted of [false, true]) {
      rig = new VoiceFsmRig();
      rig.goToTranscribing();
      rig.isSpeakerMuted = muted;
      rig.session = { ...rig.session, isProcessing: true, isWaitingPermission: true, pendingPermissionTool: "Bash", pendingPermissionRequestId: "r1" };
      rig.send(permission("Bash"));
      rig.send(TranscriptionCompleted("y luego los tests"));
      const asking = muted ? VoiceState.AwaitingPermission : VoiceState.Speaking;
      expect(rig.state).toBe(asking);
      rig.clearEffects();
      // Sent from another device: the permission stays open.
      expect(rig.send(VoiceEvent.UserPromptSubmitted)).toBe(true);
      expect(rig.state).toBe(asking);
      expect(rig.effects).toEqual([]);
      expect(rig.context.isWaitingPermission).toBe(true);
    }
  });

  it("cancelling a dictation leaves a permission not heard yet to be answered, and reads it", () => {
    for (const reach of ["goToCapturing", "goToTranscribing"] as const) {
      for (const muted of [false, true]) {
        rig = new VoiceFsmRig();
        rig[reach]();
        rig.isSpeakerMuted = muted;
        rig.send(permission("Bash"));
        rig.clearEffects();
        expect(rig.send(UserCancelled)).toBe(true);
        expect(rig.context.isWaitingPermission).toBe(true);
        expect(rig.state).toBe(muted ? VoiceState.AwaitingPermission : VoiceState.Speaking);
        expect(rig.effects).toEqual([PauseVad, ConfigureVadForPermission, muted ? VoiceEffect.ResumeVad : VoiceEffect.SpeakPermissionPrompt("Bash", true)]);
      }
    }
  });

  it("cancelling the answer to a permission heard denies it", () => {
    rig.goToAwaitingPermission("Bash");
    rig.send(SpeechStarted);
    rig.clearEffects();
    expect(rig.send(UserCancelled)).toBe(true);
    expect(rig.state).toBe(VoiceState.ListeningReady);
    expect(rig.effects).toContainEqual(SendPermissionResponse(false, false, null));
  });

  it("back in a session that waits for a permission its prompt is read, or taken as seen with the speaker muted", () => {
    for (const muted of [false, true]) {
      rig = new VoiceFsmRig();
      rig.goToListeningReady();
      rig.isSpeakerMuted = muted;
      rig.send(VoiceEvent.SessionSuspended);
      rig.send(permission("Bash"));
      expect(rig.state).toBe(VoiceState.AwaitingPermission);
      rig.clearEffects();

      expect(rig.send(VoiceEvent.SessionResumed)).toBe(true);
      expect(rig.context.isSuspended).toBe(false);
      expect(rig.effects).toEqual([PauseVad, ConfigureVadForPermission, muted ? VoiceEffect.ResumeVad : VoiceEffect.SpeakPermissionPrompt("Bash", true)]);
      if (!muted) {
        rig.send(VoiceEvent.TtsFinishedSpeaking);
        rig.send(VoiceEvent.ReadyToneCompleted);
      }
      expect(rig.state).toBe(VoiceState.AwaitingPermission);

      // The first answer counts.
      rig.send(SpeechStarted);
      rig.send(speechEnded());
      rig.clearEffects();
      rig.send(TranscriptionCompleted("sí"));
      expect(rig.effects).toEqual([VoiceEffect.ProcessPermissionTranscription("sí")]);
    }
  });

  /** Voice asked a question, request `q`, and listens for the answer to the part it read. */
  function goToAwaitingAnswer(): void {
    rig = new VoiceFsmRig();
    rig.session = { ...rig.session, isWaitingPermission: true, pendingPermissionTool: "AskUserQuestion", pendingPermissionRequestId: "q" };
    expect(rig.goToAwaitingPermission("AskUserQuestion")).toBe(true);
    rig.clearEffects();
  }

  it("a question that moves to its next part has it read, the mic closed until then", () => {
    goToAwaitingAnswer();
    expect(rig.send(VoiceEvent.NextQuestionPart("another"))).toBe(false);
    expect(rig.send(VoiceEvent.NextQuestionPart("q"))).toBe(true);
    expect(rig.state).toBe(VoiceState.Speaking);
    expect(rig.effects).toEqual([VoiceEffect.StopTts, PauseVad, ConfigureVadForPermission, VoiceEffect.SpeakPermissionPrompt("AskUserQuestion", true)]);
    // An utterance that began for the part before.
    expect(rig.send(SpeechStarted)).toBe(false);
  });

  it("what the user is saying when a question moves on answers nothing, and the next part is read", () => {
    for (const end of [TranscriptionCompleted("uno"), VoiceEvent.TranscriptionFailed("x"), UserCancelled]) {
      goToAwaitingAnswer();
      rig.send(SpeechStarted);
      expect(rig.send(VoiceEvent.NextQuestionPart("q"))).toBe(true);
      expect(rig.state).toBe(VoiceState.Capturing);
      rig.send(speechEnded());
      rig.clearEffects();
      expect(rig.send(end)).toBe(true);
      expect(rig.effects).toEqual([PauseVad, ConfigureVadForPermission, VoiceEffect.SpeakPermissionPrompt("AskUserQuestion", true)]);
    }
  });

  it("skipping a reply reads the permission that waited behind it", () => {
    rig.goToSpeaking("Hecho.");
    rig.send(permission("Bash"));
    rig.clearEffects();
    expect(rig.send(VoiceEvent.UserSkippedTts)).toBe(true);
    expect(rig.state).toBe(VoiceState.Speaking);
    expect(rig.effects).toEqual([VoiceEffect.StopTts, PauseVad, ConfigureVadForPermission, VoiceEffect.SpeakPermissionPrompt("Bash", true)]);
  });

  it("an answer to another permission than the one pending is ignored", () => {
    rig.goToAwaitingPermission("Bash");
    rig.clearEffects();
    expect(rig.send(VoiceEvent.UserRespondedPermission(true, false, "other"))).toBe(false);
    expect(rig.send(VoiceEvent.PermissionAnswerSent(true, "other"))).toBe(false);
    expect(rig.state).toBe(VoiceState.AwaitingPermission);
    expect(rig.effects).toEqual([]);
  });

  it("an answer already sent moves the machine on and sends nothing", () => {
    rig.goToAwaitingPermission("Bash");
    rig.clearEffects();
    expect(rig.send(VoiceEvent.PermissionAnswerSent(true, null))).toBe(true);
    expect(rig.state).toBe(VoiceState.WaitingForAgent);
    expect(rig.effects.some((effect) => effect.kind === "SendPermissionResponse")).toBe(false);
  });

  it("transcription flow", () => {
    rig.goToTranscribing();
    rig.clearEffects();

    expect(rig.send(TranscriptionCompleted("hola mundo"))).toBe(true);
    expect(rig.state).toBe(VoiceState.WaitingForAgent);

    expect(rig.effects).toContainEqual(PlaySentTone);
    expect(rig.effects).toContainEqual(SendToAgent("hola mundo"));
    expect(rig.context.lastTranscription).toBe("hola mundo");
  });

  // Agent response

  it("agent response flow", () => {
    rig.goToWaitingForAgent();
    rig.clearEffects();

    // The reply arrives: stays waitingForAgent until TTS starts.
    expect(rig.send(AgentResponseReceived("Respuesta de Claude"))).toBe(true);
    expect(rig.state).toBe(VoiceState.WaitingForAgent);
    expect(rig.effects).toContainEqual(SpeakResponse("Respuesta de Claude"));

    // TTS starts: speaking.
    rig.clearEffects();
    expect(rig.send(TtsStartedSpeaking)).toBe(true);
    expect(rig.state).toBe(VoiceState.Speaking);
    expect(rig.effects).toContainEqual(StopProcessingFeedback);
  });

  it("TTS start while capturing keeps the capture", () => {
    // Auto-read (or another TTS outside the machine) starting while the user already speaks: the user has the floor,
    // the TTS is silenced and the capture goes on.
    rig.goToCapturing();
    expect(rig.state).toBe(VoiceState.Capturing);
    rig.clearEffects();

    expect(rig.send(TtsStartedSpeaking), "ttsStartedSpeaking in capturing must not be ignored").toBe(true);
    expect(rig.state).toBe(VoiceState.Capturing);
    expect(rig.effects).toContainEqual(StopTts);
    expect(rig.effects).not.toContainEqual(PauseVad);
  });

  it("TTS start while speaking re-anchors the gating", () => {
    // A new queued chunk sounding with the machine already speaking (the ready tone window): the self-loop must
    // re-anchor the pauseVAD.
    rig.goToSpeaking();
    expect(rig.state).toBe(VoiceState.Speaking);
    rig.clearEffects();

    expect(rig.send(TtsStartedSpeaking), "ttsStartedSpeaking in speaking must not be ignored").toBe(true);
    expect(rig.state).toBe(VoiceState.Speaking);
    expect(rig.effects).toContainEqual(PauseVad);
  });

  it("TTS completion flow", () => {
    rig.goToSpeaking();
    rig.clearEffects();
    expect(rig.state).toBe(VoiceState.Speaking);

    // TTS ends: stays speaking while the ready tone plays.
    expect(rig.send(TtsFinishedSpeaking)).toBe(true);
    expect(rig.state).toBe(VoiceState.Speaking);
    expect(rig.effects).toContainEqual(PlayReadyTone);

    // The tone ends: listeningReady with the VAD on.
    rig.clearEffects();
    rig.send(ReadyToneCompleted);
    expect(rig.state).toBe(VoiceState.ListeningReady);
    expect(rig.effects).toContainEqual(ResumeVad);
  });

  // Mute

  it("mute and unmute flow", () => {
    rig.goToListeningReady();
    rig.clearEffects();

    // Muting: stays listeningReady with the VAD paused.
    expect(rig.toggleMicMute()).toBe(true);
    expect(rig.state).toBe(VoiceState.ListeningReady);
    expect(rig.isMicMuted).toBe(true);
    expect(rig.effects).toContainEqual(PauseVad);
    rig.clearEffects();

    // Unmuting: still listeningReady, the VAD resumed.
    expect(rig.toggleMicMute()).toBe(true);
    expect(rig.state).toBe(VoiceState.ListeningReady);
    expect(rig.isMicMuted).toBe(false);
    expect(rig.effects).toContainEqual(ResumeVad);

    // The VAD resumes when the tone ends.
    rig.clearEffects();
    rig.send(ReadyToneCompleted);
    expect(rig.effects).toContainEqual(ResumeVad);
  });

  // Permissions

  it("permission request flow", () => {
    rig.goToListeningReady();
    rig.clearEffects();

    // The request moves to speaking to read the prompt.
    expect(rig.send(permission("Bash"))).toBe(true);
    expect(rig.state).toBe(VoiceState.Speaking);

    // Tuned for short answers, and the prompt read.
    expect(rig.effects).toContainEqual(PauseVad);
    expect(rig.effects).toContainEqual(ConfigureVadForPermission);
    expect(rig.effects.some((effect) => effect.kind === "SpeakPermissionPrompt" && effect.tool === "Bash")).toBe(true);

    expect(rig.context.isWaitingPermission).toBe(true);
    expect(rig.context.pendingPermissionTool).toBe("Bash");

    // The prompt ends → ready tone → awaitingPermission.
    rig.clearEffects();
    rig.send(TtsFinishedSpeaking);
    expect(rig.state).toBe(VoiceState.Speaking);
    rig.send(ReadyToneCompleted);
    expect(rig.state).toBe(VoiceState.AwaitingPermission);
  });

  it("permission VAD waits for TTS to finish", () => {
    rig.goToListeningReady();
    rig.clearEffects();

    rig.send(permission("Bash"));
    expect(rig.state).toBe(VoiceState.Speaking);

    // The VAD is paused (not resumed) while TTS speaks.
    expect(rig.effects).toContainEqual(PauseVad);
    expect(rig.effects).not.toContainEqual(ResumeVad);
    expect(rig.effects.some((effect) => effect.kind === "SpeakPermissionPrompt")).toBe(true);

    // The prompt ends: the ready tone plays, the VAD still off.
    rig.clearEffects();
    rig.send(TtsFinishedSpeaking);
    expect(rig.state).toBe(VoiceState.Speaking);
    expect(rig.effects).not.toContainEqual(ResumeVad);

    // The tone ends: now the VAD is on, in awaitingPermission.
    rig.clearEffects();
    rig.send(ReadyToneCompleted);
    expect(rig.state).toBe(VoiceState.AwaitingPermission);
    expect(rig.effects).toContainEqual(ResumeVad);
  });

  it("permission with the speaker muted activates the VAD at once", () => {
    rig.goToListeningReady();
    rig.toggleSpeakerMute(true);
    rig.clearEffects();

    // With the speaker muted there is no TTS to wait for.
    rig.send(permission("Bash"));
    expect(rig.state).toBe(VoiceState.AwaitingPermission);
    expect(rig.effects.some((effect) => effect.kind === "SpeakPermissionPrompt")).toBe(false);

    // From listeningReady the VAD was already on: only tuned for the permission.
    expect(rig.effects).toContainEqual(ConfigureVadForPermission);
    expect(rig.effects).not.toContainEqual(PauseVad);
  });

  it("permission granted flow", () => {
    rig.goToAwaitingPermission("Bash");
    rig.clearEffects();

    expect(rig.send(UserRespondedPermission(true, false, null))).toBe(true);
    expect(rig.state).toBe(VoiceState.WaitingForAgent);

    expect(rig.effects).toContainEqual(StopTts);
    expect(rig.effects).toContainEqual(PlaySentTone);
    expect(rig.effects).toContainEqual(ConfigureVadNormal);
    expect(rig.effects).toContainEqual(SendPermissionResponse(true, false, null));
  });

  it("permission denied via cancel flow", () => {
    rig.goToAwaitingPermission("Bash");
    rig.clearEffects();

    // Cancelling (Escape) denies: back to listeningReady.
    expect(rig.send(UserCancelled)).toBe(true);
    expect(rig.state).toBe(VoiceState.ListeningReady);

    expect(rig.effects).toContainEqual(SendPermissionResponse(false, false, null));
    expect(rig.effects).toContainEqual(PlayReadyTone);
  });

  // Skip TTS

  it("skip TTS flow", () => {
    rig.goToSpeaking("respuesta larga");
    rig.clearEffects();
    expect(rig.state).toBe(VoiceState.Speaking);

    // Skipping: listeningReady.
    expect(rig.send(UserSkippedTts)).toBe(true);
    expect(rig.state).toBe(VoiceState.ListeningReady);
    expect(rig.effects).toContainEqual(StopTts);
    expect(rig.effects).toContainEqual(PlayReadyTone);

    // The VAD resumes when the tone ends.
    rig.clearEffects();
    rig.send(ReadyToneCompleted);
    expect(rig.effects).toContainEqual(ResumeVad);
  });

  // Errors

  it("initialization failure", () => {
    rig.send(UserActivatedVoice);
    rig.clearEffects();

    expect(rig.send(InitializationFailed("No microphone"))).toBe(true);
    expect(rig.state).toBe(VoiceState.Error);
    expect(rig.context.lastError).toBe("No microphone");
    expect(rig.effects).toContainEqual(ShowError("No microphone"));
  });

  it("retry after error", () => {
    rig.send(UserActivatedVoice);
    rig.send(InitializationFailed("Test error"));
    rig.clearEffects();
    expect(rig.state).toBe(VoiceState.Error);

    expect(rig.send(RetryRequested)).toBe(true);
    expect(rig.state).toBe(VoiceState.Initializing);
    // The error is cleared and the services initialized again.
    expect(rig.context.lastError).toBeNull();
    expect(rig.effects).toContainEqual(InitializeServices);
  });

  // History

  it("transition history", () => {
    expect(rig.controller.history.transitions).toHaveLength(0);

    rig.send(UserActivatedVoice);
    rig.send(ServicesReady); // self-transition (initializing → initializing)
    rig.send(ReadyToneCompleted);
    rig.send(SpeechStarted);

    // Every transition is recorded, self-transitions included.
    const history = rig.controller.history.transitions;
    expect(history).toHaveLength(4);
    const pairs = history.map((record) => [record.fromState, record.toState]);
    expect(pairs[0]).toEqual([VoiceState.Inactive, VoiceState.Initializing]);
    expect(pairs[1]).toEqual([VoiceState.Initializing, VoiceState.Initializing]);
    expect(pairs[2]).toEqual([VoiceState.Initializing, VoiceState.ListeningReady]);
    expect(pairs[3]).toEqual([VoiceState.ListeningReady, VoiceState.Capturing]);
  });

  // Ignored events

  it("ignored events in the inactive state", () => {
    expect(rig.state).toBe(VoiceState.Inactive);

    expect(rig.send(SpeechStarted)).toBe(false);
    expect(rig.state).toBe(VoiceState.Inactive);

    expect(rig.send(TranscriptionCompleted("test"))).toBe(false);
    expect(rig.state).toBe(VoiceState.Inactive);

    expect(rig.send(TtsFinishedSpeaking)).toBe(false);
    expect(rig.state).toBe(VoiceState.Inactive);
  });

  // Permissions from other states

  it("permission requested from waitingForAgent reads the prompt and then listens", () => {
    rig.goToWaitingForAgent();
    expect(rig.state).toBe(VoiceState.WaitingForAgent);
    rig.clearEffects();

    // From waitingForAgent: speaking, to read the prompt.
    rig.send(permission("Bash"));
    expect(rig.state).toBe(VoiceState.Speaking);
    expect(
      rig.effects.some((effect) => effect.kind === "SpeakPermissionPrompt" && effect.tool === "Bash"),
      "agentRequestedPermission from waitingForAgent must read the prompt",
    ).toBe(true);

    // The prompt ends → ready tone.
    rig.clearEffects();
    rig.send(TtsFinishedSpeaking);
    expect(rig.state).toBe(VoiceState.Speaking);

    // The tone ends → awaitingPermission.
    rig.clearEffects();
    rig.send(ReadyToneCompleted);
    expect(rig.state).toBe(VoiceState.AwaitingPermission);
    expect(rig.effects, "the end of the ready tone must turn the VAD on to hear the answer").toContainEqual(ResumeVad);
  });

  it("permission requested while speaking waits for the reply and then reads the prompt", () => {
    rig.goToSpeaking();
    expect(rig.state).toBe(VoiceState.Speaking);
    rig.clearEffects();

    // The request while TTS speaks: stays speaking with the permission pending.
    rig.send(permission("Edit"));
    expect(rig.state).toBe(VoiceState.Speaking);
    expect(rig.context.isWaitingPermission).toBe(true);
    expect(rig.context.pendingPermissionTool).toBe("Edit");
    // The reply keeps sounding.
    expect(rig.effects).not.toContainEqual(StopTts);

    // The reply ends: the permission prompt is read (it had not been yet).
    rig.clearEffects();
    rig.send(TtsFinishedSpeaking);
    expect(rig.state).toBe(VoiceState.Speaking);
    expect(rig.effects.some((effect) => effect.kind === "SpeakPermissionPrompt" && effect.tool === "Edit")).toBe(true);

    // The prompt ends: the ready tone.
    rig.clearEffects();
    rig.send(TtsFinishedSpeaking);
    expect(rig.state).toBe(VoiceState.Speaking);
    expect(rig.effects).toContainEqual(PlayReadyTone);

    // The tone ends → awaitingPermission.
    rig.clearEffects();
    rig.send(ReadyToneCompleted);
    expect(rig.state).toBe(VoiceState.AwaitingPermission);
    expect(rig.effects, "the end of the ready tone must turn the VAD on to hear the answer").toContainEqual(ResumeVad);
  });

  // Processing feedback

  it("processing feedback starts when the transcription completes", () => {
    rig.goToTranscribing();
    rig.clearEffects();

    rig.send(TranscriptionCompleted("test"));

    expect(rig.effects, "transcriptionCompleted must start the processing feedback").toContainEqual(StartProcessingFeedback);
  });

  it("processing feedback stops when TTS starts", () => {
    rig.goToWaitingForAgent();
    rig.send(AgentResponseReceived("respuesta"));
    rig.clearEffects();

    rig.send(TtsStartedSpeaking);

    expect(rig.effects, "ttsStartedSpeaking must stop the processing feedback").toContainEqual(StopProcessingFeedback);
  });

  it("processing feedback stops when the agent finishes", () => {
    rig.goToWaitingForAgent();
    rig.clearEffects();

    // The agent ends with no reply yet: stays waitingForAgent (a reply may still be on its way).
    rig.send(AgentProcessingFinished);

    expect(rig.effects, "agentProcessingFinished must stop the processing feedback").toContainEqual(StopProcessingFeedback);
    expect(rig.state).toBe(VoiceState.WaitingForAgent);
  });

  // Cancel

  it("user cancelled from capturing", () => {
    rig.goToCapturing();
    rig.clearEffects();
    expect(rig.state).toBe(VoiceState.Capturing);

    expect(rig.send(UserCancelled)).toBe(true);
    expect(rig.state).toBe(VoiceState.ListeningReady);
    expect(rig.effects).toContainEqual(PlayReadyTone);

    // The VAD resumes when the tone ends.
    rig.clearEffects();
    rig.send(ReadyToneCompleted);
    expect(rig.effects).toContainEqual(ResumeVad);
  });

  it("user cancelled from waitingForAgent", () => {
    rig.goToWaitingForAgent();
    rig.clearEffects();
    expect(rig.state).toBe(VoiceState.WaitingForAgent);

    expect(rig.send(UserCancelled)).toBe(true);
    expect(rig.state).toBe(VoiceState.ListeningReady);
    expect(rig.effects).toContainEqual(StopProcessingFeedback);
    expect(rig.effects).toContainEqual(CancelAgentOperation);
    expect(rig.effects).toContainEqual(PlayReadyTone);
  });

  it("a turn cancelled with a reply about to be read leaves the next one waiting for no TTS", () => {
    rig.goToWaitingForAgent();
    rig.send(AgentResponseReceived("Respuesta"));
    expect(rig.context.isAwaitingTtsStart).toBe(true);
    expect(rig.send(UserCancelled)).toBe(true);
    expect(rig.state).toBe(VoiceState.ListeningReady);
    // The next turn, with the speaker muted, ends when the agent does.
    rig.isSpeakerMuted = true;
    rig.send(AgentProcessingStarted);
    expect(rig.context.isAwaitingTtsStart).toBe(false);
    rig.send(AgentResponseReceived("Otra"));
    rig.send(AgentProcessingFinished);
    expect(rig.state).toBe(VoiceState.ListeningReady);
  });

  it("a prompt typed after a turn cancelled with a reply about to be read waits for no TTS", () => {
    rig.goToWaitingForAgent();
    rig.send(AgentResponseReceived("Respuesta"));
    expect(rig.send(UserCancelled)).toBe(true);
    rig.isSpeakerMuted = true;
    rig.send(UserPromptSubmitted);
    expect(rig.state).toBe(VoiceState.WaitingForAgent);
    expect(rig.context.isAwaitingTtsStart).toBe(false);
    rig.send(AgentResponseReceived("Otra"));
    rig.send(AgentProcessingFinished);
    expect(rig.state).toBe(VoiceState.ListeningReady);
  });

  it("waits for quiet and pauses detection for one unsent notice", () => {
    rig.goToCapturing();
    rig.send(VoiceEvent.PromptNotSent);
    rig.send(VoiceEvent.PromptNotSent);
    expect(rig.state).toBe(VoiceState.Capturing);
    expect(rig.send(VoiceEvent.HeldResponsesFlushDue)).toBe(false);
    rig.send(VoiceEvent.SpeechDiscarded);
    rig.clearEffects();
    rig.send(VoiceEvent.HeldResponsesFlushDue);
    rig.send(VoiceEvent.HeldResponsesFlushDue);
    expect(rig.effects).toEqual([PauseVad, VoiceEffect.SpeakUnsentNotice]);
    rig.send(TtsStartedSpeaking);
    rig.send(TtsFinishedSpeaking);
    rig.send(VoiceEvent.ReadyToneCompleted);
    expect(rig.state).toBe(VoiceState.ListeningReady);
  });

  it("drops the unsent notice during mute or a call", () => {
    rig.goToListeningReady();
    rig.isSpeakerMuted = true;
    rig.send(VoiceEvent.PromptNotSent);
    expect(rig.context.hasUnsentNotice).toBe(false);
    rig.isSpeakerMuted = false;
    rig.interruptAudio();
    rig.send(VoiceEvent.PromptNotSent);
    expect(rig.context.hasUnsentNotice).toBe(false);
  });

  it("a prompt not sent ends the wait for the agent", () => {
    rig.goToWaitingForAgent();
    rig.send(AgentProcessingFinished);
    expect(rig.state).toBe(VoiceState.WaitingForAgent);
    rig.clearEffects();
    expect(rig.send(VoiceEvent.PromptNotSent)).toBe(true);
    expect(rig.state).toBe(VoiceState.ListeningReady);
    expect(rig.context.isAgentProcessing).toBe(false);
    expect(rig.effects).toContainEqual(PlayReadyTone);
  });

  it("a prompt not sent while a reply is about to sound leaves the TTS to end the turn", () => {
    rig.goToWaitingForAgent();
    rig.send(AgentResponseReceived("Respuesta"));
    rig.send(VoiceEvent.PromptNotSent);
    expect(rig.state).toBe(VoiceState.WaitingForAgent);
  });

  // Transcription errors

  it("transcription failed", () => {
    rig.goToTranscribing();
    rig.clearEffects();
    expect(rig.state).toBe(VoiceState.Transcribing);

    expect(rig.send(TranscriptionFailed("No se pudo transcribir"))).toBe(true);
    expect(rig.state).toBe(VoiceState.ListeningReady);
    expect(rig.context.lastError).toBe("No se pudo transcribir");
    expect(rig.effects).toContainEqual(PlayReadyTone);
    expect(rig.effects).toContainEqual(ShowError("No se pudo transcribir"));
  });

  // Compacting

  it("compacting started from listeningReady", () => {
    rig.goToListeningReady();
    rig.clearEffects();

    expect(rig.send(AgentCompactingStarted)).toBe(true);
    expect(rig.state).toBe(VoiceState.WaitingForAgent);
    expect(rig.context.isCompacting).toBe(true);
    expect(rig.effects).toContainEqual(PauseVad);
    expect(rig.effects).toContainEqual(SpeakCompactingMessage);
  });

  it("compacting finished from waitingForAgent", () => {
    rig.goToListeningReady();
    rig.send(AgentCompactingStarted);
    rig.clearEffects();
    expect(rig.context.isCompacting).toBe(true);

    expect(rig.send(AgentCompactingFinished)).toBe(true);
    expect(rig.context.isCompacting).toBe(false);
  });

  // Session ended

  it("session ended from listeningReady", () => {
    rig.goToListeningReady();
    rig.clearEffects();

    // The session ends (a clear, say): voice mode stays on.
    expect(rig.send(SessionEnded)).toBe(true);
    expect(rig.state).toBe(VoiceState.ListeningReady);
    // The services keep running.
    expect(rig.effects).not.toContainEqual(StopAllServices);
  });

  it("session ended from waitingForAgent", () => {
    rig.goToWaitingForAgent();
    rig.clearEffects();

    // The session ends while waiting (plan mode's "continue with clear"): voice stays on for the next.
    expect(rig.send(SessionEnded)).toBe(true);
    expect(rig.state).toBe(VoiceState.ListeningReady);
    expect(rig.effects).toContainEqual(StopProcessingFeedback);
    expect(rig.effects).toContainEqual(ConfigureVadNormal);
    expect(rig.effects).toContainEqual(PlayReadyTone);
  });

  // Replies with the mic muted

  it("agent response while the mic is muted", () => {
    rig.goToListeningReady();
    rig.toggleMicMute(); // muted, stays listeningReady
    rig.clearEffects();
    expect(rig.state).toBe(VoiceState.ListeningReady);
    expect(rig.isMicMuted).toBe(true);

    // The agent starts working (a prompt from the Mac's terminal).
    rig.send(AgentProcessingStarted);
    expect(rig.state).toBe(VoiceState.WaitingForAgent);

    // Its reply: still waitingForAgent with the mic muted, and TTS asked for.
    expect(rig.send(AgentResponseReceived("Respuesta"))).toBe(true);
    expect(rig.state).toBe(VoiceState.WaitingForAgent);
    expect(rig.isMicMuted).toBe(true);
    expect(rig.effects).toContainEqual(SpeakResponse("Respuesta"));

    // TTS starts: speaking, the mic still muted.
    rig.clearEffects();
    rig.send(TtsStartedSpeaking);
    expect(rig.state).toBe(VoiceState.Speaking);
    expect(rig.isMicMuted).toBe(true);
  });

  // Prompts the user sent

  it("user prompt submitted from listeningReady", () => {
    rig.goToListeningReady();
    rig.clearEffects();

    // The user sends a prompt by text (the terminal).
    expect(rig.send(UserPromptSubmitted)).toBe(true);
    expect(rig.state).toBe(VoiceState.WaitingForAgent);
    expect(rig.effects).toContainEqual(PauseVad);
    expect(rig.effects).toContainEqual(MarkMessageSent);
    expect(rig.effects).toContainEqual(StartProcessingFeedback);
  });

  it("user prompt submitted from inactive is ignored", () => {
    expect(rig.state).toBe(VoiceState.Inactive);
    rig.clearEffects();

    // A prompt by text with voice mode off must not turn it on.
    expect(rig.send(UserPromptSubmitted), "userPromptSubmitted must be ignored in inactive").toBe(false);
    expect(rig.state, "the state must stay inactive").toBe(VoiceState.Inactive);
    expect(rig.effects, "an ignored userPromptSubmitted must have no effects").toHaveLength(0);
  });

  it("user prompt submitted from speaking", () => {
    rig.goToSpeaking();
    rig.clearEffects();
    expect(rig.state).toBe(VoiceState.Speaking);

    // A prompt while TTS speaks: TTS stops.
    expect(rig.send(UserPromptSubmitted)).toBe(true);
    expect(rig.state).toBe(VoiceState.WaitingForAgent);
    expect(rig.effects).toContainEqual(StopTts);
    expect(rig.effects).toContainEqual(StartProcessingFeedback);
  });

  // Speaker mute

  it("speaker mute toggle", () => {
    rig.goToListeningReady();
    rig.clearEffects();
    expect(rig.isSpeakerMuted).toBe(false);

    expect(rig.toggleSpeakerMute(true)).toBe(true);
    expect(rig.isSpeakerMuted).toBe(true);
    // The state does not change.
    expect(rig.state).toBe(VoiceState.ListeningReady);

    rig.toggleSpeakerMute(false);
    expect(rig.isSpeakerMuted).toBe(false);
  });

  // Tools

  it("tool started plays the tool tone", () => {
    rig.goToWaitingForAgent();
    rig.clearEffects();

    expect(rig.send(ToolStarted("Bash"))).toBe(true);
    expect(rig.effects).toContainEqual(PlayToolTone);
    // The state does not change.
    expect(rig.state).toBe(VoiceState.WaitingForAgent);
  });

  // The agent working from listeningReady

  it("agent processing started from listeningReady", () => {
    rig.goToListeningReady();
    rig.clearEffects();

    // The agent starts working (something the user sent from the terminal before, say).
    expect(rig.send(AgentProcessingStarted)).toBe(true);
    expect(rig.state).toBe(VoiceState.WaitingForAgent);
    expect(rig.context.isAgentProcessing).toBe(true);
    expect(rig.effects).toContainEqual(PauseVad);
    expect(rig.effects).toContainEqual(MarkProcessingStarted);
    expect(rig.effects).toContainEqual(StartProcessingFeedback);
  });

  // Speaking the answer to a permission

  it("speech started from awaitingPermission", () => {
    rig.goToAwaitingPermission("Bash");
    rig.clearEffects();
    expect(rig.state).toBe(VoiceState.AwaitingPermission);

    // The user starts speaking the answer.
    expect(rig.send(SpeechStarted)).toBe(true);
    expect(rig.state).toBe(VoiceState.Capturing);
    // TTS is stopped in case it was speaking.
    expect(rig.effects).toContainEqual(StopTts);
  });

  // toolStarted clears lastAgentResponse

  it("tool started clears the last agent response", () => {
    rig.goToWaitingForAgent();

    // An intermediate reply ("I'll read the file").
    rig.send(AgentResponseReceived("Voy a leer el archivo"));
    expect(rig.context.lastAgentResponse).not.toBeNull();

    // The tool starts: the reply is cleared to wait for the final one after the tool.
    rig.send(ToolStarted("Read"));
    expect(rig.context.lastAgentResponse, "toolStarted must clear lastAgentResponse to wait for the final reply").toBeNull();
  });

  it("tool started clears the last agent response while speaking", () => {
    rig.goToSpeaking("respuesta intermedia");
    expect(rig.state).toBe(VoiceState.Speaking);
    expect(rig.context.lastAgentResponse).not.toBeNull();

    // The tool starts while TTS speaks.
    rig.send(ToolStarted("Bash"));
    expect(rig.state).toBe(VoiceState.Speaking);
    expect(rig.context.lastAgentResponse, "toolStarted while speaking must clear lastAgentResponse").toBeNull();
  });

  // Race: when procEnd arrives

  it("procEnd with a response stays in listeningReady", () => {
    rig.goToWaitingForAgent();

    // The reply arrives and TTS reads it.
    rig.send(AgentResponseReceived("resultado"));
    rig.send(TtsStartedSpeaking);
    rig.send(TtsFinishedSpeaking); // ready tone
    rig.send(ReadyToneCompleted); // listeningReady
    expect(rig.state).toBe(VoiceState.ListeningReady);

    // A late procEnd is a self-loop that clears the processing flag.
    rig.clearEffects();
    rig.send(AgentProcessingFinished);
    expect(rig.state).toBe(VoiceState.ListeningReady);
  });

  it("procEnd after a tool started stays waiting", () => {
    // The whole race: an intermediate reply, a tool clears it, procEnd comes with no final reply (so it keeps waiting),
    // and the final reply arrives and is read.
    rig.goToWaitingForAgent("haz algo");

    // 1. The intermediate reply.
    rig.send(AgentResponseReceived("Voy a hacerlo"));
    expect(rig.context.lastAgentResponse).not.toBeNull();

    // 2. The tool clears it.
    rig.send(ToolStarted("Bash"));
    expect(rig.context.lastAgentResponse).toBeNull();

    // 3. procEnd with no final reply: keeps waiting.
    rig.clearEffects();
    rig.send(AgentProcessingFinished);
    expect(rig.state, "procEnd with no lastAgentResponse must stay in waitingForAgent").toBe(VoiceState.WaitingForAgent);

    // 4. The final reply arrives: TTS reads it.
    rig.send(AgentResponseReceived("Listo, archivo creado"));
    expect(rig.effects).toContainEqual(SpeakResponse("Listo, archivo creado"));
  });

  // Held replies (the user has the floor)

  it("a background turn keeps the mic and holds only its final reply", () => {
    rig.goToListeningReady();
    rig.clearEffects();

    rig.runBackgroundTurn("Ha terminado el subagente de tests");

    expect(rig.state).toBe(VoiceState.ListeningReady);
    expect(rig.effects, "A background turn must not take the mic").not.toContainEqual(PauseVad);
    expect(rig.effects).not.toContainEqual(PlayToolTone);
    expect(rig.spokenTexts, "Nothing is read until the user is quiet").toHaveLength(0);
    expect(rig.context.heldResponses).toEqual(["Ha terminado el subagente de tests"]);
    expect(rig.context.isBackgroundTurn).toBe(false);
    expect(rig.context.isAgentProcessing).toBe(false);
  });

  it("held replies are read in order when the user is quiet", () => {
    rig.goToListeningReady();
    rig.runBackgroundTurn("Primero");
    rig.runBackgroundTurn("Segundo");
    rig.runBackgroundTurn("Tercero");
    rig.clearEffects();

    expect(rig.send(HeldResponsesFlushDue)).toBe(true);

    expect(rig.spokenTexts).toEqual(["Primero", "Segundo", "Tercero"]);
    expect(rig.effects[0]).toEqual(PauseVad);
    expect(rig.context.heldResponses).toHaveLength(0);

    rig.send(TtsStartedSpeaking);
    expect(rig.state).toBe(VoiceState.Speaking);
    rig.clearEffects();
    rig.send(TtsFinishedSpeaking);
    expect(rig.effects).toContainEqual(PlayReadyTone);
    rig.send(ReadyToneCompleted);
    expect(rig.state).toBe(VoiceState.ListeningReady);
  });

  it("flush with an empty queue is ignored", () => {
    rig.goToListeningReady();
    expect(rig.send(HeldResponsesFlushDue)).toBe(false);
  });

  it("flush while capturing is ignored", () => {
    rig.goToListeningReady();
    rig.runBackgroundTurn("Aviso");
    rig.send(SpeechStarted);

    expect(rig.send(HeldResponsesFlushDue)).toBe(false);
    expect(rig.state).toBe(VoiceState.Capturing);
    expect(rig.context.heldResponses).toEqual(["Aviso"]);
  });

  it("the capture survives replies, prompts and tools", () => {
    rig.goToCapturing();
    rig.clearEffects();

    rig.send(AgentProcessingStarted);
    rig.send(AgentResponseReceived("Respuesta mientras hablas"));
    rig.send(UserPromptSubmitted);
    expect(rig.send(ToolStarted("Bash"))).toBe(false);
    rig.send(AgentProcessingFinished);

    expect(rig.state).toBe(VoiceState.Capturing);
    expect(rig.effects, "The capture must not be paused, spoken over or toned").toHaveLength(0);
    expect(rig.context.heldResponses).toEqual(["Respuesta mientras hablas"]);
    expect(rig.context.isAgentProcessing, "procEnd during capture must not leave a stale flag").toBe(false);

    rig.send(speechEnded());
    rig.send(TranscriptionCompleted("mi mensaje"));
    expect(rig.state).toBe(VoiceState.WaitingForAgent);
    expect(rig.context.heldResponses, "The sent message supersedes the held replies").toHaveLength(0);
  });

  it("a background turn interrupted by a user message drops its latest reply", () => {
    rig.goToListeningReady();
    rig.send(BackgroundTurnStarted);
    rig.send(AgentProcessingStarted);
    rig.send(SpeechStarted);
    rig.send(AgentResponseReceived("Parcial"));
    rig.send(speechEnded());
    rig.send(TranscriptionCompleted("otra cosa"));

    expect(rig.context.isBackgroundTurn).toBe(false);
    expect(rig.context.backgroundTurnResponse).toBeNull();
    expect(rig.context.heldResponses).toHaveLength(0);
  });

  it("a suspended controller holds nothing and the return reads no queue", () => {
    // The user is in another session: background turns of this one must not fill the queue, or on return the
    // auto-read and the drain both read the same reply.
    rig.goToListeningReady();
    rig.send(SessionSuspended);

    rig.runBackgroundTurn("Primero");
    rig.runBackgroundTurn("Segundo");
    expect(rig.context.heldResponses).toHaveLength(0);
    expect(rig.context.isBackgroundTurn).toBe(false);

    rig.send(SessionResumed);
    expect(rig.state).toBe(VoiceState.ListeningReady);
    expect(rig.context.heldResponses).toHaveLength(0);
    expect(rig.send(HeldResponsesFlushDue), "Nothing is left for the drain after returning").toBe(false);
  });

  it("a suspended listeningReady does not hold stray replies", () => {
    rig.goToListeningReady();
    rig.send(SessionSuspended);

    rig.send(AgentResponseReceived("Respuesta suelta"));

    expect(rig.context.heldResponses).toHaveLength(0);
    expect(rig.context.lastAgentResponse).toBe("Respuesta suelta");
  });

  it("a sent dictation drops stale held replies before the new answer", () => {
    rig.goToListeningReady();
    rig.runBackgroundTurn("Aviso viejo");
    rig.send(SpeechStarted);
    rig.send(speechEnded());
    rig.send(TranscriptionCompleted("nueva pregunta"));
    expect(rig.context.heldResponses).toHaveLength(0);

    rig.clearEffects();
    rig.send(AgentResponseReceived("Respuesta nueva"));
    rig.send(TtsStartedSpeaking);
    rig.send(AgentProcessingFinished);
    rig.send(TtsFinishedSpeaking);
    rig.send(ReadyToneCompleted);

    expect(rig.state).toBe(VoiceState.ListeningReady);
    expect(rig.send(HeldResponsesFlushDue), "The old reply must not be read after the new answer").toBe(false);
    expect(rig.spokenTexts).toEqual(["Respuesta nueva"]);
  });

  it("a submitted prompt drops held replies", () => {
    rig.goToListeningReady();
    rig.runBackgroundTurn("Aviso");
    rig.send(BackgroundTurnStarted);

    rig.send(UserPromptSubmitted);

    expect(rig.state).toBe(VoiceState.WaitingForAgent);
    expect(rig.context.heldResponses).toHaveLength(0);
    expect(rig.context.isBackgroundTurn).toBe(false);
  });

  it("a background turn through a permission never queues its reply", () => {
    rig.goToListeningReady();
    rig.send(BackgroundTurnStarted);
    rig.send(AgentProcessingStarted);
    rig.send(AgentResponseReceived("A"));
    expect(rig.context.backgroundTurnResponse).toBe("A");

    rig.send(permission("Bash"));
    expect(rig.state).toBe(VoiceState.Speaking);
    expect(rig.context.isBackgroundTurn, "Asking the user makes it a foreground turn").toBe(false);
    expect(rig.context.backgroundTurnResponse).toBeNull();

    rig.send(TtsFinishedSpeaking);
    rig.send(ReadyToneCompleted);
    expect(rig.state).toBe(VoiceState.AwaitingPermission);
    rig.send(UserRespondedPermission(true, false, null));
    expect(rig.state).toBe(VoiceState.WaitingForAgent);

    rig.clearEffects();
    rig.send(AgentResponseReceived("B"));
    rig.send(TtsStartedSpeaking);
    rig.send(AgentProcessingFinished);
    rig.send(TtsFinishedSpeaking);
    rig.send(ReadyToneCompleted);
    expect(rig.state).toBe(VoiceState.ListeningReady);
    expect(rig.spokenTexts).toEqual(["B"]);
    expect(rig.context.heldResponses).toHaveLength(0);
    expect(rig.send(HeldResponsesFlushDue)).toBe(false);

    // The next turn the user opens is not mistaken for a background one.
    rig.send(AgentProcessingStarted);
    expect(rig.state).toBe(VoiceState.WaitingForAgent);
    rig.send(UserPromptSubmitted);
    expect(rig.context.heldResponses, "A is never queued later").toHaveLength(0);
  });

  it("a background turn is dropped when its permission is answered from the terminal", () => {
    rig.goToListeningReady();
    rig.send(BackgroundTurnStarted);
    rig.send(AgentProcessingStarted);
    rig.send(AgentResponseReceived("A"));
    rig.isSpeakerMuted = true;
    rig.send(permission("Bash"));
    expect(rig.state).toBe(VoiceState.AwaitingPermission);

    // Denied from the terminal: the turn ends without its reply queued.
    rig.send(AgentProcessingFinished);
    expect(rig.state).toBe(VoiceState.ListeningReady);
    expect(rig.context.heldResponses).toHaveLength(0);
    expect(rig.context.isBackgroundTurn).toBe(false);
  });

  it("muting the speaker while reading during a background turn keeps the floor", () => {
    rig.goToListeningReady();
    rig.runBackgroundTurn("Aviso");
    rig.send(BackgroundTurnStarted);
    rig.send(AgentProcessingStarted);
    rig.send(HeldResponsesFlushDue);
    rig.send(TtsStartedSpeaking);
    expect(rig.state).toBe(VoiceState.Speaking);

    rig.toggleSpeakerMute(true);

    expect(rig.state, "A background turn never takes the mic").toBe(VoiceState.ListeningReady);
    expect(rig.context.isBackgroundTurn).toBe(true);
  });

  it("flush with the speaker muted drops the queue silently", () => {
    rig.goToListeningReady();
    rig.runBackgroundTurn("Aviso");
    rig.isSpeakerMuted = true;
    rig.clearEffects();

    expect(rig.send(HeldResponsesFlushDue)).toBe(true);
    expect(rig.spokenTexts).toHaveLength(0);
    expect(rig.context.heldResponses).toHaveLength(0);
  });

  it("leaving the session drops held replies", () => {
    rig.goToListeningReady();
    rig.runBackgroundTurn("Aviso");
    rig.send(BackgroundTurnStarted);

    rig.send(SessionSuspended);

    expect(rig.context.heldResponses).toHaveLength(0);
    expect(rig.context.isBackgroundTurn).toBe(false);
  });

  it("the held queue has a safety cap", () => {
    rig.goToListeningReady();
    for (let index = 0; index < VoiceContext.MAX_HELD_RESPONSES + 5; index++) {
      rig.runBackgroundTurn(`Aviso ${index}`);
    }
    expect(rig.context.heldResponses).toHaveLength(VoiceContext.MAX_HELD_RESPONSES);
    expect(rig.context.heldResponses[0]).toBe("Aviso 5");
  });

  it("a user turn still takes the mic", () => {
    // A turn the user opened (no backgroundTurnStarted) behaves as before.
    rig.goToListeningReady();
    rig.send(AgentProcessingStarted);
    expect(rig.state).toBe(VoiceState.WaitingForAgent);
  });

  // Mic mute toggled from several states

  it("mute toggle from speaking", () => {
    rig.goToSpeaking();
    rig.clearEffects();
    expect(rig.state).toBe(VoiceState.Speaking);
    expect(rig.isMicMuted).toBe(false);

    // Muting while speaking only changes the flag: TTS goes on.
    rig.toggleMicMute();
    expect(rig.state).toBe(VoiceState.Speaking);
    expect(rig.isMicMuted).toBe(true);
    expect(rig.effects, "Muting must not stop TTS").not.toContainEqual(StopTts);

    // Unmuting while speaking only changes the flag.
    rig.toggleMicMute();
    expect(rig.state).toBe(VoiceState.Speaking);
    expect(rig.isMicMuted).toBe(false);
  });

  it("mute toggle from waitingForAgent", () => {
    rig.goToWaitingForAgent();
    rig.clearEffects();
    expect(rig.state).toBe(VoiceState.WaitingForAgent);
    expect(rig.isMicMuted).toBe(false);

    // Muting: only the flag, no effects.
    rig.toggleMicMute();
    expect(rig.state).toBe(VoiceState.WaitingForAgent);
    expect(rig.isMicMuted).toBe(true);
    expect(rig.effects, "Muting in waitingForAgent must have no effects").toHaveLength(0);

    // Unmuting: only the flag.
    rig.toggleMicMute();
    expect(rig.state).toBe(VoiceState.WaitingForAgent);
    expect(rig.isMicMuted).toBe(false);
  });

  it("mute toggle from awaitingPermission", () => {
    rig.goToAwaitingPermission("Bash");
    rig.clearEffects();
    expect(rig.state).toBe(VoiceState.AwaitingPermission);
    expect(rig.isMicMuted).toBe(false);

    // Muting pauses the VAD (no speech is to be detected).
    rig.toggleMicMute();
    expect(rig.state).toBe(VoiceState.AwaitingPermission);
    expect(rig.isMicMuted).toBe(true);
    expect(rig.effects).toContainEqual(PauseVad);

    // Unmuting resumes it (to hear the answer again).
    rig.clearEffects();
    rig.toggleMicMute();
    expect(rig.state).toBe(VoiceState.AwaitingPermission);
    expect(rig.isMicMuted).toBe(false);
    expect(rig.effects).toContainEqual(ResumeVad);
  });

  it("mute persists through state transitions", () => {
    // Muted in listeningReady, it lasts through waitingForAgent and speaking.
    rig.goToListeningReady();
    rig.toggleMicMute();
    expect(rig.isMicMuted).toBe(true);

    // The agent starts working (input from the terminal).
    rig.send(AgentProcessingStarted);
    expect(rig.state).toBe(VoiceState.WaitingForAgent);
    expect(rig.isMicMuted, "The mic mute must last in waitingForAgent").toBe(true);

    // Reply and TTS.
    rig.send(AgentResponseReceived("respuesta"));
    rig.send(TtsStartedSpeaking);
    expect(rig.state).toBe(VoiceState.Speaking);
    expect(rig.isMicMuted, "The mic mute must last in speaking").toBe(true);

    // TTS ends → ready tone → listeningReady.
    rig.send(TtsFinishedSpeaking);
    rig.send(ReadyToneCompleted);
    expect(rig.state).toBe(VoiceState.ListeningReady);
    expect(rig.isMicMuted, "The mic mute must last back in listeningReady").toBe(true);
  });
});
