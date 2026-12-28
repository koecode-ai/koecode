// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.
//
// Off-main processing stage between the AVAudioEngine input tap and the
// voice pipeline consumers (SpeechAnalyzer feed, Silero VAD, level meter,
// watchdog clocks).

import Foundation
@preconcurrency import AVFoundation
import FluidAudio
import Speech
import os

/// What the pipeline asks of its voice detector: Silero (`VadManager`) in the
/// app, a scripted one in the tests, which have no model to load.
nonisolated protocol StreamingVoiceDetector: Sendable {
    func makeStreamState() async -> VadStreamState
    func processStreamingChunk(_ samples: [Float], state: VadStreamState) async throws -> VadStreamResult
}

extension VadManager: StreamingVoiceDetector {
    func processStreamingChunk(_ samples: [Float], state: VadStreamState) async throws -> VadStreamResult {
        try await processStreamingChunk(samples, state: state, config: .default)
    }
}

/// Processes microphone buffers off the main thread.
///
/// Every buffer the tap delivers is copied on the tap thread (tap memory is
/// only valid during the block) and handed to a private serial queue. All
/// mutable state here is touched only on that queue, so the main-actor owner
/// can reconfigure or tear the pipeline down at any moment (an AirPods
/// disconnect) without releasing a converter in the middle of a conversion.
///
/// Silero VAD inference runs on a single consumer task fed by an ordered
/// command stream, so chunks are always evaluated in order against the
/// stream state they produced. Main-actor consumers (audio level, VAD events,
/// "audio is back" after a silence warning) are reached through callbacks
/// that hop to main; the watchdog reads its clocks through a lock instead of
/// paying a main hop per buffer.
nonisolated final class AudioTapPipeline: @unchecked Sendable {

    struct Config {
        /// What the analyzer takes; nil when it has no format to give, and then it gets nothing.
        var analyzerFormat: AVAudioFormat?
        var maxPreSpeechBuffers: Int
    }

    /// Converts to one format from whatever format each buffer has: a route change (AirPods
    /// going from music to calls) can change the microphone's between two buffers, before the
    /// capture restarts or without it.
    private struct Resampler {
        let target: AVAudioFormat
        private var converter: AVAudioConverter?

        init(to target: AVAudioFormat) { self.target = target }

        /// The buffer in `target`, or nil when it cannot be converted.
        mutating func convert(_ buffer: AVAudioPCMBuffer) -> AVAudioPCMBuffer? {
            if buffer.format == target { return buffer }
            if converter?.inputFormat != buffer.format {
                converter = AVAudioConverter(from: buffer.format, to: target)
            }
            guard let converter else { return nil }
            return AudioTapPipeline.convert(buffer, with: converter, to: target)
        }
    }

    /// What Silero takes.
    private static let vadFormat = AVAudioFormat(
        commonFormat: .pcmFormatFloat32, sampleRate: Double(VadManager.sampleRate), channels: 1, interleaved: false)!

    // MARK: - Callbacks (invoked on the main actor)

    /// Audio level in 0...1, already hysteresis-filtered (changes > 0.05).
    var onLevel: (@MainActor (Float) -> Void)?
    /// First audible buffer after `markSilenceSignaled()`.
    var onAudibleAgain: (@MainActor () -> Void)?
    /// Silero speech start / end.
    var onVadEvent: (@MainActor (VadStreamEvent) -> Void)?

    // MARK: - Queue-confined state

    private let queue = DispatchQueue(label: DiagnosticNames.queueLabel("audio-pipeline"), qos: .userInteractive)

    private var config: Config?
    private var analyzerResampler: Resampler?
    private var vadResampler = Resampler(to: vadFormat)
    private var analyzerContinuation: AsyncStream<AnalyzerInput>.Continuation?
    /// True while an utterance is being fed live to the analyzer (speaking or
    /// grace period); false while idle, when buffers go to the pre-speech ring.
    private var isLiveFeeding = false
    private var isPaused = false
    private var preSpeechBuffers: [AVAudioPCMBuffer] = []
    private var vadChunkBuffer: [Float] = []
    private var bufferCount = 0
    private var lastReportedLevel: Float = 0

    // MARK: - Watchdog clocks (lock-protected: tap clock written on the tap
    // thread, audible clock on the queue, both read on main)

    private let watchdogLock = NSLock()
    private var lastTapCallbackTime = Date()
    private var lastAudibleCallbackTime = Date()
    private var silenceSignaled = false
    private var tapCount = 0
    private var audibleCount = 0

    /// Cumulative counts survive a clock reset or a fresh utterance between scene changes.
    var captureProgress: String {
        let input = watchdogLock.withLock { "taps=\(tapCount) nonzero=\(audibleCount)" }
        return input + " " + openUtteranceLog.progress
    }

    // MARK: - VAD consumer

    private enum VadCommand {
        case attach(any StreamingVoiceDetector)
        case detach
        case resetState
        case chunk([Float])
    }

    private let vadCommands: AsyncStream<VadCommand>.Continuation
    private let vadConsumer: Task<Void, Never>

    init() {
        let (stream, continuation) = AsyncStream<VadCommand>.makeStream()
        vadCommands = continuation
        // The consumer only captures the callback holder, not self, so the
        // pipeline can be released while the stream drains.
        let events = VadEventSink()
        vadEvents = events
        let log = OpenUtteranceLog()
        openUtteranceLog = log
        vadConsumer = Task.detached(priority: .userInitiated) {
            var vad: (any StreamingVoiceDetector)?
            var state: VadStreamState?
            for await command in stream {
                switch command {
                case .attach(let manager):
                    vad = manager
                    state = await manager.makeStreamState()
                case .detach:
                    vad = nil
                    state = nil
                case .resetState:
                    if let manager = vad {
                        state = await manager.makeStreamState()
                    }
                case .chunk(let samples):
                    log.dequeued()
                    guard let manager = vad, let current = state else { continue }
                    do {
                        let result = try await manager.processStreamingChunk(samples, state: current)
                        state = result.state
                        log.evaluated(result, at: Date())
                        if let event = result.event {
                            events.deliver(event)
                        }
                    } catch {
                        Logger.audioCapture.error("Silero VAD error: \(error, privacy: .public)")
                    }
                }
            }
        }
    }

    deinit {
        vadCommands.finish()
        vadConsumer.cancel()
    }

    /// Forwards VAD events to `onVadEvent` without retaining the pipeline
    /// from the consumer task.
    private nonisolated final class VadEventSink: @unchecked Sendable {
        private let lock = NSLock()
        private var handler: (@MainActor (VadStreamEvent) -> Void)?

        func set(_ handler: (@MainActor (VadStreamEvent) -> Void)?) {
            lock.lock(); self.handler = handler; lock.unlock()
        }

        func deliver(_ event: VadStreamEvent) {
            lock.lock(); let handler = self.handler; lock.unlock()
            guard let handler else { return }
            DispatchQueue.main.async { MainActor.assumeIsolated { handler(event) } }
        }
    }

    private let vadEvents: VadEventSink
    private let openUtteranceLog: OpenUtteranceLog

    // MARK: - Owner API (call from the main actor)

    /// Installs or replaces the configuration of a capture. Clears the buffers
    /// because their contents were produced for the previous one.
    func configure(_ config: Config) {
        queue.async {
            self.config = config
            self.analyzerResampler = config.analyzerFormat.map(Resampler.init(to:))
            self.vadResampler = Resampler(to: Self.vadFormat)
            self.preSpeechBuffers.removeAll()
            self.vadChunkBuffer.removeAll()
            self.lastReportedLevel = 0
        }
    }

    /// Drops converters, buffers and the analyzer feed; keeps the paused flag
    /// and the attached VAD model, whose stream state is reset.
    func reset() {
        queue.async {
            self.config = nil
            self.analyzerResampler = nil
            self.analyzerContinuation = nil
            self.isLiveFeeding = false
            self.preSpeechBuffers.removeAll()
            self.vadChunkBuffer.removeAll()
            self.lastReportedLevel = 0
        }
        vadCommands.yield(.resetState)
    }

    /// Hands over the continuation of the current utterance analyzer (or nil
    /// while one is being recreated). A new analyzer always starts idle.
    func setAnalyzerContinuation(_ continuation: AsyncStream<AnalyzerInput>.Continuation?) {
        queue.async {
            self.analyzerContinuation = continuation
            self.isLiveFeeding = false
        }
    }

    func setPaused(_ paused: Bool) {
        queue.async { self.isPaused = paused }
    }

    /// Speech started: flush the pre-speech ring to the analyzer and feed
    /// live from here on. Done as one step on the queue so no buffer can
    /// slip between the flush and the mode change.
    func beginLiveFeed() {
        queue.async {
            guard !self.isLiveFeeding else { return }
            self.isLiveFeeding = true
            self.openUtteranceLog.begin(at: Date())
            if let continuation = self.analyzerContinuation {
                for buffer in self.preSpeechBuffers {
                    continuation.yield(AnalyzerInput(buffer: buffer))
                }
                if !self.preSpeechBuffers.isEmpty {
                    Logger.audioCapture.debug("Flushed \(self.preSpeechBuffers.count) pre-speech buffers to analyzer")
                }
            }
            self.preSpeechBuffers.removeAll()
        }
    }

    /// Utterance snapshotted: back to the pre-speech ring, and forget partial
    /// VAD chunks of the old utterance.
    func endLiveFeed() {
        queue.async {
            self.isLiveFeeding = false
            self.vadChunkBuffer.removeAll()
        }
    }

    /// Forgets everything heard so far, and what the detector made of it: the
    /// audio that follows does not continue it. A detector left inside an
    /// utterance never tells the start of the next one.
    func discardHeardAudio() {
        queue.async {
            self.isLiveFeeding = false
            self.preSpeechBuffers.removeAll()
            self.vadChunkBuffer.removeAll()
            self.vadCommands.yield(.resetState)
        }
    }

    func attachVad(_ manager: any StreamingVoiceDetector) {
        vadCommands.yield(.attach(manager))
    }

    func detachVad() {
        queue.async { self.vadChunkBuffer.removeAll() }
        vadCommands.yield(.detach)
    }

    /// Installs the main-actor handlers. Call once, before the tap starts.
    func setHandlers(
        onLevel: @escaping @MainActor (Float) -> Void,
        onAudibleAgain: @escaping @MainActor () -> Void,
        onVadEvent: @escaping @MainActor (VadStreamEvent) -> Void
    ) {
        self.onLevel = onLevel
        self.onAudibleAgain = onAudibleAgain
        vadEvents.set(onVadEvent)
    }

    // MARK: - Watchdog API (any thread)

    func resetWatchdogClocks() {
        watchdogLock.lock()
        lastTapCallbackTime = Date()
        lastAudibleCallbackTime = Date()
        watchdogLock.unlock()
    }

    var watchdogClocks: (lastTap: Date, lastAudible: Date) {
        watchdogLock.lock(); defer { watchdogLock.unlock() }
        return (lastTapCallbackTime, lastAudibleCallbackTime)
    }

    /// Returns true if the flag was not already set.
    @discardableResult
    func markSilenceSignaled() -> Bool {
        watchdogLock.lock(); defer { watchdogLock.unlock() }
        guard !silenceSignaled else { return false }
        silenceSignaled = true
        return true
    }

    /// Returns true if the flag was set.
    @discardableResult
    func clearSilenceSignaled() -> Bool {
        watchdogLock.lock(); defer { watchdogLock.unlock() }
        let wasSet = silenceSignaled
        silenceSignaled = false
        return wasSet
    }

    // MARK: - Tap entry point (tap thread)

    /// Copies the buffer and enqueues it. Cheap enough for the tap thread:
    /// a memcpy of one 4096-frame buffer every ~85 ms.
    func ingest(_ buffer: AVAudioPCMBuffer) {
        // The tap clock counts every callback, empty ones included, so the
        // watchdog distinguishes "tap dead" from "tap alive but silent"
        watchdogLock.lock()
        lastTapCallbackTime = Date()
        tapCount += 1
        watchdogLock.unlock()
        guard buffer.frameLength > 0, let copy = Self.copy(buffer) else { return }
        queue.async { self.process(copy) }
    }

    static func copy(_ buffer: AVAudioPCMBuffer) -> AVAudioPCMBuffer? {
        guard let copy = AVAudioPCMBuffer(pcmFormat: buffer.format, frameCapacity: buffer.frameLength) else { return nil }
        copy.frameLength = buffer.frameLength
        guard let src = buffer.floatChannelData, let dst = copy.floatChannelData else { return nil }
        for channel in 0..<Int(buffer.format.channelCount) {
            memcpy(dst[channel], src[channel], Int(buffer.frameLength) * MemoryLayout<Float>.size)
        }
        return copy
    }

    // MARK: - Processing (queue)

    private func process(_ buffer: AVAudioPCMBuffer) {
        bufferCount += 1
        if bufferCount % 100 == 1 {
            Logger.audioCapture.debug("processAudioBuffer #\(self.bufferCount), frames=\(buffer.frameLength)")
        }

        let now = Date()
        var audibleAgain = false
        var level: Float = 0
        if let channelData = buffer.floatChannelData?[0] {
            let frameLength = Int(buffer.frameLength)
            var sum: Float = 0
            for i in 0..<frameLength {
                let sample = channelData[i]
                sum += sample * sample
            }
            let rms = sqrt(sum / Float(frameLength))

            // Even a silent room has a noise floor > 0: an RMS of exactly
            // zero means the device is delivering zeros, which the watchdog
            // reports as a phantom state.
            if rms > 0 {
                watchdogLock.lock()
                lastAudibleCallbackTime = now
                audibleCount += 1
                if silenceSignaled {
                    silenceSignaled = false
                    audibleAgain = true
                }
                watchdogLock.unlock()
            }

            if rms > 0.0001 {
                let logLevel = log10(max(rms, 0.0001))
                level = min(1.0, max(0.0, (logLevel + 4) / 4))
            }
        }

        if audibleAgain, let onAudibleAgain {
            DispatchQueue.main.async { MainActor.assumeIsolated { onAudibleAgain() } }
        }

        var reportedLevel: Float?
        if !isPaused && abs(level - lastReportedLevel) > 0.05 {
            reportedLevel = level
        } else if isPaused && lastReportedLevel > 0 {
            reportedLevel = 0
        }
        if let reportedLevel, let onLevel {
            lastReportedLevel = reportedLevel
            DispatchQueue.main.async { MainActor.assumeIsolated { onLevel(reportedLevel) } }
        }

        guard !isPaused, let config else { return }

        feedAnalyzer(buffer, config: config)
        feedVad(buffer)
        // Told on the tap's clock, not the detector's, so a detector that stopped is told too.
        if isLiveFeeding, let report = openUtteranceLog.report(at: now, inputRate: buffer.format.sampleRate) {
            // Notice, so that the system keeps it: it is read after the fact.
            Logger.audioCapture.notice("\(report, privacy: .public)")
        }
    }

    private func feedAnalyzer(_ buffer: AVAudioPCMBuffer, config: Config) {
        // The analyzer converts nothing itself: audio in a format it does not take ends the
        // process, so what cannot be converted is dropped.
        guard let inputBuffer = analyzerResampler?.convert(buffer) else {
            if bufferCount % 100 == 1 {
                Logger.audioCapture.error("Buffer #\(self.bufferCount) not converted for the analyzer")
            }
            return
        }

        if isLiveFeeding, let continuation = analyzerContinuation {
            continuation.yield(AnalyzerInput(buffer: inputBuffer))
        } else {
            // Idle: keep a rolling window so the start of the next utterance
            // reaches the analyzer even though the VAD reacts late.
            preSpeechBuffers.append(inputBuffer)
            if preSpeechBuffers.count > config.maxPreSpeechBuffers {
                preSpeechBuffers.removeFirst(preSpeechBuffers.count - config.maxPreSpeechBuffers)
            }
        }
    }

    private func feedVad(_ buffer: AVAudioPCMBuffer) {
        guard let converted = vadResampler.convert(buffer), let data = converted.floatChannelData?[0] else {
            openUtteranceLog.conversionFailed()
            return
        }
        withExtendedLifetime(converted) {
            vadChunkBuffer.append(contentsOf: UnsafeBufferPointer(start: data, count: Int(converted.frameLength)))
        }
        let chunkSize = VadManager.chunkSize
        while vadChunkBuffer.count >= chunkSize {
            let chunk = Array(vadChunkBuffer.prefix(chunkSize))
            vadChunkBuffer.removeFirst(chunkSize)
            openUtteranceLog.queued(chunk)
            vadCommands.yield(.chunk(chunk))
        }
    }

    private static func convert(
        _ buffer: AVAudioPCMBuffer,
        with converter: AVAudioConverter,
        to targetFormat: AVAudioFormat
    ) -> AVAudioPCMBuffer? {
        let ratio = targetFormat.sampleRate / buffer.format.sampleRate
        let outputFrameCount = AVAudioFrameCount(Double(buffer.frameLength) * ratio)
        guard let outputBuffer = AVAudioPCMBuffer(pcmFormat: targetFormat, frameCapacity: outputFrameCount) else {
            return nil
        }
        var error: NSError?
        converter.convert(to: outputBuffer, error: &error) { _, outStatus in
            outStatus.pointee = .haveData
            return buffer
        }
        return error == nil ? outputBuffer : nil
    }
}

/// Says every five seconds what the detector makes of an utterance that stays
/// open, to tell why one does not end: a voice nearby, noise between its two
/// thresholds, a recurrent state left without a value by a broken sample, a
/// detector that gets no audio or does not answer, or an end it told and nobody
/// took. Only figures: nothing of what was said.
nonisolated final class OpenUtteranceLog: @unchecked Sendable {
    static let interval: TimeInterval = 5
    static let startThreshold = VadConfig.default.defaultThreshold
    static let endThreshold = VadSegmentationConfig.default.effectiveNegativeThreshold(baseThreshold: startThreshold)

    /// What was heard since the last report.
    private struct Window {
        var probabilities: [Float] = []
        var quietest = Float.infinity
        var loudest: Float = 0
        var brokenSamples = 0
        var failedConversions = 0
    }

    // Filled by the pipeline's queue and the detector's task.
    private let lock = NSLock()
    private var window = Window()
    private var began = Date()
    private var reported = Date()
    private var waiting = 0
    private var submitted = 0
    private var completed = 0

    var progress: String {
        lock.withLock { "vadSubmitted=\(submitted) vadCompleted=\(completed) waiting=\(waiting)" }
    }
    private var lastEvaluation: Date?
    private var detectorIsOpen = false
    private var modelState: VadState?

    /// An utterance starts.
    func begin(at now: Date) {
        lock.withLock {
            window = Window()
            began = now
            reported = now
        }
    }

    /// A chunk is on its way to the detector.
    func queued(_ samples: [Float]) {
        let finite = samples.filter(\.isFinite)
        let level = sqrt(finite.reduce(0) { $0 + $1 * $1 } / Float(max(finite.count, 1)))
        lock.withLock {
            submitted += 1
            waiting += 1
            window.quietest = min(window.quietest, level)
            window.loudest = max(window.loudest, level)
            window.brokenSamples += samples.count - finite.count
        }
    }

    /// The detector takes the next chunk.
    func dequeued() {
        lock.withLock { waiting -= 1 }
    }

    func evaluated(_ result: VadStreamResult, at now: Date) {
        lock.withLock {
            window.probabilities.append(result.probability)
            completed += 1
            lastEvaluation = now
            detectorIsOpen = result.state.triggered
            modelState = result.state.modelState
        }
    }

    /// A buffer did not reach the detector.
    func conversionFailed() {
        lock.withLock { window.failedConversions += 1 }
    }

    /// The report, when one is due.
    func report(at now: Date, inputRate: Double) -> String? {
        lock.withLock {
            guard now.timeIntervalSince(reported) >= Self.interval else { return nil }
            defer {
                window = Window()
                reported = now
            }
            let chances = window.probabilities
            let below = chances.filter { $0 < Self.endThreshold }.count
            let above = chances.filter { $0 >= Self.startThreshold }.count
            let range = chances.isEmpty ? "none" : String(
                format: "%.2f to %.2f, last %.2f", chances.min() ?? 0, chances.max() ?? 0, chances.last ?? 0)
            let age = lastEvaluation.map { String(format: "%.1f s ago", now.timeIntervalSince($0)) } ?? "never"
            let stateIsFinite = modelState.map { ($0.hiddenState + $0.cellState).allSatisfy(\.isFinite) } ?? true
            return String(
                format: "Utterance open for %.0f s: detector %@; probability %@; below/between/above the thresholds %d/%d/%d; "
                    + "last chunk %@, %d waiting; input %.0f Hz, chunk level %.0f to %.0f dB; "
                    + "failed conversions %d, broken samples %d, state finite %@",
                now.timeIntervalSince(began), detectorIsOpen ? "open" : "closed", range,
                below, chances.count - below - above, above,
                age, waiting, inputRate, Self.decibels(window.quietest), Self.decibels(window.loudest),
                window.failedConversions, window.brokenSamples, stateIsFinite ? "yes" : "no")
        }
    }

    private static func decibels(_ amplitude: Float) -> Float {
        amplitude.isFinite ? 20 * log10(max(amplitude, 1e-6)) : -120
    }
}
