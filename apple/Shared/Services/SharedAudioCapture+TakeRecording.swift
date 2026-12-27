// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.
//
// Recording of takes: the mic and the agent's output (called "koe" here: its voice and the tones),
// written while a take is open (see RealtimeAudioMixer.swift).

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

    // MARK: - Output Recording

    /// Forwards each microphone buffer to `onOutput` while a take is open, with no voice filter: a
    /// take keeps all the ambient sound. While TTS plays through a speaker the buffer is ducked
    /// first, or the agent's voice, picked up by the microphone, would be heard as an echo over its
    /// own clean track. Used only from the input tap's thread.
    ///
    /// The host time is `mach_absolute_time()` on arrival, not the tap's `AVAudioTime.hostTime`,
    /// which can come invalid on a real device (`isHostTimeValid` false). It is the same clock
    /// ReplayKit uses (`CMClockGetHostTimeClock()`), so both can be aligned.
    final class MicSegmentForwarder {
        var onOutput: (AVAudioPCMBuffer, UInt64) -> Void
        private let isTTSPlaying: () -> Bool
        private let outputCanLeakIntoMic: () -> Bool

        init(
            isTTSPlaying: @escaping () -> Bool,
            outputCanLeakIntoMic: @escaping () -> Bool,
            onOutput: @escaping (AVAudioPCMBuffer, UInt64) -> Void
        ) {
            self.isTTSPlaying = isTTSPlaying
            self.outputCanLeakIntoMic = outputCanLeakIntoMic
            self.onOutput = onOutput
        }

        /// Gain during TTS. It attenuates instead of silencing, so the ambient sound does not
        /// vanish during a long reply. This is not echo cancellation: a fainter echo can remain,
        /// and only headphones remove it all.
        private static let ttsDuckGain: Float = 0.32 // about -10 dB

        /// Length of the duck's ramp. A gain that changes from one buffer to the next is heard as a
        /// sharp cut in the ambient sound.
        private static let duckRampSeconds: Float = 0.25
        /// Gain of the previous buffer's last sample, where the next ramp starts. Used only from
        /// the tap's thread.
        private var currentDuckGain: Float = 1

        func append(_ buffer: AVAudioPCMBuffer) {
            // The live stream takes the microphone even with no take open.
            let streamMic = SessionVideoRecordingHook.streamMic
            guard SharedAudioCapture.hasOpenSegment || streamMic != nil else { return }
            guard let copy = Self.copy(buffer) else { return }
            // Only when the output is a speaker the microphone can hear: with headphones there is
            // no echo to avoid.
            let target: Float = (isTTSPlaying() && outputCanLeakIntoMic()) ? Self.ttsDuckGain : 1
            if target != currentDuckGain || currentDuckGain != 1 {
                currentDuckGain = Self.applyDuckRamp(copy, from: currentDuckGain, to: target)
            }
            let hostTime = mach_absolute_time()
            if SharedAudioCapture.hasOpenSegment {
                onOutput(copy, hostTime)
            }
            streamMic?(copy, hostTime)
        }

        /// The output tap uses it too: a tap's buffer is only valid during its block, and the video
        /// pipeline queues it.
        static func copy(_ buffer: AVAudioPCMBuffer) -> AVAudioPCMBuffer? {
            AudioTapPipeline.copy(buffer)
        }

        /// Applies the duck sample by sample, sliding from `from` to `target` at the pace of
        /// `duckRampSeconds`. The ramp spans several buffers if needed (4096 frames at 48 kHz are
        /// about 85 ms). Returns the gain it ended with, where the next buffer starts.
        private static func applyDuckRamp(_ buffer: AVAudioPCMBuffer, from: Float, to target: Float) -> Float {
            guard let data = buffer.floatChannelData, buffer.frameLength > 0 else { return from }
            let frameCount = Int(buffer.frameLength)
            let step = 1 / (duckRampSeconds * Float(buffer.format.sampleRate))
            var finalGain = from
            for channel in 0..<Int(buffer.format.channelCount) {
                var gain = from
                let samples = data[channel]
                for i in 0..<frameCount {
                    if gain < target {
                        gain = min(gain + step, target)
                    } else if gain > target {
                        gain = max(gain - step, target)
                    }
                    samples[i] *= gain
                }
                finalGain = gain
            }
            return finalGain
        }
    }

    /// Recording mode is on for the current voice conversation (`AppState.isRecordingModeActive`),
    /// until voice mode ends. It decides whether the engine installs the recording taps when it
    /// starts or restarts, so that a take can open at any later moment without touching the engine.
    /// Whether a take is open now is `hasOpenSegment`. Written on main by ActionDispatcher and the
    /// voice adapter, read on the audio engine queue and the tap threads: it lives in `takeFlags`.
    public nonisolated static var recordingModeArmed: Bool {
        get { takeFlags.withLock { $0.recordingModeArmed } }
        set { takeFlags.withLock { $0.recordingModeArmed = newValue } }
    }

    /// True while a take is open (between `startRecordingSegment` and
    /// `stopRecordingSegment`). Unlike `recordingModeArmed`, which lasts the
    /// whole conversation, it only survives engine restarts (a route change),
    /// so the take is reopened on the new engine instead of losing the rest.
    /// Read on every mic buffer from the tap thread.
    nonisolated static var hasOpenSegment: Bool {
        get { takeFlags.withLock { $0.hasOpenSegment } }
        set { takeFlags.withLock { $0.hasOpenSegment = newValue } }
    }

    /// Clears `hasOpenSegment` and says whether it was set, in one step, so
    /// two closers (main and the engine queue) never both finalize a take.
    nonisolated static func closeOpenSegment() -> Bool {
        takeFlags.withLock { flags in
            defer { flags.hasOpenSegment = false }
            return flags.hasOpenSegment
        }
    }

    nonisolated struct TakeFlags: Sendable {
        var recordingModeArmed = false
        var hasOpenSegment = false
    }

    /// The take's static state, shared by main, `audioEngineQueue` and the
    /// real-time tap threads. An unfair lock, as in
    /// `SessionVideoRecordingHook`: uncontended it costs nanoseconds per
    /// buffer, and it donates priority if the audio thread holds it.
    nonisolated static let takeFlags = OSAllocatedUnfairLock(initialState: TakeFlags())


    /// In recording mode, installs a tap on the main mixer that delivers everything that plays
    /// (TTS, tones and the silences between). It is installed once per engine start; where each
    /// buffer goes is decided per call.
    nonisolated func installOutputRecordingTapIfArmed(on engine: AVAudioEngine) {
        guard Self.recordingModeArmed else {
            recordingOutputFormat = nil
            return
        }
        let format = engine.mainMixerNode.outputFormat(forBus: 0)
        engine.mainMixerNode.installTap(onBus: 0, bufferSize: 4096, format: format) { [weak self] buffer, _ in
            // Copied before handing it over: a tap's buffer is only valid during this block, and
            // the video pipeline queues it.
            guard let copy = MicSegmentForwarder.copy(buffer) else { return }
            // Not the tap's `AVAudioTime`, for the reason given in `MicSegmentForwarder`.
            let hostTime = mach_absolute_time()
            if let appendKoe = SessionVideoRecordingHook.appendKoe {
                appendKoe(copy, hostTime)
            } else {
                self?.currentTakeWriter?.submitKoe(copy)
            }
            SessionVideoRecordingHook.streamKoe?(copy, hostTime)
        }
        recordingOutputFormat = format
    }

    /// Opens a take on the running engine, without touching the engine or its taps. Called when a
    /// take starts (`startRecordingSegment`) and when the engine is restarted with a take open. It
    /// sets `hasOpenSegment` before checking the formats: if the engine is still starting, this
    /// call does nothing more, and `startEngine`, on the same serial queue, opens the take once the
    /// formats are known.
    ///
    /// With a video pipeline registered (`SessionVideoRecordingHook.appendMic`) no writer is
    /// created here: that pipeline (iOS/Services/SessionVideoRecorder.swift) receives the buffers
    /// through the hooks and writes them itself, with or without video.
    nonisolated func openNewSegmentFiles() {
        Self.hasOpenSegment = true
        guard let tapFormat = recordingTapFormat, let outputFormat = recordingOutputFormat else { return }
        // After an engine restart the writer of the open take is still running. An AVAssetWriter
        // needs `finishWriting()` to leave a valid file, so it is finished as a take of its own.
        if let previous = takeCurrentWriter() {
            // From main, as every other take is closed: it asks UIKit for background time.
            Task { @MainActor in SessionRecordingMixer.finalizeAudioOnlyTake(previous) }
        }
        guard SessionVideoRecordingHook.appendMic == nil else { return }
        let stamp = TakeStamp.string()
        currentTakeWriter = try? TakeAudioOnlyWriter(stamp: stamp, micFormat: tapFormat, koeFormat: outputFormat)
    }

    /// Opens a take in the current voice conversation, at any time. Does nothing outside recording
    /// mode.
    public func startRecordingSegment() {
        guard Self.recordingModeArmed else { return }
        audioEngineQueue.async { [weak self] in
            self?.openNewSegmentFiles()
        }
        // The take keeps the ambient sound even with the mic muted (`systemInputMuted`).
        applyInputMute(takeOpen: true)
    }

    /// Closes the open take, if any, and exports it without waiting for the voice conversation to
    /// end, so one conversation can hold several takes. Safe to call with none open. A take the
    /// video pipeline is writing is closed apart, with
    /// `SessionVideoRecordingHook.recorder?.stopRecording()`.
    public func stopRecordingSegment() {
        guard Self.closeOpenSegment() else { return }
        applyInputMute(takeOpen: false)
        guard let writer = takeCurrentWriter() else { return }
        SessionRecordingMixer.finalizeAudioOnlyTake(writer)
    }
}
