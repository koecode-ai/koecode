// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.
//
// Koe's footprint on a session as the apps show it: the fox from the engine's
// `koe_footprint`, the session menu's «Koe, look after it» / «I'll look after it», and
// Koe's messages in the chat.

import Testing
import Foundation
import KoeWire
@testable import KoeCode

@Suite("Koe's footprint")
@MainActor
struct KoeFootprintTests {

    private static let engineID = UUID().uuidString.lowercased()

    private static func session(footprint: SessionKoeFootprint?, status: SessionStatus = .running,
                                rev: Int64 = 1) -> KoeWire.Session {
        KoeWire.Session(id: engineID, rev: rev, name: "web", kind: .agent,
                          path: "~/web", fullPath: "/tmp/web", sortOrder: 0, isOrchestrator: false,
                          status: status, activity: .idle, activeSubagentIDs: [],
                          holdingPeerMessage: false, koeFootprint: footprint,
                          koeFootprintAt: footprint == nil ? nil : 1_000)
    }

    // MARK: The fox

    @Test("Only `koe` wears the fox; `taken_by_user`, absent and unknown values do not")
    func foxFollowsTheEngine() throws {
        let cases: [(SessionKoeFootprint?, Bool)] = [
            (.koe, true), (.takenByUser, false), (nil, false), (.unknown("later"), false),
        ]
        for (footprint, fox) in cases {
            let snapshot = try #require(SessionSnapshot(engine: Self.session(footprint: footprint)))
            #expect(snapshot.hasKoeFootprint == fox, "\(String(describing: footprint))")
            #expect(SessionSummary(snapshot: snapshot).hasKoeFootprint == fox)
            #expect(SessionRowData(id: snapshot.id, name: "web", path: "~/web", isRunning: true,
                                   isSelected: false, snapshot: snapshot).hasKoeFootprint == fox)
        }
    }

    @Test("The listing alone and the turn state alone both carry it (the Mac's two paths)")
    func listingAndTurnStateCarryIt() throws {
        let listed = try #require(SessionSnapshot(listing: Self.session(footprint: .koe)))
        #expect(listed.hasKoeFootprint)

        var local = SessionSnapshot(id: UUID())
        local.applyTurnState(engine: Self.session(footprint: .koe))
        #expect(local.hasKoeFootprint)
        local.applyTurnState(engine: Self.session(footprint: nil, rev: 2))
        #expect(!local.hasKoeFootprint, "the fox goes as soon as the engine's new state arrives")
    }

    @Test("A session.patch puts the fox and its unset takes it away")
    func patchMovesTheFox() throws {
        let base = Self.session(footprint: nil)
        let given = EngineSessionPatch.apply(
            SessionPatch(sessionID: Self.engineID, rev: 2,
                         changes: SessionChanges(koeFootprint: .koe, koeFootprintAt: 2_000)), to: base)
        #expect(try #require(SessionSnapshot(engine: given)).hasKoeFootprint)
        let taken = EngineSessionPatch.apply(
            SessionPatch(sessionID: Self.engineID, rev: 3, changes: SessionChanges(),
                         unset: ["koe_footprint", "koe_footprint_at"]), to: given)
        #expect(try !#require(SessionSnapshot(engine: taken)).hasKoeFootprint)
    }

    @Test("The observed session follows the snapshot")
    func observedSessionFollows() {
        let state = AppState()
        var snapshot = SessionSnapshot(id: UUID())
        snapshot.hasKoeFootprint = true
        state.upsertSession(snapshot)
        #expect(state.observedSession(for: snapshot.id).hasKoeFootprint)
        snapshot.hasKoeFootprint = false
        state.upsertSession(snapshot)
        #expect(!state.observedSession(for: snapshot.id).hasKoeFootprint)
    }

    // MARK: The menu

    @Test("A running session offers «Koe, look after it» without the fox, «I'll look after it» with it")
    func menuOffersTheRightOption() {
        let give = KoeFootprintAction(isOrchestrator: false, isRunning: true, hasFootprint: false)
        #expect(give == .give)
        #expect(give?.givesToKoe == true)
        #expect(give?.title == L10n.koeFootprintGive)
        let take = KoeFootprintAction(isOrchestrator: false, isRunning: true, hasFootprint: true)
        #expect(take == .take)
        #expect(take?.givesToKoe == false)
        #expect(take?.title == L10n.koeFootprintTake)
    }

    @Test("Koe and a stopped session get neither option")
    func menuHidesTheOptions() {
        for hasFootprint in [false, true] {
            #expect(KoeFootprintAction(isOrchestrator: true, isRunning: true, hasFootprint: hasFootprint) == nil)
            #expect(KoeFootprintAction(isOrchestrator: false, isRunning: false, hasFootprint: hasFootprint) == nil)
        }
    }

    @Test("A refusal shows the engine's reason")
    func refusalShowsTheReason() {
        let error = EngineRPCError.engine(RPCError(code: .invalidParams, message: "session is stopped"))
        let failure = SessionActionFailure(title: L10n.koeFootprintFailed, error: error)
        #expect(failure.title == L10n.koeFootprintFailed)
        #expect(failure.message == "session is stopped")
    }

    @Test("Strings exist in Spanish and English")
    func stringsAreLocalized() throws {
        let keys = ["koe_footprint_mark", "koe_footprint_give", "koe_footprint_take", "koe_footprint_failed",
                    "koe_message_from", "koe_message_to"]
        for language in ["es", "en"] {
            let path = try #require(Bundle.main.path(forResource: "Localizable", ofType: "strings",
                                                     inDirectory: nil, forLocalization: language))
            let table = try #require(NSDictionary(contentsOfFile: path) as? [String: String])
            for key in keys {
                #expect(table[key]?.isEmpty == false, "\(language): \(key)")
            }
        }
    }

    // MARK: Koe's messages

    private static func peer(_ kind: ChatPeerKind, outgoing: Bool = false) -> ChatItem {
        ChatItem(id: "p1", sessionID: engineID, rev: 1, ts: 1_000, kind: .peer,
                 peer: ChatPeer(messageID: "p1", text: "Revisa los tests", outgoing: outgoing, peerKind: kind))
    }

    @Test("Koe's message is Koe's, in the history and live, never the user's nor a session's")
    func koeMessageIsKoes() throws {
        let history = try #require(HostSessionFeed.message(for: Self.peer(.koe)))
        #expect(history.isFromKoe)
        #expect(history.type == .peer(name: L10n.orchestratorSessionName, outgoing: false))
        #expect(history.type != .user)

        for kind in [ChatPeerKind.session, .app, .subagent, .backgroundTask] {
            #expect(HostSessionFeed.message(for: Self.peer(kind))?.isFromKoe == false, "\(kind)")
        }

        let live = try #require(EngineSessionTranslator.peerInfo(of: Self.peer(.koe)))
        #expect(live.isKoe)
        #expect(ChatMessage.peer(live).isFromKoe)
    }
}
