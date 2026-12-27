import { spokenLanguage, spokenText } from "../texts";
import { PcmClip } from "../audio/PcmClip";
import type { VoiceSessionSnapshot } from "../fsm/VoiceContext";
import type { VoiceController } from "../fsm/VoiceController";
import type { VoiceEffect } from "../fsm/VoiceEffect";
import type { VoiceEffectHandler } from "../fsm/VoiceEffectHandler";
import { VoiceEvent } from "../fsm/VoiceEvent";
import { VoiceState } from "../fsm/VoiceState";
import type { AudioRouteController } from "../route/AudioRouteController";
import type { AudioRouteEffect, AudioRouteTimer } from "../route/AudioRouteEffect";
import type { AudioRouteEffectHandler } from "../route/AudioRouteEffectHandler";
import { AudioRouteEvent, AudioStartOrigin } from "../route/AudioRouteEvent";
import { MarkdownText } from "../text/MarkdownText";
import type { MonotonicClock } from "../time/MonotonicClock";
import type { TimerScheduler } from "../time/TimerScheduler";
import type { AgentEffects } from "./AgentEffects";
import { AudioCapture } from "./AudioCapture";
import { type AudioRoutePlatform, EngineRoutePlatform } from "./AudioRoutePlatform";
import { ProcessingPulses } from "./ProcessingPulses";
import { recognitionResultOf, TranscriptionMatcher } from "./TranscriptionMatcher";
import {
  Tone,
  toneSounds,
  VoiceAudioFailure,
  type VoiceAudioListener,
  type VoiceAudioSettings,
} from "./VoiceAudioTypes";
import {
  type EngineCommand,
  type EngineEvent,
  samplesFromBase64,
  samplesToBase64,
  type TtsOutcome,
  type VoiceEngineConnection,
} from "./VoiceEngineProtocol";
import type { VoiceLoop } from "./VoiceLoop";

/** Quiet time in listeningReady before the held replies are read. */
export const HELD_FLUSH_QUIET_MS = 2_000;
/** The held flush's key on the shared TimerScheduler. */
export const HELD_FLUSH_KEY = "voiceAudio.heldFlush";

/**
 * The FIFO of messages to speak, as the adapter sees it: the engine's `TtsQueue` (sentence by sentence, the next one
 * synthesized while the previous sounds, on the gated TTS output), plus what the voice loop must know at once: whether
 * a message is queued or sounding. Exposed for voice mode.
 */
export class VoiceTts {
  private readonly engine: VoiceEngineConnection;
  private readonly settings: () => VoiceAudioSettings;
  private nextId = 0;
  private readonly live = new Set<number>();

  constructor(engine: VoiceEngineConnection, settings: () => VoiceAudioSettings) {
    this.engine = engine;
    this.settings = settings;
  }

  /** Something is queued or sounding. */
  get isBusy(): boolean {
    return this.live.size > 0;
  }

  /** `message` is queued or sounding and was not stopped. */
  isSpeaking(message: number): boolean {
    return this.live.has(message);
  }

  /** Queues `text` (the engine strips its tags, as Swift's TTS) with the user's voice and speed; its id. */
  speak(text: string): number {
    const id = ++this.nextId;
    this.live.add(id);
    const current = this.settings();
    this.engine.send({
      cmd: "speak",
      message: id,
      text,
      locale: current.speech.locale ?? current.locale,
      voice: current.speech.voiceId,
      speed: current.speech.speed,
    });
    return id;
  }

  /** Stops at once («skip»): the sentence that sounds, the synthesis and every queued message. */
  stop(): void {
    this.forget();
    this.engine.send({ cmd: "stopTts" });
  }

  /** Forgets every message: the engine stops them itself (`stop`). */
  forget(): void {
    this.live.clear();
  }

  /** `message` ended. */
  finished(message: number): void {
    this.live.delete(message);
  }
}

/** What the adapter is made of. */
export interface VoiceAudioAdapterOptions {
  readonly routeController: AudioRouteController;
  /** The Rust half: models, capture runs, transcription, TTS and tones. */
  readonly engine: VoiceEngineConnection;
  /** The routes' facts; by default the engine's ({@link EngineRoutePlatform}). */
  readonly routes?: AudioRoutePlatform;
  /** The voice loop: the controllers live on it, and every engine event is posted to it. */
  readonly loop: VoiceLoop;
  readonly clock: MonotonicClock;
  readonly timers: TimerScheduler;
  readonly agent: AgentEffects;
  /** Read again at each use. */
  readonly settings: () => VoiceAudioSettings;
  /** The global mutes of the app (the same snapshot the controllers read). */
  readonly session: () => VoiceSessionSnapshot;
  /** The localized text of each failure, for the events that carry one. By default its code. */
  readonly describe?: (failure: VoiceAudioFailure) => string;
  readonly listener?: VoiceAudioListener;
}

/**
 * The audio half of Swift's `VoiceServicesAdapter`, plus the route delegate of `SharedAudioCapture`: it runs the audio
 * effects of the {@link VoiceController}s (VAD, permission/normal tuning, transcription, speech, tones, the processing
 * pulses) and every effect of the {@link AudioRouteController} (capture, routes, timers), and turns what the engine
 * reports back into events of those machines. The agent and session effects go to `agent`.
 *
 * **One voice loop.** Everything here runs on the voice loop, where the controllers live: the effects, the timers, and
 * every event of the engine (capture, recognizer, TTS, tones), which is posted there first. A callback is never sent to
 * a controller from inside one of its own transitions: it is posted, as Swift's async callbacks were.
 *
 * Only the {@link activeController} (the session voice mode follows) drives the services; the effects of any other
 * controller are dropped, except its `SendToAgent` and `KeepDictation` (the phrase of a session left
 * halfway), which go to `agent`.
 *
 * What goes frame by frame (the capture, Silero, the segmenter, the gate, the outputs) is the engine's, in Rust: only
 * events, levels and finished utterances cross.
 *
 * Android's `adapter/VoiceAudioAdapter.kt`.
 */
export class VoiceAudioAdapter implements VoiceEffectHandler, AudioRouteEffectHandler {
  private readonly routeController: AudioRouteController;
  private readonly engine: VoiceEngineConnection;
  private readonly routes: AudioRoutePlatform;
  private readonly loop: VoiceLoop;
  private readonly timers: TimerScheduler;
  private readonly agent: AgentEffects;
  private readonly settings: () => VoiceAudioSettings;
  private readonly session: () => VoiceSessionSnapshot;
  private readonly describe: (failure: VoiceAudioFailure) => string;
  private readonly listener: VoiceAudioListener;

  /** The FIFO of messages to speak, on the gated TTS output. */
  readonly tts: VoiceTts;

  /** The voice machine of the session voice mode follows; only its effects drive the services. Voice loop. */
  activeController: VoiceController | null = null;

  private vadListening = false;
  /** The utterance under way talked over Koe: the engine hears it to its end with the VAD paused. */
  private bargeInUnderWay = false;
  private permissionMode = false;
  /** A recognizer is loaded and prepared (Kotlin's `recognizer` not null). */
  private recognizerReady = false;

  private initGeneration = 0;
  private initController: VoiceController | null = null;
  /** The TTS has sounded since it was last idle: its end is `TtsFinishedSpeaking`, not a failure. */
  private ttsSpeaking = false;
  /** Something of what was said since it was last idle did not sound whole: its end is `TtsCut`. */
  private ttsCut = false;
  private toneTokens = 0;
  private readonly toneEnds = new Map<number, () => void>();
  private lastPipeline = "";

  private readonly capture: AudioCapture;
  private readonly transcriptions: TranscriptionMatcher;
  private readonly pulses: ProcessingPulses;

  constructor(options: VoiceAudioAdapterOptions) {
    this.routeController = options.routeController;
    this.engine = options.engine;
    this.routes = options.routes ?? new EngineRoutePlatform(options.engine);
    this.loop = options.loop;
    this.timers = options.timers;
    this.agent = options.agent;
    this.settings = options.settings;
    this.session = options.session;
    this.describe = options.describe ?? ((failure) => failure.code);
    this.listener = options.listener ?? {};
    this.tts = new VoiceTts(this.engine, this.settings);
    this.capture = new AudioCapture(
      this.routeController,
      this.routes,
      this.engine,
      options.clock,
      this.timers,
      this.listener,
      (code, micHeld) => this.startRefused(code, micHeld),
    );
    this.transcriptions = new TranscriptionMatcher(
      this.timers,
      this.describe,
      (task) => this.post(task),
      (text) => this.listener.onPartialTranscription?.(text),
      ({ audio, ...ids }) => {
        const request = this.recognitionRequest();
        this.engine.send({ cmd: "transcribe", ...ids, samples: samplesToBase64(audio.samples), ...request });
      },
    );
    this.pulses = new ProcessingPulses(
      options.clock,
      this.timers,
      () => this.activeController?.isEnabled === true && !this.session().isSpeakerMuted,
      () => this.tts.isBusy,
      () => this.playTone(Tone.Processing),
    );
    this.routeController.handler = this;
    this.engine.subscribe((event) => this.post(() => this.onEngineEvent(event)));
  }

  /** Makes this adapter the handler of `controller` (every session's machine is attached). */
  attach(controller: VoiceController): void {
    controller.handler = this;
  }

  /** A route event of the platform (devices, sleep…), from any callback: posted to the route machine. */
  postRouteEvent(event: AudioRouteEvent): void {
    this.post(() => this.routeController.send(event));
  }

  /** The VoiceFSM wants the VAD to process audio (`ResumeVad` / `PauseVad`). */
  get isVadListening(): boolean {
    return this.vadListening;
  }

  /** The permission tuning is on (`ConfigureVadForPermission`). */
  get isPermissionMode(): boolean {
    return this.permissionMode;
  }

  /** Whether a recognizer was picked and prepared when voice started. */
  get hasRecognizer(): boolean {
    return this.recognizerReady;
  }

  // ============================================================
  // VoiceEffectHandler
  // ============================================================

  onTransition(controller: VoiceController): void {
    if (controller !== this.activeController) return;
    this.scheduleHeldResponsesFlush(controller);
  }

  execute(controller: VoiceController, effect: VoiceEffect): void;
  execute(controller: AudioRouteController, effect: AudioRouteEffect): void;
  execute(controller: VoiceController | AudioRouteController, effect: VoiceEffect | AudioRouteEffect): void {
    if (controller === this.routeController) this.executeRoute(effect as AudioRouteEffect);
    else this.executeVoice(controller as VoiceController, effect as VoiceEffect);
  }

  private executeVoice(controller: VoiceController, effect: VoiceEffect): void {
    if (controller !== this.activeController) {
      if (effect.kind === "SendToAgent") this.agent.sendToAgent(controller, effect.text);
      if (effect.kind === "KeepDictation") this.agent.keepDictation(controller, effect.text);
      return;
    }
    switch (effect.kind) {
      case "InitializeServices":
        return this.initializeServices(controller);
      case "StopAllServices":
        return this.stopServices(true);
      case "PauseAllServices":
        return this.stopServices(false);

      case "StartVad":
        return this.startVad();
      case "PauseVad":
        if (this.session().isMicMuted) this.transcriptions.clear();
        this.vadListening = false;
        this.pushPipeline();
        // The VAD was paused already when it started, so the pause alone would not end it.
        if (this.bargeInUnderWay) this.engine.send({ cmd: "dropUtterance" });
        this.bargeInUnderWay = false;
        return;
      case "ResumeVad":
        return this.resumeVad();
      case "ConfigureVadForPermission":
        this.permissionMode = true;
        return this.pushPipeline();
      case "ConfigureVadNormal":
        this.permissionMode = false;
        return this.pushPipeline();

      case "TranscribeAudio":
        return this.transcriptions.transcribe(controller, effect.audio, this.recognizerReady);

      case "SpeakResponse":
        return this.speakReply(effect.text);
      case "SpeakPermissionPrompt":
        return this.speak(this.agent.permissionPrompt(controller, effect.tool, effect.allowAlways));
      case "SpeakUnsentNotice":
        return this.speak(spokenText(spokenLanguage(this.settings().locale), "spoken_message_not_sent"));
      case "SpeakCompactingMessage":
        return this.speak(this.agent.compactingMessage(controller));
      case "StopTts":
        return this.stopTts();
      // Barge-in: held while the user's words are transcribed, then on again or stopped.
      case "PauseTts":
        return this.engine.send({ cmd: "pauseTts" });
      case "ResumeTts":
        return this.engine.send({ cmd: "resumeTts" });

      case "PlayReadyTone":
        return this.playTone(Tone.Ready, () => this.readyToneEnded(controller));
      case "PlaySentTone":
        return this.playTone(Tone.Sent);
      case "PlayToolTone":
        return this.playTone(Tone.Tool);
      case "PlayProcessingTone":
        if (!this.session().isSpeakerMuted && !this.tts.isBusy) this.playTone(Tone.Processing);
        return;
      case "StartProcessingFeedback":
        return this.pulses.start();
      case "StopProcessingFeedback":
        return this.pulses.stop();
      case "MarkProcessingStarted":
        return this.pulses.noteSound();
      // In the table as in Swift's, and nothing to do, as on the iPhone (`VoiceServicesAdapter`): it has no error tone
      // (a TODO there), and the silence counter is reset by `MarkProcessingStarted` alone.
      case "PlayErrorTone":
      case "MarkMessageSent":
        return;

      case "SendToAgent":
        return this.agent.sendToAgent(controller, effect.text);
      case "KeepDictation":
        return this.agent.keepDictation(controller, effect.text);
      case "SendPermissionResponse":
        return this.agent.sendPermissionResponse(controller, effect.granted, effect.always, effect.requestId);
      case "ProcessPermissionTranscription":
        return this.agent.processPermissionTranscription(controller, effect.text);
      case "CancelAgentOperation":
        return this.agent.cancelAgentOperation(controller);
      case "NotifyLiveActivity":
        return this.agent.notifyLiveActivity(controller, effect.state, effect.message);
      case "ShowError":
        return this.agent.showError(controller, effect.message);
    }
  }

  // Services

  /** Asks the engine to load the VAD and pick and prepare the recognizer; then `ServicesReady` or `InitializationFailed`. */
  private initializeServices(controller: VoiceController): void {
    const generation = ++this.initGeneration;
    this.initController = controller;
    const wanted = this.settings();
    this.engine.send({ cmd: "load", generation, recognizer: wanted.recognizer, locale: wanted.locale });
  }

  private servicesLoaded(event: Extract<EngineEvent, { event: "loaded" }>): void {
    // Voice stopped (or started again) while loading: the engine frees what this load took when it hears the stop.
    if (event.generation !== this.initGeneration || this.initController === null) return;
    const controller = this.initController;
    this.initController = null;
    if (event.selection !== null) this.listener.onRecognizerSelected?.(event.selection);
    const failure = event.failure;
    if (failure !== null) {
      const described =
        failure.code === "no_recognizer"
          ? VoiceAudioFailure.NoRecognizer(event.selection?.resolution ?? null)
          : failure.code === "vad_failed"
            ? VoiceAudioFailure.VadFailed(failure.detail)
            : VoiceAudioFailure.RecognizerFailed(failure.detail);
      controller.send(VoiceEvent.InitializationFailed(this.describe(described)));
      return;
    }
    this.recognizerReady = true;
    this.pushPipeline();
    controller.send(VoiceEvent.ServicesReady);
  }

  /**
   * Stops speech, capture and the transcription in progress; with `unload`, frees the VAD and the recognizer too
   * (Swift's `stopAll(unloadModels:)`).
   */
  private stopServices(unload: boolean): void {
    this.initGeneration++;
    this.initController = null;
    this.ttsSpeaking = false;
    this.ttsCut = false;
    this.tts.forget();
    this.engine.send({ cmd: "stop", unload });
    this.vadListening = false;
    this.pushPipeline();
    this.routeController.send(AudioRouteEvent.StopRequested);
    this.transcriptions.clear();
    if (unload) this.recognizerReady = false;
  }

  // VAD

  /**
   * Starts capturing with the VAD deaf: the machine opens it with `ResumeVad` once the ready tone ended (Swift's
   * `startListening`, which paused processing before starting). A capture alive already stays.
   */
  private startVad(): void {
    if (this.session().isMicMuted) return;
    if (this.routeController.state.value.isActive) return;
    this.vadListening = false;
    this.pushPipeline();
    this.routeController.send(AudioRouteEvent.StartRequested(AudioStartOrigin.User));
  }

  /**
   * Opens the VAD, starting the capture first if `StartVad` found the mic muted: voice turned on muted never started
   * it, and unmuting only resumes (the iPhone has the same gap; the table stays as Swift's).
   */
  private resumeVad(): void {
    if (this.session().isMicMuted) return;
    this.startVad();
    this.vadListening = true;
    this.pushPipeline();
  }

  /**
   * The recognition request now: the language and the words to bias towards, the permission answers in permission
   * mode and the followed session's voice vocabulary otherwise (the recognizer's hotwords).
   */
  private recognitionRequest(): { locale: string; phrases: readonly string[]; boosted: readonly string[] } {
    const current = this.settings();
    if (this.permissionMode) return { locale: current.locale, phrases: current.permissionPhrases, boosted: [] };
    return { locale: current.locale, phrases: current.vocabulary, boosted: current.boostedVocabulary };
  }

  /** Tells the engine what its capture thread reads, when it changed: listening, the tuning and the request. */
  private pushPipeline(): void {
    const current = this.settings();
    const command: EngineCommand = {
      cmd: "pipeline",
      listening: this.vadListening,
      permission: this.permissionMode,
      userSilenceSec: current.userSilenceSec,
      ...this.recognitionRequest(),
      // Nothing to talk over with the speaker muted; and a permission prompt is answered after it, never over it, so
      // that what the echo canceller leaves of Koe («yeah») can never answer it.
      bargeIn: current.bargeIn && !this.session().isMicMuted && !this.session().isSpeakerMuted && !this.permissionMode,
      keepAudio: current.keepAudio,
      speakerFilter: current.speakerFilter,
    };
    const key = JSON.stringify(command);
    if (key === this.lastPipeline) return;
    this.lastPipeline = key;
    this.engine.send(command);
  }

  // Speech

  /**
   * Queues `text`; with the speaker muted nothing sounds and the machine hears a failure (Swift's skip). Voice loop.
   *
   * Public for what the agent half says outside the machine's effects, as Swift's adapter called its `speak`
   * directly: the next part of a question, or a prompt not understood. The active machine hears its start and its end
   * as for any speech.
   */
  speak(text: string): void {
    const session = this.session();
    // Only permission prompts are held for recovery. A capture restart must not discard ordinary replies.
    if (session.isAudioInterrupted && session.isWaitingPermission) {
      this.speechSkipped("audio interrupted");
      return;
    }
    if (session.isSpeakerMuted) {
      this.post(() => this.speechSkipped("speaker muted"));
      return;
    }
    this.tts.speak(text);
  }

  /**
   * Queues the agent's own words, `text`, without their markdown ({@link MarkdownText.plain}): a reply, the last one
   * read again. Our phrases go through {@link speak} as they are (a question's numbered options keep their numbers);
   * the engine then strips the tags' brackets of every text.
   */
  speakReply(text: string): void {
    this.speak(MarkdownText.plain(text));
  }

  /**
   * Our own stop: the machine already moved on, so the dropped messages produce no event (Swift's stop published
   * `isSpeaking = false`; with a pending permission it played a second ready tone).
   */
  private stopTts(): void {
    this.ttsSpeaking = false;
    this.ttsCut = false;
    this.tts.stop();
  }

  /** A speak that produced no sound: a failure, unless another message is sounding (its end will guide). */
  private speechSkipped(reason: string): void {
    if (this.tts.isBusy || this.ttsSpeaking) return;
    this.activeController?.send(VoiceEvent.TtsFailed(`speak skipped: ${reason}`));
  }

  private ttsStarted(message: number): void {
    // A skip (stopTts) between the queue's start and this event: the machine already moved on.
    if (!this.tts.isSpeaking(message)) return;
    this.ttsSpeaking = true;
    this.pulses.noteSound();
    this.activeController?.send(VoiceEvent.TtsStartedSpeaking);
  }

  private ttsFinished(message: number, outcome: TtsOutcome, error: string | null, idle: boolean): void {
    if (outcome === "Stopped") return;
    this.tts.finished(message);
    if (outcome === "Interrupted" || outcome === "Failed") this.ttsCut = true;
    if (!idle) return;
    const cut = this.ttsCut;
    this.ttsCut = false;
    if (this.ttsSpeaking) {
      this.ttsSpeaking = false;
      this.activeController?.send(cut ? VoiceEvent.TtsCut : VoiceEvent.TtsFinishedSpeaking);
    } else {
      this.speechSkipped(outcome === "Failed" ? (error ?? outcome) : outcome);
    }
  }

  // Tones

  /**
   * The tone of a voice mode the agent turns off; `onEnd` runs on the voice loop when it ended, or at once when it
   * must not sound (tones off, the speaker muted). Voice loop.
   */
  playListeningClosedTone(onEnd: () => void): void {
    this.playTone(Tone.ListeningClosed, onEnd);
  }

  /** Plays `tone`; `onEnd` runs on the voice loop when it really ended, or at once if it must not sound. */
  private playTone(tone: Tone, onEnd?: () => void): void {
    const token = ++this.toneTokens;
    if (onEnd) this.toneEnds.set(token, onEnd);
    const settings = this.settings().tones;
    const speakerMuted = this.session().isSpeakerMuted;
    this.engine.send({ cmd: "tone", token, tone, settings, speakerMuted });
    if (toneSounds(tone, settings, speakerMuted)) this.pulses.noteSound();
  }

  private toneEnded(token: number): void {
    const onEnd = this.toneEnds.get(token);
    this.toneEnds.delete(token);
    onEnd?.();
  }

  /**
   * The ready tone ended. If speech started meanwhile (a reply that arrived during the tone), this end is stale: it
   * would open the VAD with the reply sounding (leak 1). Dropped; the reply's own end plays another ready tone. The
   * gate keeps the VAD deaf until the tone drained.
   */
  private readyToneEnded(controller: VoiceController): void {
    if (this.tts.isBusy || this.ttsSpeaking) return;
    controller.send(VoiceEvent.ReadyToneCompleted);
  }

  // Held replies (Swift's `scheduleHeldResponsesFlush`)

  /** Every transition restarts the wait; leaving listeningReady or reading them cancels it. */
  private scheduleHeldResponsesFlush(controller: VoiceController): void {
    this.timers.cancel(HELD_FLUSH_KEY);
    if (controller.state.value !== VoiceState.ListeningReady || (!controller.context.value.hasUnsentNotice && controller.context.value.heldResponses.length === 0)) return;
    this.timers.schedule(HELD_FLUSH_KEY, HELD_FLUSH_QUIET_MS, () => {
      if (controller === this.activeController) controller.send(VoiceEvent.HeldResponsesFlushDue);
    });
  }

  // ============================================================
  // AudioRouteEffectHandler
  // ============================================================

  private executeRoute(effect: AudioRouteEffect): void {
    switch (effect.kind) {
      case "StartCapture":
        return this.capture.start(effect.allowBluetooth);
      case "TeardownEngine":
        return this.capture.teardown();
      case "DeactivateSession":
        return this.routes.deactivateSession();
      case "ReleaseCaptureResources":
        this.capture.stopWatchdog();
        return this.transcriptions.clear();
      case "SetPreferredInput":
        return this.routes.setPreferredInput(effect.selection);
      // Posted: the voice machine's effects may send to the route machine, which is mid-transition.
      case "NotifyInterrupted":
        return this.postToVoice(VoiceEvent.AudioInterrupted);
      case "NotifyRecovered":
        return this.postToVoice(VoiceEvent.AudioRecovered);
      case "NotifyRecoveryFailed":
        return this.postToVoice(VoiceEvent.AudioRecoveryFailed(this.describe(VoiceAudioFailure.Route(effect.message))));
      case "NotifyHeadphonesLost":
        return this.post(() => this.headphonesLost());
      case "PlayReadyTone":
        return this.playTone(Tone.Ready);
      // The controller's own; never handed over.
      case "ArmTimer":
      case "ArmReclaimCooldown":
      case "ClearReclaimCooldown":
      case "SnapshotBluetoothInputs":
        return;
    }
  }

  onTimerFired(controller: AudioRouteController, timer: AudioRouteTimer): void {
    let event: AudioRouteEvent;
    switch (timer.kind) {
      case "Coalesce":
        event = AudioRouteEvent.CoalesceTimerFired;
        break;
      case "Retry":
        event = AudioRouteEvent.RetryTimerFired;
        break;
      // Worked out now, 2.5 s after the loss, when the device list is reliable.
      case "Settle": {
        const inputs = this.routes.bluetoothInputIds();
        const leavers = controller.context.value.bluetoothLeaverIds;
        event = AudioRouteEvent.SettleTimerFired({
          remainingBluetooth: inputs.size > 0,
          hasTakeover: [...inputs].some((id) => !leavers.has(id)),
          stopVoicePreferred: this.settings().stopVoiceOnHeadphonesLost,
        });
        break;
      }
      case "BtHandoffCheck":
        event = AudioRouteEvent.BtHandoffCheckFired(!this.routes.routeHasBluetooth() && this.routes.bluetoothInputIds().size > 0);
        break;
    }
    controller.send(event);
  }

  bluetoothInputIds(_controller: AudioRouteController): ReadonlySet<string> {
    return this.routes.bluetoothInputIds();
  }

  private postToVoice(event: VoiceEvent): void {
    this.post(() => this.activeController?.send(event));
  }

  /**
   * The microphone refused the capture the user started, and the route machine does not retry it. With no device (or
   * any reason but another app holding it) voice stops with the engine's reason. A microphone another app holds keeps
   * the iPhone's rule (voice waits, marked interrupted, until the other app lets go): the bar only says why.
   */
  private startRefused(code: string, micHeld: boolean): void {
    const text = this.describe(VoiceAudioFailure.CaptureRefused(code));
    if (micHeld) {
      this.post(() => {
        const controller = this.activeController;
        if (controller !== null) this.agent.showError(controller, text);
      });
      return;
    }
    this.postToVoice(VoiceEvent.AudioRecoveryFailed(text));
  }

  /** The headphones went with no handover and the setting asks to stop: voice off, as on the iPhone. */
  private headphonesLost(): void {
    this.listener.onHeadphonesLost?.();
    const controller = this.activeController;
    if (controller === null) return;
    if (controller.isEnabled && controller.state.value !== VoiceState.Inactive) controller.send(VoiceEvent.UserDeactivatedVoice);
  }

  // ============================================================
  // The engine's events, on the voice loop
  // ============================================================

  private onEngineEvent(event: EngineEvent): void {
    switch (event.event) {
      case "loaded":
        return this.servicesLoaded(event);
      case "captureStarted":
      case "captureFailed":
      case "captureEnded":
      case "captureAbandoned":
      case "teardownCompleted":
      case "level":
        return this.capture.onRunEvent(event);
      case "speechStarted":
        if (!this.capture.isCurrent(event.run)) return;
        this.transcriptions.speechStarted(event.id);
        this.activeController?.send(VoiceEvent.SpeechStarted);
        return;
      case "bargedIn":
        if (!this.capture.isCurrent(event.run)) return;
        this.transcriptions.speechStarted(event.id);
        this.bargeInUnderWay = true;
        this.activeController?.send(VoiceEvent.UserBargedIn);
        return;
      case "utterance": {
        if (!this.capture.isCurrent(event.run)) return;
        this.bargeInUnderWay = false;
        const clip = new PcmClip(samplesFromBase64(event.samples));
        this.transcriptions.utteranceEnded(event.id, event.streamed, () => this.activeController?.send(VoiceEvent.SpeechEnded(clip)));
        return;
      }
      case "discarded":
        if (!this.capture.isCurrent(event.run)) return;
        this.bargeInUnderWay = false;
        this.activeController?.send(VoiceEvent.SpeechDiscarded);
        return;
      case "speakerEnrolled":
      case "speakerProfile":
        // The voice settings', when the user records or deletes their voice.
        return;
      case "partial":
        return this.transcriptions.partial(event.id, event.text);
      case "result":
        return this.transcriptions.result(event.id, recognitionResultOf(event.text, event.error));
      case "gate": {
        const { event: _event, ...transition } = event;
        this.listener.onGate?.(transition);
        return;
      }
      case "ttsStarted":
        return this.ttsStarted(event.message);
      case "ttsFinished":
        return this.ttsFinished(event.message, event.outcome, event.error, event.idle);
      case "toneEnded":
        return this.toneEnded(event.token);
      case "speechPrepared":
        // The voice test's: voice mode loads the voice with its first phrase.
        return;
      case "routes":
        this.routes.onSnapshot?.(event);
        return;
      case "route":
        this.routeController.send(event.route as AudioRouteEvent);
        return;
      case "model":
        // The settings', not the voice's.
        return;
    }
  }

  // ============================================================

  /** Voice is going away for good: stops and frees everything. Voice loop. */
  shutdown(): void {
    this.stopServices(true);
    this.pulses.stop();
    this.capture.stopWatchdog();
    this.timers.cancel(HELD_FLUSH_KEY);
    this.engine.send({ cmd: "shutdown" });
  }

  private post(task: () => void): void {
    this.loop.post(task);
  }
}
