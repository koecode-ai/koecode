// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.
//
// At launch the empty state flashed before the sessions showed up: the Mac
// painted it while it connected to the engine, and the iPhone/iPad before
// every engine's lists arrived. It now waits until every engine said it holds
// nothing, and an engine that cannot be reached shows its state instead.

import Testing
import Foundation
@testable import KoeCode

@Suite("What shows with no session open")
@MainActor
struct NoSessionPlaceholderTests {
    @Test("The home only once every engine said it holds nothing")
    func engines() {
        #expect(NoSessionPlaceholder.resolve(engines: [.waiting], hasSessions: false) == .loading)
        #expect(NoSessionPlaceholder.resolve(engines: [.loaded], hasSessions: false) == .home)
        #expect(NoSessionPlaceholder.resolve(engines: [.loaded, .waiting], hasSessions: false) == .loading,
                "one engine empty, another still on its way")
        #expect(NoSessionPlaceholder.resolve(engines: [.unreachable], hasSessions: false) == .unreachable)
        #expect(NoSessionPlaceholder.resolve(engines: [.loaded, .unreachable], hasSessions: false) == .unreachable,
                "an engine that cannot say what it holds")
        #expect(NoSessionPlaceholder.resolve(engines: [.waiting, .unreachable], hasSessions: true) == .pickSession)
    }

    @Test("Mac launch with sessions: connecting, the session list, then the project list; never the home")
    func macLaunchWithSessions() {
        let steps: [(EngineServiceState, Bool, Bool)] = [
            (.unused, false, false),          // the window, before the engine is asked for
            (.starting(nil), false, false),   // connecting
            (.starting(nil), false, false),   // the session list in, the project list not yet
            (.starting(nil), true, true),     // both lists: the sessions are there
        ]
        let shown = steps.map { NoSessionPlaceholder.mac(engine: $0.0, listsLoaded: $0.1, restoring: false,
                                                         hasSessions: $0.2) }
        #expect(shown == [.loading, .loading, .loading, .pickSession])
    }

    @Test("Mac launch on an empty engine: the home comes last, after both lists")
    func macLaunchEmpty() {
        let shown = [(EngineServiceState.unused, false), (.starting(nil), false), (.starting(nil), true)]
            .map { NoSessionPlaceholder.mac(engine: $0.0, listsLoaded: $0.1, restoring: false, hasSessions: false) }
        #expect(shown == [.loading, .loading, .home])
    }

    @Test("Mac: an engine that cannot be reached shows its state, never the home")
    func macUnreachable() {
        let failed = EngineServiceState.failed(.socketNotReady(path: "engine.sock"), logPath: "engine.log")
        #expect(NoSessionPlaceholder.mac(engine: failed, listsLoaded: false, restoring: false, hasSessions: false)
                == .unreachable)
        #expect(NoSessionPlaceholder.mac(engine: failed, listsLoaded: true, restoring: false, hasSessions: false)
                == .unreachable)
        #expect(NoSessionPlaceholder.mac(engine: .stopped, listsLoaded: true, restoring: true, hasSessions: true)
                == .unreachable)
        #expect(NoSessionPlaceholder.mac(engine: .starting(nil), listsLoaded: true, restoring: true, hasSessions: false)
                == .loading, "the sessions left running still reopening")
    }

    @Test("Koe alone is not a session to pick")
    func koeAlone() {
        var koe = SessionSnapshot(id: UUID())
        koe.isOrchestrator = true
        #expect(!NoSessionPlaceholder.hasSomethingToPick([koe], projects: []))
        #expect(NoSessionPlaceholder.hasSomethingToPick([koe, SessionSnapshot(id: UUID())], projects: []))
    }

    @Test("A device starts without the Mac's list, and switching Mac forgets it")
    func deviceListState() {
        let state = AppState()
        #expect(!state.hasSessionList)
        state.hasSessionList = true
        state.resetForMacSwitch()
        #expect(!state.hasSessionList)
        #expect(state.isLoadingSessions)
    }
}
