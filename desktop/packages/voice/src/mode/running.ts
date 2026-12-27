import type { ReadonlyState } from "@koe/koewire-client";
import { StateValue } from "@koe/koewire-client";
import type { VoiceSettingsStore } from "../settings/VoicePreferences";
import type { VoiceSettingsViewModel } from "../settings/VoiceSettingsViewModel";
import type { VoiceTestViewModel } from "../trial/VoiceTestViewModel";
import type { VoiceCoordinator } from "./VoiceCoordinator";
import type { VoiceViewModel } from "./VoiceViewModel";

/** What the running app's voice is: its voice mode and the bar's model, set by `startVoiceMode` while the app runs. */
export interface RunningVoice {
  readonly coordinator: VoiceCoordinator;
  readonly bar: VoiceViewModel;
  /** The voice settings of this computer. */
  readonly settings: VoiceSettingsStore;
  readonly saveFailed: ReadonlyState<boolean>;
  /** A model of Settings › Conversation, for as long as the section is on screen (it closes it). */
  readonly settingsModel: () => VoiceSettingsViewModel;
  /** A voice test, for as long as it is on screen (it closes it): voice mode stops when it starts. */
  readonly testModel: () => VoiceTestViewModel;
  /** Opens the system's privacy settings of the microphone (macOS); null where there are none (Linux). */
  readonly openMicrophonePrivacy: (() => void) | null;
}

export const runningVoice = new StateValue<RunningVoice | null>(null);

/** Whether the voice test's dialog is open over Settings › Conversation («Probar la voz»). */
export const voiceTestOpen = new StateValue<boolean>(false);

function derived<T>(read: (running: RunningVoice | null) => T): ReadonlyState<T> {
  const value = new StateValue<T>(read(runningVoice.value));
  runningVoice.subscribe((running) => value.set(read(running)));
  return value;
}

/**
 * Voice mode of the running app: what the voice bar, the status bar's indicator and the settings work on. Null before
 * the app started it, after it closed, and outside the app.
 */
export const voiceMode: ReadonlyState<VoiceCoordinator | null> = derived((running) => running?.coordinator ?? null);

/** The voice bar's model in the running app (and the status bar's indicator's); null when {@link voiceMode} is. */
export const voiceBar: ReadonlyState<VoiceViewModel | null> = derived((running) => running?.bar ?? null);
