// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import Foundation
import KoeWire
import XCTest
@testable import KoeCode

/// A newer bundled engine waits for a busy engine to be idle: the settings say so, and
/// «Reiniciar el motor ahora» applies it at once.
@MainActor
extension EngineScenarios {
    func testARestartWaitingForABusyEngineShowsInTheSettingsUntilItIsDone() async throws {
        let rig = try await sessionRig(script: Self.lifecycleScript)
        // «trabaja» works until a key comes: the engine is not idle.
        _ = try await rig.other.call(RPCMethods.SessionSend.self,
                                     .init(sessionID: rig.engineId, messageID: UUID().uuidString.lowercased(),
                                           text: "trabaja"),
                                     timeout: .seconds(10))
        try await waitUntil(15, "the turn working") {
            let list = try await rig.other.call(RPCMethods.SessionList.self, .init(), timeout: .seconds(5))
            return list.sessions.first { $0.id == rig.engineId }?.activity == .working
        }

        let rpcs = VersionRPCLog()
        let service = makeService(on: rig.harness, timing: fastServiceTiming, bundleVersion: .fixed("9.9.9"),
                                  rpcObserver: rpcs.observer)
        _ = try await service.engine()
        let model = EngineSettingsModel(service: service)
        guard let before = model.connectedInfo else { return XCTFail("not connected: \(service.state)") }
        try await serviceWaitUntil(5, "the restart asked") { rpcs.restarts.count == 1 }
        try await serviceWaitUntil(5, "the waiting restart in the settings") { model.restartWaitText != nil }
        XCTAssertEqual(model.restartWaitText, L10n.engineRestartWaitsForIdle)

        // Busy, it does not restart; the settings read the same from the engine.
        try await Task.sleep(for: .seconds(1.5))
        XCTAssertEqual(model.connectedInfo?.bootID, before.bootID)
        await service.refreshRestartWait()
        XCTAssertEqual(model.restartWaitText, L10n.engineRestartWaitsForIdle)

        // «Reiniciar el motor ahora»: the engine comes back and nothing waits any more.
        let failure = await model.restart()
        XCTAssertNil(failure)
        try await waitUntil(15, "the restarted engine") {
            guard let now = model.connectedInfo else { return false }
            return now.bootID != before.bootID
        }
        XCTAssertNil(model.restartWaitText)
        await service.refreshRestartWait()
        XCTAssertNil(model.restartWaitText)
    }
}
