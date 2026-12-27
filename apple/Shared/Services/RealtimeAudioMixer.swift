// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.
//
// Mixes the microphone and the agent's output ("koe": its voice and the tones) in real time and
// writes the result compressed (AAC).
//
// Pieces of this file:
// - CausalLevelingGain: gain that brings the microphone to the agent's level, from running averages.
// - MonoDownmixConverter: converts any input format to mono at the target sample rate, keeping
//   state across calls (streaming).
// - PCMSampleBufferFactory: AVAudioPCMBuffer -> CMSampleBuffer bridge, to feed an audio
//   AVAssetWriterInput with PCM and let it encode to AAC.
// - SimpleAudioMixer: the mix itself, for audio-only takes, the single audio track of overlay takes
//   and the RTMP stream. It pairs by accumulated samples at the output rate, not by buffer arrival:
//   both sources come from the same AVAudioEngine, so their content is aligned by position, but
//   their taps can have different sample rates (AirPods over HFP at 16-24 kHz, output at 44.1 or
//   48 kHz). Pairing buffer to buffer would then drift, with silences in the agent's voice and
//   queues that keep growing.
// - TakeAudioOnlyWriter: SimpleAudioMixer plus an audio-only AVAssetWriter, to produce
//   <stamp>-mix.m4a in one pass. Used when a take has no video: no video pipeline is registered, or
//   the iOS one never got a frame.

@preconcurrency import AVFoundation
import Accelerate
import CoreMedia
import Foundation
import os

// MARK: - Causal Leveling

/// Levels the microphone's gain with moving averages of both RMS values, counting only samples
/// above a threshold. It matches the RMS with a peak headroom limit and a floor of 1x: it never
/// attenuates the microphone.
nonisolated final class CausalLevelingGain {
    private static let voiceThreshold: Float = 0.001
    /// Weight of the new value in the exponential moving average. Low on purpose: a window of a few
    /// seconds adapts within a take without reacting to each buffer.
    private let newSampleWeight: Float = 0.05

    private var micRMS: Float = 0
    private var koeRMS: Float = 0
    private var micPeak: Float = 0

    func update(micMono: AVAudioPCMBuffer?, koe: AVAudioPCMBuffer?) {
        if let micMono, let stats = Self.stats(micMono) {
            micRMS = micRMS == 0 ? stats.rms : (1 - newSampleWeight) * micRMS + newSampleWeight * stats.rms
            micPeak = max(micPeak * 0.995, stats.peak)
        }
        if let koe, let stats = Self.stats(koe) {
            koeRMS = koeRMS == 0 ? stats.rms : (1 - newSampleWeight) * koeRMS + newSampleWeight * stats.rms
        }
    }

    var micGain: Float {
        guard micRMS > 0, koeRMS > 0, micPeak > 0 else { return 1 }
        return max(min(koeRMS / micRMS, 0.95 / micPeak), 1)
    }

    private static func stats(_ buffer: AVAudioPCMBuffer) -> (rms: Float, peak: Float)? {
        guard let data = buffer.floatChannelData, buffer.frameLength > 0 else { return nil }
        var sumSquares: Double = 0
        var voiced: Double = 0
        var peak: Float = 0
        for channel in 0..<Int(buffer.format.channelCount) {
            let samples = data[channel]
            for i in 0..<Int(buffer.frameLength) {
                let value = abs(samples[i])
                if value > voiceThreshold {
                    sumSquares += Double(value * value)
                    voiced += 1
                }
                if value > peak { peak = value }
            }
        }
        guard voiced > 0 else { return (0, peak) }
        return (Float((sumSquares / voiced).squareRoot()), peak)
    }
}

// MARK: - Mono Conversion

/// Converts buffers to mono Float32 at the target sample rate, with one AVAudioConverter that keeps
/// its state for the whole take.
nonisolated final class MonoDownmixConverter {
    private let converter: AVAudioConverter
    let targetFormat: AVAudioFormat
    /// Lets the owner notice that the input format changed mid-take (engine restarted by a route
    /// change) and make a new converter, since this one would no longer convert anything.
    let sourceFormat: AVAudioFormat

    init?(from sourceFormat: AVAudioFormat, targetSampleRate: Double) {
        guard let targetFormat = AVAudioFormat(standardFormatWithSampleRate: targetSampleRate, channels: 1),
              let converter = AVAudioConverter(from: sourceFormat, to: targetFormat) else { return nil }
        self.converter = converter
        self.targetFormat = targetFormat
        self.sourceFormat = sourceFormat
    }

    /// Converts one buffer. The output can have fewer or more frames than the input, so the
    /// capacity is generous and the output's `frameLength` is the one that counts.
    func convert(_ buffer: AVAudioPCMBuffer) -> AVAudioPCMBuffer? {
        var provided = false
        let inputBlock: AVAudioConverterInputBlock = { _, outStatus in
            if provided {
                outStatus.pointee = .noDataNow
                return nil
            }
            provided = true
            outStatus.pointee = .haveData
            return buffer
        }
        let ratio = targetFormat.sampleRate / buffer.format.sampleRate
        let capacity = AVAudioFrameCount(Double(buffer.frameLength) * ratio + 16)
        guard let output = AVAudioPCMBuffer(pcmFormat: targetFormat, frameCapacity: capacity) else { return nil }
        var error: NSError?
        let status = converter.convert(to: output, error: &error, withInputFrom: inputBlock)
        guard status != .error, output.frameLength > 0 else { return nil }
        return output
    }
}

// MARK: - Bridge to CMSampleBuffer

nonisolated enum PCMSampleBufferFactory {
    /// Wraps an AVAudioPCMBuffer as a PCM CMSampleBuffer with the given PTS. The AVAssetWriterInput
    /// does the AAC encoding.
    static func makeSampleBuffer(pcmBuffer: AVAudioPCMBuffer, presentationTime: CMTime) -> CMSampleBuffer? {
        var formatDescription: CMAudioFormatDescription?
        var asbd = pcmBuffer.format.streamDescription.pointee
        var status = CMAudioFormatDescriptionCreate(
            allocator: kCFAllocatorDefault,
            asbd: &asbd,
            layoutSize: 0,
            layout: nil,
            magicCookieSize: 0,
            magicCookie: nil,
            extensions: nil,
            formatDescriptionOut: &formatDescription
        )
        guard status == noErr, let formatDescription else { return nil }

        var timing = CMSampleTimingInfo(
            duration: CMTime(value: 1, timescale: Int32(pcmBuffer.format.sampleRate)),
            presentationTimeStamp: presentationTime,
            decodeTimeStamp: .invalid
        )

        var sampleBuffer: CMSampleBuffer?
        status = CMSampleBufferCreate(
            allocator: kCFAllocatorDefault,
            dataBuffer: nil,
            dataReady: false,
            makeDataReadyCallback: nil,
            refcon: nil,
            formatDescription: formatDescription,
            sampleCount: CMItemCount(pcmBuffer.frameLength),
            sampleTimingEntryCount: 1,
            sampleTimingArray: &timing,
            sampleSizeEntryCount: 0,
            sampleSizeArray: nil,
            sampleBufferOut: &sampleBuffer
        )
        guard status == noErr, let sampleBuffer else { return nil }

        status = CMSampleBufferSetDataBufferFromAudioBufferList(
            sampleBuffer,
            blockBufferAllocator: kCFAllocatorDefault,
            blockBufferMemoryAllocator: kCFAllocatorDefault,
            flags: 0,
            bufferList: pcmBuffer.mutableAudioBufferList
        )
        guard status == noErr else { return nil }
        return sampleBuffer
    }
}

// MARK: - Mix

/// Causal mixer of microphone and agent output. It uses no clocks or timestamps: both inputs are
/// converted to the output format and mixed as far as both have samples, so different buffer
/// cadences do not unbalance it (see the file header).
nonisolated final class SimpleAudioMixer: @unchecked Sendable {
    /// Called from `submitMic`, `submitKoe` and `flush` with `lock` held, possibly on any of the
    /// real-time audio threads.
    var onMixed: ((AVAudioPCMBuffer) -> Void) = { _ in }

    /// Protects the accumulators: `submitMic` and `submitKoe` come from different taps, not
    /// necessarily on the same thread, and mutating a Swift array from two threads corrupts memory.
    /// The critical section is short enough for real time.
    private let lock = NSLock()
    /// Microphone samples waiting for a pair, already mono at the output rate.
    private var micPending: [Float] = []
    /// Agent samples waiting for a pair, one array per output channel, all of the same length.
    private var koePending: [[Float]]
    private let micDownmix: MonoDownmixConverter?
    private let gain = CausalLevelingGain()
    let koeFormat: AVAudioFormat

    /// Safety limit, in frames: if one source stops (the microphone's tap dies in a route change)
    /// the other must not pile up. Beyond it, the excess is mixed with silence instead of being
    /// dropped. 2 s at the output rate, far above the normal transient offset (under 0.2 s).
    private let maxPendingFrames: Int
    /// Threshold of the diagnostic log, doubled each time to log only a few times per take. It
    /// starts below the limit, to show the imbalance while it grows.
    private var nextPendingLogThreshold: Int
    /// Total frames mixed without a pair because of the limit, with its own doubling log threshold.
    private var overflowFrames = 0
    private var nextOverflowLogThreshold: Int

    init(micFormat: AVAudioFormat, koeFormat: AVAudioFormat) {
        self.koeFormat = koeFormat
        self.micDownmix = MonoDownmixConverter(from: micFormat, targetSampleRate: koeFormat.sampleRate)
        koePending = Array(repeating: [], count: Int(koeFormat.channelCount))
        maxPendingFrames = Int(koeFormat.sampleRate * 2)
        nextPendingLogThreshold = Int(koeFormat.sampleRate)
        nextOverflowLogThreshold = Int(koeFormat.sampleRate * 4)
    }

    func submitMic(_ buffer: AVAudioPCMBuffer) {
        // Outside the lock: it is the expensive part, and only this path uses the converter.
        guard let micMono = micDownmix?.convert(buffer),
              let data = micMono.floatChannelData else { return }
        lock.lock()
        gain.update(micMono: micMono, koe: nil)
        micPending.append(contentsOf: UnsafeBufferPointer(start: data[0], count: Int(micMono.frameLength)))
        drainLocked()
        lock.unlock()
    }

    func submitKoe(_ buffer: AVAudioPCMBuffer) {
        guard let data = buffer.floatChannelData, buffer.frameLength > 0 else { return }
        let sourceChannels = Int(buffer.format.channelCount)
        lock.lock()
        gain.update(micMono: nil, koe: buffer)
        for channel in 0..<koePending.count {
            // With fewer channels than the output (mono into stereo) the last one is repeated: the
            // arrays of `koePending` must always have the same length.
            let source = data[min(channel, sourceChannels - 1)]
            koePending[channel].append(contentsOf: UnsafeBufferPointer(start: source, count: Int(buffer.frameLength)))
        }
        drainLocked()
        lock.unlock()
    }

    /// Call with `lock` held.
    private func drainLocked() {
        emitChunk(frames: min(micPending.count, koePending[0].count), useMic: true, useKoe: true)

        let micCount = micPending.count
        let koeCount = koePending[0].count
        if max(micCount, koeCount) >= nextPendingLogThreshold {
            nextPendingLogThreshold *= 2
            Logger.audioCapture.warning("SimpleAudioMixer: acumuladores desequilibrados mic=\(micCount) koe=\(koeCount) frames — ¿una fuente parada?")
        }
        // After pairing, at most one of the two has samples left.
        if micCount > maxPendingFrames {
            emitChunk(frames: micCount - maxPendingFrames, useMic: true, useKoe: false)
            overflowFrames += micCount - maxPendingFrames
        }
        if koeCount > maxPendingFrames {
            emitChunk(frames: koeCount - maxPendingFrames, useMic: false, useKoe: true)
            overflowFrames += koeCount - maxPendingFrames
        }
        if overflowFrames >= nextOverflowLogThreshold {
            nextOverflowLogThreshold *= 2
            Logger.audioCapture.warning("SimpleAudioMixer: \(self.overflowFrames) frames mezclados sin pareja por desbordamiento acumulado")
        }
    }

    /// Call when the take closes: mixes what is still waiting, with silence where the other source
    /// has run out, so the end of the take is not lost. It takes `lock`, so any thread may call it.
    func flush() {
        lock.lock()
        emitChunk(frames: min(micPending.count, koePending[0].count), useMic: true, useKoe: true)
        emitChunk(frames: micPending.count, useMic: true, useKoe: false)
        emitChunk(frames: koePending[0].count, useMic: false, useKoe: true)
        lock.unlock()
    }

    /// Emits `frames` mixed samples from the given accumulators; an unused one counts as silence.
    /// Call with `lock` held. Does nothing if `frames` <= 0.
    private func emitChunk(frames: Int, useMic: Bool, useKoe: Bool) {
        guard frames > 0,
              let out = AVAudioPCMBuffer(pcmFormat: koeFormat, frameCapacity: AVAudioFrameCount(frames)) else { return }
        out.frameLength = AVAudioFrameCount(frames)
        guard let outData = out.floatChannelData else { return }
        let byteCount = frames * MemoryLayout<Float>.size

        if useKoe {
            for channel in 0..<koePending.count {
                koePending[channel].withUnsafeBufferPointer { source in
                    _ = memcpy(outData[channel], source.baseAddress, byteCount)
                }
                koePending[channel].removeFirst(frames)
            }
        } else {
            for channel in 0..<koePending.count {
                memset(outData[channel], 0, byteCount)
            }
        }

        if useMic {
            var g = gain.micGain
            micPending.withUnsafeBufferPointer { source in
                guard let base = source.baseAddress else { return }
                for channel in 0..<koePending.count {
                    vDSP_vsma(base, 1, &g, outData[channel], 1, outData[channel], 1, vDSP_Length(frames))
                }
            }
            micPending.removeFirst(frames)
        }

        onMixed(out)
    }
}

// MARK: - Audio-Only Writer

/// `SimpleAudioMixer` plus an audio-only `AVAssetWriter` (AAC) that produce `<stamp>-mix.m4a` in
/// one pass. On iOS the video pipeline also falls back to it when no frame arrives
/// (iOS/Services/SessionVideoRecorder.swift).
nonisolated final class TakeAudioOnlyWriter: @unchecked Sendable {
    let url: URL
    private let writer: AVAssetWriter
    private let input: AVAssetWriterInput
    private let mixer: SimpleAudioMixer
    private var sessionStarted = false
    private var nextFrame: AVAudioFramePosition = 0
    private let sampleRate: Double
    /// Keeps `append()` and `finish()` apart: a buffer that arrives while the take closes on
    /// another thread could be appended after `markAsFinished()`, and AVAssetWriterInput crashes on
    /// that (EXC_BREAKPOINT).
    private let lock = NSLock()
    private var isFinishing = false

    init(stamp: String, micFormat: AVAudioFormat, koeFormat: AVAudioFormat,
         directory dir: URL = SessionRecordingMixer.recordingsDirectory) throws {
        try FileManager.default.createDirectory(at: dir, withIntermediateDirectories: true)
        url = dir.appendingPathComponent("\(stamp)-mix.m4a")
        sampleRate = koeFormat.sampleRate

        writer = try AVAssetWriter(outputURL: url, fileType: .m4a)
        let settings: [String: Any] = [
            AVFormatIDKey: kAudioFormatMPEG4AAC,
            AVSampleRateKey: koeFormat.sampleRate,
            AVNumberOfChannelsKey: koeFormat.channelCount,
        ]
        input = AVAssetWriterInput(mediaType: .audio, outputSettings: settings)
        input.expectsMediaDataInRealTime = true
        writer.add(input)

        mixer = SimpleAudioMixer(micFormat: micFormat, koeFormat: koeFormat)
        mixer.onMixed = { [weak self] buffer in self?.append(buffer) }
    }

    func submitMic(_ buffer: AVAudioPCMBuffer) { mixer.submitMic(buffer) }
    func submitKoe(_ buffer: AVAudioPCMBuffer) { mixer.submitKoe(buffer) }

    private func append(_ buffer: AVAudioPCMBuffer) {
        let pts = CMTime(value: nextFrame, timescale: Int32(sampleRate))
        nextFrame += AVAudioFramePosition(buffer.frameLength)
        guard let sampleBuffer = PCMSampleBufferFactory.makeSampleBuffer(pcmBuffer: buffer, presentationTime: pts) else { return }
        lock.lock()
        defer { lock.unlock() }
        guard !isFinishing else { return }
        if !sessionStarted {
            writer.startWriting()
            writer.startSession(atSourceTime: .zero)
            sessionStarted = true
        }
        guard input.isReadyForMoreMediaData else { return }
        input.append(sampleBuffer)
    }

    /// Synchronous because `finish()` is async, and Swift 6 does not allow calling `lock()` and
    /// `unlock()` directly from an async context.
    private func markAsFinishing() -> Bool {
        lock.lock()
        defer { lock.unlock() }
        isFinishing = true
        let wasStarted = sessionStarted
        if wasStarted { input.markAsFinished() }
        return wasStarted
    }

    /// Drains the mixer and closes the writer. Returns the file's URL only if it was completed.
    /// Runs where its caller does, not on a thread of its own.
    nonisolated(nonsending) func finish() async -> URL? {
        mixer.flush()
        let wasStarted = markAsFinishing()
        guard wasStarted else {
            writer.cancelWriting()
            return nil
        }
        await writer.finishWriting()
        if writer.status != .completed {
            Logger.audioCapture.error("TakeAudioOnlyWriter: finishWriting no completado, status=\(self.writer.status.rawValue) error=\(String(describing: self.writer.error))")
        }
        return writer.status == .completed ? url : nil
    }
}
