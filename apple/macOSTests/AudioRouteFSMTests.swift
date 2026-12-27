// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.
//
// Tests for the audio route FSM. The scenarios are the behavior the app needs: if a
// test cannot pass without changing the table, the bug is in the table, not in the scenario.

import XCTest
@testable import KoeCode

@MainActor
final class MockAudioRouteDelegate: AudioRouteControllerDelegate {
    var executedEffects: [AudioRouteEffect] = []
    var firedTimers: [AudioRouteTimer] = []
    var bluetoothUIDs: Set<String> = []

    func audioRouteController(_ controller: AudioRouteController, execute effect: AudioRouteEffect) {
        executedEffects.append(effect)
    }

    func audioRouteController(_ controller: AudioRouteController, timerFired timer: AudioRouteTimer) {
        firedTimers.append(timer)
    }

    func audioRouteControllerBluetoothInputUIDs(_ controller: AudioRouteController) -> Set<String> {
        bluetoothUIDs
    }

    func reset() {
        executedEffects = []
        firedTimers = []
    }

    func count(of effect: AudioRouteEffect) -> Int {
        executedEffects.filter { $0 == effect }.count
    }
}

@MainActor
final class AudioRouteFSMTests: XCTestCase {

    var controller: AudioRouteController!
    var mock: MockAudioRouteDelegate!

    override func setUp() async throws {
        controller = AudioRouteController()
        mock = MockAudioRouteDelegate()
        controller.delegate = mock
    }

    override func tearDown() async throws {
        controller = nil
        mock = nil
    }

    // MARK: - Helpers

    /// From idle to capturing, with a start by the user.
    private func startToCapturing(routeHasBluetooth: Bool = true) {
        controller.send(.startRequested(origin: .user))
        XCTAssertEqual(controller.state, .starting)
        controller.send(.startSucceeded(routeHasBluetooth: routeHasBluetooth))
        XCTAssertEqual(controller.state, .capturing)
        mock.reset()
    }

    /// A whole restart: teardown, retry, successful start.
    private func completeRestart(routeHasBluetooth: Bool = true) {
        XCTAssertEqual(controller.state, .restarting)
        controller.send(.teardownCompleted)
        controller.send(.retryTimerFired)
        controller.send(.startSucceeded(routeHasBluetooth: routeHasBluetooth))
        XCTAssertEqual(controller.state, .capturing)
    }

    // MARK: - Entering the car: the cascade becomes one restart

    func testCarEntryCoalescesCascadeIntoOneRestart() {
        startToCapturing()

        // The car appears: the last one to arrive is preferred.
        controller.send(.routeNewDeviceAvailable(justArrivedUID: "car-hfp", snapshotUIDs: ["airpods", "car-hfp"]))
        XCTAssertEqual(controller.state, .capturing)
        XCTAssertTrue(mock.executedEffects.contains(.setPreferredInput(.port(uid: "car-hfp"))))
        XCTAssertTrue(mock.executedEffects.contains(.notifyInterrupted))
        XCTAssertEqual(controller.activeTimerKinds, ["coalesce"])

        // The cascade goes on (the engine dies, HFP settles): the timer starts again, with no restart.
        controller.send(.engineConfigChanged(engineRunning: false))
        controller.send(.routeNewDeviceAvailable(justArrivedUID: nil, snapshotUIDs: ["airpods", "car-hfp"]))
        XCTAssertEqual(controller.state, .capturing)
        XCTAssertEqual(controller.activeTimerKinds, ["coalesce"])
        XCTAssertEqual(mock.count(of: .teardownEngine), 0, "Ningún reinicio hasta que la cascada asiente")

        // One restart once it settles: each HFP cycle would make the car announce the connection again.
        controller.send(.coalesceTimerFired)
        XCTAssertEqual(controller.state, .restarting)
        XCTAssertEqual(mock.count(of: .teardownEngine), 1)

        completeRestart()
        XCTAssertEqual(mock.count(of: .teardownEngine), 1)
        XCTAssertEqual(mock.count(of: .startCapture(allowBluetooth: true)), 1)
        XCTAssertTrue(mock.executedEffects.contains(.notifyRecovered))
    }

    // MARK: - Putting the AirPods away inside the car

    func testStoringAirPodsInCarKeepsVoiceOnCar() {
        startToCapturing()

        controller.send(.interruptionBegan(cause: .routeDisconnected))
        XCTAssertEqual(controller.state, .settlingRouteLoss)
        XCTAssertTrue(mock.executedEffects.contains(.setPreferredInput(.none)))
        XCTAssertEqual(controller.activeTimerKinds, ["settle"])

        // No restarts while it settles.
        XCTAssertFalse(controller.send(.engineConfigChanged(engineRunning: false)))

        // The car takes over: a normal restart, without cooldown.
        controller.send(.settleTimerFired(outcome: BluetoothSettleOutcome(
            remainingBluetooth: true, hasTakeover: true, stopVoicePreferred: false
        )))
        XCTAssertEqual(controller.state, .restarting)
        XCTAssertFalse(mock.executedEffects.contains(.armReclaimCooldown))
        XCTAssertNil(controller.context.reclaimCooldownUntil)

        controller.send(.teardownCompleted)
        controller.send(.retryTimerFired)
        // Bluetooth is allowed, so the car gets selected.
        XCTAssertTrue(mock.executedEffects.contains(.startCapture(allowBluetooth: true)))
    }

    // MARK: - Another device takes the AirPods

    func testAirPodsStolenArmsCooldownAndStartsWithoutBluetooth() {
        startToCapturing()

        controller.send(.routeDeviceLost(bluetoothLeaverUIDs: ["airpods"], snapshotUIDs: []))
        XCTAssertEqual(controller.state, .settlingRouteLoss)
        XCTAssertEqual(controller.context.bluetoothLeaverUIDs, ["airpods"])

        // No Bluetooth is left once it settles: another device took them.
        controller.send(.settleTimerFired(outcome: BluetoothSettleOutcome(
            remainingBluetooth: false, hasTakeover: false, stopVoicePreferred: false
        )))
        XCTAssertEqual(controller.state, .restarting)
        XCTAssertNotNil(controller.context.reclaimCooldownUntil, "Cooldown armado")

        controller.send(.teardownCompleted)
        controller.send(.retryTimerFired)
        // Without HFP in the category: activating with it counts as a high-priority claim and
        // would take the AirPods back, over and over.
        XCTAssertTrue(mock.executedEffects.contains(.startCapture(allowBluetooth: false)))
        controller.send(.startSucceeded(routeHasBluetooth: false))
        XCTAssertEqual(controller.state, .capturing)

        // During the cooldown a new Bluetooth device does not become the preference.
        mock.reset()
        controller.send(.routeNewDeviceAvailable(justArrivedUID: "airpods", snapshotUIDs: ["airpods"]))
        XCTAssertFalse(mock.executedEffects.contains(.setPreferredInput(.port(uid: "airpods"))))
        XCTAssertFalse(mock.executedEffects.contains(.setPreferredInput(.firstAvailableBluetooth)))
    }

    // MARK: - Taking the AirPods off

    func testTakingAirPodsOffAutoContinuesOnSpeaker() {
        startToCapturing()
        controller.send(.routeDeviceLost(bluetoothLeaverUIDs: ["airpods"], snapshotUIDs: []))

        // The device that left is still available (paired with this one): a normal restart, which
        // goes on over the speaker.
        controller.send(.settleTimerFired(outcome: BluetoothSettleOutcome(
            remainingBluetooth: true, hasTakeover: false, stopVoicePreferred: false
        )))
        XCTAssertEqual(controller.state, .restarting)
        XCTAssertNil(controller.context.reclaimCooldownUntil)
        XCTAssertFalse(mock.executedEffects.contains(.notifyHeadphonesLost))
    }

    func testTakingAirPodsOffStopsVoiceWithSettingEnabled() {
        startToCapturing()
        controller.send(.routeDeviceLost(bluetoothLeaverUIDs: ["airpods"], snapshotUIDs: []))

        controller.send(.settleTimerFired(outcome: BluetoothSettleOutcome(
            remainingBluetooth: true, hasTakeover: false, stopVoicePreferred: true
        )))
        XCTAssertEqual(controller.state, .idle)
        XCTAssertTrue(mock.executedEffects.contains(.notifyHeadphonesLost))
        XCTAssertTrue(mock.executedEffects.contains(.teardownEngine))
    }

    // MARK: - Calls and Siri

    func testPhoneCallSuspendsAndResumes() {
        startToCapturing()

        controller.send(.interruptionBegan(cause: .call))
        XCTAssertEqual(controller.state, .suspended(cause: .interruption))
        XCTAssertTrue(mock.executedEffects.contains(.notifyInterrupted))

        // While suspended, engine and watchdog events are dropped; a lost route only updates the
        // snapshot, without a restart.
        controller.send(.routeDeviceLost(bluetoothLeaverUIDs: ["airpods"], snapshotUIDs: []))
        XCTAssertEqual(controller.state, .suspended(cause: .interruption))
        XCTAssertEqual(mock.count(of: .teardownEngine), 0)
        XCTAssertFalse(controller.send(.engineConfigChanged(engineRunning: false)))
        XCTAssertFalse(controller.send(.watchdogTapStale))

        controller.send(.interruptionEnded(shouldResume: true, appActive: true))
        XCTAssertEqual(controller.state, .restarting)
    }

    func testInterruptionEndedInBackgroundDefersToForeground() {
        startToCapturing()
        controller.send(.interruptionBegan(cause: .call))

        controller.send(.interruptionEnded(shouldResume: true, appActive: false))
        XCTAssertEqual(controller.state, .suspended(cause: .interruption))
        XCTAssertTrue(controller.context.resumeOnForeground)

        controller.send(.appBecameActive)
        XCTAssertEqual(controller.state, .restarting)
    }

    func testInterruptionEndedRestartsRegardlessOfShouldResume() {
        startToCapturing()
        controller.send(.interruptionBegan(cause: .call))

        // shouldResume is only logged: it restarts whenever there was a capture.
        controller.send(.interruptionEnded(shouldResume: false, appActive: true))
        XCTAssertEqual(controller.state, .restarting)
    }

    func testHungSuspensionRescuedByBecameActive() {
        // An interruption whose .ended never arrives (Siri, for example): becameActive recovers it.
        startToCapturing()
        controller.send(.interruptionBegan(cause: .call))
        controller.send(.appBecameActive)
        XCTAssertEqual(controller.state, .restarting)
    }

    func testCallDuringUserStartDoesNotReopenMicAfterEnd() {
        // A call during a user's start, before any capture: when it ends nothing restarts, or the mic
        // would be capturing while the user sees voice off.
        controller.send(.startRequested(origin: .user))
        XCTAssertEqual(controller.state, .starting)
        controller.send(.interruptionBegan(cause: .call))
        XCTAssertEqual(controller.state, .suspended(cause: .interruption))
        XCTAssertFalse(controller.context.wasRecordingAtSuspension)

        controller.send(.interruptionEnded(shouldResume: true, appActive: true))
        XCTAssertEqual(controller.state, .idle, "No rearrancar tras una llamada que cortó una activación fallida")
    }

    func testCallDuringInternalRestartReopensMicAfterEnd() {
        // An internal restart stays in .restarting (.starting is always a user's start). There was a
        // capture before it, so it restarts when the call ends.
        startToCapturing()
        controller.send(.watchdogTapStale) // → restarting (origin internalRestart)
        XCTAssertEqual(controller.state, .restarting)
        controller.send(.interruptionBegan(cause: .call))
        XCTAssertTrue(controller.context.wasRecordingAtSuspension)
        controller.send(.interruptionEnded(shouldResume: true, appActive: true))
        XCTAssertEqual(controller.state, .restarting)
    }

    func testUnpairedInterruptionEndedWhileCapturingRestarts() {
        // .ended without a processed .began (the app was suspended in between): the engine may be
        // dead, so it restarts at once instead of waiting for the watchdog.
        startToCapturing()
        controller.send(.interruptionEnded(shouldResume: true, appActive: true))
        XCTAssertEqual(controller.state, .restarting)
        XCTAssertTrue(mock.executedEffects.contains(.teardownEngine))
    }

    // MARK: - Media services reset

    func testMediaServicesResetRebuilds() {
        startToCapturing()
        controller.send(.mediaServicesReset)
        XCTAssertEqual(controller.state, .restarting)
        XCTAssertTrue(mock.executedEffects.contains(.teardownEngine))
    }

    // MARK: - Watchdog

    func testWatchdogTapStaleRestarts() {
        startToCapturing()
        controller.send(.watchdogTapStale)
        XCTAssertEqual(controller.state, .restarting)
    }

    func testMicPermissionRevokedFails() {
        startToCapturing()
        controller.send(.micPermissionRevoked)
        XCTAssertEqual(controller.state, .failed(reason: .permissionRevoked))
        XCTAssertTrue(mock.executedEffects.contains(.notifyRecoveryFailed(.micPermissionRevoked)))
        // A full stop: watchdog, transcription and listeners are released, not only the engine, or the
        // watchdog would keep firing.
        XCTAssertTrue(mock.executedEffects.contains(.releaseCaptureResources))
    }

    /// Silence with the permission granted is not an event of the FSM: the translator only sets
    /// errorMessage. A revoked permission and a stale tap do nothing in suspended states.
    func testSilenceRelatedEventsAreInertOutsideCapturing() {
        startToCapturing()
        controller.send(.interruptionBegan(cause: .call))
        XCTAssertEqual(controller.state, .suspended(cause: .interruption))
        mock.reset()
        XCTAssertFalse(controller.send(.micPermissionRevoked),
                       "Suspendido: los hallazgos del watchdog se descartan")
        XCTAssertTrue(mock.executedEffects.isEmpty)
    }

    // MARK: - The mic is held by another app

    func testMicHeldByOtherAppFailsWithoutRetries() {
        controller.send(.startRequested(origin: .user))
        controller.send(.startFailed(micHeld: true))
        XCTAssertEqual(controller.state, .failed(reason: .micHeldByOtherApp))
        XCTAssertTrue(controller.activeTimerKinds.isEmpty, "Sin reintentos: no ayudan hasta que suelte el micro")

        // Only the user activating voice again leaves failed.
        XCTAssertFalse(controller.send(.appBecameActive))
        controller.send(.startRequested(origin: .user))
        XCTAssertEqual(controller.state, .starting)
    }

    // MARK: - Stop ends everything, with no late restarts

    func testStopFromCapturingCancelsPendingCoalesce() {
        startToCapturing()
        controller.send(.routeNewDeviceAvailable(justArrivedUID: "car", snapshotUIDs: ["car"]))
        XCTAssertEqual(controller.activeTimerKinds, ["coalesce"])

        controller.send(.stopRequested)
        XCTAssertEqual(controller.state, .idle)
        XCTAssertTrue(controller.activeTimerKinds.isEmpty, "Salir del estado cancela sus timers")
        XCTAssertTrue(mock.executedEffects.contains(.teardownEngine))
        XCTAssertTrue(mock.executedEffects.contains(.deactivateSession))
    }

    func testStopFromSettlingCancelsSettleTimer() {
        startToCapturing()
        controller.send(.routeDeviceLost(bluetoothLeaverUIDs: ["airpods"], snapshotUIDs: []))
        XCTAssertEqual(controller.activeTimerKinds, ["settle"])

        controller.send(.stopRequested)
        XCTAssertEqual(controller.state, .idle)
        XCTAssertTrue(controller.activeTimerKinds.isEmpty)
    }

    // MARK: - Retry loop

    func testRetryLoopExhaustsAfterThreeAttempts() {
        // Only internal restarts retry, so it gets there through the watchdog.
        startToCapturing()
        controller.send(.watchdogTapStale)
        controller.send(.teardownCompleted)
        controller.send(.retryTimerFired)

        for attempt in 1...3 {
            controller.send(.startFailed(micHeld: false))
            XCTAssertEqual(controller.state, .restarting)
            XCTAssertEqual(controller.context.retryCount, attempt)
            XCTAssertEqual(controller.activeTimerKinds, ["retry"])
            controller.send(.retryTimerFired)
        }

        controller.send(.startFailed(micHeld: false))
        XCTAssertEqual(controller.state, .failed(reason: .retriesExhausted))
        XCTAssertTrue(mock.executedEffects.contains(.notifyRecoveryFailed(.audioRecoveryFailed)))
    }

    func testUserStartFailureDoesNotRetryInBackground() {
        // A failed user's start only sets errorMessage: retrying in the background would open the mic
        // with voice off.
        controller.send(.startRequested(origin: .user))
        controller.send(.startFailed(micHeld: false))
        XCTAssertEqual(controller.state, .failed(reason: .retriesExhausted))
        XCTAssertTrue(controller.activeTimerKinds.isEmpty, "Sin retry pendiente")
        XCTAssertFalse(mock.executedEffects.contains(.notifyRecoveryFailed(.audioRecoveryFailed)))
    }

    func testUserStartThatFailsAfterItsRouteChangedNeverOpensTheMic() {
        let route: [(String, [AudioRouteEvent])] = [
            ("headphones lost", [.routeDeviceLost(bluetoothLeaverUIDs: ["airpods"], snapshotUIDs: [])]),
            ("route disconnected", [.interruptionBegan(cause: .routeDisconnected)]),
            ("audio services reset", [.mediaServicesReset]),
            ("lost, then reset", [.routeDeviceLost(bluetoothLeaverUIDs: ["airpods"], snapshotUIDs: []), .mediaServicesReset]),
            ("lost, then a call", [.routeDeviceLost(bluetoothLeaverUIDs: ["airpods"], snapshotUIDs: []),
                                   .interruptionBegan(cause: .call)]),
        ]
        for (name, events) in route {
            for micHeld in [false, true] {
                controller = AudioRouteController()
                controller.delegate = mock
                controller.send(.startRequested(origin: .user))
                events.forEach { controller.send($0) }
                mock.reset()
                controller.send(.startFailed(micHeld: micHeld))
                XCTAssertTrue(controller.activeTimerKinds.isEmpty, name)

                controller.send(.settleTimerFired(outcome: .init(
                    remainingBluetooth: false, hasTakeover: false, stopVoicePreferred: false)))
                controller.send(.teardownCompleted)
                controller.send(.retryTimerFired)
                controller.send(.interruptionEnded(shouldResume: true, appActive: true))
                controller.send(.appBecameActive)
                controller.send(.teardownCompleted)
                controller.send(.retryTimerFired)
                XCTAssertFalse(mock.executedEffects.contains {
                    if case .startCapture = $0 { return true } else { return false }
                }, "\(name), micHeld \(micHeld)")
            }
        }
    }

    func testRouteLossWhileAUserStartSucceedsStillRetriesItsRestart() {
        controller.send(.startRequested(origin: .user))
        controller.send(.routeDeviceLost(bluetoothLeaverUIDs: ["airpods"], snapshotUIDs: []))
        controller.send(.startSucceeded(routeHasBluetooth: false))
        controller.send(.settleTimerFired(outcome: .init(
            remainingBluetooth: false, hasTakeover: false, stopVoicePreferred: false)))
        controller.send(.teardownCompleted)
        controller.send(.retryTimerFired)
        controller.send(.startFailed(micHeld: false))
        XCTAssertEqual(controller.state, .restarting)
        XCTAssertEqual(controller.activeTimerKinds, ["retry"])
    }

    // MARK: - A user's start cancels the cooldown

    func testUserStartClearsReclaimCooldown() {
        startToCapturing()
        controller.send(.routeDeviceLost(bluetoothLeaverUIDs: ["airpods"], snapshotUIDs: []))
        controller.send(.settleTimerFired(outcome: BluetoothSettleOutcome(
            remainingBluetooth: false, hasTakeover: false, stopVoicePreferred: false
        )))
        XCTAssertNotNil(controller.context.reclaimCooldownUntil)
        controller.send(.stopRequested)
        XCTAssertNotNil(controller.context.reclaimCooldownUntil, "Parar no perdona el cooldown")

        // The user starts again, so claiming Bluetooth is legitimate.
        mock.reset()
        controller.send(.startRequested(origin: .user))
        XCTAssertNil(controller.context.reclaimCooldownUntil)
        XCTAssertTrue(mock.executedEffects.contains(.startCapture(allowBluetooth: true)))
    }

    // MARK: - Safety net for the handoff race

    func testBtHandoffSafetyNetOnlyOnUserStarts() {
        // A user's start that lands on the speaker sets the 3 s check.
        controller.send(.startRequested(origin: .user))
        controller.send(.startSucceeded(routeHasBluetooth: false))
        XCTAssertEqual(controller.activeTimerKinds, ["btHandoffCheck"])

        // The Mac let go of the AirPods: restart on Bluetooth, with the ready tone.
        mock.reset()
        controller.send(.btHandoffCheckFired(idleBluetoothAvailable: true))
        XCTAssertEqual(controller.state, .restarting)
        XCTAssertTrue(mock.executedEffects.contains(.setPreferredInput(.firstAvailableBluetooth)))
        XCTAssertTrue(controller.context.pendingReadyTone)

        controller.send(.teardownCompleted)
        controller.send(.retryTimerFired)
        controller.send(.startSucceeded(routeHasBluetooth: true))
        XCTAssertTrue(mock.executedEffects.contains(.playReadyTone))
        XCTAssertFalse(controller.context.pendingReadyTone)

        // Internal restarts do not set it again: it would take the AirPods in a loop.
        XCTAssertTrue(controller.activeTimerKinds.isEmpty)
    }

    // MARK: - macOS sleep and wake

    func testMacSleepTearsDownAndWakeDoesNotAutoRestart() {
        startToCapturing()

        controller.send(.systemWillSleep)
        XCTAssertEqual(controller.state, .suspended(cause: .systemSleep))
        XCTAssertTrue(mock.executedEffects.contains(.teardownEngine))

        mock.reset()
        controller.send(.systemDidWake)
        XCTAssertEqual(controller.state, .idle)
        XCTAssertEqual(mock.count(of: .startCapture(allowBluetooth: true)), 0, "Al despertar no se rearranca solo")
    }

    // MARK: - Chained HAL notifications on macOS

    func testMacChainedDeviceNotificationsCoalesce() {
        startToCapturing()

        controller.send(.inputDeviceChanged)
        controller.send(.sampleRateChanged)
        controller.send(.inputDeviceDied)
        XCTAssertEqual(controller.state, .capturing)
        XCTAssertEqual(controller.activeTimerKinds, ["coalesce"], "La cadena re-arma un único timer")
        XCTAssertEqual(mock.count(of: .teardownEngine), 0)

        controller.send(.coalesceTimerFired)
        XCTAssertEqual(controller.state, .restarting)
        XCTAssertEqual(mock.count(of: .teardownEngine), 1, "Un solo restart para toda la cadena")
    }

    // MARK: - Invariants

    func testTimersAreCancelledOnEveryStateExit() {
        // Settling, with its timer set: a call arrives in the middle.
        startToCapturing()
        controller.send(.routeDeviceLost(bluetoothLeaverUIDs: ["airpods"], snapshotUIDs: []))
        XCTAssertEqual(controller.activeTimerKinds, ["settle"])

        controller.send(.interruptionBegan(cause: .call))
        XCTAssertEqual(controller.state, .suspended(cause: .interruption))
        XCTAssertTrue(controller.activeTimerKinds.isEmpty, "El settle no puede disparar en suspended")
    }

    func testRouteLossDuringRestartFreezesRetries() {
        startToCapturing()
        controller.send(.watchdogTapStale)
        XCTAssertEqual(controller.state, .restarting)
        controller.send(.teardownCompleted)
        XCTAssertEqual(controller.activeTimerKinds, ["retry"])

        // A Bluetooth handoff in the middle of a restart: the pending retry is dropped.
        controller.send(.routeDeviceLost(bluetoothLeaverUIDs: ["airpods"], snapshotUIDs: []))
        XCTAssertEqual(controller.state, .settlingRouteLoss)
        XCTAssertEqual(controller.activeTimerKinds, ["settle"], "El retry murió al salir de restarting")
    }

    func testSnapshotStaysCurrentWhileFrozen() {
        // The known Bluetooth devices are updated even when the event is absorbed.
        startToCapturing()
        controller.send(.interruptionBegan(cause: .call))

        controller.send(.routeNewDeviceAvailable(justArrivedUID: "car", snapshotUIDs: ["car"]))
        XCTAssertEqual(controller.state, .suspended(cause: .interruption))
        XCTAssertEqual(controller.context.knownBluetoothInputUIDs, ["car"])
    }

    func testStopIsIdempotentFromIdle() {
        XCTAssertTrue(controller.send(.stopRequested))
        XCTAssertEqual(controller.state, .idle)
        XCTAssertTrue(mock.executedEffects.isEmpty, "Stop en idle no desmonta nada")
    }
}
