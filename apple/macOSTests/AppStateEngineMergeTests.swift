// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import XCTest
@testable import KoeCode

/// Several engines' sessions in one `AppState`: each engine's list touches only its own
/// sessions, and losing an engine takes only its sessions away.
@MainActor
final class AppStateEngineMergeTests: XCTestCase {
    private let home = UUID()
    private let cloud = UUID()

    private func snapshots(_ ids: [UUID]) -> [UUID: SessionSnapshot] {
        Dictionary(uniqueKeysWithValues: ids.map { ($0, SessionSnapshot(id: $0)) })
    }

    func testEachEngineKeepsItsOwnSessions() {
        let state = AppState()
        let a = UUID(), b = UUID(), c = UUID()
        state.mergeSessions(snapshots([a, b]), from: home)
        state.mergeSessions(snapshots([c]), from: cloud)
        XCTAssertEqual(Set(state.sessions.keys), [a, b, c])
        XCTAssertEqual(state.sessionRef(c), SessionRef(engineId: cloud, sessionId: c))

        // The home engine's list now lacks `b`: only `b` leaves.
        state.mergeSessions(snapshots([a]), from: home)
        XCTAssertEqual(Set(state.sessions.keys), [a, c])
    }

    /// On the Mac the local engine's sessions are in `AppState` unmarked: an engine's list
    /// with the same id never replaces nor claims one, and later leaves it alone.
    func testAnEngineNeverReplacesASessionNoEngineClaims() {
        let state = AppState()
        let local = UUID()
        var mine = SessionSnapshot(id: local)
        mine.name = "local"
        state.upsertSession(mine)
        var theirs = SessionSnapshot(id: local)
        theirs.name = "remote"

        state.mergeSessions([local: theirs], from: cloud)
        XCTAssertEqual(state.sessions[local]?.name, "local")
        XCTAssertNil(state.sessionRef(local))

        state.mergeSessions([:], from: cloud)
        XCTAssertEqual(state.sessions[local]?.name, "local")
    }

    /// Two engines with a session of the same UUID: both show, each under its own engine, and
    /// what the app does on the second one goes out with that engine's own id.
    func testTwoEnginesSessionsWithTheSameIdBothShowAndEachOpensItsOwn() throws {
        let state = AppState()
        let aliases = EngineSessionAliases()
        let shared = UUID()
        let wire = shared.uuidString.lowercased()
        func claim(_ engine: UUID) -> UUID? {
            aliases.claim(wire, engine: engine) { id in
                state.sessionRef(id).map { $0.engineId != engine } ?? false
            }
        }

        let homeId = try XCTUnwrap(claim(home))
        state.mergeSessions(snapshots([homeId]), from: home)
        let cloudId = try XCTUnwrap(claim(cloud))
        state.mergeSessions(snapshots([cloudId]), from: cloud)

        XCTAssertEqual(homeId, shared)
        XCTAssertNotEqual(cloudId, shared)
        XCTAssertEqual(Set(state.sessions.keys), [homeId, cloudId])
        XCTAssertEqual(state.sessionRef(homeId)?.engineId, home)
        XCTAssertEqual(state.sessionRef(cloudId)?.engineId, cloud)

        // Inbound, each engine's events name their own session; outbound, the alias is the
        // second engine's id again. The plain id is not an alias.
        XCTAssertEqual(aliases.local(wire, engine: home), homeId)
        XCTAssertEqual(aliases.local(wire.uppercased(), engine: cloud), cloudId)
        XCTAssertEqual(aliases.wire(of: cloudId), wire)
        XCTAssertNil(aliases.wire(of: homeId))

        // Claimed again after a reconnection, the alias stays; a later list of the same
        // engine keeps both sessions.
        XCTAssertEqual(claim(cloud), cloudId)
        XCTAssertEqual(EngineSessionAliases.alias(of: shared, engine: cloud), cloudId)
        state.mergeSessions(snapshots([homeId]), from: home)
        XCTAssertEqual(Set(state.sessions.keys), [homeId, cloudId])
    }

    /// The one table `EngineID.wire` reads: an alias goes out as the engine's id.
    func testAnAliasGoesOutAsTheEnginesOwnId() throws {
        let id = UUID(), engine = UUID()
        let alias = try XCTUnwrap(EngineSessionAliases.shared.claim(id.uuidString, engine: engine) { _ in true })
        XCTAssertNotEqual(alias, id)
        XCTAssertEqual(EngineID.wire(alias), id.uuidString.lowercased())
        XCTAssertEqual(EngineID.wire(id), id.uuidString.lowercased())
    }

    func testRemovingAnEngineTakesOnlyItsSessionsAndProjects() {
        let state = AppState()
        let a = UUID(), c = UUID()
        state.mergeSessions(snapshots([a]), from: home)
        state.mergeSessions(snapshots([c]), from: cloud)
        state.activeSessionId = c
        state.removeEngine(cloud)
        XCTAssertEqual(Set(state.sessions.keys), [a])
        XCTAssertNil(state.activeSessionId)
        XCTAssertNil(state.sessionRef(c))

        // Back: its sessions return next to the others.
        state.mergeSessions(snapshots([c]), from: cloud)
        XCTAssertEqual(Set(state.sessions.keys), [a, c])
    }
}
