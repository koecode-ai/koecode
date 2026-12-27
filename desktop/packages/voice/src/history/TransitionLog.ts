import type { MonotonicClock } from "../time/MonotonicClock";

/** A transition that happened, self-transitions included. */
export interface LoggedTransition<S, E, X> {
  readonly timestampMs: number;
  readonly fromState: S;
  readonly toState: S;
  readonly event: E;
  readonly effects: readonly X[];
}

/** An event the table ignored in `state`. */
export interface LoggedIgnored<S, E> {
  readonly timestampMs: number;
  readonly state: S;
  readonly event: E;
}

/**
 * The bounded debug history of a state machine controller: its transitions and the events it ignored (Swift's
 * `transitionHistory`/`ignoredEvents` of `VoiceConversationController` and `AudioRouteController`, written once for
 * both). The oldest records are dropped past {@link maxTransitions} and {@link maxIgnored}. Timestamps come from the
 * controller's {@link MonotonicClock}: milliseconds comparable with each other, not a time of day.
 *
 * Like the controllers that own it, it is used from the voice loop only.
 */
export class TransitionLog<S, E, X> {
  /** Swift's `maxHistorySize`. */
  static readonly DEFAULT_MAX_TRANSITIONS = 100;

  /** Swift's `maxIgnoredEventsSize`. */
  static readonly DEFAULT_MAX_IGNORED = 50;

  readonly maxTransitions: number;
  readonly maxIgnored: number;

  private readonly clock: MonotonicClock;
  private readonly transitionRecords: LoggedTransition<S, E, X>[] = [];
  private readonly ignoredRecords: LoggedIgnored<S, E>[] = [];

  constructor(
    clock: MonotonicClock,
    maxTransitions: number = TransitionLog.DEFAULT_MAX_TRANSITIONS,
    maxIgnored: number = TransitionLog.DEFAULT_MAX_IGNORED,
  ) {
    this.clock = clock;
    this.maxTransitions = maxTransitions;
    this.maxIgnored = maxIgnored;
  }

  /** The transitions kept, oldest first (a copy). */
  get transitions(): readonly LoggedTransition<S, E, X>[] {
    return [...this.transitionRecords];
  }

  /** The ignored events kept, oldest first (a copy). */
  get ignored(): readonly LoggedIgnored<S, E>[] {
    return [...this.ignoredRecords];
  }

  recordTransition(fromState: S, toState: S, event: E, effects: readonly X[]): void {
    this.transitionRecords.push({ timestampMs: this.clock.nowMs(), fromState, toState, event, effects: [...effects] });
    while (this.transitionRecords.length > this.maxTransitions) this.transitionRecords.shift();
  }

  recordIgnored(state: S, event: E): void {
    this.ignoredRecords.push({ timestampMs: this.clock.nowMs(), state, event });
    while (this.ignoredRecords.length > this.maxIgnored) this.ignoredRecords.shift();
  }
}
