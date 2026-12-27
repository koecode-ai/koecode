// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

@preconcurrency import AVFoundation
import FluidAudio
import Speech
import Testing
import os
@testable import KoeCode

/// The microphone's format can change between two buffers of the tap. The analyzer traps with a format it does not
/// take, and the detector hears nothing at another rate: both go on getting theirs.
@Suite("Audio tap pipeline")
struct AudioTapPipelineTests {
    /// Counts the samples the detector gets.
    private actor SampleCounter: StreamingVoiceDetector {
        private(set) var samples = 0

        func makeStreamState() async -> VadStreamState { .initial() }

        func processStreamingChunk(_ samples: [Float], state: VadStreamState) async throws -> VadStreamResult {
            self.samples += samples.count
            return VadStreamResult(state: state, event: nil, probability: 0)
        }
    }

    private static let words = AVAudioFormat(commonFormat: .pcmFormatInt16, sampleRate: 16_000, channels: 1, interleaved: true)!
    private static let microphones: [(rate: Double, channels: AVAudioChannelCount)] = [(48_000, 1), (16_000, 1), (24_000, 1), (44_100, 2), (48_000, 1)]

    /// `live`: the utterance is open, or its audio waits before it.
    @Test(.timeLimit(.minutes(1)), arguments: [true, false])
    func aFormatChangeKeepsTheAnalyzerAndTheDetectorFed(live: Bool) async throws {
        let pipeline = AudioTapPipeline()
        let detector = SampleCounter()
        pipeline.attachVad(detector)
        pipeline.configure(.init(analyzerFormat: Self.words, maxPreSpeechBuffers: Self.microphones.count))
        let (inputs, continuation) = AsyncStream<AnalyzerInput>.makeStream()
        pipeline.setAnalyzerContinuation(continuation)
        if live { pipeline.beginLiveFeed() }

        // One second from each microphone.
        for (rate, channels) in Self.microphones {
            let format = try #require(AVAudioFormat(standardFormatWithSampleRate: rate, channels: channels))
            let buffer = try #require(AVAudioPCMBuffer(pcmFormat: format, frameCapacity: AVAudioFrameCount(rate)))
            buffer.frameLength = buffer.frameCapacity
            pipeline.ingest(buffer)
        }
        if !live { pipeline.beginLiveFeed() }

        var heard: [AVAudioPCMBuffer] = []
        for await input in inputs {
            heard.append(input.buffer)
            if heard.count == Self.microphones.count { break }
        }
        #expect(heard.allSatisfy { $0.format == Self.words }, "\(heard.map(\.format))")
        #expect(heard.allSatisfy { abs(Int($0.frameLength) - 16_000) < 200 }, "\(heard.map(\.frameLength))")

        let expected = Self.microphones.count * 16_000 - VadManager.chunkSize - 1_000
        while await detector.samples < expected { try await Task.sleep(for: .milliseconds(10)) }
    }
}

/// Main and the engine's queue open and close a take while the tap threads hand its writer their buffers.
@Suite("Take writer")
struct TakeWriterTests {
    private static let format = AVAudioFormat(standardFormatWithSampleRate: 48_000, channels: 1)!

    private static func writer(_ name: String) throws -> TakeAudioOnlyWriter {
        try TakeAudioOnlyWriter(stamp: name, micFormat: format, koeFormat: format,
                                directory: FileManager.default.temporaryDirectory.appending(path: "TakeWriterTests"))
    }

    /// A tap thread never gets a writer that is being freed.
    @MainActor @Test func theTapThreadsReadItWhileItChanges() throws {
        let capture = SharedAudioCapture()
        let writers = try (0..<500).map { try Self.writer("\($0)") }.map { OSAllocatedUnfairLock<TakeAudioOnlyWriter?>(initialState: $0) }
        let finished = OSAllocatedUnfairLock(initialState: false)
        DispatchQueue.concurrentPerform(iterations: 4) { thread in
            if thread == 0 {
                // The capture holds the only reference: the next one frees it.
                for writer in writers {
                    capture.currentTakeWriter = writer.withLock { let taken = $0; $0 = nil; return taken }
                    usleep(100)
                }
                finished.withLock { $0 = true }
            } else {
                while !finished.withLock({ $0 }) {
                    if let url = capture.currentTakeWriter?.url { #expect(url.pathExtension == "m4a") }
                }
            }
        }
    }

    /// Two that close the same take at once finish it once.
    @MainActor @Test func oneCloserGetsIt() throws {
        let capture = SharedAudioCapture()
        for round in 0..<50 {
            capture.currentTakeWriter = try Self.writer("closed-\(round)")
            let closers = OSAllocatedUnfairLock(initialState: 0)
            DispatchQueue.concurrentPerform(iterations: 4) { _ in
                if capture.takeCurrentWriter() != nil { closers.withLock { $0 += 1 } }
            }
            #expect(closers.withLock { $0 } == 1)
        }
    }
}
