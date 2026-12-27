import type { AgentEffects } from "../../src/adapter/AgentEffects";
import { VoiceAudioAdapter } from "../../src/adapter/VoiceAudioAdapter";
import {
  type GateTransition,
  type RecognizerAvailability,
  type RecognizerSelection,
  type VoiceAudioListener,
  type VoiceAudioSettings,
  voiceAudioSettings,
} from "../../src/adapter/VoiceAudioTypes";
import type { VoiceLoop } from "../../src/adapter/VoiceLoop";
import { VoiceSessionSnapshot } from "../../src/fsm/VoiceContext";
import { VoiceController } from "../../src/fsm/VoiceController";
import { VoiceEvent } from "../../src/fsm/VoiceEvent";
import { VoiceState } from "../../src/fsm/VoiceState";
import { AudioRouteController } from "../../src/route/AudioRouteController";
import type { AudioRouteEvent } from "../../src/route/AudioRouteEvent";
import { AudioRouteState } from "../../src/route/AudioRouteState";
import { FakeClock, FakeTimerScheduler } from "../time/FakeTimers";
import { FakeVoiceEngine, type Frame, phrase, SPEAKER_MARGIN_MS } from "./FakeVoiceEngine";
import { ManualExecutor } from "./ManualExecutor";

export const ES = "es-ES";

/** Records every call of the agent half (`RecordingAgent` of `AdapterRig.kt`). */
export class RecordingAgent implements AgentEffects {
  readonly calls: string[] = [];
  readonly controllers: VoiceController[] = [];

  sendToAgent(controller: VoiceController, text: string): void {
    this.record(controller, `send:${text}`);
  }

  keepDictation(controller: VoiceController, text: string): void {
    this.record(controller, `keep:${text}`);
  }

  sendPermissionResponse(controller: VoiceController, granted: boolean, always: boolean, requestId: string | null): void {
    this.record(controller, `permission:${granted}:${always}:${requestId}`);
  }

  processPermissionTranscription(controller: VoiceController, text: string): void {
    this.record(controller, `processPermission:${text}`);
  }

  cancelAgentOperation(controller: VoiceController): void {
    this.record(controller, "cancel");
  }

  notifyLiveActivity(controller: VoiceController, state: string, message: string | null): void {
    this.record(controller, `live:${state}:${message}`);
  }

  showError(controller: VoiceController, message: string): void {
    this.record(controller, `error:${message}`);
  }

  permissionPrompt(controller: VoiceController, tool: string, allowAlways: boolean): string {
    this.record(controller, `prompt:${tool}:${allowAlways}`);
    return `¿Permites ${tool}?`;
  }

  compactingMessage(controller: VoiceController): string {
    this.record(controller, "compacting");
    return "Compactando la sesión.";
  }

  private record(controller: VoiceController, call: string): void {
    this.calls.push(call);
    this.controllers.push(controller);
  }
}

/** Records what the adapter tells the interface (`RecordingListener` of `AudioFakes.kt`). */
export class RecordingListener implements VoiceAudioListener {
  readonly selections: RecognizerSelection[] = [];
  readonly partials: string[] = [];
  readonly silence: boolean[] = [];
  readonly gates: GateTransition[] = [];
  headphonesLost = 0;

  onRecognizerSelected(selection: RecognizerSelection): void {
    this.selections.push(selection);
  }

  onPartialTranscription(text: string): void {
    this.partials.push(text);
  }

  onHearingSilenceChanged(silent: boolean): void {
    this.silence.push(silent);
  }

  onHeadphonesLost(): void {
    this.headphonesLost++;
  }

  onGate(transition: GateTransition): void {
    this.gates.push(transition);
  }
}

/**
 * {@link VoiceAudioAdapter} with the real controllers over a {@link FakeVoiceEngine} (`AdapterRig` and
 * `FakeVoiceAudio`): a voice loop the test drains by hand ({@link voice}; the test is the voice loop, as the
 * {@link FakeTimerScheduler} fires on it).
 */
export class AdapterRig {
  settings: VoiceAudioSettings;
  session: VoiceSessionSnapshot = VoiceSessionSnapshot.None;

  readonly clock = new FakeClock(1_000);
  readonly timers = new FakeTimerScheduler(this.clock);
  readonly voice = new ManualExecutor();
  readonly engine: FakeVoiceEngine;
  readonly agent = new RecordingAgent();
  readonly listener = new RecordingListener();
  readonly routeController: AudioRouteController;
  readonly controller: VoiceController;
  readonly adapter: VoiceAudioAdapter;

  constructor(
    options: {
      readonly settings?: VoiceAudioSettings;
      readonly recognizerAvailability?: RecognizerAvailability;
      readonly loop?: VoiceLoop;
    } = {},
  ) {
    this.settings = options.settings ?? voiceAudioSettings(ES, { permissionPhrases: ["sí", "no", "siempre"] });
    this.engine = new FakeVoiceEngine(this.clock, options.recognizerAvailability ?? { kind: "Ready" });
    this.routeController = new AudioRouteController(this.clock, this.timers);
    this.controller = new VoiceController(this.clock, () => this.session);
    this.controller.isEnabled = true;
    this.adapter = new VoiceAudioAdapter({
      routeController: this.routeController,
      engine: this.engine,
      routes: this.engine.routes,
      loop: options.loop ?? this.voice,
      clock: this.clock,
      timers: this.timers,
      agent: this.agent,
      settings: () => this.settings,
      session: () => this.session,
      listener: this.listener,
    });
    this.adapter.attach(this.controller);
    this.adapter.activeController = this.controller;
  }

  get state(): VoiceState {
    return this.controller.state.value;
  }

  get routeState(): AudioRouteState {
    return this.routeController.state.value;
  }

  get routes() {
    return this.engine.routes;
  }

  get recognizer() {
    return this.engine.recognizer;
  }

  get ttsOutput() {
    return this.engine.ttsOutput;
  }

  get toneOutput() {
    return this.engine.toneOutput;
  }

  /** Runs what was posted to the voice loop, until nothing is left. */
  drain(): void {
    this.voice.drain();
  }

  /** Drains, then checks `condition` (the engine answers at once, so there is nothing to wait for). */
  until(what: string, condition: () => boolean): void {
    this.drain();
    if (!condition()) throw new Error(`timed out waiting for ${what} (voice=${this.state.name}, route=${String(this.routeState.kind)})`);
  }

  /** Every event the voice machine got, handled or ignored. */
  voiceEvents(): VoiceEvent[] {
    return [...this.controller.history.transitions.map((t) => t.event), ...this.controller.history.ignored.map((i) => i.event)];
  }

  /** Every event the route machine got, handled or ignored. */
  routeEvents(): AudioRouteEvent[] {
    return [
      ...this.routeController.history.transitions.map((t) => t.event),
      ...this.routeController.history.ignored.map((i) => i.event),
    ];
  }

  /** Lets the gate's drain after the last playback pass, so the VAD hears. */
  passGate(): void {
    this.timers.advanceBy(SPEAKER_MARGIN_MS + 50);
  }

  /** One spoken phrase: `speechFrames` of speech, then enough quiet for the grace period to end. */
  speak(speechFrames: number = 20, silenceFrames: number = 60): void {
    this.engine.feed(phrase(speechFrames, silenceFrames));
  }

  feed(frames: readonly Frame[]): void {
    this.engine.feed(frames);
  }

  /** Voice on, services loaded, ready tone played: listening with the capture running. */
  goToListening(): void {
    this.controller.send(VoiceEvent.UserActivatedVoice);
    this.drain();
    if (this.state !== VoiceState.Initializing) throw new Error(`not initializing: ${this.state.name}`);
    this.toneOutput.end(this.toneOutput.plays.length - 1);
    this.drain();
    this.until("capture", () => this.routeState === AudioRouteState.Capturing);
    if (this.state !== VoiceState.ListeningReady) throw new Error(`not listening: ${this.state.name}`);
  }
}
