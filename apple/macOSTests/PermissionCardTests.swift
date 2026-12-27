// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import Foundation
import KoeWire
import XCTest
@testable import KoeCode

/// The permission card's model (`PermissionCard`): its buttons from the request's options, what
/// each one answers, and the one the voice highlights.
final class PermissionCardTests: XCTestCase {
    /// An ACP agent's own options, with its names.
    static let acpOptions = [
        PermissionChoice(optionId: "proceed_once", kind: .allowOnce, name: "Permitir una vez"),
        PermissionChoice(optionId: "proceed_always", kind: .allowAlways, name: "Permitir siempre «npm install»"),
        PermissionChoice(optionId: "cancel", kind: .rejectOnce, name: "Rechazar"),
        PermissionChoice(optionId: "never", kind: .rejectAlways, name: "Rechazar siempre"),
    ]
    /// An ACP agent that rejects only for good.
    static let acpWithoutRejectOnce = [
        PermissionChoice(optionId: "proceed_once", kind: .allowOnce, name: "Allow"),
        PermissionChoice(optionId: "proceed_always", kind: .allowAlways, name: "Always allow"),
        PermissionChoice(optionId: "never", kind: .rejectAlways, name: "Never"),
    ]
    /// What the engine gives Claude Code (and every agent without options of its own): its
    /// own ids, no names; «always» only when the request offers it.
    static let claudeCodeOptions = [
        PermissionChoice(optionId: "allow_once", kind: .allowOnce),
        PermissionChoice(optionId: "allow_always", kind: .allowAlways),
        PermissionChoice(optionId: "reject_once", kind: .rejectOnce),
    ]
    static let claudeCodeWithoutAlways = [
        PermissionChoice(optionId: "allow_once", kind: .allowOnce),
        PermissionChoice(optionId: "reject_once", kind: .rejectOnce),
    ]

    private struct Expected: Equatable {
        let id: String
        let title: String
        let isPrimary: Bool
        let isReject: Bool
        let answer: PermissionAnswer
    }

    private func buttons(_ card: PermissionCard) -> [Expected] {
        card.buttons.map { Expected(id: $0.id, title: $0.title, isPrimary: $0.isPrimary, isReject: $0.isReject,
                                    answer: $0.answer) }
    }

    func testAnACPAgentsOptionsKeepTheirOrderAndNamesAndAnswerByOption() {
        let card = PermissionCard(options: Self.acpOptions)
        XCTAssertEqual(buttons(card), [
            Expected(id: "proceed_once", title: "Permitir una vez", isPrimary: true, isReject: false,
                     answer: PermissionAnswer(granted: true, always: false, optionId: "proceed_once")),
            Expected(id: "proceed_always", title: "Permitir siempre «npm install»", isPrimary: false, isReject: false,
                     answer: PermissionAnswer(granted: true, always: true, optionId: "proceed_always")),
            Expected(id: "cancel", title: "Rechazar", isPrimary: false, isReject: true,
                     answer: PermissionAnswer(granted: false, always: false, optionId: "cancel")),
            Expected(id: "never", title: "Rechazar siempre", isPrimary: false, isReject: true,
                     answer: PermissionAnswer(granted: false, always: false, optionId: "never")),
        ])
        XCTAssertNil(card.voiceHighlightedId)
    }

    func testOptionsWithoutANameAreNamedByTheirKind() {
        let card = PermissionCard(options: Self.claudeCodeOptions + [PermissionChoice(optionId: "r2", kind: .rejectAlways)])
        XCTAssertEqual(buttons(card), [
            Expected(id: "allow_once", title: L10n.allow, isPrimary: true, isReject: false,
                     answer: PermissionAnswer(granted: true, always: false, optionId: "allow_once")),
            Expected(id: "allow_always", title: L10n.always, isPrimary: false, isReject: false,
                     answer: PermissionAnswer(granted: true, always: true, optionId: "allow_always")),
            Expected(id: "reject_once", title: L10n.deny, isPrimary: false, isReject: true,
                     answer: PermissionAnswer(granted: false, always: false, optionId: "reject_once")),
            Expected(id: "r2", title: L10n.deny, isPrimary: false, isReject: true,
                     answer: PermissionAnswer(granted: false, always: false, optionId: "r2")),
        ])
        // An empty name is no name.
        XCTAssertEqual(PermissionCard(options: [PermissionChoice(optionId: "a", kind: .allowOnce, name: "")]).buttons.map(\.title), [L10n.allow])
    }

    func testAKindTheAppDoesNotKnowIsKeptWithItsNameAndAnswersNarrowest() {
        let options = [
            PermissionChoice(optionId: "a", kind: .allowOnce, name: "Allow"),
            PermissionChoice(optionId: "ask", kind: .unknown("ask_later"), name: "Ask me later"),
            PermissionChoice(optionId: "nameless", kind: .unknown("ask_later")),
        ]
        let card = PermissionCard(options: options)
        XCTAssertEqual(card.buttons.map(\.id), ["a", "ask"], "an unknown kind without a name has nothing to call it")
        XCTAssertEqual(card.buttons[1].answer, PermissionAnswer(granted: false, always: false, optionId: "ask"))
        XCTAssertFalse(card.buttons[1].isReject)
    }

    func testTheOptionsSurviveAStoredPermissionAndAnOldOneHasNone() throws {
        let info = PermissionInfo(requestId: "r-t1", tool: "Bash", toolUseId: "t1", message: "ls", options: Self.acpOptions)
        let decoded = try JSONDecoder().decode(PermissionInfo.self, from: JSONEncoder().encode(info))
        XCTAssertEqual(decoded.options, Self.acpOptions)
        let old = try JSONDecoder().decode(PermissionInfo.self, from: Data(#"{"requestId":"r-t1","tool":"Bash","message":"ls"}"#.utf8))
        XCTAssertNil(old.options)
    }

    func testTheEnginesOptionsBecomeTheCardsChoices() {
        let pending = PendingPermission(
            requestID: "r-t1", toolUseID: "t1", tool: "Bash", message: EngineSessionTranslatorTests.permissionText, allowAlways: true,
            options: [PermissionOption(optionID: "proceed_once", kind: .allowOnce, name: "Allow"),
                      PermissionOption(optionID: "x", kind: .unknown("later"), name: "Later"),
                      PermissionOption(optionID: "allow_always", kind: .allowAlways)])
        XCTAssertEqual(EngineSessionTranslator.permissionInfo(pending).options, [
            PermissionChoice(optionId: "proceed_once", kind: .allowOnce, name: "Allow"),
            PermissionChoice(optionId: "x", kind: .unknown("later"), name: "Later"),
            PermissionChoice(optionId: "allow_always", kind: .allowAlways),
        ])
        let none = PendingPermission(requestID: "r-t1", toolUseID: "t1", tool: "Bash", message: EngineSessionTranslatorTests.permissionText,
                                     allowAlways: true, options: [])
        XCTAssertNil(EngineSessionTranslator.permissionInfo(none).options)
    }

    // MARK: The voice

    /// The one translation: allow → allow_once, always → allow_always, deny → reject_once or,
    /// without one, reject_always; nothing → none.
    func testTheVoicesChoiceTranslatesToTheOptionOfItsKind() {
        let all: [PermissionChoice.Kind] = [.allowOnce, .allowAlways, .rejectOnce, .rejectAlways]
        let rows: [(PermissionResponseSelection, [PermissionChoice.Kind], Int?)] = [
            (.allow, all, 0),
            (.always, all, 1),
            (.deny, all, 2),
            (.none, all, nil),
            (.deny, [.allowOnce, .rejectAlways], 1),
            (.deny, [.rejectAlways, .rejectOnce], 1),
            (.deny, [.allowOnce, .allowAlways], nil),
            (.always, [.allowOnce, .rejectOnce], nil),
            (.allow, [.allowAlways, .rejectOnce], nil),
            (.allow, [.unknown("x"), .allowOnce, .allowOnce], 1),
            (.allow, [], nil),
        ]
        for (selection, kinds, expected) in rows {
            XCTAssertEqual(PermissionCard.voiceChoice(selection, among: kinds), expected, "\(selection) in \(kinds)")
        }
    }

    /// The card's state: what the voice chose, over the options of ACP, and of Claude Code.
    func testTheCardHighlightsTheOptionTheVoiceChose() {
        let rows: [(String, [PermissionChoice], [PermissionResponseSelection: String?])] = [
            ("ACP", Self.acpOptions,
             [.allow: "proceed_once", .always: "proceed_always", .deny: "cancel", .none: nil]),
            ("ACP without reject_once", Self.acpWithoutRejectOnce,
             [.allow: "proceed_once", .always: "proceed_always", .deny: "never", .none: nil]),
            ("Claude Code", Self.claudeCodeOptions,
             [.allow: "allow_once", .always: "allow_always", .deny: "reject_once", .none: nil]),
            ("Claude Code without always", Self.claudeCodeWithoutAlways,
             [.allow: "allow_once", .always: nil, .deny: "reject_once", .none: nil]),
        ]
        for (name, options, expected) in rows {
            for (selection, id) in expected {
                let card = PermissionCard(options: options, voiceSelection: selection)
                XCTAssertEqual(card.voiceHighlightedId, id, "\(name), \(selection)")
                if let id {
                    // What the highlighted button sends is the decision the voice says.
                    let answer = card.buttons.first { $0.id == id }?.answer
                    XCTAssertEqual(answer?.granted, selection != .deny, "\(name), \(selection)")
                    XCTAssertEqual(answer?.always, selection == .always, "\(name), \(selection)")
                }
            }
        }
    }
}

/// A card's button through the dispatcher: an option goes to `onRespondPermissionOption` with
/// its id, an answer without one to `onRespondPermission`, as the voice and the alerts send it.
@MainActor
final class PermissionAnswerRoutingTests: XCTestCase {
    func testAnOptionGoesWithItsIdAndADecisionWithout() {
        let state = AppState()
        let dispatcher = ActionDispatcher(state: state)
        let sessionId = UUID()
        state.upsertSession(SessionSnapshot(id: sessionId))
        func ask() {
            dispatcher.processEvent(.permissionRequested(
                sessionId: sessionId, permission: PermissionInfo(requestId: "r-1", tool: "Bash", message: "ls")))
        }
        var byDecision: [String] = []
        var byOption: [String] = []
        dispatcher.onRespondPermission = { _, granted, always in byDecision.append("\(granted) \(always)") }
        dispatcher.onRespondPermissionOption = { _, granted, always, optionId in
            byOption.append("\(granted) \(always) \(optionId)")
        }
        ask()
        dispatcher.pressPermission(in: sessionId, granted: true, always: true, optionId: "proceed_always")
        ask()
        dispatcher.pressPermission(in: sessionId, granted: false, always: false)
        XCTAssertEqual(byOption, ["true true proceed_always"])
        XCTAssertEqual(byDecision, ["false false"])

        // Nobody listening for options: the decision still goes out.
        dispatcher.onRespondPermissionOption = nil
        ask()
        dispatcher.pressPermission(in: sessionId, granted: false, always: false, optionId: "never")
        XCTAssertEqual(byDecision, ["false false", "false false"])
    }

    func testAPendingRequestsOptionsReachTheCardAndGoWhenItIsAnswered() {
        let state = AppState()
        let dispatcher = ActionDispatcher(state: state)
        let sessionId = UUID()
        state.upsertSession(SessionSnapshot(id: sessionId))
        dispatcher.processEvent(.permissionRequested(sessionId: sessionId, permission: PermissionInfo(
            requestId: "r-t1", tool: "Bash", toolUseId: "t1", message: "npm install", options: PermissionCardTests.acpOptions)))
        XCTAssertEqual(state.sessions[sessionId]?.pendingPermissionOptions, PermissionCardTests.acpOptions)
        XCTAssertEqual(state.observedSession(for: sessionId).permissionCard.buttons.map(\.id),
                       PermissionCardTests.acpOptions.map(\.optionId))
        dispatcher.pressPermission(in: sessionId, granted: true, always: false, optionId: "proceed_once")
        XCTAssertNil(state.sessions[sessionId]?.pendingPermissionOptions)
    }
}

/// The answer on the wire, over the in-memory engine: the `option_id` of the button pressed and
/// its decision, and the card the request's options give.
@MainActor
final class PermissionAnswerByOptionTests: XCTestCase {
    private var engine: FakeEngine!
    private var client: EngineClient!

    override func tearDown() async throws {
        await client?.disconnect()
        client = nil
        engine = nil
        try await super.tearDown()
    }

    private func connect() async throws {
        engine = FakeEngine()
        engine.rpcResponder = { RPCResult(id: $0.id, result: [:]) }
        client = EngineClient(configuration: engine.configuration())
        let state = await client.connect()
        XCTAssertTrue(state.isConnected, "\(state)")
    }

    /// The request as the engine shows it, with the agent's options.
    private func pending(options: [PermissionOption]?) -> PendingPermission {
        PendingPermission(requestID: "r-tu-1", toolUseID: "tu-1", tool: "Bash", message: EngineSessionTranslatorTests.permissionText,
                          allowAlways: true, options: options)
    }

    private static let acpOptions = PermissionCardTests.acpOptions.map {
        PermissionOption(optionID: $0.optionId, kind: PermissionOptionKind(rawValue: $0.kind.rawValue), name: $0.name)
    }

    /// Presses one of the card's buttons: the shared command the Mac and the iPhone send.
    private func press(_ button: PermissionCard.Button) async throws -> PermissionAnswerParams {
        let before = sentAnswers().count
        var translator = EngineSessionTranslator(appSessionId: EngineSessionTranslatorTests.appId)
        try await EngineSessionCommands(sessionId: EngineSessionTranslatorTests.appId)
            .answerPermission(EngineSessionCommands.response(granted: button.answer.granted, always: button.answer.always),
                              optionId: button.answer.optionId, requestId: "r-tu-1", translator: &translator)
            .run(on: client)
        try await waitUntil(2, "permission.answer") { self.sentAnswers().count > before }
        return try sentAnswers()[before].params(RPCMethods.PermissionAnswer.self)
    }

    private func sentAnswers() -> [RPC] {
        engine.transports.flatMap(\.sentFrames).compactMap { frame in
            if case .rpc(let rpc) = frame.message, rpc.method == RPCMethods.PermissionAnswer.name { return rpc }
            return nil
        }
    }

    func testTheCardHasTheAgentsOptionsAndEachButtonSendsItsId() async throws {
        try await connect()
        let info = EngineSessionTranslator.permissionInfo(pending(options: Self.acpOptions))
        let card = PermissionCard(options: try XCTUnwrap(info.options))
        XCTAssertEqual(card.buttons.map(\.title), PermissionCardTests.acpOptions.map { $0.name! })

        let expected: [(String, PermissionAnswerParamsDecision)] = [
            ("proceed_once", .allow), ("proceed_always", .allowAlways), ("cancel", .deny), ("never", .deny),
        ]
        for (button, (optionId, decision)) in zip(card.buttons, expected) {
            let params = try await press(button)
            XCTAssertEqual(params.optionID, optionId)
            XCTAssertEqual(params.decision, decision, optionId)
            XCTAssertEqual(params.requestID, "r-tu-1")
        }
    }
}
