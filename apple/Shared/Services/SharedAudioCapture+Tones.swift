// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.
//
// Feedback tones played through the engine's player node.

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

    // MARK: - Feedback Tone Playback (via AVAudioPlayerNode)

    /// Playback nodes and buffers, prepared before building the graph.
    struct TonePlaybackResources {
        let player: AVAudioPlayerNode
        let ttsPlayer: AVAudioPlayerNode
        let format: AVAudioFormat
        let ready: AVAudioPCMBuffer?
        let sent: AVAudioPCMBuffer?
        let tool: AVAudioPCMBuffer?
        let processing: AVAudioPCMBuffer?
        let reconnect: AVAudioPCMBuffer?
        let sessionDone: AVAudioPCMBuffer?
        let listeningClosed: AVAudioPCMBuffer?
        let wake: AVAudioPCMBuffer?
    }

    /// Creates the playback nodes and the tone buffers. Only CPU work, no HAL.
    func makeTonePlaybackResources() -> TonePlaybackResources? {
        guard let format = AVAudioFormat(
            commonFormat: .pcmFormatFloat32,
            sampleRate: 44100,
            channels: 1,
            interleaved: false
        ) else {
            Logger.audioCapture.error("Could not create tone format")
            return nil
        }

        return TonePlaybackResources(
            player: AVAudioPlayerNode(),
            ttsPlayer: AVAudioPlayerNode(),
            format: format,
            ready: generateToneBuffer(
                frequencies: FeedbackToneConfig.readyToneFrequencies,
                duration: FeedbackToneConfig.readyToneDuration,
                volume: FeedbackToneConfig.toneVolume,
                format: format
            ),
            sent: generateToneBuffer(
                frequencies: FeedbackToneConfig.sentToneFrequencies,
                duration: FeedbackToneConfig.sentToneDuration,
                volume: FeedbackToneConfig.toneVolume,
                format: format
            ),
            tool: generateToneBuffer(
                frequencies: [FeedbackToneConfig.toolToneFrequency],
                duration: FeedbackToneConfig.toolToneDuration,
                volume: FeedbackToneConfig.toolToneVolume,
                format: format
            ),
            processing: generateToneBuffer(
                frequencies: FeedbackToneConfig.processingToneFrequencies,
                duration: FeedbackToneConfig.processingToneDuration,
                volume: FeedbackToneConfig.processingToneVolume,
                format: format
            ),
            reconnect: generateToneBuffer(
                frequencies: FeedbackToneConfig.reconnectToneFrequencies,
                duration: FeedbackToneConfig.reconnectToneDuration,
                volume: FeedbackToneConfig.reconnectToneVolume,
                format: format
            ),
            sessionDone: generateToneBuffer(
                frequencies: FeedbackToneConfig.sessionDoneToneFrequencies,
                duration: FeedbackToneConfig.sessionDoneToneDuration,
                volume: FeedbackToneConfig.sessionDoneToneVolume,
                format: format
            ),
            listeningClosed: generateToneBuffer(
                frequencies: FeedbackToneConfig.listeningClosedToneFrequencies,
                duration: FeedbackToneConfig.listeningClosedToneDuration,
                volume: FeedbackToneConfig.listeningClosedToneVolume,
                format: format
            ),
            wake: generateSilenceBuffer(duration: 0.30, format: format)
        )
    }

    /// A buffer with a sequence of tones; `duration` is the length of each, in seconds.
    private func generateToneBuffer(frequencies: [Double], duration: Double, volume: Float, format: AVAudioFormat) -> AVAudioPCMBuffer? {
        let sampleRate = format.sampleRate
        let samplesPerTone = Int(sampleRate * duration)
        let totalSamples = samplesPerTone * frequencies.count

        guard let buffer = AVAudioPCMBuffer(pcmFormat: format, frameCapacity: AVAudioFrameCount(totalSamples)) else {
            return nil
        }
        buffer.frameLength = AVAudioFrameCount(totalSamples)

        guard let channelData = buffer.floatChannelData?[0] else { return nil }

        for (index, frequency) in frequencies.enumerated() {
            let startSample = index * samplesPerTone
            for i in 0..<samplesPerTone {
                let t = Double(i) / sampleRate
                let envelope = sin(Double.pi * Double(i) / Double(samplesPerTone))
                let sample = sin(2.0 * Double.pi * frequency * t) * envelope
                channelData[startSample + i] = Float(sample) * volume
            }
        }

        return buffer
    }

    /// Noise too low to hear, which wakes up a Bluetooth output.
    private func generateSilenceBuffer(duration: Double, format: AVAudioFormat) -> AVAudioPCMBuffer? {
        let sampleRate = format.sampleRate
        let totalSamples = Int(sampleRate * duration)

        guard let buffer = AVAudioPCMBuffer(pcmFormat: format, frameCapacity: AVAudioFrameCount(totalSamples)) else {
            return nil
        }
        buffer.frameLength = AVAudioFrameCount(totalSamples)

        guard let channelData = buffer.floatChannelData?[0] else { return nil }

        for i in 0..<totalSamples {
            channelData[i] = Float.random(in: -0.001...0.001)
        }

        return buffer
    }

    /// "Ready to listen" (ascending).
    public func playReadyTone() {
        playToneBuffer(readyToneBuffer, volume: cloud.feedbackVolume)
    }

    /// "Ready to listen"; `completion` runs once it has played (or at once when it cannot).
    public func playReadyTone(completion: @escaping () -> Void) {
        playToneBuffer(readyToneBuffer, volume: cloud.feedbackVolume, completion: completion)
    }

    /// "Message sent" (descending).
    public func playSentTone() {
        playToneBuffer(sentToneBuffer, volume: cloud.feedbackVolume)
    }

    /// "Tool running" (click).
    public func playToolTone() {
        playToneBuffer(toolToneBuffer, volume: cloud.toolVolume)
    }

    /// "Processing" (low pulses).
    public func playProcessingTone() {
        playToneBuffer(processingToneBuffer, volume: cloud.processingVolume)
    }

    /// "Reconnecting" (two descending notes).
    public func playReconnectTone() {
        playToneBuffer(reconnectToneBuffer, volume: cloud.feedbackVolume)
    }

    /// "A background session has finished" (high bell).
    public func playSessionDoneTone() {
        playToneBuffer(sessionDoneToneBuffer, volume: cloud.feedbackVolume)
    }

    /// Listening closed by the agent; `completion` runs once it has played
    /// (or at once when there is no engine to play it).
    public func playListeningClosedTone(completion: @escaping () -> Void) {
        playToneBuffer(listeningClosedToneBuffer, volume: cloud.feedbackVolume, completion: completion)
    }

    // MARK: - Tone Playback

    /// Plays a tone on `playerNode`. Without a running engine it only calls `completion`.
    private func playToneBuffer(_ buffer: AVAudioPCMBuffer?, volume: Float = 1.0, completion: (() -> Void)? = nil) {
        if buffer == nil {
            Logger.audioCapture.debug("playToneBuffer: buffer is nil")
        }
        if playerNode == nil {
            Logger.audioCapture.debug("playToneBuffer: playerNode is nil")
        }
        if audioEngine?.isRunning != true {
            let engineRunning = audioEngine?.isRunning ?? false
            Logger.audioCapture.debug("playToneBuffer: audioEngine not running (isRunning=\(engineRunning))")
        }

        guard let buffer = buffer,
              let player = playerNode,
              audioEngine?.isRunning == true else {
            Logger.audioCapture.debug("playToneBuffer: skipping playback, calling completion")
            completion?()
            return
        }

        Logger.audioCapture.debug("playToneBuffer: playing tone")

        let isFirstTone = !hasPlayedFirstTone
        let wakeBuffer = bluetoothWakeBuffer
        hasPlayedFirstTone = true

        toneQueue.async { [weak self] in
            guard let self = self else { return }

            player.volume = volume

            let needsWakeBuffer = isFirstTone && self.isOutputDeviceBluetooth()

            if needsWakeBuffer, let wakeBuffer = wakeBuffer {
                Logger.audioCapture.debug("Bluetooth detected - playing wake buffer first")
                player.scheduleBuffer(wakeBuffer, at: nil, options: .interrupts, completionCallbackType: .dataPlayedBack) { _ in
                    Logger.audioCapture.debug("Wake buffer finished, scheduling tone")
                    player.scheduleBuffer(buffer, at: nil, options: [], completionCallbackType: .dataPlayedBack) { _ in
                        DispatchQueue.main.async {
                            completion?()
                        }
                    }
                }
            } else {
                player.scheduleBuffer(buffer, at: nil, options: .interrupts, completionCallbackType: .dataPlayedBack) { _ in
                    DispatchQueue.main.async {
                        completion?()
                    }
                }
            }
        }
    }

    private nonisolated func isOutputDeviceBluetooth() -> Bool {
        #if os(iOS)
        let route = AVAudioSession.sharedInstance().currentRoute
        for output in route.outputs {
            if output.portType == .bluetoothA2DP ||
               output.portType == .bluetoothHFP ||
               output.portType == .bluetoothLE {
                Logger.audioCapture.debug("iOS: Output is Bluetooth (\(output.portType.rawValue))")
                return true
            }
        }
        return false
        #elseif os(macOS)
        return isOutputDeviceBluetoothMacOS()
        #endif
    }

    #if os(macOS)
    private nonisolated func isOutputDeviceBluetoothMacOS() -> Bool {
        var deviceID = AudioDeviceID()
        var size = UInt32(MemoryLayout<AudioDeviceID>.size)

        var address = AudioObjectPropertyAddress(
            mSelector: kAudioHardwarePropertyDefaultOutputDevice,
            mScope: kAudioObjectPropertyScopeGlobal,
            mElement: kAudioObjectPropertyElementMain
        )

        let status = AudioObjectGetPropertyData(
            AudioObjectID(kAudioObjectSystemObject),
            &address,
            0,
            nil,
            &size,
            &deviceID
        )

        guard status == noErr else { return false }

        var transportType: UInt32 = 0
        size = UInt32(MemoryLayout<UInt32>.size)

        address = AudioObjectPropertyAddress(
            mSelector: kAudioDevicePropertyTransportType,
            mScope: kAudioObjectPropertyScopeGlobal,
            mElement: kAudioObjectPropertyElementMain
        )

        let transportStatus = AudioObjectGetPropertyData(
            deviceID,
            &address,
            0,
            nil,
            &size,
            &transportType
        )

        guard transportStatus == noErr else { return false }

        let isBluetooth = transportType == kAudioDeviceTransportTypeBluetooth ||
                          transportType == kAudioDeviceTransportTypeBluetoothLE

        if isBluetooth {
            Logger.audioCapture.debug("macOS: Output device is Bluetooth")
        }

        return isBluetooth
    }
    #endif
}
