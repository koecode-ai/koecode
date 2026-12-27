// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.
//
// Playback of the agent's speech (TTS) on its own player node.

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

extension SharedAudioCapture {

    // MARK: - TTS Audio Playback (via AVAudioPlayerNode)


    /// Ends the current TTS playback exactly once: the completion or the safety timeout, whichever
    /// comes first. The other is ignored.
    private func finishTTSPlayback(generation: Int, timedOut: Bool = false, completion: @escaping @Sendable (Bool) -> Void) {
        guard generation == ttsPlaybackGeneration, !ttsPlaybackCompleted else { return }
        ttsPlaybackCompleted = true

        if timedOut {
            // `.dataPlayedBack` never came (a device change killed the engine). Release the
            // pipeline so that TTS does not queue forever, and the temporary engine if it was the
            // one playing.
            Logger.audioCapture.warning("TTS playback completion never fired — releasing pipeline via timeout")
            ViewDebugRelay.emit(fsm: "tts", from: "playing", event: "watchdog", to: "released")
            if playbackOnlyEngine != nil {
                let pbPlayer = playbackOnlyPlayer
                let pbEngine = playbackOnlyEngine
                playbackOnlyPlayer = nil
                playbackOnlyEngine = nil
                DispatchQueue.global(qos: .utility).async {
                    pbPlayer?.stop()
                    pbEngine?.stop()
                }
            }
        }

        isTTSPlaying = false
        completion(!timedOut && !ttsPlaybackCut)
    }

    /// Plays TTS audio through the engine's TTS node, or through a temporary playback-only engine
    /// when the main one is not running.
    /// - Parameters:
    ///   - buffer: synthesized audio (Float32, any sample rate)
    ///   - volume: playback volume (1.5 by default, as a boost)
    ///   - completion: called when the playback ends, with whether it sounded to its end
    public func playTTSAudio(_ buffer: AVAudioPCMBuffer, volume: Float = 1.5, completion: @escaping @Sendable (Bool) -> Void) {
        ttsPlaybackGeneration += 1
        ttsPlaybackCompleted = false
        ttsPlaybackCut = false
        let generation = ttsPlaybackGeneration

        // If the engine dies mid-playback the completion is lost: after the buffer's duration plus
        // a margin, this clears `isTTSPlaying` and unblocks the TTS queue.
        let bufferDuration = Double(buffer.frameLength) / max(buffer.format.sampleRate, 1)
        DispatchQueue.main.asyncAfter(deadline: .now() + bufferDuration + 3.0) { [weak self] in
            self?.finishTTSPlayback(generation: generation, timedOut: true, completion: completion)
        }

        guard let ttsPlayer = ttsPlayerNode,
              let engine = audioEngine,
              engine.isRunning,
              routeController.state != .restarting else {
            startPlaybackOnlyEngine(buffer: buffer, volume: volume, generation: generation, completion: completion)
            return
        }

        isTTSPlaying = true

        // Engine work goes to the audio queue: reading the output format is a HAL call that can
        // block during a device change, and `disconnectNodeOutput` on an engine being reconfigured
        // raises an NSException (-10868). `isRunning` is checked again there because it can change
        // while waiting.
        audioEngineQueue.async { [weak self] in
            // The node is reconnected if the buffer's format changed; the engine converts the
            // sample rate.
            let hwFormat = engine.outputNode.outputFormat(forBus: 0)
            guard hwFormat.sampleRate > 0 && hwFormat.channelCount > 0, engine.isRunning else {
                Logger.audioCapture.warning("TTS: hardware format invalid (device change?) — using temp engine")
                DispatchQueue.main.async { [weak self] in
                    guard let self = self else {
                        completion(false)
                        return
                    }
                    self.startPlaybackOnlyEngine(buffer: buffer, volume: volume, generation: generation, completion: completion)
                }
                return
            }

            let currentFormat = engine.outputConnectionPoints(for: ttsPlayer, outputBus: 0).first
            if currentFormat == nil || ttsPlayer.outputFormat(forBus: 0).sampleRate != buffer.format.sampleRate {
                engine.disconnectNodeOutput(ttsPlayer)
                engine.connect(ttsPlayer, to: engine.mainMixerNode, format: buffer.format)
                Logger.audioCapture.debug("TTS node reconnected with format: \(buffer.format)")
            }

            ttsPlayer.volume = volume
            if !ttsPlayer.isPlaying {
                ttsPlayer.play()
            }
            ttsPlayer.scheduleBuffer(buffer, at: nil, options: [], completionCallbackType: .dataPlayedBack) { _ in
                DispatchQueue.main.async { [weak self] in
                    self?.finishTTSPlayback(generation: generation, completion: completion)
                }
            }
        }
    }

    /// Stops TTS at once.
    public func stopTTSPlayback() {
        // Invalidate the pending completions: whoever calls stop handles its own state, and a
        // completion flushed by `node.stop()` that arrives after a new `speak()` would mark it as
        // finished (and the open microphone would hear the TTS).
        ttsPlaybackGeneration += 1
        ttsPlaybackCompleted = true

        // On the audio queue: `stop()` waits for the render thread and can block if the HAL is in a
        // bad state. `play()` on a stopped engine raises an NSException, hence the `isRunning`
        // check.
        if let ttsPlayer = ttsPlayerNode {
            let engine = audioEngine
            audioEngineQueue.async {
                ttsPlayer.stop()
                if engine?.isRunning == true {
                    // Ready for the next `scheduleBuffer`.
                    ttsPlayer.play()
                }
            }
        }

        // In the background: `engine.stop()` can hang if the HAL is overloaded.
        let pbPlayer = playbackOnlyPlayer
        let pbEngine = playbackOnlyEngine
        playbackOnlyPlayer = nil
        playbackOnlyEngine = nil
        if pbPlayer != nil || pbEngine != nil {
            DispatchQueue.global(qos: .utility).async {
                pbPlayer?.stop()
                pbEngine?.stop()
            }
        }

        isTTSPlaying = false
    }

    /// Starts a temporary engine without input that plays TTS when the main one cannot.
    private func startPlaybackOnlyEngine(buffer: AVAudioPCMBuffer, volume: Float, generation: Int, completion: @escaping @Sendable (Bool) -> Void) {
        // With voice mode active (capturing, restarting or suspended) the session is already
        // `.playAndRecord`: switching it to `.playback` mid-restart would destroy the recording
        // route and cause a spurious `categoryChange`.
        #if os(iOS)
        let voiceSessionActive = routeController.state.isActive
        #endif

        ttsQueue.async { [weak self] in
            guard let self = self else {
                DispatchQueue.main.async { completion(false) }
                return
            }

            let engine = AVAudioEngine()
            let player = AVAudioPlayerNode()

            engine.attach(player)
            // With the buffer's format: the engine converts it.
            engine.connect(player, to: engine.mainMixerNode, format: buffer.format)

            do {
                #if os(iOS)
                if !voiceSessionActive {
                    let session = AVAudioSession.sharedInstance()
                    try session.setCategory(.playback, mode: .default)
                    try session.setActive(true)
                }
                #endif

                engine.prepare()
                try engine.start()
                player.play()

                DispatchQueue.main.async {
                    self.playbackOnlyEngine = engine
                    self.playbackOnlyPlayer = player
                    self.isTTSPlaying = true
                    self.ttsPlaybackCut = false
                }

                player.volume = volume
                player.scheduleBuffer(buffer, at: nil, options: [], completionCallbackType: .dataPlayedBack) { [weak self] _ in
                    // In the background: `engine.stop()` can hang if the HAL is in a bad state. The
                    // captured references keep the engine alive until it returns.
                    DispatchQueue.global(qos: .utility).async {
                        player.stop()
                        engine.stop()
                    }
                    DispatchQueue.main.async { [weak self] in
                        guard let self = self else {
                            completion(false)
                            return
                        }
                        // A newer temporary engine may already hold these references, since this
                        // completion can arrive late.
                        if self.playbackOnlyEngine === engine {
                            self.playbackOnlyEngine = nil
                            self.playbackOnlyPlayer = nil
                        }
                        self.finishTTSPlayback(generation: generation, completion: completion)
                    }
                }
            } catch {
                Logger.audioCapture.error("Playback-only engine error: \(error, privacy: .public)")
                DispatchQueue.main.async { [weak self] in
                    guard let self = self else {
                        completion(false)
                        return
                    }
                    self.ttsPlaybackCut = true
                    self.finishTTSPlayback(generation: generation, completion: completion)
                }
            }
        }
    }
}
