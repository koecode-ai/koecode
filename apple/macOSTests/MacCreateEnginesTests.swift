// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import Foundation
import XCTest
@testable import KoeCode

/// The engines «New session» and «New project» list (`MacCreateEngines`): the local one alone
/// needs no picker; with remote engines the local one comes first, then the remote ones in the
/// registry's order, connected or not, and only the connected ones (and the local one) can
/// offer projects and agents; a forgotten engine is not listed; the form starts on the
/// selected session's engine while it is listed, even offline, else the local one.
@MainActor
final class MacCreateEnginesTests: XCTestCase {
    private let server = UUID()
    private let laptop = UUID()

    private func local() -> EngineSidebarSource {
        EngineSidebarSource(key: MacEngines.localKey, isLocal: true, name: "Studio", state: .connected,
                            projects: [], sessions: [])
    }

    private func remote(_ key: UUID, name: String, state: EngineLiveState = .connected) -> EngineSidebarSource {
        EngineSidebarSource(key: key, isLocal: false, name: name, host: "", state: state,
                            projects: [], sessions: [])
    }

    func testTheLocalEngineAloneShowsNoPicker() {
        let engines = MacCreateEngines(groups: MacSidebarGroups(local: local(), remotes: [], registry: []))

        XCTAssertEqual(engines.choices.map(\.id), [MacEngines.localKey])
        XCTAssertFalse(engines.showsPicker)
        XCTAssertEqual(engines.initial(selected: nil), MacEngines.localKey)
    }

    func testConnectedRemoteEnginesAreOfferedAfterTheLocalOneInTheRegistryOrder() {
        let groups = MacSidebarGroups(local: local(),
                                      remotes: [remote(laptop, name: "Laptop"), remote(server, name: "Server")],
                                      registry: [server, laptop])
        let engines = MacCreateEngines(groups: groups)

        XCTAssertTrue(engines.showsPicker)
        XCTAssertEqual(engines.choices.map(\.id), [MacEngines.localKey, server, laptop])
        XCTAssertEqual(engines.choices.map(\.name), ["Studio", "Server", "Laptop"])
        XCTAssertEqual(engines.choices.map(\.isLocal), [true, false, false])
    }

    func testAnOfflineEngineIsListedButNotAvailableAndShowsThePicker() {
        let groups = MacSidebarGroups(local: local(),
                                      remotes: [remote(server, name: "Server", state: .offline("down")),
                                                remote(laptop, name: "Laptop", state: .connecting)],
                                      registry: [server, laptop])
        let engines = MacCreateEngines(groups: groups)

        XCTAssertEqual(engines.choices.map(\.id), [MacEngines.localKey, server, laptop])
        XCTAssertEqual(engines.choices.map(\.isAvailable), [true, false, false])
        XCTAssertTrue(engines.showsPicker, "an offline engine is a second engine, as for the sidebar's headers")
        XCTAssertTrue(engines.contains(server))
        XCTAssertTrue(engines.isAvailable(MacEngines.localKey))
        XCTAssertFalse(engines.isAvailable(server))
        XCTAssertFalse(engines.isAvailable(laptop), "connecting is not connected yet")
        XCTAssertFalse(engines.isAvailable(UUID()), "an engine it does not list")
    }

    func testThePickerFollowsTheSidebarsHeaderRule() {
        let alone = MacSidebarGroups(local: local(), remotes: [], registry: [])
        let offline = MacSidebarGroups(local: local(), remotes: [remote(server, name: "Server", state: .offline(nil))],
                                       registry: [server])
        let connected = MacSidebarGroups(local: local(), remotes: [remote(server, name: "Server")], registry: [server])

        for groups in [alone, offline, connected] {
            XCTAssertEqual(MacCreateEngines(groups: groups).showsPicker, groups.showsHeaders)
        }
        XCTAssertFalse(MacCreateEngines(groups: alone).showsPicker)
    }

    func testAForgottenEngineIsNotListed() {
        // Its connection may still have lists for a moment; out of the registry, no group.
        let groups = MacSidebarGroups(local: local(), remotes: [remote(server, name: "Server")], registry: [])
        let engines = MacCreateEngines(groups: groups)

        XCTAssertEqual(engines.choices.map(\.id), [MacEngines.localKey])
        XCTAssertFalse(engines.contains(server), "the form goes back to the local engine")
        XCTAssertFalse(engines.showsPicker)
    }

    func testAnEngineThatDropsStaysListedSoTheFormKeepsIt() {
        let before = MacCreateEngines(groups: MacSidebarGroups(
            local: local(), remotes: [remote(server, name: "Server")], registry: [server]))
        let after = MacCreateEngines(groups: MacSidebarGroups(
            local: local(), remotes: [remote(server, name: "Server", state: .offline("down"))], registry: [server]))

        XCTAssertTrue(before.isAvailable(server))
        XCTAssertTrue(after.contains(server), "losing the connection does not drop the engine")
        XCTAssertFalse(after.isAvailable(server))
        XCTAssertNotEqual(before, after, "the form sees the change and turns to the explanation")
    }

    func testTheFormStartsOnTheSelectedSessionsEngineEvenOffline() {
        let groups = MacSidebarGroups(local: local(),
                                      remotes: [remote(server, name: "Server"),
                                                remote(laptop, name: "Laptop", state: .offline("down"))],
                                      registry: [server, laptop])
        let engines = MacCreateEngines(groups: groups)

        XCTAssertEqual(engines.initial(selected: server), server)
        XCTAssertEqual(engines.initial(selected: laptop), laptop, "an offline engine still in the registry")
        XCTAssertEqual(engines.initial(selected: UUID()), MacEngines.localKey, "an unknown or forgotten engine")
        XCTAssertEqual(engines.initial(selected: nil), MacEngines.localKey)
    }

    func testAnOfflineEngineOffersTheSameActionsAsTheTitle() {
        for status: HostConnectionStatus in [.unreachable, .connecting, .updateRequired(nil),
                                              .macNeedsUpdate, .revoked, .notPaired, .certificateRejected] {
            var presentation = EnginePresentation()
            presentation.receive(status)
            let form = MacOfflineEngine(key: server, name: "Server", state: presentation.liveState,
                                        presentation: presentation)
            XCTAssertEqual(form.notice?.actions, presentation.notice?.actions)
        }
    }
}
