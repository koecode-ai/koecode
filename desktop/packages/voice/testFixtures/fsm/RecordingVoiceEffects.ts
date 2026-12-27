import type { VoiceController } from "../../src/fsm/VoiceController";
import type { VoiceEffect } from "../../src/fsm/VoiceEffect";
import type { VoiceEffectHandler } from "../../src/fsm/VoiceEffectHandler";
import type { VoiceEvent } from "../../src/fsm/VoiceEvent";
import type { VoiceState } from "../../src/fsm/VoiceState";

/** One call of {@link RecordingVoiceEffects.onTransition} (Kotlin's nested data class `Transition`). */
export interface RecordedVoiceTransition {
  readonly from: VoiceState;
  readonly to: VoiceState;
  readonly event: VoiceEvent;
}

/**
 * A {@link VoiceEffectHandler} that runs nothing and records everything, in order (Swift's
 * `MockVoiceConversationDelegate` of `VoiceFSMTests.swift`).
 *
 * Android's `testFixtures/…/fsm/RecordingVoiceEffects.kt`.
 */
export class RecordingVoiceEffects implements VoiceEffectHandler {
  /** The transitions reported, oldest first. */
  readonly transitions: RecordedVoiceTransition[] = [];

  /** The effects asked for, in the order they were run. */
  readonly executedEffects: VoiceEffect[] = [];

  /** The texts of the `SpeakResponse`s asked for, in order (Swift's `spokenTexts()`). */
  get spokenTexts(): string[] {
    return this.executedEffects.flatMap((effect) => (effect.kind === "SpeakResponse" ? [effect.text] : []));
  }

  onTransition(_controller: VoiceController, oldState: VoiceState, newState: VoiceState, event: VoiceEvent): void {
    this.transitions.push({ from: oldState, to: newState, event });
  }

  execute(_controller: VoiceController, effect: VoiceEffect): void {
    this.executedEffects.push(effect);
  }
}
