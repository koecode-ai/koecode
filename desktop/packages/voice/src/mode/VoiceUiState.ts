import type { SessionRef } from "@koe/state";
import type { RecognizerSelection } from "../adapter/VoiceAudioTypes";
import { VoiceState } from "../fsm/VoiceState";
import type { VoiceError } from "./VoiceError";

/**
 * What voice mode shows (the voice bar, the status bar's indicator, the settings): the state of the machine of the
 * session voice follows, and what the audio services say. Published by `VoiceCoordinator.ui`.
 *
 * Android's `voice/VoiceUiState.kt`.
 */
export interface VoiceUiState {
  /** The session voice follows: the chat or terminal on screen, or the last one when none is. */
  readonly session: SessionRef | null;
  /** Its voice machine's state; {@link VoiceState.Inactive} when voice is off. */
  readonly state: VoiceState;
  /**
   * Voice is on in some session, or asked for ({@link claiming}). Unlike {@link VoiceUiState.isActive}, also in
   * {@link VoiceState.Error} and while voice is carried to the session shown.
   */
  readonly running: boolean;
  /** Voice was asked for and waits (up to 1.5 s) for the other devices to let go of it (`VoiceHandoff`). */
  readonly claiming: boolean;
  /** The mic is muted (global, as on the iPhone: it does not change with the session). */
  readonly micMuted: boolean;
  /** The speaker is muted (global): nothing is read aloud. */
  readonly speakerMuted: boolean;
  /** What the recognizer heard so far of the phrase being dictated; null when none is. */
  readonly partial: string | null;
  /** The mic's level, 0–1, for the meter; 0 while nothing is captured. */
  readonly level: number;
  /** The mic delivers only silence (muted at the source): the bar warns. */
  readonly hearingSilence: boolean;
  /**
   * The engine of the session voice follows is not connected (down, not removed): voice goes on listening, what is
   * dictated waits in the send queue, and the bar says so.
   */
  readonly engineDown: boolean;
  /** The last thing that went wrong, until it is dismissed or voice starts again. */
  readonly error: VoiceError | null;
  /** The recognizer picked when voice started, or what it lacks; null before voice started once. */
  readonly recognizer: RecognizerSelection | null;
}

export const VoiceUiState = {
  /** Nothing yet: voice off, no session followed. */
  Initial: Object.freeze<VoiceUiState>({
    session: null,
    state: VoiceState.Inactive,
    running: false,
    claiming: false,
    micMuted: false,
    speakerMuted: false,
    partial: null,
    level: 0,
    hearingSilence: false,
    engineDown: false,
    error: null,
    recognizer: null,
  }),

  /** Voice is on for the session it follows (neither off nor in error). */
  isActive(ui: VoiceUiState): boolean {
    return ui.state.isActive;
  },

  /** Waiting for the other devices or loading the services (the bar's spinner on the wave button). */
  isInitializing(ui: VoiceUiState): boolean {
    return ui.claiming || ui.state === VoiceState.Initializing;
  },
};
