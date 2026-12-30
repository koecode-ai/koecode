import { type AssistantEntry, type ClientState, type SessionRef, refKey, sameRef } from "@koe/state";
import type { Text } from "@koecode/koewire";
import type { AudioRoutePlatform } from "../adapter/AudioRoutePlatform";
import { VoiceAudioAdapter } from "../adapter/VoiceAudioAdapter";
import { VoiceAudioFailure, type VoiceAudioListener, type VoiceAudioSettings } from "../adapter/VoiceAudioTypes";
import type { VoiceEngineConnection } from "../adapter/VoiceEngineProtocol";
import type { VoiceLoop } from "../adapter/VoiceLoop";
import type { VoiceSessionSnapshot } from "../fsm/VoiceContext";
import { VoiceController } from "../fsm/VoiceController";
import type { VoiceEffect } from "../fsm/VoiceEffect";
import type { VoiceEffectHandler } from "../fsm/VoiceEffectHandler";
import { VoiceEvent } from "../fsm/VoiceEvent";
import { VoiceState } from "../fsm/VoiceState";
import { AudioRouteController } from "../route/AudioRouteController";
import { AudioRouteFailureMessage } from "../route/AudioRouteEffect";
import { type ReadonlyState, StateValue } from "../state/StateValue";
import type { MonotonicClock } from "../time/MonotonicClock";
import type { TimerScheduler } from "../time/TimerScheduler";
import { SessionAgentEffects } from "./SessionAgentEffects";
import type { VoiceAgent } from "./VoiceAgent";
import { VoiceError } from "./VoiceError";
import { HandoffLink, VoiceHandoff } from "./VoiceHandoff";
import { VOICE_BEHAVIOR_DEFAULTS, type VoiceBehavior } from "../settings/VoiceBehavior";
import type { VoiceModeControls } from "./VoiceModeControls";
import { VoiceModeLog } from "./VoiceModeLog";
import type { SpokenPhrases } from "./VoicePhrases";
import { VoiceSessionReader } from "./VoiceSessionReader";
import { VoiceUiState } from "./VoiceUiState";

/** The engine's reason for a capture the system does not allow (the crate's `CaptureErrorKind::code`). */
const MIC_PERMISSION_DENIED = "permission_denied";

/** Swift's margin before the auto-read, so the session settles first. */
export const AUTO_READ_DELAY_MS = 500;
/** The auto-read's key on the shared TimerScheduler. */
export const AUTO_READ_KEY = "voiceMode.autoRead";

export interface VoiceCoordinatorOptions {
  /** The sessions of every engine (`ClientStore.state`). */
  readonly client: ReadonlyState<ClientState>;
  readonly agent: VoiceAgent;
  /** The Rust half of the voice (the `koe-voice` plugin in the app, a fake in the tests). */
  readonly engine: VoiceEngineConnection;
  /** The routes' facts; the engine's unless said. */
  readonly routes?: AudioRoutePlatform;
  /** The voice loop: the machines, the adapter and the timers live on it. */
  readonly loop: VoiceLoop;
  readonly clock: MonotonicClock;
  /** Fire on the voice loop. */
  readonly timers: TimerScheduler;
  /** The voice settings, read at each use (a change applies from the next utterance). */
  readonly settings: () => VoiceAudioSettings;
  readonly phrases: SpokenPhrases;
  /** A text of the engine in the voice's language (`VoicePhrases.engineText`). */
  readonly engineText: (text: Text) => string;
  readonly log?: VoiceModeLog;
  /** The engines the voice handoff talks to; none unless said (voice then starts at once). */
  readonly handoffLink?: HandoffLink;
  /** Settings › Conversation › «Comportamiento», read at each use; the Mac's defaults unless said. */
  readonly behavior?: () => VoiceBehavior;
}

interface Followed {
  readonly ref: SessionRef;
  readonly controller: VoiceController;
  readonly reader: VoiceSessionReader;
}

/**
 * Voice mode in the app (the session half of Swift's `VoiceServicesAdapter`, and what `VoiceServicesContainer` wired):
 * one {@link VoiceController} per session voice has followed, named by its {@link SessionRef} (the same session id on
 * two engines is two sessions), the session it follows now, and the {@link VoiceAudioAdapter} that runs the audio of
 * that one.
 *
 * - **One machine per session**, each fed the events of its session ({@link VoiceSessionReader}) whether it is the
 *   active one or not; only the active one's effects run (`VoiceAudioAdapter.activeController`). The phrase of a
 *   session left halfway still reaches its own session (the adapter forwards its `SendToAgent`).
 * - **The active session** is the chat or terminal on screen ({@link show}: the voice bar under each tells it); with
 *   none on screen (Settings, another tab), the last one stays. Moving to another session with voice on carries voice
 *   over, as Swift's `handleSessionChanged`: the old machine is suspended (its effects still run, so its speech and
 *   VAD stop), and the new one is resumed or, never started, activated. Back in a session, its last reply not heard
 *   yet is read once ({@link AUTO_READ_DELAY_MS}).
 * - **A session that closes** (its agent stopped, the session removed, its engine removed) loses its machine; if
 *   voice follows it, voice ends in every session it was carried to ({@link remove}). An engine that is only down keeps it: voice goes on listening (the bar says the engine is
 *   not connected, `VoiceUiState.engineDown`), a dictated prompt waits in the dispatcher's send queue like a typed
 *   one, and what the engine sends when it comes back is read once (the reader never reads history).
 * - **One device holds voice** ({@link VoiceHandoff}): turning voice on asks the other devices for it first (up to
 *   1.5 s), and another device that turns its own on stops it here.
 * - **Its chat stays live** while voice is on (`VoiceAgent.keepWatched`, the dispatcher's): with no chat on screen,
 *   without `chat.watch` no reply would arrive.
 * - **{@link ui}** publishes what the bar and the status bar show; the actions ({@link VoiceModeControls}) may be called
 *   at any time. A permission or question card tapped with voice on goes through its machine.
 *
 * **One loop.** Everything runs on the voice loop: the machines, the adapter, the timers and every state of the
 * sessions ({@link start} posts them there). The calls to the engines are the dispatcher's promises.
 *
 * Android's `voice/VoiceCoordinator.kt` (its foreground service has no counterpart here: the desktop app keeps the
 * microphone while it runs).
 */
export class VoiceCoordinator implements VoiceModeControls {
  private readonly options: VoiceCoordinatorOptions;
  private readonly log: VoiceModeLog;
  private readonly loop: VoiceLoop;
  private readonly timers: TimerScheduler;
  private readonly uiValue = new StateValue<VoiceUiState>(VoiceUiState.Initial);

  // State of the voice loop.

  private readonly followed = new Map<string, Followed>();
  private activeRef: SessionRef | null = null;
  private latest: ClientState;
  private micMuted = false;
  private speakerMuted = false;
  /**
   * The last reply of each session voice already took, by the engine's item id: the one its machine took while voice
   * followed it ({@link deliver}), the one read on return ({@link autoReadDue}), or the last one there when the user
   * left it. The one mark both readings consult. By `refKey`.
   */
  private readonly heard = new Map<string, string>();
  /** The sessions whose chats stay live for voice (the active one while voice is on), as last asked. */
  private kept: readonly SessionRef[] = [];
  private stops: (() => void)[] = [];
  private closed = false;
  /** Only the window's restored session may request voice, once it is both visible and ready. */
  private launchSession: SessionRef | null = null;
  private launchVoice: (ref: SessionRef) => void = (ref) => this.activate(ref);

  /** The route machine of the capture (one for the app: there is one mic). */
  readonly routeController: AudioRouteController;
  private readonly agentEffects: SessionAgentEffects;
  /** Runs the audio of the active machine and the route machine. */
  readonly adapter: VoiceAudioAdapter;
  private readonly handoff: VoiceHandoff;
  private readonly handler: VoiceEffectHandler;

  constructor(options: VoiceCoordinatorOptions) {
    this.options = options;
    this.log = options.log ?? VoiceModeLog.NONE;
    this.loop = options.loop;
    this.timers = options.timers;
    this.latest = options.client.value;
    this.routeController = new AudioRouteController(options.clock, options.timers);
    this.agentEffects = new SessionAgentEffects({
      agent: options.agent,
      state: () => this.latest,
      refOf: (controller) => this.refOf(controller),
      phrases: options.phrases,
      language: () => options.settings().locale,
      speak: (text) => this.adapter.speak(text),
      report: (error) => this.report(error),
      loop: options.loop,
      log: this.log,
    });
    const listener: VoiceAudioListener = {
      onRecognizerSelected: (selection) => this.updateUi({ recognizer: selection }),
      onPartialTranscription: (text) => this.updateUi({ partial: text }),
      onInputLevel: (level) => this.updateUi({ level }),
      onHearingSilenceChanged: (silent) => this.updateUi({ hearingSilence: silent }),
      // The adapter turns voice off next: the bar says why.
      onHeadphonesLost: () => this.report(VoiceError.message(options.phrases.headphonesLost())),
    };
    this.adapter = new VoiceAudioAdapter({
      routeController: this.routeController,
      engine: options.engine,
      ...(options.routes === undefined ? {} : { routes: options.routes }),
      loop: options.loop,
      clock: options.clock,
      timers: options.timers,
      agent: this.agentEffects,
      settings: options.settings,
      session: () => this.snapshot(this.activeRef),
      describe: (failure) => options.phrases.describe(failure),
      listener,
    });
    this.handler = {
      onTransition: (controller, oldState, newState) => this.onTransition(controller, oldState, newState),
      execute: (controller, effect: VoiceEffect) => this.adapter.execute(controller, effect),
    };
    this.handoff = new VoiceHandoff({
      link: options.handoffLink ?? HandoffLink.NONE,
      timers: options.timers,
      loop: options.loop,
      log: this.log,
      stopVoice: () => this.stopAll(),
      enabled: () => this.behavior.voiceHandoff,
      onWaitingChanged: () => this.publish(),
    });
  }

  private get behavior(): VoiceBehavior {
    return this.options.behavior?.() ?? VOICE_BEHAVIOR_DEFAULTS;
  }

  /** What voice mode shows. */
  get ui(): ReadonlyState<VoiceUiState> {
    return this.uiValue;
  }

  /** Starts following the sessions (every new state is posted to the voice loop) and the other devices' handoff. */
  start(restored: SessionRef | null = null, launchVoice?: (ref: SessionRef) => void): void {
    if (launchVoice) this.launchVoice = launchVoice;
    this.launchSession = this.behavior.autoActivateVoice ? restored : null;
    this.stops.push(this.options.client.subscribe((state) => this.post(() => this.onState(state))));
    this.stops.push(this.handoff.start());
    this.post(() => this.onState(this.options.client.value));
  }

  /**
   * The chat or terminal of `ref` is on screen (the voice bar under it says so): voice follows it from now on. Null
   * (none on screen) keeps the last one.
   */
  show(ref: SessionRef | null): void {
    this.post(() => {
      if (ref === null || !sameRef(ref, this.launchSession)) this.launchSession = null;
      if (ref !== null) this.follow(ref);
      this.tryLaunchVoice();
    });
  }

  private tryLaunchVoice(): void {
    const ref = this.launchSession;
    if (ref === null || !sameRef(ref, this.activeRef)) return;
    const engine = this.latest.engine(ref.engineId);
    if (!engine?.isConnected || !engine.state.sessionsCurrent) return;
    const session = this.latest.session(ref);
    if (session?.status === "starting") return;
    this.launchSession = null;
    const controller = this.active;
    if (session?.status === "running" && this.behavior.autoActivateVoice && controller && !isOn(controller)) {
      this.launchVoice(ref);
    }
  }

  /**
   * The app is closing: voice stops in every session, and the services are let go. Nothing after this is heard. Runs
   * at once, not on the loop: the app may not turn the loop again.
   */
  shutdown(): void {
    if (this.closed) return;
    this.closed = true;
    for (const stop of this.stops) stop();
    this.stops = [];
    this.handoff.cancel();
    this.timers.cancel(AUTO_READ_KEY);
    this.stopAll();
    this.adapter.shutdown();
    this.setKept([]);
  }

  // --- Actions (any time) --------------------------------------------------------------------------

  /** Turns voice on for `ref` (the wave button), following that session, once the other devices let go of it. */
  activate(ref: SessionRef): void {
    this.post(() => {
      this.launchSession = null;
      this.follow(ref);
      const controller = this.active;
      if (controller === null) return;
      this.updateUi({ error: null });
      if (controller.state.value.isActive) return;
      this.claimFor(controller);
    });
  }

  /** Turns voice off («Finalizar»), in every session it was carried to; while it waits for the other devices, it stays off. */
  deactivate(): void {
    this.post(() => {
      this.launchSession = null;
      if (!this.handoff.cancel()) this.stopAll();
    });
  }

  /**
   * The agent of `ref` turned voice mode off (the engine's `voice.end`): the closing tone, then off as
   * {@link deactivate}. False, and nothing changes, when voice is not on in that session (off, or carried to another).
   */
  endByAgent(ref: SessionRef): Promise<boolean> {
    return new Promise((resolve) => {
      this.post(() => {
        const on = this.speaksTo(ref);
        if (on) {
          this.log.log("voice_ended_by_agent", { engine_id: ref.engineId, session_id: ref.sessionId });
          // Still there when the tone ends: the user may have turned it off or left the session meanwhile.
          this.adapter.playListeningClosedTone(() => {
            if (!this.speaksTo(ref)) return;
            this.stopAll();
          });
        }
        resolve(on);
      });
    });
  }

  /** Mutes or unmutes the mic (global, as on the iPhone): the machine reads the new value. */
  toggleMicMute(): void {
    this.post(() => {
      this.micMuted = !this.micMuted;
      this.active?.toggleMute();
      this.publish();
    });
  }

  /** Mutes or unmutes the speaker (global): nothing is read aloud while muted. */
  toggleSpeakerMute(): void {
    this.post(() => {
      this.speakerMuted = !this.speakerMuted;
      this.active?.send(VoiceEvent.UserToggledSpeakerMute(this.speakerMuted));
      this.publish();
    });
  }

  /** Skips the reply being read (only the user cuts a reply). */
  skip(): void {
    this.post(() => this.active?.skipTTS());
  }

  /** Cancels what the agent is doing, or the permission being asked. */
  cancel(): void {
    this.post(() => this.active?.cancel());
  }

  /**
   * The answer to `ref`'s prompt `requestId` was tapped on its card (it already went): with voice on there and its
   * machine still holding that prompt, it stops reading or listening for the answer and moves on, sending nothing.
   * If the engine did not take it (`taken`), the prompt is asked again.
   */
  permissionTapped(ref: SessionRef, requestId: string, granted: boolean, taken: Promise<boolean>): void {
    this.post(() => {
      this.agentEffects.permissionAnsweredByTouch(ref, requestId);
      this.holdingPrompt(ref)?.send(VoiceEvent.PermissionAnswerSent(granted, requestId));
      this.askIfNotTaken(ref, requestId, null, taken);
    });
  }

  /**
   * An option of `ref`'s question card `requestId` was tapped, part `questionIndex` (the answer already went): with voice
   * holding that question, the next part is read or, the last one, the machine moves on, as when spoken.
   * If the engine did not take it (`taken`), that part is asked again.
   */
  questionTapped(ref: SessionRef, requestId: string, questionIndex: number, taken: Promise<boolean>): void {
    this.post(() => {
      const controller = this.active;
      if (controller !== null && sameRef(ref, this.activeRef) && controller.context.value.isWaitingPermission) {
        this.agentEffects.questionAnsweredByTouch(controller, requestId, questionIndex);
        this.askIfNotTaken(ref, requestId, questionIndex, taken);
      }
    });
  }

  /** The error was seen. */
  dismissError(): void {
    this.updateUi({ error: null });
  }

  // --- Voice loop ----------------------------------------------------------------------------------

  private get active(): VoiceController | null {
    return this.activeRef === null ? null : (this.followed.get(refKey(this.activeRef))?.controller ?? null);
  }

  /** `ref`'s machine when it is the active one and holds a permission or question it reads or listens for. */
  private holdingPrompt(ref: SessionRef): VoiceController | null {
    const controller = this.active;
    if (controller === null || !sameRef(ref, this.activeRef) || !controller.context.value.isWaitingPermission) return null;
    const state = controller.state.value;
    return state === VoiceState.AwaitingPermission || state === VoiceState.Speaking ? controller : null;
  }

  /** Once the engine says whether it took an answer tapped: one it did not take is as one that never was given. */
  private askIfNotTaken(ref: SessionRef, requestId: string, part: number | null, taken: Promise<boolean>): void {
    void taken.then((ok) => {
      if (!ok) this.post(() => this.agentEffects.answerNotTaken(ref, this.followed.get(refKey(ref))?.controller ?? null, requestId, part));
    });
  }

  /** Asks the other devices for voice, and turns it on in `controller` once they let go. */
  private claimFor(controller: VoiceController): void {
    this.handoff.claim(() => {
      // Still the session voice was asked for, and still off.
      if (controller === this.active && !controller.state.value.isActive) controller.send(VoiceEvent.UserActivatedVoice);
    });
  }

  /** Voice off in every session it was carried to (the user, or another device that takes it). */
  private stopAll(): void {
    for (const each of [...this.followed.values()]) {
      if (isOn(each.controller)) each.controller.send(VoiceEvent.UserDeactivatedVoice);
    }
  }

  /** Voice follows `ref` from now on (Swift's `handleSessionChanged`): voice on in the session left is carried over. */
  private follow(ref: SessionRef): void {
    if (this.closed || sameRef(ref, this.activeRef)) return;
    // Voice asked for in the session left is not carried: it was not on yet (Swift drops it too).
    this.handoff.cancel();
    // Everything before leaving a session counts as heard: the user was there.
    const left = this.activeRef;
    if (left !== null) {
      const reply = this.lastReply(left);
      if (reply !== null) this.heard.set(refKey(left), reply.id);
    }
    const old = this.active;
    const wasVoiceActive = old !== null ? isOn(old) : [...this.followed.values()].some((each) => isOn(each.controller));
    // Suspended while still the active one, so its effects stop its speech and pause the VAD.
    if (old !== null && isOn(old)) old.send(VoiceEvent.SessionSuspended);

    this.activeRef = ref;
    let next = this.followed.get(refKey(ref));
    if (next === undefined) {
      next = this.newFollowed(ref);
      this.followed.set(refKey(ref), next);
    }
    const controller = next.controller;
    this.agentEffects.followQuestion(controller);
    this.adapter.activeController = controller;
    this.log.log("voice_session_followed", { engine_id: ref.engineId, session_id: ref.sessionId, carried: wasVoiceActive });
    if (wasVoiceActive && !isOn(controller)) controller.send(VoiceEvent.UserActivatedVoice);
    else if (wasVoiceActive) controller.send(VoiceEvent.SessionResumed);
    // Voice went off while this one was suspended: off here too.
    else if (isOn(controller)) controller.send(VoiceEvent.UserDeactivatedVoice);
    this.publish();
    this.autoRead(ref);
  }

  /**
   * Back in a session with voice on, its last reply not heard yet is read once, after {@link AUTO_READ_DELAY_MS}
   * (Swift's `maybeAutoReadLastAssistantMessage`): a suspended machine holds no reply, so this is the only reading of
   * what came meanwhile. Not over the user dictating, nor with the speaker muted; a newer reply that came during the
   * wait is read instead, unless the machine took it ({@link heard}).
   */
  private autoRead(ref: SessionRef): void {
    this.timers.cancel(AUTO_READ_KEY);
    if (!this.behavior.autoReadLastMessage || !this.voiceOn(ref) || this.speakerMuted) return;
    const last = this.lastReply(ref);
    if (last === null || this.isHeard(ref, last.id)) return;
    this.timers.schedule(AUTO_READ_KEY, AUTO_READ_DELAY_MS, () => this.autoReadDue(ref));
  }

  private autoReadDue(ref: SessionRef): void {
    if (!this.behavior.autoReadLastMessage || !sameRef(ref, this.activeRef) || !this.voiceOn(ref) || this.speakerMuted) return;
    switch (this.active?.state.value) {
      case VoiceState.Capturing:
      case VoiceState.Transcribing:
        return;
      // Voice was carried here and its services still load: once they are ready.
      case VoiceState.Initializing:
        this.timers.schedule(AUTO_READ_KEY, AUTO_READ_DELAY_MS, () => this.autoReadDue(ref));
        return;
      default:
        break;
    }
    const reply = this.lastReply(ref);
    // Its machine took it meanwhile: it is read, or held to be read, already.
    if (reply === null || this.isHeard(ref, reply.id)) return;
    this.heard.set(refKey(ref), reply.id);
    this.log.log("voice_auto_read", { engine_id: ref.engineId, session_id: ref.sessionId, item_id: reply.id });
    this.adapter.speakReply(reply.text);
  }

  private isHeard(ref: SessionRef, itemId: string): boolean {
    return this.heard.get(refKey(ref)) === itemId;
  }

  /**
   * One event of `each`'s session to its machine. A reply its machine takes while voice follows the session is read,
   * held or kept for the end of the turn by the machine, so it is marked heard and the auto-read does not read it too.
   */
  private deliver(each: Followed, event: VoiceEvent): void {
    const itemId = event.kind === "AgentResponseReceived" ? event.itemId : null;
    if (itemId !== null && this.isHeard(each.ref, itemId)) return;
    const follows = this.speaksTo(each.ref);
    if (each.controller.send(event) && itemId !== null && follows) this.heard.set(refKey(each.ref), itemId);
  }

  private voiceOn(ref: SessionRef): boolean {
    const controller = this.followed.get(refKey(ref))?.controller;
    return controller !== undefined && isOn(controller);
  }

  /** Voice is on and follows `ref`: what the user says goes to that session. */
  private speaksTo(ref: SessionRef): boolean {
    return sameRef(ref, this.activeRef) && this.voiceOn(ref);
  }

  private lastReply(ref: SessionRef): AssistantEntry | null {
    const entries = this.latest.chat(ref).entries;
    for (let i = entries.length - 1; i >= 0; i--) {
      const entry = entries[i]!;
      if (entry.kind === "assistant" && entry.text.trim() !== "") return entry;
    }
    return null;
  }

  private newFollowed(ref: SessionRef): Followed {
    const controller = new VoiceController(this.options.clock, () => this.snapshot(ref), this.handler);
    controller.isEnabled = true;
    const reader = new VoiceSessionReader(ref, this.options.engineText);
    // What the session already is is no event.
    reader.next(this.latest);
    return { ref, controller, reader };
  }

  /** A new state of the sessions: each machine hears what changed in its own. */
  private onState(state: ClientState): void {
    if (this.closed) return;
    this.latest = state;
    this.agentEffects.forgetGone(state);
    for (const [key, each] of [...this.followed]) {
      const context = each.controller.context.value;
      if (context.isWaitingPermission) {
        const current = this.snapshot(each.ref);
        if (!current.isWaitingPermission || current.pendingPermissionRequestId !== context.pendingPermissionRequestId) {
          each.controller.send(VoiceEvent.PermissionCleared);
        }
      }
      this.agentEffects.followQuestion(each.controller);
      for (const event of each.reader.next(state)) this.deliver(each, event);
      if (isClosed(state, each.ref)) {
        if (sameRef(each.ref, this.launchSession)) this.launchSession = null;
        this.remove(key, each);
      }
    }
    this.tryLaunchVoice();
    const engineDown = this.engineDown();
    if (engineDown !== this.uiValue.value.engineDown) this.updateUi({ engineDown });
  }

  /** The engine of the session voice follows is there but not connected (one removed closes the session instead). */
  private engineDown(): boolean {
    if (this.activeRef === null) return false;
    const engine = this.latest.engine(this.activeRef.engineId);
    return engine !== undefined && !engine.isConnected;
  }

  /**
   * Swift's `removeController`: voice on it ends, and it is forgotten. Closing the session voice follows ends voice in
   * every session it was carried to, since its machine stops the services they would resume on. Closing another one
   * leaves voice on in the session followed.
   */
  private remove(key: string, each: Followed): void {
    const isActive = sameRef(each.ref, this.activeRef);
    if (isOn(each.controller)) {
      const othersOn = [...this.followed].some(([other, f]) => other !== key && isOn(f.controller));
      if (isActive) this.stopAll();
      else if (!othersOn) each.controller.send(VoiceEvent.UserDeactivatedVoice);
    }
    this.followed.delete(key);
    this.heard.delete(key);
    if (isActive) {
      this.activeRef = null;
      this.adapter.activeController = null;
      this.timers.cancel(AUTO_READ_KEY);
    }
    this.log.log("voice_session_closed", { engine_id: each.ref.engineId, session_id: each.ref.sessionId });
    this.publish();
  }

  private refOf(controller: VoiceController): SessionRef | null {
    for (const each of this.followed.values()) if (each.controller === controller) return each.ref;
    return null;
  }

  private snapshot(ref: SessionRef | null): VoiceSessionSnapshot {
    return {
      ...VoiceSessionReader.snapshot(this.latest, ref, this.micMuted, this.speakerMuted),
      isAudioInterrupted: this.routeController.context.value.isInterrupted,
    };
  }

  /** {@link ui} from the active machine; the voice session's chat kept live while voice is on. */
  private publish(): void {
    const state = this.active?.state.value ?? VoiceState.Inactive;
    const dictating = state === VoiceState.Capturing || state === VoiceState.Transcribing;
    const running = this.handoff.isWaiting || [...this.followed.values()].some((each) => isOn(each.controller));
    this.updateUi({
      session: this.activeRef,
      state,
      running,
      claiming: this.handoff.isWaiting,
      micMuted: this.micMuted,
      speakerMuted: this.speakerMuted,
      ...(dictating ? {} : { partial: null }),
      ...(state.isActive ? {} : { level: 0 }),
      hearingSilence: this.uiValue.value.hearingSilence && state.isActive,
      engineDown: this.engineDown(),
    });
    this.setKept(this.activeRef !== null && state !== VoiceState.Inactive ? [this.activeRef] : []);
  }

  /** Asks the dispatcher to keep `refs` watched, when they changed. */
  private setKept(refs: readonly SessionRef[]): void {
    if (refs.length === this.kept.length && refs.every((ref, i) => sameRef(ref, this.kept[i]))) return;
    this.kept = refs;
    this.options.agent.keepWatched(refs).catch(() => this.log.log("voice_keep_watched_failed"));
  }

  private report(error: VoiceError): void {
    this.log.log("voice_error", { error: error.kind });
    this.updateUi({ error: this.withHelp(error) });
  }

  /**
   * A failure that is the system denying the app the microphone (the capture refused with `permission_denied`, or the
   * permission revoked while capturing) offers its privacy settings. The machine carries only the failure's text, so it
   * is known by it: the same `describe` made it.
   */
  private withHelp(error: VoiceError): VoiceError {
    if (error.kind !== "message" || error.help !== undefined) return error;
    const { phrases } = this.options;
    const denied = [
      phrases.describe(VoiceAudioFailure.CaptureRefused(MIC_PERMISSION_DENIED)),
      phrases.describe(VoiceAudioFailure.Route(AudioRouteFailureMessage.MicPermissionRevoked)),
    ];
    return denied.includes(error.text) ? VoiceError.message(error.text, "microphonePrivacy") : error;
  }

  private updateUi(changes: Partial<VoiceUiState>): void {
    this.uiValue.set({ ...this.uiValue.value, ...changes });
  }

  private post(task: () => void): void {
    this.loop.post(task);
  }

  /** Every machine's handler: the adapter runs the effects, and {@link ui} follows the active one. */
  private onTransition(controller: VoiceController, oldState: VoiceState, newState: VoiceState): void {
    this.adapter.onTransition(controller);
    // Voice went on here (not carried from another session): the other devices turn theirs off.
    if (
      oldState === VoiceState.Inactive &&
      newState !== VoiceState.Inactive &&
      ![...this.followed.values()].some((each) => each.controller !== controller && isOn(each.controller))
    ) {
      this.handoff.announceActive();
    }
    // Any machine: voice off in a suspended session also decides whether voice still runs.
    if (oldState !== newState) this.publish();
  }
}

/** Voice is on, in error too: only {@link VoiceState.Inactive} is off for the session it follows. */
function isOn(controller: VoiceController): boolean {
  return controller.state.value !== VoiceState.Inactive;
}

/**
 * The session's agent stopped, or the session or its engine is gone: its chat is closed (as `ChatViewModel.closed`).
 * An engine that is only down is not: its sessions are not current until it is back, and keep their machines.
 */
function isClosed(state: ClientState, ref: SessionRef): boolean {
  const engine = state.engine(ref.engineId);
  if (engine === undefined) return true;
  // Not loaded yet on this connection (or the engine is down): unknown, not closed.
  if (!engine.state.sessionsCurrent) return false;
  const session = engine.state.sessions.get(ref.sessionId);
  return session === undefined || session.status === "stopped";
}
