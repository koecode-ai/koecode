// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.voice.route

import ai.koecode.voice.route.AudioRouteEffect.DeactivateSession
import ai.koecode.voice.route.AudioRouteEffect.NotifyHeadphonesLost
import ai.koecode.voice.route.AudioRouteEffect.NotifyInterrupted
import ai.koecode.voice.route.AudioRouteEffect.NotifyRecovered
import ai.koecode.voice.route.AudioRouteEffect.NotifyRecoveryFailed
import ai.koecode.voice.route.AudioRouteEffect.PlayReadyTone
import ai.koecode.voice.route.AudioRouteEffect.ReleaseCaptureResources
import ai.koecode.voice.route.AudioRouteEffect.SetPreferredInput
import ai.koecode.voice.route.AudioRouteEffect.StartCapture
import ai.koecode.voice.route.AudioRouteEffect.TeardownEngine
import ai.koecode.voice.route.AudioRouteEvent.AppBecameActive
import ai.koecode.voice.route.AudioRouteEvent.BtHandoffCheckFired
import ai.koecode.voice.route.AudioRouteEvent.CoalesceTimerFired
import ai.koecode.voice.route.AudioRouteEvent.InputDeviceDied
import ai.koecode.voice.route.AudioRouteEvent.InterruptionBegan
import ai.koecode.voice.route.AudioRouteEvent.InterruptionEnded
import ai.koecode.voice.route.AudioRouteEvent.MediaServicesReset
import ai.koecode.voice.route.AudioRouteEvent.MicPermissionRevoked
import ai.koecode.voice.route.AudioRouteEvent.RetryTimerFired
import ai.koecode.voice.route.AudioRouteEvent.RouteDeviceLost
import ai.koecode.voice.route.AudioRouteEvent.RouteNewDeviceAvailable
import ai.koecode.voice.route.AudioRouteEvent.SettleTimerFired
import ai.koecode.voice.route.AudioRouteEvent.StartFailed
import ai.koecode.voice.route.AudioRouteEvent.StartRequested
import ai.koecode.voice.route.AudioRouteEvent.StartSucceeded
import ai.koecode.voice.route.AudioRouteEvent.StopRequested
import ai.koecode.voice.route.AudioRouteEvent.TeardownCompleted
import ai.koecode.voice.route.AudioRouteEvent.WatchdogTapStale
import ai.koecode.voice.route.AudioRouteState.Capturing
import ai.koecode.voice.route.AudioRouteState.Failed
import ai.koecode.voice.route.AudioRouteState.Idle
import ai.koecode.voice.route.AudioRouteState.Restarting
import ai.koecode.voice.route.AudioRouteState.SettlingRouteLoss
import ai.koecode.voice.route.AudioRouteState.Starting
import ai.koecode.voice.route.AudioRouteState.Suspended
import ai.koecode.voice.time.FakeTimerScheduler
import ai.koecode.voice.time.TimerScheduler
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertFalse
import kotlin.test.assertTrue

/**
 * The translation of the iPhone's `apple/macOSTests/AudioRouteFSMTests.swift`: its tests, in the same
 * order, with the same events and the same checks on state, context, timers and effects. Each one names its
 * Swift test in a `// Swift:` comment.
 * If a test cannot pass without changing the table, the table is wrong, not the
 * scenario (an Android departure is said in the test).
 *
 * Each scenario says which Android callback produces its events. Scenario 13 (macOS sleep/wake) is not applicable on Android and has no test; scenario 14
 * (chained HAL notifications) is adapted to the recorder events Android does have.
 *
 * Android has no reclaim cooldown (Swift's defence against Apple's automatic switching of headphones), so
 * scenarios 3 and 11, which test it, are replaced by the test of a theft without it at the end; and no
 * `engineConfigChanged` nor `sampleRateChanged` (no producer): where Swift's tests sent them to show a row
 * is frozen or coalesced, these send another event of the same row.
 *
 * The timers do not run on their own: like Swift's tests, these send the timer events by hand, and the
 * scheduler is a [FakeTimerScheduler] that only fires when told to.
 */
class AudioRouteFsmTest {
    private val timers = FakeTimerScheduler()
    private val mock = RecordingAudioRouteEffects()
    private var controller = AudioRouteController(timers, mock)

    private val state get() = controller.state.value
    private val context get() = controller.context.value

    private fun send(event: AudioRouteEvent) = controller.send(event)

    // Helpers

    /** From idle to capturing with a start by the user. */
    private fun startToCapturing(routeHasBluetooth: Boolean = true) {
        send(StartRequested(AudioStartOrigin.User))
        assertEquals(Starting, state)
        send(StartSucceeded(routeHasBluetooth))
        assertEquals(Capturing, state)
        mock.reset()
    }

    /** A whole restart cycle: teardown, retry, start OK. */
    private fun completeRestart(routeHasBluetooth: Boolean = true) {
        assertEquals(Restarting, state)
        send(TeardownCompleted)
        send(RetryTimerFired)
        send(StartSucceeded(routeHasBluetooth))
        assertEquals(Capturing, state)
    }

    private fun settleOutcome(remainingBluetooth: Boolean, hasTakeover: Boolean, stopVoicePreferred: Boolean) =
        SettleTimerFired(BluetoothSettleOutcome(remainingBluetooth, hasTakeover, stopVoicePreferred))

    private val interruption = Suspended(AudioSuspensionCause.Interruption)
    private val call = InterruptionBegan(AudioInterruptionCause.Call)
    private val airPodsLost = RouteDeviceLost(bluetoothLeaverIds = setOf("airpods"), snapshotIds = emptySet())

    // Scenario 1: getting in the car (the cascade coalesced into ONE restart).
    // Android: AudioDeviceCallback.onAudioDevicesAdded with the car's Bluetooth input.

    // Swift: testCarEntryCoalescesCascadeIntoOneRestart
    @Test
    fun `car entry coalesces cascade into one restart`() {
        startToCapturing()

        // The car shows up: "the last one wins", the newcomer is preferred.
        send(RouteNewDeviceAvailable(justArrivedId = "car-hfp", snapshotIds = setOf("airpods", "car-hfp")))
        assertEquals(Capturing, state)
        assertTrue(SetPreferredInput(AudioInputSelection.Port("car-hfp")) in mock.executedEffects)
        assertTrue(NotifyInterrupted in mock.executedEffects)
        assertEquals(setOf("coalesce"), controller.activeTimerKinds)

        // The cascade goes on (the recorder dies, the link settles): it re-arms, it does not restart.
        send(InputDeviceDied)
        send(RouteNewDeviceAvailable(justArrivedId = null, snapshotIds = setOf("airpods", "car-hfp")))
        assertEquals(Capturing, state)
        assertEquals(setOf("coalesce"), controller.activeTimerKinds)
        assertEquals(0, mock.count(TeardownEngine), "No restart until the cascade settles")

        // It settles: ONE restart (before, 2-3 link cycles and the car announced "connected" several times).
        send(CoalesceTimerFired)
        assertEquals(Restarting, state)
        assertEquals(1, mock.count(TeardownEngine))

        completeRestart()
        assertEquals(1, mock.count(TeardownEngine))
        assertEquals(1, mock.count(StartCapture))
        assertTrue(NotifyRecovered in mock.executedEffects)
    }

    // Scenario 2: putting the AirPods away inside the car.
    // Android: OnCommunicationDeviceChangedListener losing the communication device.

    // Swift: testStoringAirPodsInCarKeepsVoiceOnCar
    @Test
    fun `storing AirPods in car keeps voice on car`() {
        startToCapturing()

        send(InterruptionBegan(AudioInterruptionCause.RouteDisconnected))
        assertEquals(SettlingRouteLoss, state)
        assertTrue(SetPreferredInput(AudioInputSelection.None) in mock.executedEffects)
        assertEquals(setOf("settle"), controller.activeTimerKinds)

        // Restarts frozen while it settles.
        assertFalse(send(WatchdogTapStale))

        // Once settled the car remains (a handover): a normal restart.
        send(settleOutcome(remainingBluetooth = true, hasTakeover = true, stopVoicePreferred = false))
        assertEquals(Restarting, state)

        send(TeardownCompleted)
        send(RetryTimerFired)
        // The start picks the car.
        assertTrue(StartCapture in mock.executedEffects)
    }

    // Scenario 4: taking the AirPods off.
    // Android: onAudioDevicesRemoved (and ACTION_AUDIO_BECOMING_NOISY for the output).

    // Swift: testTakingAirPodsOffAutoContinuesOnSpeaker
    @Test
    fun `taking AirPods off auto continues on speaker`() {
        startToCapturing()
        send(airPodsLost)

        // The leaver is still available (still paired to this device): a normal restart, carrying on
        // through the speaker (a product decision).
        send(settleOutcome(remainingBluetooth = true, hasTakeover = false, stopVoicePreferred = false))
        assertEquals(Restarting, state)
        assertFalse(NotifyHeadphonesLost in mock.executedEffects)
    }

    // Swift: testTakingAirPodsOffStopsVoiceWithSettingEnabled
    @Test
    fun `taking AirPods off stops voice with setting enabled`() {
        startToCapturing()
        send(airPodsLost)

        send(settleOutcome(remainingBluetooth = true, hasTakeover = false, stopVoicePreferred = true))
        assertEquals(Idle, state)
        assertTrue(NotifyHeadphonesLost in mock.executedEffects)
        assertTrue(TeardownEngine in mock.executedEffects)
    }

    // Scenario 5: a phone call or the assistant.
    // Android: OnModeChangedListener (MODE_IN_CALL / MODE_IN_COMMUNICATION of another app) and the loss or
    // return of audio focus; ProcessLifecycleOwner ON_START for AppBecameActive.

    // Swift: testPhoneCallSuspendsAndResumes
    @Test
    fun `phone call suspends and resumes`() {
        startToCapturing()

        send(call)
        assertEquals(interruption, state)
        assertTrue(NotifyInterrupted in mock.executedEffects)

        // Frozen: recorder and watchdog events are dropped; the route loss only rebases the snapshot
        // (stay), with no restart.
        send(airPodsLost)
        assertEquals(interruption, state)
        assertEquals(0, mock.count(TeardownEngine))
        assertFalse(send(InputDeviceDied))
        assertFalse(send(WatchdogTapStale))

        send(InterruptionEnded(shouldResume = true, appActive = true))
        assertEquals(Restarting, state)
    }

    // Swift: testInterruptionEndedInBackgroundDefersToForeground
    @Test
    fun `interruption ended in background defers to foreground`() {
        startToCapturing()
        send(call)

        send(InterruptionEnded(shouldResume = true, appActive = false))
        assertEquals(interruption, state)
        assertTrue(context.resumeOnForeground)

        send(AppBecameActive)
        assertEquals(Restarting, state)
    }

    // Swift: testInterruptionEndedRestartsRegardlessOfShouldResume
    @Test
    fun `interruption ended restarts regardless of shouldResume`() {
        startToCapturing()
        send(call)

        // Frozen behaviour: Swift only logs shouldResume and restarts whenever there was capture (gating on
        // it is future work).
        send(InterruptionEnded(shouldResume = false, appActive = true))
        assertEquals(Restarting, state)
    }

    // Swift: testHungSuspensionRescuedByBecameActive
    @Test
    fun `hung suspension rescued by became active`() {
        // An interruption whose end never comes (the assistant): AppBecameActive rescues it.
        startToCapturing()
        send(call)
        send(AppBecameActive)
        assertEquals(Restarting, state)
    }

    // Swift: testCallDuringUserStartDoesNotReopenMicAfterEnd
    @Test
    fun `call during user start does not reopen mic after end`() {
        // A call while a start by the USER is in flight (not capturing yet): when the call ends it does not
        // start again. Reopening the mic would leave voice off for the user but capturing.
        send(StartRequested(AudioStartOrigin.User))
        assertEquals(Starting, state)
        send(call)
        assertEquals(interruption, state)
        assertFalse(context.wasRecordingAtSuspension)

        send(InterruptionEnded(shouldResume = true, appActive = true))
        assertEquals(Idle, state, "No restart after a call that cut a failed activation")
    }

    // Swift: testCallDuringInternalRestartReopensMicAfterEnd
    @Test
    fun `call during internal restart reopens mic after end`() {
        // An internal restart lives wholly in restarting (never in starting, which is always a start by
        // the user). There was capture before, so a call counts as "live" and it restarts at the end.
        startToCapturing()
        send(WatchdogTapStale) // → restarting (internal restart)
        assertEquals(Restarting, state)
        send(call)
        assertTrue(context.wasRecordingAtSuspension)
        send(InterruptionEnded(shouldResume = true, appActive = true))
        assertEquals(Restarting, state)
    }

    // Swift: testUnpairedInterruptionEndedWhileCapturingRestarts
    @Test
    fun `unpaired interruption ended while capturing restarts`() {
        // An end with no begin processed (the app was paused halfway): the recorder may be dead, so restart
        // now instead of waiting 5-10 s for the watchdog.
        startToCapturing()
        send(InterruptionEnded(shouldResume = true, appActive = true))
        assertEquals(Restarting, state)
        assertTrue(TeardownEngine in mock.executedEffects)
    }

    // Scenario 6: media services reset.
    // Android: the AudioRecord dead (ERROR_DEAD_OBJECT) or the audio server restarted.

    // Swift: testMediaServicesResetRebuilds
    @Test
    fun `media services reset rebuilds`() {
        startToCapturing()
        send(MediaServicesReset)
        assertEquals(Restarting, state)
        assertTrue(TeardownEngine in mock.executedEffects)
    }

    // Scenario 7: the watchdog.
    // Android: no read for more than 5 s while capturing; silence for more than 10 s with RECORD_AUDIO
    // revoked.

    // Swift: testWatchdogTapStaleRestarts
    @Test
    fun `watchdog tap stale restarts`() {
        startToCapturing()
        send(WatchdogTapStale)
        assertEquals(Restarting, state)
    }

    // Swift: testMicPermissionRevokedFails
    @Test
    fun `mic permission revoked fails`() {
        startToCapturing()
        send(MicPermissionRevoked)
        assertEquals(Failed(AudioFailureReason.PermissionRevoked), state)
        assertTrue(NotifyRecoveryFailed(AudioRouteFailureMessage.MicPermissionRevoked) in mock.executedEffects)
        // A full stop: release the watchdog and the pending transcription, not only the recorder
        // (otherwise the watchdog kept firing forever).
        assertTrue(ReleaseCaptureResources in mock.executedEffects)
    }

    // Swift: testSilenceRelatedEventsAreInertOutsideCapturing
    @Test
    fun `silence related events are inert outside capturing`() {
        // Silence with the permission granted is no event at all. Neither the revoked
        // permission nor the stale tap fire by mistake in frozen states.
        startToCapturing()
        send(call)
        assertEquals(interruption, state)
        mock.reset()
        assertFalse(send(MicPermissionRevoked), "Suspended: the watchdog's findings are dropped")
        assertTrue(mock.executedEffects.isEmpty())
    }

    // Scenario 8: the microphone held by another app.
    // Android: an AudioRecord that does not start because another app has the mic
    // (AudioRecordingConfiguration / isClientSilenced).

    // Swift: testMicHeldByOtherAppFailsWithoutRetries
    @Test
    fun `mic held by other app fails without retries`() {
        send(StartRequested(AudioStartOrigin.User))
        send(StartFailed(micHeld = true))
        assertEquals(Failed(AudioFailureReason.MicHeldByOtherApp), state)
        // Nothing will tell its recovery, so voice does not wait for one.
        assertFalse(context.isInterrupted)
        assertTrue(controller.activeTimerKinds.isEmpty(), "No retries: they do not help until it lets go of the mic")

        // Only a new activation by the user leaves failed.
        assertFalse(send(AppBecameActive))
        send(StartRequested(AudioStartOrigin.User))
        assertEquals(Starting, state)
    }

    // Scenario 9: stopping kills everything (no zombie restarts). Android: the user turns voice off.

    // Swift: testStopFromCapturingCancelsPendingCoalesce
    @Test
    fun `stop from capturing cancels pending coalesce`() {
        startToCapturing()
        send(RouteNewDeviceAvailable(justArrivedId = "car", snapshotIds = setOf("car")))
        assertEquals(setOf("coalesce"), controller.activeTimerKinds)

        send(StopRequested)
        assertEquals(Idle, state)
        assertTrue(controller.activeTimerKinds.isEmpty(), "Leaving the state cancels its timers")
        assertTrue(TeardownEngine in mock.executedEffects)
        assertTrue(DeactivateSession in mock.executedEffects)
    }

    // Swift: testStopFromSettlingCancelsSettleTimer
    @Test
    fun `stop from settling cancels settle timer`() {
        startToCapturing()
        send(airPodsLost)
        assertEquals(setOf("settle"), controller.activeTimerKinds)

        send(StopRequested)
        assertEquals(Idle, state)
        assertTrue(controller.activeTimerKinds.isEmpty())
    }

    // Scenario 10: the retry loop. Android: StartFailed from an AudioRecord that does not start.

    // Swift: testRetryLoopExhaustsAfterThreeAttempts
    @Test
    fun `retry loop exhausts after three attempts`() {
        // Only INTERNAL restarts retry: get there through the watchdog.
        startToCapturing()
        send(WatchdogTapStale)
        send(TeardownCompleted)
        send(RetryTimerFired)

        for (attempt in 1..3) {
            send(StartFailed(micHeld = false))
            assertEquals(Restarting, state)
            assertEquals(attempt, context.retryCount)
            assertEquals(setOf("retry"), controller.activeTimerKinds)
            send(RetryTimerFired)
        }

        send(StartFailed(micHeld = false))
        assertEquals(Failed(AudioFailureReason.RetriesExhausted), state)
        assertTrue(NotifyRecoveryFailed(AudioRouteFailureMessage.AudioRecoveryFailed) in mock.executedEffects)
    }

    // Swift: testUserStartFailureDoesNotRetryInBackground
    @Test
    fun `user start failure does not retry in background`() {
        // A failed start by the user returns with the error and that is all: retrying in the background
        // would open the mic with voice off.
        send(StartRequested(AudioStartOrigin.User))
        send(StartFailed(micHeld = false))
        assertEquals(Failed(AudioFailureReason.RetriesExhausted), state)
        assertTrue(controller.activeTimerKinds.isEmpty(), "No pending retry")
        assertFalse(NotifyRecoveryFailed(AudioRouteFailureMessage.AudioRecoveryFailed) in mock.executedEffects)
    }

    // Scenario 12: the safety net of the handoff race.

    // Swift: testBtHandoffSafetyNetOnlyOnUserStarts
    @Test
    fun `Bluetooth handoff safety net only on user starts`() {
        // A start by the user that lands on the speaker arms the 3 s check.
        send(StartRequested(AudioStartOrigin.User))
        send(StartSucceeded(routeHasBluetooth = false))
        assertEquals(setOf("btHandoffCheck"), controller.activeTimerKinds)

        // The other device let go of the AirPods: restart on Bluetooth with the ready tone.
        mock.reset()
        send(BtHandoffCheckFired(idleBluetoothAvailable = true))
        assertEquals(Restarting, state)
        assertTrue(SetPreferredInput(AudioInputSelection.FirstAvailableBluetooth) in mock.executedEffects)
        assertTrue(context.pendingReadyTone)

        send(TeardownCompleted)
        send(RetryTimerFired)
        send(StartSucceeded(routeHasBluetooth = true))
        assertTrue(PlayReadyTone in mock.executedEffects)
        assertFalse(context.pendingReadyTone)

        // Internal restarts do NOT re-arm it (it stole the AirPods in a loop).
        assertTrue(controller.activeTimerKinds.isEmpty())
    }

    // Scenario 13: macOS sleep/wake. NOT APPLICABLE on Android.
    // Swift (not ported): testMacSleepTearsDownAndWakeDoesNotAutoRestart
    // Android has no system sleep that tears capture down: the foreground service keeps the recorder alive
    // with the screen off and in Doze, and switching users stops the app's process. So systemWillSleep,
    // systemDidWake and the systemSleep cause are not ported, and there is nothing to test.

    // Scenario 14: chained device notifications coalesce. Adapted: macOS's HAL notifications
    // (inputDeviceChanged, sampleRateChanged, inputDeviceDied) become the recorder event Android has.
    // Android: InputDeviceDied from AudioRecord read errors.

    // Swift: testMacChainedDeviceNotificationsCoalesce (adapted: InputDeviceDied three times, which shares
    // its table row with macOS's inputDeviceChanged and sampleRateChanged)
    @Test
    fun `chained device notifications coalesce`() {
        startToCapturing()

        send(InputDeviceDied)
        send(InputDeviceDied)
        send(InputDeviceDied)
        assertEquals(Capturing, state)
        assertEquals(setOf("coalesce"), controller.activeTimerKinds, "The chain re-arms one single timer")
        assertEquals(0, mock.count(TeardownEngine))

        send(CoalesceTimerFired)
        assertEquals(Restarting, state)
        assertEquals(1, mock.count(TeardownEngine), "One single restart for the whole chain")
    }

    // Invariants

    // Swift: testTimersAreCancelledOnEveryStateExit
    @Test
    fun `timers are cancelled on every state exit`() {
        // The settle timer armed while settling; a call comes halfway through the window.
        startToCapturing()
        send(airPodsLost)
        assertEquals(setOf("settle"), controller.activeTimerKinds)

        send(call)
        assertEquals(interruption, state)
        assertTrue(controller.activeTimerKinds.isEmpty(), "The settle timer cannot fire while suspended")
    }

    // Swift: testRouteLossDuringRestartFreezesRetries
    @Test
    fun `route loss during restart freezes retries`() {
        startToCapturing()
        send(WatchdogTapStale)
        assertEquals(Restarting, state)
        send(TeardownCompleted)
        assertEquals(setOf("retry"), controller.activeTimerKinds)

        // A Bluetooth handover halfway through the restart: freeze (the pending retry dies).
        send(airPodsLost)
        assertEquals(SettlingRouteLoss, state)
        assertEquals(setOf("settle"), controller.activeTimerKinds, "The retry died when restarting was left")
    }

    // Swift: testSnapshotStaysCurrentWhileFrozen
    @Test
    fun `snapshot stays current while frozen`() {
        // The diff base of known Bluetooth inputs is rebased even when the event is absorbed.
        startToCapturing()
        send(call)

        send(RouteNewDeviceAvailable(justArrivedId = "car", snapshotIds = setOf("car")))
        assertEquals(interruption, state)
        assertEquals(setOf("car"), context.knownBluetoothInputIds)
    }

    // Swift: testStopIsIdempotentFromIdle
    @Test
    fun `stop is idempotent from idle`() {
        assertTrue(send(StopRequested))
        assertEquals(Idle, state)
        assertTrue(mock.executedEffects.isEmpty(), "Stopping in idle tears nothing down")
    }

    // Android: the theft without a cooldown, and the injected timers

    /**
     * Scenario 3 on Android, with no reclaim cooldown: the
     * theft restarts on what is left, and a Bluetooth input that comes back is preferred as usual.
     */
    @Test
    fun `AirPods stolen restarts with no reclaim cooldown`() {
        startToCapturing()

        send(airPodsLost)
        assertEquals(SettlingRouteLoss, state)
        assertEquals(setOf("airpods"), context.bluetoothLeaverIds)
        send(settleOutcome(remainingBluetooth = false, hasTakeover = false, stopVoicePreferred = false))
        assertEquals(Restarting, state)

        send(TeardownCompleted)
        send(RetryTimerFired)
        assertTrue(StartCapture in mock.executedEffects)
        send(StartSucceeded(routeHasBluetooth = false))

        // The AirPods come back: "the last one wins" as usual.
        mock.reset()
        send(RouteNewDeviceAvailable(justArrivedId = "airpods", snapshotIds = setOf("airpods")))
        assertTrue(SetPreferredInput(AudioInputSelection.Port("airpods")) in mock.executedEffects)
    }

    /** The timers armed on the scheduler fire as events with Swift's delays, and only when due. */
    @Test
    fun `timers fire as events through the scheduler`() {
        mock.timerEvent = { timer ->
            when (timer) {
                AudioRouteTimer.Coalesce -> CoalesceTimerFired
                is AudioRouteTimer.Retry -> RetryTimerFired
                else -> null
            }
        }
        startToCapturing()

        send(RouteNewDeviceAvailable(justArrivedId = "car", snapshotIds = setOf("car")))
        assertEquals(setOf("audioRoute.coalesce"), timers.pendingKeys)
        timers.advanceBy(999)
        assertEquals(Capturing, state)
        timers.advanceBy(1)
        assertEquals(Restarting, state, "Coalesce fires after 1 s")
        assertEquals(listOf<AudioRouteTimer>(AudioRouteTimer.Coalesce), mock.firedTimers)

        // The start chained to the teardown waits 0.5 s.
        send(TeardownCompleted)
        assertEquals(timers.clock.nowMs + 500, timers.dueMs("audioRoute.retry"))
        timers.advanceBy(500)
        assertEquals(1, mock.count(StartCapture))

        // Failed retries wait 1, 2 and 3 s.
        for (attempt in 1..3) {
            send(StartFailed(micHeld = false))
            assertEquals(timers.clock.nowMs + attempt * 1_000L, timers.dueMs("audioRoute.retry"))
            timers.advanceBy(attempt * 1_000L)
            assertEquals(attempt + 1, mock.count(StartCapture))
        }
    }

    /** A stop removes the timers from the scheduler too: nothing fires later (no zombie restart). */
    @Test
    fun `stop leaves no timer on the scheduler`() {
        mock.timerEvent = { if (it == AudioRouteTimer.Settle) error("zombie settle") else null }
        startToCapturing()
        send(airPodsLost)
        assertEquals(setOf("audioRoute.settle"), timers.pendingKeys)

        send(StopRequested)
        assertTrue(timers.pendingKeys.isEmpty())
        timers.advanceBy(10_000)
        assertTrue(mock.firedTimers.isEmpty())
        assertEquals(Idle, state)
    }

    /**
     * A callback already queued when its timer is re-armed (a real scheduler may lose that race) does not
     * fire: a stale Retry(1) neither fires early nor swallows the pending Retry(2).
     */
    @Test
    fun `a stale timer callback does not fire`() {
        val queued = mutableListOf<() -> Unit>()
        val racyTimers = object : TimerScheduler {
            override fun schedule(key: String, delayMs: Long, fire: () -> Unit) {
                queued += fire
            }

            override fun cancel(key: String) = Unit
            override fun cancelAll() = Unit
        }
        controller = AudioRouteController(racyTimers, mock)
        startToCapturing()
        send(MediaServicesReset)
        send(TeardownCompleted)
        send(RetryTimerFired)
        queued.clear()

        send(StartFailed(micHeld = false))
        send(StartFailed(micHeld = false))
        assertEquals(2, queued.size)
        assertEquals(setOf("retry"), controller.activeTimerKinds)

        queued[0]()
        assertTrue(mock.firedTimers.isEmpty(), "Retry(1) was replaced by Retry(2)")
        assertEquals(setOf("retry"), controller.activeTimerKinds)

        queued[1]()
        assertEquals(listOf<AudioRouteTimer>(AudioRouteTimer.Retry(2)), mock.firedTimers)
        assertTrue(controller.activeTimerKinds.isEmpty())
    }
}
