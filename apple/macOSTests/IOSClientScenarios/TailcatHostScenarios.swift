// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import Foundation
import KoeWire
import XCTest
@testable import KoeCode

/// The Mac as the host of remote access: Ajustes → Dispositivos' model
/// (`EngineRemoteAccessModel`) against a harness engine with a local relay. Its switch turns
/// the `tc` of the next pairing links off and on with the same address, «Cambiar la dirección»
/// gives another one, and a change made by another client shows without reloading.
extension TailcatClientScenarios {
    @MainActor
    func testTailcat_macSwitchAndRotationChangeTheLink() async throws {
        let (engine, _) = try await startTailcatEngine()
        let firstLink = try await tailcatLink(engine)
        let original = try XCTUnwrap(firstLink.tailcat)
        try await closePairingWindow(engine)

        let app = unixClient(engine, name: "the Mac")
        try await connectOrFail(app, engine)
        let model = EngineRemoteAccessModel(app.settings)
        model.begin()
        defer { model.end() }
        // With the pairing window closed and no paired device the default
        // is enabled but opens no listener. An explicit switch-on below runs it.
        let loaded = try await waitUntil(10) { model.status?.state == .off }
        XCTAssertEqual(model.status?.reason?.code, "remote_waiting_for_device")
        XCTAssertTrue(loaded, "the switch reads remote.status: \(String(describing: model.status?.state))")
        XCTAssertTrue(model.isEnabled, "on by default")

        // Off: the engine says so, and the next window's link has no tc.
        await model.setEnabled(false)
        XCTAssertNil(model.failure)
        XCTAssertEqual(model.status?.enabled, false)
        XCTAssertFalse(model.isEnabled)
        let offStatus = try await app.call(RPCMethods.RemoteStatus.self, .init(), timeout: .seconds(10)).status
        XCTAssertFalse(offStatus.enabled)
        XCTAssertEqual(offStatus.state, .off)
        let offLink = try PairingLink(parsing: try await openPairingWindow(engine).link)
        XCTAssertNil(offLink.tailcat, "remote access off: the link carries no tc")
        try await closePairingWindow(engine)

        // On again: the same address comes back.
        await model.setEnabled(true)
        XCTAssertNil(model.failure)
        XCTAssertTrue(model.isEnabled)
        let backLink = try await tailcatLink(engine)
        let back = try XCTUnwrap(backLink.tailcat)
        XCTAssertEqual(back, original, "turned on again with the same address")
        try await closePairingWindow(engine)

        // Another client turns it off and on: the model follows remote.changed.
        let cli = unixClient(engine, name: "the CLI")
        try await connectOrFail(cli, engine)
        _ = try await cli.call(RPCMethods.RemoteSet.self, .init(enabled: false), timeout: .seconds(10))
        let followedOff = try await waitUntil(5) { model.status?.enabled == false && model.status?.state == .off }
        XCTAssertTrue(followedOff, "remote.changed turned the switch off")
        _ = try await cli.call(RPCMethods.RemoteSet.self, .init(enabled: true), timeout: .seconds(10))
        let followedOn = try await waitUntil(20) { model.status?.enabled == true && model.status?.state == .running }
        XCTAssertTrue(followedOn, "remote.changed turned it on: \(String(describing: model.status?.state))")

        // «Cambiar la dirección»: another tc in the next link.
        await model.rotate()
        XCTAssertNil(model.failure, "rotate: \(String(describing: model.failure))")
        XCTAssertTrue(model.rotated)
        let rotatedLink = try await tailcatLink(engine)
        let rotated = try XCTUnwrap(rotatedLink.tailcat)
        XCTAssertNotEqual(rotated, original, "a rotated address")
        try await closePairingWindow(engine)
    }
}
