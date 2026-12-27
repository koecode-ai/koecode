// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import Foundation
import KoeWire
import XCTest
@testable import KoeCode

/// On the iPhone/iPad, a turn the engine opened
/// (`turn_origin: background`) through `HostSessionFeed`, `SessionSnapshot.apply(engine:)` and
/// `ActionDispatcher`, over the in-memory engine: the state the views read says it is a
/// background turn, no cancel sends `session.cancel`, and a prompt of this app makes it the
/// user's at once.
@MainActor
final class BackgroundTurnFeedTests: XCTestCase {
    private let appId = UUID()
    private var engineId: String { EngineID.wire(appId) }
    private var engine: FakeEngine!
    private var client: EngineClient!
    private var state: AppState!
    private var dispatcher: ActionDispatcher!
    private var chat: ChatEventHandler!
    private var tts: MockTTSService!
    private var feed: HostSessionFeed!
    private var rev: Int64 = 0

    override func setUp() async throws {
        try await super.setUp()
        engine = FakeEngine()
        engine.rpcResponder = { rpc in RPCResult(id: rpc.id, result: [:]) }
        client = EngineClient(configuration: engine.configuration())
        let connected = await client.connect()
        XCTAssertTrue(connected.isConnected, "\(connected)")

        state = AppState()
        state.upsertSession(SessionSnapshot(id: appId))
        state.activeSessionId = appId
        dispatcher = ActionDispatcher(state: state)
        chat = ChatEventHandler(appState: state)
        tts = MockTTSService()
        dispatcher.chatEventHandler = chat
        dispatcher.ttsService = tts
        dispatcher.voiceFSMAdapter?.speechOverride = tts
        feed = HostSessionFeed(client: client)
        feed.appState = state
        feed.dispatcher = dispatcher
        // As `HostConnection` wires it.
        dispatcher.onCancelExecution = { [weak feed] id in feed?.cancel(sessionId: id) }
        apply(.idle)
    }

    override func tearDown() async throws {
        await client?.disconnect()
        client = nil
        engine = nil
        feed = nil
        try await super.tearDown()
    }

    /// The session's next state, as `HostConnection` applies it: the feed's events first, then
    /// the snapshot.
    private func apply(_ activity: SessionActivity, origin: TurnOrigin? = nil) {
        rev += 1
        let session = KoeWire.Session(id: engineId, rev: rev, name: "S", kind: .agent, path: "~/p", fullPath: "/tmp/p",
                                        sortOrder: 0, isOrchestrator: false, agentSessionID: "agent-1",
                                        status: .running, activity: activity, turnOrigin: origin,
                                        activeSubagentIDs: [], pendingPermission: nil, holdingPeerMessage: false)
        feed.apply(sessions: [session])
        state.updateSession(appId) { $0.apply(engine: session) }
    }

    private var snapshot: SessionSnapshot { state.sessions[appId] ?? SessionSnapshot(id: appId) }

    private func sent(_ method: String) -> [RPC] {
        engine.transports.flatMap(\.sentFrames).compactMap { frame in
            if case .rpc(let rpc) = frame.message, rpc.method == method { return rpc }
            return nil
        }
    }

    private func cancelLines() -> Int {
        state.messages(for: appId).filter { $0.text == L10n.chatStatusCancelled }.count
    }

    /// Time for an rpc that should not go out to go out.
    private func settle() async throws {
        try await Task.sleep(for: .milliseconds(100))
    }

    // MARK: What the views read of a background turn

    func testABackgroundTurnIsNotTheUsersWorkingOrCompacting() {
        for activity in [SessionActivity.working, .compacting] {
            apply(activity, origin: .background)
            XCTAssertTrue(snapshot.isBackgroundTurn, "\(activity)")
            XCTAssertTrue(snapshot.isProcessing, "\(activity)")
            XCTAssertFalse(snapshot.isStoppableTurn, "no stop button while \(activity)")
            XCTAssertEqual(snapshot.phaseText, activity == .working ? L10n.workingInBackground : L10n.compactingContext, "\(activity)")

            apply(.idle)
            XCTAssertFalse(snapshot.isBackgroundTurn, "\(activity) ended")
            XCTAssertFalse(snapshot.isStoppableTurn)
        }

        // The user's next turn shows as ever.
        apply(.working, origin: .user)
        XCTAssertFalse(snapshot.isBackgroundTurn)
        XCTAssertTrue(snapshot.isStoppableTurn)
        XCTAssertTrue(snapshot.isThinking)
        XCTAssertEqual(snapshot.phaseText, L10n.processing)
    }

    /// A turn that waits for the user (a permission, a dialog) is not a background one.
    func testABackgroundTurnThatWaitsForTheUserIsNotBackground() {
        apply(.waitingPermission, origin: .background)
        XCTAssertFalse(snapshot.isBackgroundTurn)
    }

    // MARK: Cancelling

    func testNoCancelSendsSessionCancelInABackgroundTurn() async throws {
        for activity in [SessionActivity.working, .compacting] {
            apply(activity, origin: .background)
            dispatcher.dispatch(.cancelExecution(sessionId: appId))
            feed.cancel(sessionId: appId)
            try await settle()
            XCTAssertTrue(sent(RPCMethods.SessionCancel.name).isEmpty, "\(activity)")
            XCTAssertEqual(cancelLines(), 0, "\(activity)")
            XCTAssertTrue(snapshot.isProcessing, "the turn goes on while \(activity)")
            apply(.idle)
        }
    }

    // MARK: A prompt of this app, and «turn_origin changes in the middle of a turn»

    func testAPromptOfThisAppMakesTheTurnTheUsersAtOnce() async throws {
        // A prompt goes out once the feed has seen the connection; before, it waits «En cola».
        feed.start()
        try await waitUntil(3, "the feed sees the connection") { feed.isAuthenticated }
        apply(.working, origin: .background)
        XCTAssertNotNil(feed.sendPrompt("hola", isVoice: false))
        XCTAssertFalse(snapshot.isBackgroundTurn, "at once, before the engine says so")
        XCTAssertTrue(snapshot.isStoppableTurn)
        XCTAssertTrue(snapshot.isThinking)

        // The `background` the engine still had does not take the turn back.
        apply(.working, origin: .background)
        XCTAssertFalse(snapshot.isBackgroundTurn)
        apply(.working, origin: .user)
        XCTAssertFalse(snapshot.isBackgroundTurn)

        dispatcher.dispatch(.cancelExecution(sessionId: appId))
        try await waitUntil(3, "session.cancel goes out") { sent(RPCMethods.SessionCancel.name).count == 1 }

        // The claim ended with the engine's `user`: a later `background` is followed again.
        apply(.working, origin: .background)
        XCTAssertTrue(snapshot.isBackgroundTurn)
    }

    func testTheTurnFollowsTheEnginesOriginInTheMiddleOfATurn() {
        apply(.working, origin: .background)
        apply(.working, origin: .user)
        XCTAssertFalse(snapshot.isBackgroundTurn, "another device's prompt made it the user's")
        XCTAssertTrue(snapshot.isStoppableTurn)
        apply(.working, origin: .background)
        XCTAssertTrue(snapshot.isBackgroundTurn)
    }

    /// A session that is not the one shown gets the same state: it comes from the engine's
    /// session, not from the view.
    func testASessionNotShownGetsTheMarkToo() {
        state.activeSessionId = nil
        apply(.working, origin: .background)
        XCTAssertTrue(snapshot.isBackgroundTurn)
    }
}
