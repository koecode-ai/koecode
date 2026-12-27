// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.voice.route

/**
 * Who runs what the audio route machine asks for and turns its timers into events (Swift's
 * `AudioRouteControllerDelegate`): the capture service of the app, or a recorder in the tests. Called by
 * [AudioRouteController] on its thread.
 */
interface AudioRouteEffectHandler {
    /**
     * Runs one effect. The ones the controller handles itself ([AudioRouteEffect.ArmTimer] and
     * [AudioRouteEffect.SnapshotBluetoothInputs]) never get here.
     */
    fun execute(controller: AudioRouteController, effect: AudioRouteEffect)

    /**
     * [timer] fired. The handler builds the event with its payload (the settle outcome must read the
     * devices available when it fires) and sends it back with [AudioRouteController.send].
     */
    fun onTimerFired(controller: AudioRouteController, timer: AudioRouteTimer)

    /** The ids of the Bluetooth inputs available now, for [AudioRouteEffect.SnapshotBluetoothInputs]. */
    fun bluetoothInputIds(controller: AudioRouteController): Set<String>
}
