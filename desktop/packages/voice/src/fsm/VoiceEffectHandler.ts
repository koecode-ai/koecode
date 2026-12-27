import type { VoiceController } from "./VoiceController";
import type { VoiceEffect } from "./VoiceEffect";
import type { VoiceEvent } from "./VoiceEvent";
import type { VoiceState } from "./VoiceState";

/**
 * Who runs what the voice machine asks for (Swift's `VoiceConversationDelegate`): the adapter of the app, or a recorder
 * in the tests. Called by `VoiceController` on its loop, after each transition: first {@link onTransition}, then
 * {@link executeEffects} when there are effects.
 *
 * Kotlin's default `executeEffects` (one by one with {@link execute}, as in Swift) is {@link runEffects}: a handler
 * that leaves {@link executeEffects} out gets it.
 *
 * Swift's `didEncounterError` is not ported: the controller never calls it.
 *
 * Android's `fsm/VoiceEffectHandler.kt`.
 */
export interface VoiceEffectHandler {
  /** The machine moved from `oldState` to `newState` (maybe the same one) on `event`. */
  onTransition(controller: VoiceController, oldState: VoiceState, newState: VoiceState, event: VoiceEvent): void;

  /** Runs one effect. */
  execute(controller: VoiceController, effect: VoiceEffect): void;

  /** Runs the effects of a transition, in order. Left out, {@link runEffects} runs them one by one with {@link execute}. */
  executeEffects?(controller: VoiceController, effects: readonly VoiceEffect[]): void;
}

/** Runs `effects` through `handler`: its own `executeEffects` if it has one, else one by one with `execute`. */
export function runEffects(handler: VoiceEffectHandler, controller: VoiceController, effects: readonly VoiceEffect[]): void {
  if (handler.executeEffects) {
    handler.executeEffects(controller, effects);
    return;
  }
  for (const effect of effects) handler.execute(controller, effect);
}
