import { PcmClip } from "../../src/audio/PcmClip";
import type { VoiceContext } from "../../src/fsm/VoiceContext";
import { VoiceSessionSnapshot } from "../../src/fsm/VoiceContext";
import { VoiceController } from "../../src/fsm/VoiceController";
import type { VoiceEffect } from "../../src/fsm/VoiceEffect";
import { VoiceEvent } from "../../src/fsm/VoiceEvent";
import { VoiceState } from "../../src/fsm/VoiceState";
import { FakeClock } from "../time/FakeTimers";
import { RecordingVoiceEffects } from "./RecordingVoiceEffects";

/** The end of an utterance with `samples` (Swift's `.speechEnded(audioSamples:)`). */
export function speechEnded(...samples: number[]): VoiceEvent {
  return VoiceEvent.SpeechEnded(new PcmClip(samples));
}

/** The agent asks permission for `tool`, with no message and "always allow" offered. */
export function permission(tool: string): VoiceEvent {
  return VoiceEvent.AgentRequestedPermission(tool, null, true);
}

/**
 * A {@link VoiceController} wired as in the `setUp` of Swift's `VoiceFSMTests`: enabled, with a
 * {@link RecordingVoiceEffects} as its handler and a session snapshot the test changes by hand (Swift's `AppState`,
 * whose mutes the caller changes before sending the event). It also carries the helpers of that file, ported once,
 * and the event sequences its tests repeat to reach each state.
 *
 * Android's `testFixtures/…/fsm/VoiceFsmRig.kt` (its companion's `speechEnded` and `permission` are also the
 * module's functions of the same name).
 */
export class VoiceFsmRig {
  static readonly speechEnded = speechEnded;
  static readonly permission = permission;

  readonly clock: FakeClock;

  /** What the table reads from the app: no active session, the mutes as the test leaves them. */
  session: VoiceSessionSnapshot = VoiceSessionSnapshot.None;

  readonly recorder = new RecordingVoiceEffects();

  readonly controller: VoiceController;

  constructor(clock: FakeClock = new FakeClock()) {
    this.clock = clock;
    this.controller = new VoiceController(clock, () => this.session, this.recorder);
    this.controller.isEnabled = true;
  }

  get state(): VoiceState {
    return this.controller.state.value;
  }

  get context(): VoiceContext {
    return this.controller.context.value;
  }

  /** The effects run so far (Swift's `mockDelegate.executedEffects`); {@link clearEffects} empties it. */
  get effects(): readonly VoiceEffect[] {
    return this.recorder.executedEffects;
  }

  /** The texts read aloud so far (Swift's `spokenTexts()`). */
  get spokenTexts(): string[] {
    return this.recorder.spokenTexts;
  }

  /** A call takes the audio, or gives it back, as the adapter tells it: the snapshot first, then the event. */
  interruptAudio(): boolean {
    this.session = { ...this.session, isAudioInterrupted: true };
    return this.controller.send(VoiceEvent.AudioInterrupted);
  }

  recoverAudio(): boolean {
    this.session = { ...this.session, isAudioInterrupted: false };
    return this.controller.send(VoiceEvent.AudioRecovered);
  }

  /** The global mic mute, changed with no event (Swift's `appState.isMicMuted`). */
  get isMicMuted(): boolean {
    return this.session.isMicMuted;
  }

  set isMicMuted(value: boolean) {
    this.session = { ...this.session, isMicMuted: value };
  }

  /** The global speaker mute, changed with no event (Swift's `appState.isSpeakerMuted = …`). */
  get isSpeakerMuted(): boolean {
    return this.session.isSpeakerMuted;
  }

  set isSpeakerMuted(value: boolean) {
    this.session = { ...this.session, isSpeakerMuted: value };
  }

  send(event: VoiceEvent): boolean {
    return this.controller.send(event);
  }

  clearEffects(): void {
    this.recorder.executedEffects.length = 0;
  }

  /** Toggles the mic as the voice adapter does: the global mute first, then the event. */
  toggleMicMute(): boolean {
    this.isMicMuted = !this.isMicMuted;
    return this.send(VoiceEvent.UserToggledMute);
  }

  /** Sets the speaker mute as the caller does: the global mute first, then the event. */
  toggleSpeakerMute(muted: boolean): boolean {
    this.isSpeakerMuted = muted;
    return this.send(VoiceEvent.UserToggledSpeakerMute(muted));
  }

  /** Activate, services ready, ready tone done. */
  goToListeningReady(): void {
    this.send(VoiceEvent.UserActivatedVoice);
    this.send(VoiceEvent.ServicesReady);
    this.send(VoiceEvent.ReadyToneCompleted);
  }

  /** {@link goToListeningReady}, then the user starts speaking. */
  goToCapturing(): void {
    this.goToListeningReady();
    this.send(VoiceEvent.SpeechStarted);
  }

  /** {@link goToCapturing}, then the user stops speaking (an empty utterance, as Swift's `audioSamples: []`). */
  goToTranscribing(): void {
    this.goToCapturing();
    this.send(speechEnded());
  }

  /** {@link goToTranscribing}, then `transcription` comes back and is sent. */
  goToWaitingForAgent(transcription: string = "test"): void {
    this.goToTranscribing();
    this.send(VoiceEvent.TranscriptionCompleted(transcription));
  }

  /** {@link goToWaitingForAgent}, then `response` arrives and TTS starts reading it. */
  goToSpeaking(response: string = "respuesta"): void {
    this.goToWaitingForAgent();
    this.send(VoiceEvent.AgentResponseReceived(response));
    this.send(VoiceEvent.TtsStartedSpeaking);
  }

  /**
   * Takes the machine to awaitingPermission through the whole flow: listeningReady → speaking (the prompt) → TTS done
   * → ready tone → awaitingPermission. Returns whether it got there.
   */
  goToAwaitingPermission(tool: string): boolean {
    this.goToListeningReady();
    this.send(permission(tool));
    // speaking: TTS reading the prompt.
    this.send(VoiceEvent.TtsFinishedSpeaking);
    // speaking: the ready tone playing.
    this.send(VoiceEvent.ReadyToneCompleted);
    // awaitingPermission: VAD on.
    return this.state === VoiceState.AwaitingPermission;
  }

  /** A background turn (a task notification) that ends with `final`. */
  runBackgroundTurn(final: string, intermediate: string = "Voy a mirarlo"): void {
    this.send(VoiceEvent.BackgroundTurnStarted);
    this.send(VoiceEvent.AgentProcessingStarted);
    this.send(VoiceEvent.ToolStarted("Read"));
    this.send(VoiceEvent.AgentResponseReceived(intermediate));
    this.send(VoiceEvent.AgentResponseReceived(final));
    this.send(VoiceEvent.AgentProcessingFinished);
  }
}
