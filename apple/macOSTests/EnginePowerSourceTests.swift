// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import Foundation
import KoeWire
import XCTest
@testable import KoeCode

/// Whether the engine's computer is on battery, over the in-memory engine: asked with
/// `engine.power` and followed with `engine.power_changed`, once for all of an engine's projects.
@MainActor
final class EnginePowerSourceTests: XCTestCase {
    private func connect(onBattery: Bool?) async -> (FakeEngine, EngineClient) {
        let fake = FakeEngine()
        fake.rpcResponder = { rpc in
            guard rpc.method == RPCMethods.EnginePower.name else { return RPCResult(id: rpc.id, result: [:]) }
            guard let onBattery else { return RPCResult(id: rpc.id, error: RPCError(code: .unknownMethod, message: "unknown method")) }
            return RPCResult(id: rpc.id, RPCMethods.EnginePower.self, result: EnginePowerResult(onBattery: onBattery))
        }
        let client = EngineClient(configuration: fake.configuration())
        _ = await client.connect()
        addTeardownBlock { await client.disconnect() }
        return (fake, client)
    }

    private func asked(_ fake: FakeEngine) -> Int {
        fake.transports.flatMap(\.sentFrames).filter {
            guard case .rpc(let rpc) = $0.message else { return false }
            return rpc.method == RPCMethods.EnginePower.name
        }.count
    }

    func testTheEngineSaysItsPowerAndEachChange() async throws {
        let (fake, client) = await connect(onBattery: true)
        let data = EngineProjectData { client }
        addTeardownBlock { @MainActor in data.reset() }
        let power = data.power()
        XCTAssertFalse(power.isOnBattery, "nothing is said before the engine does")
        try await waitUntil(2, "on battery") { power.isOnBattery }

        fake.current?.deliver(Frame(EnginePowerChanged(onBattery: false).asMessage, seq: 1))
        try await waitUntil(2, "back on mains power") { !power.isOnBattery }
        XCTAssertTrue(data.power() === power, "one for every project of the engine")
        XCTAssertEqual(asked(fake), 1)
    }

    func testAnEngineThatDoesNotSayItWarnsOfNothing() async throws {
        let (fake, client) = await connect(onBattery: nil)
        let power = EnginePowerSource { client }
        addTeardownBlock { @MainActor in power.stop() }
        try await waitUntil(2, "engine.power asked") { self.asked(fake) == 1 }
        XCTAssertFalse(power.isOnBattery)
    }
}
