// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.
//
// While the app read Koe's answer aloud, a [KoeCode] notice the engine typed into Koe cut the
// reading: no client told the engine about the voice exchange (`session.voice_exchange`), and
// the notice reached the voice machine as the user's own prompt, which stops the TTS.

import XCTest
@testable import KoeCode

private actor ReportSink {
    private(set) var reports: [VoiceExchangeReporter.Report] = []
    func add(_ report: VoiceExchangeReporter.Report) { reports.append(report) }
}

@MainActor
final class VoiceExchangeReporterTests: XCTestCase {
    private let koe = UUID()

    private func waitFor(_ sink: ReportSink, count: Int, file: StaticString = #filePath, line: UInt = #line) async -> [VoiceExchangeReporter.Report] {
        for _ in 0..<200 {
            let reports = await sink.reports
            if reports.count >= count { return reports }
            try? await Task.sleep(for: .milliseconds(5))
        }
        let reports = await sink.reports
        XCTFail("expected \(count) reports, got \(reports.count): \(reports)", file: file, line: line)
        return reports
    }

    func testExchangeOnlyWithKoeWhileTheVoiceMachineIsBusy() {
        for state in VoiceExchangeReporter.busyStates {
            XCTAssertEqual(VoiceExchangeReporter.exchangeSession(state: state, activeSession: koe, activeIsKoe: true), koe, "\(state)")
            XCTAssertNil(VoiceExchangeReporter.exchangeSession(state: state, activeSession: koe, activeIsKoe: false), "not Koe: \(state)")
        }
        for state in [VoiceConversationState.inactive, .listeningReady, .error] {
            XCTAssertNil(VoiceExchangeReporter.exchangeSession(state: state, activeSession: koe, activeIsKoe: true), "idle: \(state)")
        }
        XCTAssertNil(VoiceExchangeReporter.exchangeSession(state: .speaking, activeSession: nil, activeIsKoe: true))
    }

    func testStartEndAndNoRepeats() async {
        let sink = ReportSink()
        let reporter = VoiceExchangeReporter(renewal: .seconds(3600)) { await sink.add($0) }
        reporter.update(koe)
        reporter.update(koe)
        reporter.update(nil)
        reporter.update(nil)
        let reports = await waitFor(sink, count: 2)
        XCTAssertEqual(reports, [.init(session: koe, active: true), .init(session: koe, active: false)])
    }

    func testRenewedWhileItLastsAndNotAfter() async {
        let sink = ReportSink()
        let reporter = VoiceExchangeReporter(renewal: .milliseconds(20)) { await sink.add($0) }
        reporter.update(koe)
        let renewed = await waitFor(sink, count: 3)
        XCTAssertTrue(renewed.allSatisfy { $0 == .init(session: koe, active: true) })
        reporter.update(nil)
        let ended = await waitFor(sink, count: renewed.count + 1)
        try? await Task.sleep(for: .milliseconds(80))
        let after = await sink.reports
        XCTAssertEqual(after.last, .init(session: koe, active: false))
        XCTAssertEqual(after.count, ended.count, "no renewal once it ended")
    }

    func testFollowsTheAppState() async {
        let appState = AppState()
        var snapshot = SessionSnapshot(id: koe)
        snapshot.isOrchestrator = true
        appState.upsertSession(snapshot)
        let other = UUID()
        appState.upsertSession(SessionSnapshot(id: other))
        appState.activeSessionId = koe
        appState.voiceFSMState = .listeningReady

        let sink = ReportSink()
        let reporter = VoiceExchangeReporter(renewal: .seconds(3600)) { await sink.add($0) }
        reporter.follow(appState)
        appState.voiceFSMState = .capturing
        _ = await waitFor(sink, count: 1)
        appState.voiceFSMState = .speaking
        appState.voiceFSMState = .listeningReady
        _ = await waitFor(sink, count: 2)
        appState.voiceFSMState = .speaking
        _ = await waitFor(sink, count: 3)
        // Voice on another session: the exchange with Koe ended.
        appState.activeSessionId = other
        let reports = await waitFor(sink, count: 4)
        XCTAssertEqual(reports, [
            .init(session: koe, active: true), .init(session: koe, active: false),
            .init(session: koe, active: true), .init(session: koe, active: false),
        ])
        XCTAssertNil(reporter.session)
    }
}

@MainActor
final class VoiceReadingNotCutTests: XCTestCase {
    func testPromptsTheUserDidNotWriteOpenABackgroundTurn() {
        XCTAssertEqual(VoiceServicesAdapter.voiceEvent(forUserMessage: "[KoeCode] Novedades de tus sesiones"), .backgroundTurnStarted)
        XCTAssertEqual(VoiceServicesAdapter.voiceEvent(forUserMessage: "<task-notification><summary>x</summary></task-notification>"), .backgroundTurnStarted)
        XCTAssertEqual(VoiceServicesAdapter.voiceEvent(forUserMessage: "¿Cómo va el plan?"), .userPromptSubmitted)
    }

    private func speaking() -> (VoiceConversationController, MockVoiceConversationDelegate) {
        let appState = AppState()
        let controller = VoiceConversationController()
        controller.appState = appState
        let delegate = MockVoiceConversationDelegate()
        controller.delegate = delegate
        controller.isEnabled = true
        controller.send(.userActivatedVoice)
        controller.send(.servicesReady)
        controller.send(.readyToneCompleted)
        controller.send(.speechStarted)
        controller.send(.speechEnded(audioSamples: []))
        controller.send(.transcriptionCompleted(text: "¿qué tal?"))
        controller.send(.agentResponseReceived(text: "Primera respuesta"))
        controller.send(.ttsStartedSpeaking)
        XCTAssertEqual(controller.state, .speaking)
        delegate.executedEffects.removeAll()
        return (controller, delegate)
    }

    func testANoticeWhileSpeakingQueuesItsAnswer() {
        let (controller, delegate) = speaking()
        controller.send(VoiceServicesAdapter.voiceEvent(forUserMessage: "[KoeCode] Una sesión terminó"))
        XCTAssertEqual(controller.state, .speaking)
        XCTAssertFalse(delegate.executedEffects.contains(.stopTTS), "the reading goes on")

        controller.send(.agentResponseReceived(text: "Segunda respuesta"))
        XCTAssertEqual(controller.state, .speaking)
        XCTAssertTrue(delegate.executedEffects.contains(.speakResponse(text: "Segunda respuesta")), "queued after the first")
        XCTAssertFalse(delegate.executedEffects.contains(.stopTTS))
    }

    func testTheUsersOwnPromptStillStopsTheReading() {
        let (controller, delegate) = speaking()
        controller.send(VoiceServicesAdapter.voiceEvent(forUserMessage: "para, otra cosa"))
        XCTAssertEqual(controller.state, .waitingForAgent)
        XCTAssertTrue(delegate.executedEffects.contains(.stopTTS))
    }
}
