// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import Foundation
import KoeWire
import XCTest
@testable import KoeCode

/// A tool call the agent's own automatic mode blocked, as the chat shows it live (translator →
/// `ActionDispatcher` → `ChatEventHandler`) and in the history (`HostSessionFeed.message(for:)`):
/// with the engine's reason when it gives one, a plain failed row when it does not. And the
/// permission card of an order's turn: the order's words, device and time, one use only.
@MainActor
final class AutoModeBlockTests: XCTestCase {
    private let appId = UUID()
    private let reason = "[Destructive or Unwanted Actions] deploy.sh community"

    /// 01:16 on 27 Nov 2026, UTC.
    private let wordsAt: Int64 = 1_795_741_000_000

    private func toolItem(state: ChatToolState, reason: String?, agentID: String? = nil,
                          id: String = "it-deploy", rev: Int64 = 1) -> ChatItem {
        ChatItem(id: id, sessionID: EngineID.wire(appId), rev: rev, ts: wordsAt, kind: .tool,
                 tool: ChatTool(toolUseID: "tu-deploy", name: "Bash", agentID: agentID,
                                input: ["command": .string("./deploy.sh community")], state: state,
                                denialReason: reason))
    }

    private func liveRows(_ items: [ChatItem]) -> [ChatMessage] {
        let state = AppState()
        state.upsertSession(SessionSnapshot(id: appId))
        state.activeSessionId = appId
        let dispatcher = ActionDispatcher(state: state)
        let chat = ChatEventHandler(appState: state)
        dispatcher.chatEventHandler = chat
        var translator = EngineSessionTranslator(appSessionId: appId)
        for item in items {
            for event in translator.apply(chatItem: item) { dispatcher.processEvent(event) }
        }
        let rows = state.messages(for: appId).filter { $0.type != .thinking }
        withExtendedLifetime(chat) {}
        return rows
    }

    // MARK: The blocked tool

    func testADeniedCallWithAReasonShowsItOnTheHistoryPath() throws {
        let message = try XCTUnwrap(HostSessionFeed.message(for: toolItem(state: .denied, reason: reason)))
        XCTAssertEqual(message.id, "tu-deploy")
        XCTAssertEqual(message.type, .tool(name: "Bash", success: false))
        XCTAssertTrue(message.isComplete)
        XCTAssertEqual(message.denialReason, reason, "the engine's text, verbatim")
    }

    func testADeniedCallWithAReasonShowsItOnTheLivePath() throws {
        let rows = liveRows([toolItem(state: .running, reason: nil), toolItem(state: .denied, reason: reason, rev: 2)])
        XCTAssertEqual(rows.count, 1, "\(rows)")
        let row = try XCTUnwrap(rows.first)
        XCTAssertEqual(row.type, .tool(name: "Bash", success: false))
        XCTAssertTrue(row.isComplete)
        XCTAssertEqual(row.denialReason, reason)
        let history = try XCTUnwrap(HostSessionFeed.message(for: toolItem(state: .denied, reason: reason, rev: 2)))
        XCTAssertEqual(row.id, history.id)
        XCTAssertEqual(row.text, history.text)
        XCTAssertEqual(row.denialReason, history.denialReason, "the same row live and in the history")
    }

    func testAReasonThatComesInALaterRevisionReachesTheRow() throws {
        let rows = liveRows([toolItem(state: .denied, reason: nil),
                             toolItem(state: .denied, reason: reason, rev: 2),
                             toolItem(state: .denied, reason: "[Production Deploy]", rev: 3)])
        XCTAssertEqual(rows.count, 1, "\(rows)")
        XCTAssertEqual(rows.first?.denialReason, "[Production Deploy]", "a later denial of the same item updates it")
    }

    func testADeniedCallWithoutAReasonIsTodaysFailedRow() throws {
        for reason in [nil, "", "  \n"] as [String?] {
            let history = try XCTUnwrap(HostSessionFeed.message(for: toolItem(state: .denied, reason: reason)))
            XCTAssertEqual(history.type, .tool(name: "Bash", success: false))
            XCTAssertNil(history.denialReason, "no empty reason line for \(String(describing: reason))")
            let live = try XCTUnwrap(liveRows([toolItem(state: .denied, reason: reason)]).first)
            XCTAssertEqual(live.type, .tool(name: "Bash", success: false))
            XCTAssertNil(live.denialReason)
            XCTAssertEqual(live, history)
        }
    }

    func testOnlyADeniedCallCarriesAReason() throws {
        // The engine sends a reason only with `denied`; a stray one on another state is not a block.
        for state in [ChatToolState.succeeded, .failed, .running] {
            let message = try XCTUnwrap(HostSessionFeed.message(for: toolItem(state: state, reason: reason)))
            XCTAssertNil(message.denialReason, "\(state)")
        }
    }

    func testASubagentsBlockedCallShowsItsReasonLiveAndInHistory() throws {
        let item = toolItem(state: .denied, reason: reason, agentID: "sub-1")
        let history = try XCTUnwrap(HostSessionFeed.message(for: item))
        XCTAssertEqual(history.id, "tu-deploy")
        XCTAssertEqual(history.denialReason, reason)
        let rows = liveRows([item])
        XCTAssertEqual(rows.map(\.id), [history.id])
        XCTAssertEqual(rows.first?.denialReason, reason)
    }
}
