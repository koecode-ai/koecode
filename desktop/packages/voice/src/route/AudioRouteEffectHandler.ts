import type { AudioRouteController } from "./AudioRouteController";
import type { AudioRouteEffect, AudioRouteTimer } from "./AudioRouteEffect";

/**
 * Who runs what the audio route machine asks for and turns its timers into events (Swift's
 * `AudioRouteControllerDelegate`): the capture of the app (the adapter over koe-voice), or a recorder in the tests.
 * Called by `AudioRouteController` on the voice loop.
 *
 * Android's `route/AudioRouteEffectHandler.kt`.
 */
export interface AudioRouteEffectHandler {
  /**
   * Runs one effect. The ones the controller handles itself (`ArmTimer`, the cooldown and `SnapshotBluetoothInputs`)
   * never get here.
   */
  execute(controller: AudioRouteController, effect: AudioRouteEffect): void;

  /**
   * `timer` fired. The handler builds the event with its payload (the settle outcome must read the devices available
   * when it fires) and sends it back with `AudioRouteController.send`.
   */
  onTimerFired(controller: AudioRouteController, timer: AudioRouteTimer): void;

  /** The ids of the Bluetooth inputs available now, for `SnapshotBluetoothInputs`. */
  bluetoothInputIds(controller: AudioRouteController): ReadonlySet<string>;
}
