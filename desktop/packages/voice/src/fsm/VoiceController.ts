import { TransitionLog } from "../history/TransitionLog";
import { type ReadonlyState, StateValue } from "../state/StateValue";
import type { MonotonicClock } from "../time/MonotonicClock";
import { VoiceContext, VoiceSessionSnapshot } from "./VoiceContext";
import type { VoiceEffect } from "./VoiceEffect";
import { runEffects, type VoiceEffectHandler } from "./VoiceEffectHandler";
import { VoiceEvent, type VoiceEventKind } from "./VoiceEvent";
import { VoiceState } from "./VoiceState";
import { VoiceTransitions } from "./VoiceTransitions";

/**
 * The events whose transition to {@link VoiceState.Inactive} is real, not Swift's "stay".
 */
const REAL_DEACTIVATIONS: ReadonlySet<VoiceEventKind> = new Set<VoiceEventKind>([
  "UserDeactivatedVoice",
  "SessionEnded",
  "SessionSuspended",
]);

/**
 * The voice state machine of one session (Swift's `VoiceConversationController`): it runs each event through
 * {@link VoiceTransitions}, keeps the state and the context, records a bounded history and hands the effects to its
 * {@link handler}.
 *
 * Not safe to call reentrantly from several loops, on purpose, like Swift's `@MainActor`: every call comes from the
 * voice loop.
 *
 * Android's `fsm/VoiceController.kt` (its `StateFlow`s are {@link ReadonlyState}s).
 */
export class VoiceController {
  private readonly stateValue = new StateValue<VoiceState>(VoiceState.Inactive);
  private readonly contextValue = new StateValue<VoiceContext>(VoiceContext.Initial);
  private readonly session: () => VoiceSessionSnapshot;

  /** Runs the effects; null until the adapter sets it (Swift's weak `delegate`). */
  handler: VoiceEffectHandler | null;

  /** Whether this machine takes events: on while voice mode is on for its session. Off, {@link send} ignores all. */
  isEnabled = false;

  /** Transitions (up to 100) and ignored events (up to 50), for diagnosis. */
  readonly history: TransitionLog<VoiceState, VoiceEvent, VoiceEffect>;

  /**
   * @param clock timestamps of the history (never read by the transitions).
   * @param session what the table reads from the active session and the global mutes, read at each event.
   * @param handler runs the effects; null until the adapter sets it.
   */
  constructor(
    clock: MonotonicClock,
    session: () => VoiceSessionSnapshot = () => VoiceSessionSnapshot.None,
    handler: VoiceEffectHandler | null = null,
  ) {
    this.history = new TransitionLog<VoiceState, VoiceEvent, VoiceEffect>(clock);
    this.session = session;
    this.handler = handler;
  }

  /** The current state. */
  get state(): ReadonlyState<VoiceState> {
    return this.stateValue;
  }

  /** The current context. */
  get context(): ReadonlyState<VoiceContext> {
    return this.contextValue;
  }

  /**
   * Runs `event` through the table. Returns true if there was a transition (self-transitions included), false if the
   * event was ignored or the machine is disabled.
   */
  send(event: VoiceEvent): boolean {
    if (!this.isEnabled) return false;

    const oldState = this.stateValue.value;
    const oldContext = this.contextValue.value;
    const result = VoiceTransitions.transition(oldState, event, oldContext, this.session());
    if (result === null) {
      // Not handled in this state: recorded for diagnosis.
      this.history.recordIgnored(oldState, event);
      return false;
    }

    // Swift's "stay" rule: an Inactive from an active state keeps the current state, except for the events whose move
    // to Inactive is real (deactivating, the session ending, and suspending while initializing). The table never asks
    // for "stay" today; the rule is kept so it behaves as Swift's.
    const newState =
      result.newState === VoiceState.Inactive && oldState !== VoiceState.Inactive && !REAL_DEACTIVATIONS.has(event.kind)
        ? oldState
        : result.newState;

    this.stateValue.set(newState);
    // With no change, the transition counter still advances.
    this.contextValue.set(result.contextUpdate ? result.contextUpdate(oldContext) : oldContext.incrementTransition());

    this.history.recordTransition(oldState, newState, event, result.effects);

    this.handler?.onTransition(this, oldState, newState, event);
    // Read again: onTransition may have cleared it, as Kotlin's second `handler?.`.
    const handler = this.handler;
    if (result.effects.length > 0 && handler) runEffects(handler, this, result.effects);
    return true;
  }

  // Shorthands, as Swift's convenience extension.

  /** The caller has already changed the global mute the session snapshot reads. */
  toggleMute(): boolean {
    return this.send(VoiceEvent.UserToggledMute);
  }

  skipTTS(): boolean {
    return this.send(VoiceEvent.UserSkippedTts);
  }

  cancel(): boolean {
    return this.send(VoiceEvent.UserCancelled);
  }
}
