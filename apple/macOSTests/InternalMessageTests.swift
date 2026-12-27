// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import Foundation
import KoeWire
import XCTest
@testable import KoeCode

/// The engine's `peer` chat items as the chat and the voice take them: who sent one comes from
/// its `peer_kind`, never from its text, and none is the user's prompt. An internal message of
/// the engine (`app`) shows as KoeCode's; only a prompt of an older conversation is recognised
/// by its text.
@MainActor
final class InternalMessageTests: XCTestCase {
    private let appId = UUID()

    private func peer(_ kind: ChatPeerKind, text: String = "Hola", outgoing: Bool = false,
                      sessionName: String? = nil, id: String = "p1", rev: Int64 = 1) -> ChatItem {
        ChatItem(id: id, sessionID: EngineID.wire(appId), rev: rev, ts: 1_000, kind: .peer,
                 peer: ChatPeer(messageID: id, text: text, outgoing: outgoing, peerKind: kind, sessionName: sessionName))
    }

    private func prompt(_ text: String, id: String = "u1") -> ChatItem {
        ChatItem(id: id, sessionID: EngineID.wire(appId), rev: 1, ts: 1_000, kind: .user,
                 user: ChatUser(text: text, voice: false, delivery: .delivered))
    }

    // MARK: The chat

    func testEachPeerKindShowsWhoSentItNeverTheUser() {
        let cases: [(ChatItem, String?)] = [
            (peer(.app), L10n.appName),
            (peer(.session, sessionName: "web"), "web"),
            (peer(.session), nil),
            (peer(.koe), L10n.orchestratorSessionName),
            (peer(.backgroundTask), L10n.peerMessageBackgroundTask),
            (peer(.subagent), L10n.peerMessageSubagent),
            (peer(.unknown("later"), sessionName: "x"), "x"),
        ]
        for (item, name) in cases {
            let message = HostSessionFeed.message(for: item)
            XCTAssertEqual(message?.type, .peer(name: name, outgoing: false), "\(item.peer!.peerKind)")
            XCTAssertEqual(message?.text, "Hola")
            XCTAssertEqual(message?.isSubagentReport, item.peer!.peerKind == .subagent, "\(item.peer!.peerKind)")
        }
    }

    /// By its kind, not its text: a session's message that starts like a notice is the session's.
    func testAPeerItemIsNeverRecognisedByItsText() {
        let message = HostSessionFeed.message(for: peer(.session, text: "[KoeCode] Una sesión terminó", sessionName: "web"))
        XCTAssertEqual(message?.type, .peer(name: "web", outgoing: false))
        XCTAssertEqual(message?.text, "[KoeCode] Una sesión terminó")
    }

    /// A notice grouped by plan keeps every section: the bubble folds it like any long message.
    func testAGroupedNoticeIsShownWhole() {
        let grouped = (1...6).map { "Plan \($0)\n- paso \($0) parado" }.joined(separator: "\n\n")
        let message = HostSessionFeed.message(for: peer(.app, text: grouped))
        XCTAssertEqual(message?.text, grouped)
        XCTAssertEqual(message?.type, .peer(name: L10n.appName, outgoing: false))
    }

    func testAnOldConversationsTypedNoticeIsKoeCodesAndTheUsersPromptIsTheirs() {
        let notice = HostSessionFeed.message(for: prompt("[KoeCode] Una sesión terminó"))
        XCTAssertEqual(notice?.type, .peer(name: L10n.appName, outgoing: false))
        XCTAssertEqual(notice?.text, "Una sesión terminó")

        let task = HostSessionFeed.message(for: prompt("<task-notification><summary>Hecho</summary></task-notification>"))
        XCTAssertEqual(task?.type, .peer(name: L10n.peerMessageBackgroundTask, outgoing: false))

        let mine = HostSessionFeed.message(for: prompt("¿Cómo va el plan?"))
        XCTAssertEqual(mine?.type, .user)
    }

    func testAPeerItemGoesOutOnceAsAPeerMessage() {
        var translator = EngineSessionTranslator(appSessionId: appId)
        let first = translator.apply(chatItem: peer(.app, text: "Aviso"))
        XCTAssertEqual(first.map(\.type), [.peerMessage(message: PeerMessageInfo(id: "p1", peerName: L10n.appName,
                                                                                  isOutgoing: false, text: "Aviso"))])
        XCTAssertTrue(translator.apply(chatItem: peer(.app, text: "Aviso", rev: 2)).isEmpty, "a later revision")

        let old = translator.apply(chatItem: prompt("[KoeCode] Aviso viejo", id: "u-old"))
        XCTAssertEqual(old.first?.type, .peerMessage(message: PeerMessageInfo(id: "u-old", peerName: L10n.appName,
                                                                               isOutgoing: false, text: "Aviso viejo")))
        XCTAssertFalse(old.contains { if case .userMessage = $0.type { return true } else { return false } })
    }

    /// The Mac's live path (`HostSessionFeed` → `ActionDispatcher`): the notice is a row of
    /// KoeCode in the chat, and nothing reaches the session's input.
    func testALiveNoticeIsARowOfKoeCode() {
        let state = AppState()
        state.upsertSession(SessionSnapshot(id: appId))
        state.activeSessionId = appId
        let dispatcher = ActionDispatcher(state: state)
        let chat = ChatEventHandler(appState: state)
        dispatcher.chatEventHandler = chat
        var sent: [String] = []
        dispatcher.onSendPrompt = { _, text, _ in sent.append(text) }
        var translator = EngineSessionTranslator(appSessionId: appId)
        for event in translator.apply(chatItem: peer(.app, text: "Plan A bloqueado")) { dispatcher.processEvent(event) }

        let rows = state.messages(for: appId).filter { $0.type != .thinking }
        XCTAssertEqual(rows.map(\.type), [.peer(name: L10n.appName, outgoing: false)])
        XCTAssertEqual(rows.map(\.text), ["Plan A bloqueado"])
        XCTAssertTrue(sent.isEmpty, "nothing is typed into the session")
        withExtendedLifetime(chat) {}
    }

    // MARK: The voice

    func testOnlyParentCallsPlayTheToolTone() {
        let state = AppState()
        state.upsertSession(SessionSnapshot(id: appId))
        state.activeSessionId = appId
        let adapter = VoiceServicesAdapter(appState: state)
        let controller = adapter.controller(for: appId)
        controller.appState = state
        let delegate = MockVoiceConversationDelegate()
        controller.delegate = delegate
        controller.isEnabled = true
        controller.send(.userActivatedVoice)
        controller.send(.servicesReady)
        controller.send(.readyToneCompleted)
        controller.send(.speechStarted)
        controller.send(.speechEnded(audioSamples: []))
        controller.send(.transcriptionCompleted(text: "¿qué tal?"))
        delegate.executedEffects.removeAll()
        let child = ToolInfo(name: "Read", toolUseId: "c", agentId: "child")
        adapter.processAppEvent(.toolStarted(sessionId: appId, tool: child), isActiveSession: true)
        adapter.processAppEvent(.toolFinished(sessionId: appId, tool: child, success: true), isActiveSession: true)
        XCTAssertTrue(delegate.executedEffects.isEmpty)
        let parent = ToolInfo(name: "Read", toolUseId: "p")
        adapter.processAppEvent(.toolStarted(sessionId: appId, tool: parent), isActiveSession: true)
        XCTAssertTrue(delegate.executedEffects.contains(.playToolTone))
    }

    func testNoPeerMessageIsTheUsersPrompt() {
        for kind in ChatPeerKind.knownCases + [.unknown("later")] {
            let info = EngineSessionTranslator.peerInfo(of: peer(kind))!
            XCTAssertEqual(VoiceServicesAdapter.voiceEvent(forPeerMessage: info), .backgroundTurnStarted, "\(kind)")
        }
        let sent = EngineSessionTranslator.peerInfo(of: peer(.session, outgoing: true, sessionName: "web"))!
        XCTAssertNil(VoiceServicesAdapter.voiceEvent(forPeerMessage: sent), "this session's own message")
    }

    /// Koe reads an answer aloud and an internal message arrives: the reading goes on and the
    /// message's answer waits in the queue.
    func testAnInternalMessageWhileSpeakingQueuesItsAnswer() {
        let state = AppState()
        state.upsertSession(SessionSnapshot(id: appId))
        state.activeSessionId = appId
        let adapter = VoiceServicesAdapter(appState: state)
        let controller = adapter.controller(for: appId)
        controller.appState = state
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

        for kind in ChatPeerKind.knownCases {
            let info = EngineSessionTranslator.peerInfo(of: peer(kind, id: "p-\(kind)"))!
            adapter.processAppEvent(.peerMessage(sessionId: appId, message: info), isActiveSession: true)
            XCTAssertEqual(controller.state, .speaking, "\(kind)")
            XCTAssertFalse(delegate.executedEffects.contains(.stopTTS), "the reading goes on: \(kind)")
        }

        adapter.processAppEvent(AppEvent(sessionId: appId, type: .agentResponse(text: "Segunda respuesta")),
                                isActiveSession: true)
        XCTAssertEqual(controller.state, .speaking)
        XCTAssertTrue(delegate.executedEffects.contains(.speakResponse(text: "Segunda respuesta")), "queued after the first")
        XCTAssertFalse(delegate.executedEffects.contains(.stopTTS))
    }
}
