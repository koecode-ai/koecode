import type { PromptTap } from "@koe/sessions";
import { type SessionRef, sameRef } from "@koe/state";
import type { VoiceAudioSettings } from "../adapter/VoiceAudioTypes";
import { VoiceState } from "../fsm/VoiceState";
import { VOICE_BEHAVIOR_DEFAULTS, type VoiceBehavior } from "../settings/VoiceBehavior";
import { StateValue, type ReadonlyState } from "../state/StateValue";
import type { VoiceModeControls } from "./VoiceModeControls";
import type { MissingModel, ModelEntry, VoiceModels } from "./VoiceModels";
import type { VoiceUiState } from "./VoiceUiState";

/** The colour of «Finalizar» and its meter (the iPhone's `buttonColor`). */
export const VoiceTone = {
  /** Gray: the mic muted, or voice off. */
  Off: "off",
  /** Blue: listening, waiting for speech. */
  Ready: "ready",
  /** Green: capturing speech. */
  Hearing: "hearing",
  /** Orange: starting, transcribing, waiting for the agent, speaking, or in error. */
  Busy: "busy",
} as const;
export type VoiceTone = (typeof VoiceTone)[keyof typeof VoiceTone];

/** Voice is on and past its start (the iPhone's `isVoiceReady`): the bar shows its controls instead of the wave button. */
export function showsControls(ui: VoiceUiState): boolean {
  return ui.state.isActive && ui.state !== VoiceState.Initializing;
}

/**
 * What the user is saying, for the provisional message of theirs at the end of the chat (the Mac's
 * `ProvisionalUserBubble`): the words recognized so far, and `transcribing` while the utterance is being finished (its
 * label says «Transcribiendo…»). While no word is recognized nothing shows: the waves of the bar's «Finalizar» already
 * say the user is heard. On the desktop Parakeet gives words only for a long dictation's decoded part.
 */
export interface Spoken {
  readonly text: string;
  readonly transcribing: boolean;
}

/**
 * What the user is saying in `ref`'s session while they have the floor and some of it is recognized; null otherwise,
 * and always null with «Mostrar la transcripción mientras hablo» off (`behavior`): then nothing of it shows until it is
 * sent.
 */
export function spoken(ui: VoiceUiState, ref: SessionRef, behavior: VoiceBehavior): Spoken | null {
  if (!behavior.showLiveTranscript) return null;
  if (!showsControls(ui) || !voiceIn(ui, ref)) return null;
  if (ui.state !== VoiceState.Capturing && ui.state !== VoiceState.Transcribing) return null;
  if (ui.partial === null || ui.partial.trim() === "") return null;
  return { text: ui.partial, transcribing: ui.state === VoiceState.Transcribing };
}

/** The user can speak now (the iPhone's `canSpeak`): the meter moves. */
export function canSpeak(ui: VoiceUiState): boolean {
  return !ui.micMuted && ui.state.canReceiveUserInput;
}

export function voiceTone(ui: VoiceUiState): VoiceTone {
  if (ui.micMuted) return VoiceTone.Off;
  if (ui.state === VoiceState.ListeningReady || ui.state === VoiceState.AwaitingPermission) return VoiceTone.Ready;
  if (ui.state === VoiceState.Capturing) return VoiceTone.Hearing;
  if (ui.state === VoiceState.Inactive) return VoiceTone.Off;
  return VoiceTone.Busy;
}

/** Voice was asked for in `ref` and lacks models: the bar says which, with their size or their download's progress. */
export interface ModelsNeeded {
  readonly ref: SessionRef;
  /** In the order they were found missing, each with its last known state. */
  readonly missing: readonly MissingModel[];
}

export interface VoiceViewModelOptions {
  /** What voice mode publishes (`VoiceCoordinator.ui`). */
  readonly voiceUi: ReadonlyState<VoiceUiState>;
  /** Voice mode, asked for only when an action needs it. */
  readonly controls: () => VoiceModeControls;
  /** The models' catalog: voice does not start while one it needs is missing. None: nothing is checked. */
  readonly models?: VoiceModels | null;
  /** The voice settings, read when voice is asked for (which voice, so which model). */
  readonly settings: () => VoiceAudioSettings;
  /**
   * Opens the system's privacy settings of the microphone, offered beside a failure that is the system denying it
   * (macOS). None where the system has no such setting (Linux): nothing is offered.
   */
  readonly openMicrophonePrivacy?: (() => void) | null;
  /** How voice mode behaves on this computer (Settings › Conversation › «Comportamiento»). None: its defaults. */
  readonly behavior?: ReadonlyState<VoiceBehavior>;
}

/** The fields of the bar's state but the mic's level. */
function sameBar(a: VoiceUiState, b: VoiceUiState): boolean {
  return (
    sameRef(a.session, b.session) &&
    a.state === b.state &&
    a.running === b.running &&
    a.claiming === b.claiming &&
    a.micMuted === b.micMuted &&
    a.speakerMuted === b.speakerMuted &&
    a.partial === b.partial &&
    a.hearingSilence === b.hearingSilence &&
    a.engineDown === b.engineDown &&
    a.error === b.error &&
    a.recognizer === b.recognizer
  );
}

/**
 * The model of voice's parts of the chat bar (the Apple apps' `ChatBar`, apple/Shared/Views/ChatBar.swift, and their
 * `AppState`): what voice mode shows ({@link ui}, {@link level}) and its actions. Voice mode is asked for only when an
 * action needs it.
 *
 * Unlike Android, it asks for no microphone permission: on the desktop the system asks it when voice first captures
 * (macOS, with the app's usage description) or there is none (Linux). Instead, before voice starts, it checks that the
 * models voice needs are downloaded: with one missing, voice does not start and the bar offers its download
 * ({@link needed}); once downloaded, voice starts in the session it was asked for, without restarting.
 *
 * Android's `feature/voice/VoiceViewModel.kt`.
 */
export class VoiceViewModel {
  private readonly uiValue: StateValue<VoiceUiState>;
  private readonly levelValue: StateValue<number>;
  private readonly neededValue = new StateValue<ModelsNeeded | null>(null);
  private readonly behaviorValue: ReadonlyState<VoiceBehavior>;
  private readonly stops: (() => void)[] = [];
  /** Each wave tap, so an older one that finished its check late does nothing. */
  private asked = 0;
  private readonly options: VoiceViewModelOptions;

  constructor(options: VoiceViewModelOptions) {
    this.options = options;
    const { voiceUi, models } = options;
    this.behaviorValue = options.behavior ?? new StateValue(VOICE_BEHAVIOR_DEFAULTS);
    this.uiValue = new StateValue(VoiceViewModel.barOf(voiceUi.value));
    this.levelValue = new StateValue(voiceUi.value.level);
    this.stops.push(
      voiceUi.subscribe((ui) => {
        const bar = VoiceViewModel.barOf(ui);
        if (!sameBar(bar, this.uiValue.value)) this.uiValue.set(bar);
        this.levelValue.set(ui.level);
      }),
    );
    if (models != null) this.stops.push(models.entries.subscribe((entries) => this.modelsChanged(entries)));
  }

  private static barOf(ui: VoiceUiState): VoiceUiState {
    return ui.level === 0 ? ui : { ...ui, level: 0 };
  }

  /**
   * What the bar shows: the voice state without the mic's level. The meter reads {@link level} itself, so the bar is
   * not drawn again ten times a second (`ChatBarVUMeter` in apple/Shared/Views/ChatBar.swift).
   */
  get ui(): ReadonlyState<VoiceUiState> {
    return this.uiValue;
  }

  /** The mic's level, 0–1, for the meter. */
  get level(): ReadonlyState<number> {
    return this.levelValue;
  }

  /** How voice mode behaves on this computer: whether what the user says shows while they speak ({@link spoken}). */
  get behavior(): ReadonlyState<VoiceBehavior> {
    return this.behaviorValue;
  }

  /** The models voice lacks since it was last asked for; null when none (or after {@link dismissNeeded}). */
  get needed(): ReadonlyState<ModelsNeeded | null> {
    return this.neededValue;
  }

  /**
   * The wave button in `ref`'s bar: voice starts there, once its models are there. Resolves when it was asked for or
   * found lacking.
   */
  async wave(ref: SessionRef, launchReady?: () => boolean): Promise<void> {
    const asked = ++this.asked;
    const { models, settings } = this.options;
    const missing = models == null ? [] : await models.missing(settings());
    // Opening the app must never arm a later download to turn on the microphone.
    if (asked !== this.asked || (launchReady && (!launchReady() || missing.length > 0))) return;
    if (missing.length === 0) {
      this.neededValue.set(null);
      this.options.controls().activate(ref);
      return;
    }
    this.neededValue.set({ ref, missing });
  }

  /** Downloads every model voice lacks that is not downloading yet. */
  downloadNeeded(): void {
    const needed = this.neededValue.value;
    const models = this.options.models;
    if (needed === null || models == null) return;
    for (const { model } of needed.missing) {
      if (model.state.kind !== "downloading" && model.state.kind !== "installing" && model.state.kind !== "installed") models.download(model.id);
    }
  }

  /** The note of the missing models was closed: voice stays off, and starts no more when they arrive. */
  dismissNeeded(): void {
    this.asked++;
    this.neededValue.set(null);
  }

  finish(): void {
    this.dismissNeeded();
    this.options.controls().deactivate();
  }

  toggleMic(): void {
    this.options.controls().toggleMicMute();
  }

  toggleSpeaker(): void {
    this.options.controls().toggleSpeakerMute();
  }

  /** Keep a partial utterance separate. Only interrupt playback, and only after the send succeeds. */
  typedPrompt() {
    return {
      language: this.options.settings().locale,
      sent: () => {
        if (this.ui.value.state === VoiceState.Speaking) this.skip();
      },
    };
  }

  skip(): void {
    this.options.controls().skip();
  }

  cancel(): void {
    this.options.controls().cancel();
  }

  dismissError(): void {
    this.options.controls().dismissError();
  }

  /** Whether this system has privacy settings of the microphone to open (macOS). */
  get canOpenMicrophonePrivacy(): boolean {
    return this.options.openMicrophonePrivacy != null;
  }

  /** Opens the system's privacy settings of the microphone, where there are. */
  openMicrophonePrivacy(): void {
    this.options.openMicrophonePrivacy?.();
  }

  /** An answer was tapped on a card (it is already sent): voice, if it runs, no longer waits for it. */
  promptTapped(tap: PromptTap): void {
    if (!this.uiValue.value.running) return;
    if (tap.answer.kind === "question") this.options.controls().questionTapped(tap.ref, tap.requestId, tap.answer.questionIndex, tap.taken);
    else this.options.controls().permissionTapped(tap.ref, tap.requestId, tap.answer.granted, tap.taken);
  }

  /** Stops hearing voice mode and the catalog. */
  close(): void {
    for (const stop of this.stops.splice(0)) stop();
  }

  private modelsChanged(entries: readonly ModelEntry[]): void {
    const needed = this.neededValue.value;
    if (needed === null) return;
    const missing = needed.missing.map((each) => ({ ...each, model: entries.find((entry) => entry.id === each.model.id) ?? each.model }));
    if (missing.every((each) => each.model.state.kind === "installed")) {
      // Everything voice lacked is here: it starts where it was asked for.
      this.asked++;
      this.neededValue.set(null);
      this.options.controls().activate(needed.ref);
      return;
    }
    this.neededValue.set({ ref: needed.ref, missing });
  }
}

/** Whether `ui` is voice's in `ref`: the bar of that session shows its controls, its partial and its spinner. */
export function voiceIn(ui: VoiceUiState, ref: SessionRef): boolean {
  return sameRef(ui.session, ref);
}
