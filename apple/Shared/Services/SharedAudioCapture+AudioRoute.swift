// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.
//
// Executor of the audio route FSM's effects.

import Foundation
@preconcurrency import AVFoundation
import Combine
import Darwin
import FluidAudio
import Speech
import os
#if os(macOS)
import CoreAudio
import AppKit
#elseif os(iOS)
import UIKit
#endif

// MARK: - AudioRouteControllerDelegate (runs the FSM's effects)

extension SharedAudioCapture: AudioRouteControllerDelegate {

    public func audioRouteController(_ controller: AudioRouteController, execute effect: AudioRouteEffect) {
        switch effect {
        case .startCapture(let allowBluetooth):
            // Asynchronous by design: the outcome returns to the FSM as an event, never inside
            // `send()`. The generation invalidates this start if a stop or a new `.startCapture`
            // supersedes it (see `startGeneration`).
            startGeneration += 1
            let generation = startGeneration
            Task { @MainActor [weak self] in
                guard let self else { return }
                await self.performStartCapture(allowBluetooth: allowBluetooth, generation: generation)
                // Superseded: `performStartCapture` has already torn down without publishing. Its
                // outcome would reach the wrong cycle, so it is not sent. The `startRecording()`
                // callers wait for the start that took its place; a stop has already released them.
                guard generation == self.startGeneration else {
                    Logger.audioCapture.debug("Start outcome dropped (superseded, gen \(generation) != \(self.startGeneration))")
                    return
                }
                if self.isRecording {
                    self.tapPipeline.resetWatchdogClocks()
                    self.lastStartCompletedAt = Date()
                    self.routeController.send(.startSucceeded(routeHasBluetooth: self.currentRouteHasBluetooth()))
                    self.routeController.currentInputDeviceName = self.currentInputDeviceName()
                } else {
                    self.routeController.send(.startFailed(micHeld: self.micHeldByOtherApp))
                }
                self.resumeStartWaiters()
            }

        case .teardownEngine:
            executeEngineTeardown()

        case .releaseCaptureResources:
            // Full stop after a terminal failure: what is left besides the engine.
            stopWatchdog()
            pendingTranscription = nil
            #if os(macOS)
            removeDeviceAliveListener()
            #endif

        case .deactivateSession:
            // Only iOS has an audio session to deactivate.
            #if os(iOS)
            // The serial queue runs this after any teardown.
            audioEngineQueue.async {
                do {
                    try AVAudioSession.sharedInstance().setActive(false, options: .notifyOthersOnDeactivation)
                    Logger.audioCapture.info("iOS: Audio session deactivated")
                } catch {
                    Logger.audioCapture.warning("iOS: Failed to deactivate audio session: \(error, privacy: .public)")
                }
            }
            #endif

        case .setPreferredInput(let selection):
            #if os(iOS)
            let session = AVAudioSession.sharedInstance()
            switch selection {
            case .port(let uid):
                if let port = (session.availableInputs ?? []).first(where: { $0.uid == uid }) {
                    do {
                        try session.setPreferredInput(port)
                        Logger.audioCapture.info("iOS: Routing voice to just-connected Bluetooth: \(port.portName, privacy: .public)")
                    } catch {
                        Logger.audioCapture.error("iOS: Failed to prefer just-connected Bluetooth: \(error, privacy: .public)")
                        selectBluetoothInputIfAvailable(session)
                    }
                } else {
                    selectBluetoothInputIfAvailable(session)
                }
            case .firstAvailableBluetooth:
                selectBluetoothInputIfAvailable(session)
            case .none:
                try? session.setPreferredInput(nil)
            }
            #else
            _ = selection // macOS: the HAL manages the route, there is no session preference
            #endif

        case .notifyInterrupted:
            onAudioInterrupted?()

        case .notifyRecovered:
            Logger.audioCapture.info("Audio restart successful")
            onAudioRecovered?()

        case .notifyRecoveryFailed(let message):
            let text: String
            switch message {
            case .micInUseByOtherApp: text = errorMessage ?? L10n.micInUseByOtherApp
            case .audioRecoveryFailed: text = errorMessage ?? L10n.voiceAudioRecoveryFailed
            case .micPermissionRevoked: text = L10n.noMicPermission
            }
            onAudioRecoveryFailed?(text)

        case .notifyHeadphonesLost:
            Logger.audioCapture.info("iOS: Headphones lost with no Bluetooth takeover — ending voice mode (user setting)")
            onBluetoothHeadphonesLost?()

        case .playReadyTone:
            Logger.audioCapture.debug("iOS: Playing ready tone after Bluetooth handoff restart")
            playReadyTone()

        case .snapshotBluetoothInputs, .armTimer, .armReclaimCooldown, .clearReclaimCooldown:
            break // handled by the controller itself
        }
    }

    public func audioRouteController(_ controller: AudioRouteController, timerFired timer: AudioRouteTimer) {
        switch timer {
        case .coalesce:
            routeController.send(.coalesceTimerFired)

        case .retry:
            routeController.send(.retryTimerFired)

        case .settle:
            // Only iOS arms this timer (loss of the session's Bluetooth route).
            #if os(iOS)
            // Read when the timer fires, not when it is armed: 2.5 s after the disconnection
            // `availableInputs` is reliable.
            let inputs = availableBluetoothInputs()
            let leavers = routeController.context.bluetoothLeaverUIDs
            let hasTakeover = inputs.contains { !leavers.contains($0.uid) }
            // With no listener, voice mode cannot be turned off cleanly: going on through the
            // speaker is better than leaving the microphone dead.
            let stopVoicePreferred = CloudSettingsService.shared.stopVoiceOnHeadphonesLoss
                && onBluetoothHeadphonesLost != nil
            routeController.send(.settleTimerFired(outcome: BluetoothSettleOutcome(
                remainingBluetooth: !inputs.isEmpty,
                hasTakeover: hasTakeover,
                stopVoicePreferred: stopVoicePreferred
            )))
            #endif

        case .btHandoffCheck:
            // Only iOS arms it: the capture may start before the Mac has released the AirPods.
            #if os(iOS)
            let idle = !currentRouteHasBluetooth() && !availableBluetoothInputs().isEmpty
            if idle {
                Logger.audioCapture.info("iOS: Bluetooth available but not in use after 3s, restarting audio...")
            }
            routeController.send(.btHandoffCheckFired(idleBluetoothAvailable: idle))
            #endif
        }
    }

    public func audioRouteControllerBluetoothInputUIDs(_ controller: AudioRouteController) -> Set<String> {
        #if os(iOS)
        return Set(availableBluetoothInputs().map(\.uid))
        #else
        return []
        #endif
    }

    // MARK: - Helpers

    private func currentRouteHasBluetooth() -> Bool {
        #if os(iOS)
        return AVAudioSession.sharedInstance().currentRoute.inputs.contains {
            Self.bluetoothPortTypes.contains($0.portType)
        }
        #else
        // The handoff check is an iOS concept: true keeps the table from arming it on macOS.
        return true
        #endif
    }

    /// Name of the current input device, for the audio FSM's debug panel: the route's port on iOS,
    /// the default input device on macOS.
    private func currentInputDeviceName() -> String? {
        #if os(iOS)
        return AVAudioSession.sharedInstance().currentRoute.inputs.first?.portName
        #else
        guard let deviceID = currentDefaultInputDeviceID() else { return nil }
        var address = AudioObjectPropertyAddress(
            mSelector: kAudioObjectPropertyName,
            mScope: kAudioObjectPropertyScopeGlobal,
            mElement: kAudioObjectPropertyElementMain
        )
        var name: Unmanaged<CFString>?
        var size = UInt32(MemoryLayout<Unmanaged<CFString>?>.size)
        let status = AudioObjectGetPropertyData(deviceID, &address, 0, nil, &size, &name)
        guard status == noErr, let cf = name?.takeRetainedValue() else { return nil }
        return cf as String
        #endif
    }

    /// Compact snapshot of the route for the debug events: current input and output and the
    /// available inputs. On macOS only the default input, since listing every HAL device costs more
    /// and adds little.
    func debugRouteDescription() -> String? {
        #if os(iOS)
        let session = AVAudioSession.sharedInstance()
        let route = session.currentRoute
        let inputs = route.inputs.map(\.portName).joined(separator: "+")
        let outputs = route.outputs.map(\.portName).joined(separator: "+")
        let available = (session.availableInputs ?? []).map(\.portName).joined(separator: ", ")
        return "in:\(inputs.isEmpty ? "—" : inputs) out:\(outputs.isEmpty ? "—" : outputs) avail:[\(available)]"
        #else
        guard let name = currentInputDeviceName() else { return nil }
        return "in:\(name)"
        #endif
    }

    /// Resumes the `startRecording()` calls waiting for the start's outcome.
    func resumeStartWaiters() {
        let waiters = startWaiters
        startWaiters = []
        for waiter in waiters {
            waiter.resume()
        }
    }

    /// Tears the engine down and sends `teardownCompleted`, also when there is nothing left to tear
    /// down.
    private func executeEngineTeardown() {
        let capturedPlayer = playerNode
        let capturedTTSPlayer = ttsPlayerNode
        let capturedEngine = audioEngine

        playerNode = nil
        ttsPlayerNode = nil
        readyToneBuffer = nil
        sentToneBuffer = nil
        toolToneBuffer = nil
        sessionDoneToneBuffer = nil
        toneFormat = nil
        audioEngine = nil
        audioConverter = nil
        isTTSPlaying = false
        ttsPlaybackCut = true
        isRecording = false

        stopAnalyzer()

        // On the serial audio queue: `stop()` and `removeTap()` on a dying Bluetooth device can
        // hold the HAL's locks for seconds. The captured references keep the objects alive until
        // then.
        audioEngineQueue.async { [weak self] in
            capturedPlayer?.stop()
            capturedTTSPlayer?.stop()
            if let engine = capturedEngine {
                engine.inputNode.removeTap(onBus: 0)
                if let player = capturedPlayer {
                    engine.detach(player)
                }
                if let ttsPlayer = capturedTTSPlayer {
                    engine.detach(ttsPlayer)
                }
                engine.stop()
            }
            DispatchQueue.main.async {
                self?.routeController.send(.teardownCompleted)
            }
        }
    }
}
