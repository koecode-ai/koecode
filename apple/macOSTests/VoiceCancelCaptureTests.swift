// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

@preconcurrency import AVFoundation
import FluidAudio
import XCTest
@testable import KoeCode

/// Cancelling while the user speaks ends the utterance for the voice machine, the capture and the detector alike.
/// If only the machine knew, the capture and the detector would stay inside the phrase, and the next one would never
/// start and be lost. A noise the capture drops ends it for all of them too.
@MainActor
final class VoiceCancelCaptureTests: XCTestCase {
    /// Hears speech in a loud chunk, with the state rules of FluidAudio's: a start only from outside an utterance,
    /// an end only from inside one.
    private struct LevelDetector: StreamingVoiceDetector {
        func makeStreamState() async -> VadStreamState { .initial() }

        func processStreamingChunk(_ samples: [Float], state: VadStreamState) async throws -> VadStreamResult {
            let loud = samples.contains { abs($0) > 0.1 }
            var next = state
            next.triggered = loud
            let event: VadStreamEvent? = loud == state.triggered
                ? nil : VadStreamEvent(kind: loud ? .speechStart : .speechEnd, sampleIndex: 0)
            return VadStreamResult(state: next, event: event, probability: loud ? 1 : 0)
        }
    }

    private var capture: SharedAudioCapture!
    private var controller: VoiceConversationController!
    private var delegate: MockVoiceConversationDelegate!
    private var appState: AppState!
    private var starts = 0

    override func setUp() async throws {
        starts = 0
        appState = AppState()
        controller = VoiceConversationController()
        controller.appState = appState
        delegate = MockVoiceConversationDelegate()
        controller.delegate = delegate
        controller.isEnabled = true

        capture = SharedAudioCapture()
        capture.config = VoiceDetectionConfig(postSpeechSilenceDuration: 0.05, minSpeechDuration: 0)
        capture.onSpeechStart = { [weak self] in
            self?.starts += 1
            self?.send(.speechStarted)
        }
        capture.onAudioReady = { [weak self] samples in self?.send(.speechEnded(audioSamples: samples)) }
        capture.onSpeechDiscarded = { [weak self] in self?.send(.speechDiscarded) }
        capture.tapPipeline.attachVad(LevelDetector())
        // The analyzer takes 16-bit samples, and traps with any other.
        let words = try XCTUnwrap(AVAudioFormat(commonFormat: .pcmFormatInt16, sampleRate: 16_000, channels: 1, interleaved: true))
        capture.tapPipeline.configure(.init(analyzerFormat: words, maxPreSpeechBuffers: 5))

        send(.userActivatedVoice)
        send(.servicesReady)
        send(.readyToneCompleted)
    }

    override func tearDown() async throws {
        capture.onSpeechStart = nil
        capture.onAudioReady = nil
        capture.onSpeechDiscarded = nil
        capture.stopAnalyzer()
        capture = nil
        controller = nil
        delegate = nil
        appState = nil
    }

    /// Sends `event` and runs on the capture the effects that reach it.
    private func send(_ event: VoiceConversationEvent) {
        let before = delegate.executedEffects.count
        controller.send(event)
        appState.voiceFSMState = controller.state
        for effect in delegate.executedEffects[before...] {
            switch effect {
            case .pauseVAD: capture.pauseProcessing()
            case .resumeVAD: capture.resumeProcessing()
            default: break
            }
        }
    }

    private func micFormat() throws -> AVAudioFormat {
        try XCTUnwrap(AVAudioFormat(standardFormatWithSampleRate: 16_000, channels: 1))
    }

    /// A detector's chunk of audio through the tap.
    private func hear(speech: Bool) throws {
        let format = try micFormat()
        let count = VadManager.chunkSize
        let buffer = try XCTUnwrap(AVAudioPCMBuffer(pcmFormat: format, frameCapacity: AVAudioFrameCount(count)))
        buffer.frameLength = AVAudioFrameCount(count)
        for i in 0..<count { buffer.floatChannelData?[0][i] = speech ? (i % 2 == 0 ? 0.5 : -0.5) : 0.001 }
        capture.tapPipeline.ingest(buffer)
    }

    private func wait(_ what: String, until condition: () -> Bool) async throws {
        for _ in 0..<500 where !condition() { try await Task.sleep(for: .milliseconds(10)) }
        XCTAssertTrue(condition(), what)
    }

    func testAfterCancellingTheNextPhraseStartsCleanAndIsSent() async throws {
        try await cancelThenSpeak(permission: false)
    }

    func testAfterCancellingWithAPermissionNotHeardTheNextPhraseStartsCleanAndAnswersIt() async throws {
        try await cancelThenSpeak(permission: true)
    }

    func testCancelBeforeTheFirstWordRemovesTheMeter() async throws {
        try hear(speech: true)
        try await wait("speech starts") { starts == 1 }
        XCTAssertTrue(LiveTranscript.shared.showsWave)
        send(.userCancelled)
        XCTAssertFalse(LiveTranscript.shared.isVisible)
    }

    func testANoiseWithoutWordsListensAgainAndTheNextPhraseIsSent() async throws {
        try await noiseThenSpeak { capture.handleTranscriberResult(text: ".", isFinal: true) }
    }

    func testASpeechTooShortListensAgainAndTheNextPhraseIsSent() async throws {
        capture.config.minSpeechDuration = 60
        try await noiseThenSpeak { capture.handleTranscriberResult(text: "old", isFinal: true) }
    }

    private func noiseThenSpeak(heard: () -> Void) async throws {
        try hear(speech: true)
        try await wait("the noise starts") { starts == 1 }
        XCTAssertTrue(LiveTranscript.shared.showsWave)
        heard()
        try hear(speech: false)
        try await wait("listening again") { controller.state == .listeningReady }
        XCTAssertFalse(LiveTranscript.shared.isVisible)
        XCTAssertFalse(delegate.executedEffects.contains(.pauseVAD), "the VAD stays open")

        capture.config.minSpeechDuration = 0
        try hear(speech: true)
        try await wait("the next phrase starts") { starts == 2 }
        XCTAssertEqual(controller.state, .capturing)
        capture.handleTranscriberResult(text: "new", isFinal: true)
        try hear(speech: false)
        try await wait("the next phrase ends") { controller.state == .transcribing }
        XCTAssertEqual(capture.pendingTranscription, "new")
    }

    private func cancelThenSpeak(permission: Bool) async throws {
        try hear(speech: true)
        try await wait("the first phrase starts") { starts == 1 }
        XCTAssertEqual(controller.state, .capturing)
        capture.handleTranscriberResult(text: "old", isFinal: true)
        capture.handleTranscriberResult(text: "words", isFinal: false)
        if permission { send(.agentRequestedPermission(tool: "Bash", message: nil, allowAlways: true)) }

        send(.userCancelled)
        XCTAssertEqual(controller.state, permission ? .speaking : .listeningReady)
        XCTAssertEqual(LiveTranscript.shared.text, "")
        if permission { send(.ttsFinishedSpeaking) }
        send(.readyToneCompleted)

        // The user goes on talking: no silence in between lets the detector close the old phrase by itself.
        try hear(speech: true)
        try await wait("the next phrase starts") { starts == 2 }
        XCTAssertEqual(controller.state, .capturing)
        capture.handleTranscriberResult(text: "new", isFinal: true)
        try hear(speech: false)
        try await wait("the next phrase ends") { controller.state == .transcribing }
        let text = try XCTUnwrap(capture.pendingTranscription)
        XCTAssertEqual(text, "new")
        send(.transcriptionCompleted(text: text))
        XCTAssertTrue(delegate.executedEffects.contains(
            permission ? .processPermissionTranscription(text: "new") : .sendToAgent(text: "new")))
    }

    func testDetectorProgressSurvivesUtterancesAndDistinguishesBlockedInferenceFromQueuedAudio() {
        let log = OpenUtteranceLog()
        log.queued([0])
        log.dequeued()
        log.queued([0])
        XCTAssertEqual(log.progress, "vadSubmitted=2 vadCompleted=0 waiting=1")

        let model = VadState(hiddenState: [0], cellState: [0])
        let state = VadStreamState(modelState: model, triggered: true)
        log.evaluated(VadStreamResult(state: state, event: nil, probability: 1), at: Date())
        log.begin(at: Date())
        XCTAssertEqual(log.progress, "vadSubmitted=2 vadCompleted=1 waiting=1")
    }

    func testTheOpenUtteranceLogTellsWhyAnUtteranceDoesNotEnd() throws {
        let start = Date(timeIntervalSince1970: 0)
        func result(_ probability: Float, open: Bool = true, cell: Float = 0) -> VadStreamResult {
            let model = VadState(hiddenState: [0], cellState: [cell])
            return VadStreamResult(state: VadStreamState(modelState: model, triggered: open), event: nil, probability: probability)
        }
        let quiet = [Float](repeating: 0.01, count: 100)

        let log = OpenUtteranceLog()
        log.begin(at: start)
        for (samples, probability) in [([Float](repeating: 0.1, count: 100), Float(0.9)), (quiet, 0.8), (quiet, 0.5)] {
            log.queued(samples)
            log.dequeued()
            log.evaluated(result(probability), at: start + 4)
        }
        XCTAssertNil(log.report(at: start + 4.9, inputRate: 48_000), "not due yet")
        XCTAssertEqual(log.report(at: start + 5, inputRate: 48_000),
                       "Utterance open for 5 s: detector open; probability 0.50 to 0.90, last 0.50; "
                           + "below/between/above the thresholds 1/1/1; last chunk 1.0 s ago, 0 waiting; "
                           + "input 48000 Hz, chunk level -40 to -20 dB; "
                           + "failed conversions 0, broken samples 0, state finite yes")

        // The detector stops answering: the report still comes, from the tap's clock.
        log.queued([.nan] + quiet)
        log.conversionFailed()
        XCTAssertEqual(log.report(at: start + 10, inputRate: 44_100),
                       "Utterance open for 10 s: detector open; probability none; "
                           + "below/between/above the thresholds 0/0/0; last chunk 6.0 s ago, 1 waiting; "
                           + "input 44100 Hz, chunk level -40 to -40 dB; "
                           + "failed conversions 1, broken samples 1, state finite yes")

        // It told the end and the utterance is open all the same; its state is broken.
        log.dequeued()
        log.evaluated(result(1, open: false, cell: .nan), at: start + 14)
        let report = try XCTUnwrap(log.report(at: start + 15, inputRate: 48_000))
        XCTAssertTrue(report.contains("detector closed") && report.hasSuffix("state finite no"), report)
    }
}
