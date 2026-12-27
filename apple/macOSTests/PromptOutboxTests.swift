// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import Foundation
import KoeWire
import XCTest
@testable import KoeCode

/// The prompts written while the engine is away (`PromptOutbox`), and their marks in the chat:
/// «En cola» while they wait, «No enviado» once the outbox gives up, and neither turned into
/// «delivered» by an answer of the agent that is not to them.
@MainActor
final class PromptOutboxTests: XCTestCase {
    private var now = Date(timeIntervalSince1970: 1_000)
    private let session = UUID()

    private func outbox() -> PromptOutbox {
        PromptOutbox(now: { [unowned self] in self.now })
    }

    func testPromptsGoOutInTheOrderTheyWereWritten() {
        let outbox = outbox()
        outbox.add("one", messageId: "a", sessionId: session, isVoice: false)
        outbox.add("two", messageId: "b", sessionId: session, isVoice: true)
        let (due, expired) = outbox.takeAll()
        XCTAssertEqual(due.map(\.messageId), ["a", "b"])
        XCTAssertEqual(due.map(\.isVoice), [false, true])
        XCTAssertTrue(expired.isEmpty)
        XCTAssertTrue(outbox.isEmpty)
    }

    func testAPromptThatWaitedTooLongIsGivenUp() {
        let outbox = outbox()
        outbox.add("old", messageId: "a", sessionId: session, isVoice: false)
        now += PromptOutbox.timeToLive - 1
        outbox.add("new", messageId: "b", sessionId: session, isVoice: false)
        now += 1
        XCTAssertEqual(outbox.takeExpired().map(\.messageId), ["a"])
        XCTAssertEqual(outbox.entries.map(\.messageId), ["b"])

        now += PromptOutbox.timeToLive
        let (due, expired) = outbox.takeAll()
        XCTAssertTrue(due.isEmpty)
        XCTAssertEqual(expired.map(\.messageId), ["b"])
    }

    func testWhatItGivesUpIsMarkedNotSent() {
        let state = AppState()
        state.sessions[session] = SessionSnapshot(id: session)
        let outbox = outbox()
        outbox.appState = state
        for id in ["a", "b"] {
            state.appendMessageBeforeThinking(ChatMessage(id: id, text: id, type: .user, status: .queued), for: session)
            outbox.add(id, messageId: id, sessionId: session, isVoice: false)
        }
        now += PromptOutbox.timeToLive
        outbox.takeExpired()
        XCTAssertEqual(state.messages(for: session).map(\.status), [.failed, .failed])

        state.appendMessageBeforeThinking(ChatMessage(id: "c", text: "c", type: .user, status: .queued), for: session)
        outbox.add("c", messageId: "c", sessionId: session, isVoice: false)
        outbox.giveUpAll()
        XCTAssertTrue(outbox.isEmpty)
        XCTAssertEqual(state.messages(for: session).last?.status, .failed, "its connection closed: it never goes out")
    }

    func testAReloadKeepsWhatWasNotSent() {
        let state = AppState()
        state.sessions[session] = SessionSnapshot(id: session)
        state.appendMessageBeforeThinking(ChatMessage(id: "f", text: "failed", type: .user, status: .failed), for: session)
        state.appendMessageBeforeThinking(ChatMessage(id: "q", text: "queued", type: .user, status: .queued), for: session)
        var translator = EngineSessionTranslator(appSessionId: session)
        HostSessionFeed.applyHistory([], replaces: true, to: state, sessionId: session, translator: &translator)
        XCTAssertEqual(state.messages(for: session).map(\.id), ["f", "q"])
    }

    // MARK: A delivery that ends without the engine's answer

    func testADroppedConnectionQueuesThePromptAgainForTheNextOne() {
        let state = AppState()
        state.sessions[session] = SessionSnapshot(id: session)
        let outbox = outbox()
        outbox.appState = state
        state.appendMessageBeforeThinking(ChatMessage(id: "a", text: "a", type: .user, status: .sending), for: session)
        let entry = outbox.entry("a", messageId: "a", sessionId: session, isVoice: true)

        let again = outbox.deliveryFailed(entry, error: EngineRPCError.connectionLost, connected: true,
                                          newerConnection: false)
        XCTAssertFalse(again, "not on the connection that lost it")
        XCTAssertEqual(outbox.entries, [entry])
        XCTAssertEqual(state.messages(for: session).first?.status, .queued)
        XCTAssertEqual(outbox.takeAll().due, [entry], "the next connection sends it, with its message id")
    }

    func testADroppedConnectionSendsAgainAtOnceWhenANewerOneIsUp() {
        let outbox = outbox()
        let entry = outbox.entry("a", messageId: "a", sessionId: session, isVoice: false)
        XCTAssertTrue(outbox.deliveryFailed(entry, error: EngineRPCError.notConnected, connected: true,
                                            newerConnection: true))
        XCTAssertTrue(outbox.isEmpty)
    }

    func testATimeoutSendsAgainOnAConnectionStillUp() {
        let outbox = outbox()
        let entry = outbox.entry("a", messageId: "a", sessionId: session, isVoice: false)
        XCTAssertTrue(outbox.deliveryFailed(entry, error: EngineRPCError.timedOut, connected: true,
                                            newerConnection: false))
        XCTAssertFalse(outbox.deliveryFailed(entry, error: EngineRPCError.timedOut, connected: false,
                                             newerConnection: false))
        XCTAssertEqual(outbox.entries, [entry])
    }

    func testTheEnginesRefusalGivesThePromptUpAndSaysSo() {
        let state = AppState()
        state.sessions[session] = SessionSnapshot(id: session)
        let outbox = outbox()
        outbox.appState = state
        var given: [String] = []
        outbox.onGiveUp = { given.append($0.messageId) }
        state.appendMessageBeforeThinking(ChatMessage(id: "a", text: "a", type: .user, status: .sending), for: session)
        let entry = outbox.entry("a", messageId: "a", sessionId: session, isVoice: false)
        let refusal = EngineRPCError.engine(RPCError(code: .notFound, message: "no such session"))
        XCTAssertFalse(outbox.deliveryFailed(entry, error: refusal, connected: true, newerConnection: true))
        XCTAssertTrue(outbox.isEmpty)
        XCTAssertEqual(given, ["a"])
        XCTAssertEqual(state.messages(for: session).first?.status, .failed)
    }

    /// Its time counts from when it was written, not from when the connection lost it.
    func testAPromptLostTooLateIsGivenUpAndTheOwnerIsTold() {
        let outbox = outbox()
        var given: [String] = []
        outbox.onGiveUp = { given.append($0.messageId) }
        let entry = outbox.entry("a", messageId: "a", sessionId: session, isVoice: true)
        now += PromptOutbox.timeToLive
        XCTAssertFalse(outbox.deliveryFailed(entry, error: EngineRPCError.connectionLost, connected: false,
                                             newerConnection: false))
        XCTAssertTrue(outbox.isEmpty)
        XCTAssertEqual(given, ["a"])
    }

    /// A prompt lost on its way goes back before those written after it.
    func testAPromptQueuedAgainKeepsTheOrderOfWriting() {
        let outbox = outbox()
        let first = outbox.entry("one", messageId: "a", sessionId: session, isVoice: false)
        now += 1
        outbox.add("two", messageId: "b", sessionId: session, isVoice: false)
        _ = outbox.deliveryFailed(first, error: EngineRPCError.connectionLost, connected: false, newerConnection: false)
        XCTAssertEqual(outbox.takeAll().due.map(\.messageId), ["a", "b"])
    }

    func testItKeepsAPromptAsLongAsTheOtherClients() {
        XCTAssertEqual(PromptOutbox.timeToLive, 120)
    }

    func testAnAnswerDoesNotMarkAQueuedOrFailedPromptAsDelivered() {
        let state = AppState()
        state.sessions[session] = SessionSnapshot(id: session)
        state.appendMessageBeforeThinking(ChatMessage(id: "q", text: "queued", type: .user, status: .queued), for: session)
        state.appendMessageBeforeThinking(ChatMessage(id: "f", text: "failed", type: .user, status: .failed), for: session)
        state.appendMessageBeforeThinking(ChatMessage(id: "s", text: "sent", type: .user, status: .sent), for: session)
        state.markPendingAsDelivered(for: session)
        let statuses = Dictionary(uniqueKeysWithValues: state.messages(for: session).map { ($0.id, $0.status) })
        XCTAssertEqual(statuses["q"], .queued)
        XCTAssertEqual(statuses["f"], .failed)
        XCTAssertEqual(statuses["s"], .delivered)
    }
}

/// What the user is saying in voice mode (`LiveTranscript`): shown from speech detection, gone
/// when sent or dropped, and dropped when the voice FSM goes back to listening without sending.
@MainActor
final class LiveTranscriptTests: XCTestCase {
    override func tearDown() async throws {
        LiveTranscript.shared.dropped()
    }

    func testSpeechStartsTheMeterUntilTheFirstWord() {
        let state = AppState()
        let transcript = LiveTranscript.shared
        state.voiceFSMState = .listeningReady
        XCTAssertFalse(transcript.isVisible)
        state.voiceFSMState = .capturing
        transcript.update(" ")
        transcript.update(".")
        XCTAssertTrue(transcript.showsWave)
        XCTAssertTrue(transcript.isVisible)
        XCTAssertFalse(state.showsLiveTranscript(settingOn: false))
        XCTAssertTrue(state.showsLiveTranscript(settingOn: true))
        transcript.update("Hello")
        XCTAssertFalse(transcript.showsWave)
        XCTAssertTrue(transcript.isVisible)
        transcript.sent()
        XCTAssertFalse(transcript.isVisible)
    }

    func testDiscardOrLeavingCaptureWithoutWordsRemovesTheMeter() {
        let state = AppState()
        let transcript = LiveTranscript.shared
        for end in [VoiceConversationState.listeningReady, .inactive, .error, .transcribing] {
            state.voiceFSMState = .capturing
            XCTAssertTrue(transcript.showsWave)
            state.voiceFSMState = end
            XCTAssertFalse(transcript.isVisible)
        }
        state.voiceFSMState = .capturing
        transcript.dropped()
        XCTAssertFalse(transcript.isVisible)
    }

    func testItShowsTheRecognizedWordsTrimmed() {
        LiveTranscript.shared.update("  pruébalo con 3G ")
        XCTAssertEqual(LiveTranscript.shared.text, "pruébalo con 3G")
        LiveTranscript.shared.sent()
        XCTAssertEqual(LiveTranscript.shared.text, "")
    }

    func testListeningAgainWithoutSendingDropsIt() {
        let state = AppState()
        state.voiceFSMState = .capturing
        LiveTranscript.shared.update("para")
        state.voiceFSMState = .transcribing
        XCTAssertEqual(LiveTranscript.shared.text, "para", "kept while it is transcribed")
        state.voiceFSMState = .listeningReady
        XCTAssertEqual(LiveTranscript.shared.text, "", "a voice command is not sent: its bubble goes")
    }
}
