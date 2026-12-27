// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import Foundation
import KoeWire
import XCTest
@testable import KoeCode

// Engine name and subscription usage against a running engine.

@MainActor
extension EngineScenarios {
    /// The engine's name: a blank name never leaves the app, a new one goes through
    /// `engine.rename`, and another client shows it from `engine.changed`, without reconnecting.
    func testAgentParityEngineRenameIsSeenByAnotherClientWithoutReconnecting() async throws {
        let rig = try await projectDataRig()
        let name = EngineName()
        let client = rig.client
        name.start(engine: { client })
        addTeardownBlock { @MainActor in name.stop() }
        try await projectDataWaitUntil(5, "the welcome's name") { name.name != nil }

        let other = projectDataClient(on: rig.harness)
        guard await other.connect().isConnected else { throw TimedOut(what: "the second client") }
        let follower = EngineName()
        var heard: [String] = []
        follower.onRenamed = { heard.append($0) }
        follower.start(engine: { other })
        addTeardownBlock { @MainActor in follower.stop() }
        try await projectDataWaitUntil(5, "the second client's name") { follower.name != nil }
        heard.removeAll()

        var before = rig.rpcs.all.count
        let blank = await name.rename("   ")
        XCTAssertEqual(blank, L10n.engineNameBlank)
        XCTAssertFalse(rig.rpcs.all.dropFirst(before).contains { $0.method == "engine.rename" }, "a blank name is not sent")

        let newName = "Taller \(UUID().uuidString.prefix(6))"
        before = rig.rpcs.all.count
        let error = await name.rename("  \(newName)  ")
        XCTAssertNil(error)
        XCTAssertEqual(rig.rpcs.all.dropFirst(before).filter { $0.method == "engine.rename" }.count, 1)
        XCTAssertEqual(name.name, newName, "trimmed, and shown from the answer")

        try await projectDataWaitUntil(5, "engine.changed on the second client") { follower.name == newName }
        XCTAssertEqual(heard, [newName])
        let otherState = await other.state
        XCTAssertTrue(otherState.isConnected, "no reconnection was needed")

        // The engine's own refusal is shown as it comes.
        let refused = await name.rename(String(repeating: "x", count: 200))
        XCTAssertNotNil(refused)
        XCTAssertEqual(name.lastError, refused)
        XCTAssertEqual(name.name, newName, "a refused name changes nothing")
    }

    /// The subscription use is read once at start; the fake agent reports no windows, so no
    /// line is drawn (never a 0 %).
    func testAgentParitySubscriptionUsageIsReadAndDrawsNothingWithoutWindows() async throws {
        let rig = try await projectDataRig()
        let usage = EngineSubscriptionUsage()
        let client = rig.client
        usage.start(engine: { client })
        addTeardownBlock { @MainActor in usage.stop() }
        try await projectDataWaitUntil(5, "agents.subscription_usage") { usage.state.isLoaded }
        // Read on connecting (the mirror may load twice while the connection settles), never polled.
        XCTAssertFalse(rig.rpcs.all.filter { $0.method == "agents.subscription_usage" }.isEmpty)
        for (agentID, entry) in usage.state.usage where entry.windows.isEmpty {
            XCTAssertNil(usage.line(for: agentID), "no windows, no line for \(agentID)")
        }
        // Reading never asks the agents again; opening the meter does.
        let refreshes = { rig.rpcs.all.filter { $0.method == "agents.subscription_usage" && $0.params["refresh"] == .bool(true) } }
        XCTAssertTrue(refreshes().isEmpty, "a read asked for a refresh")
        usage.refresh()
        try await projectDataWaitUntil(5, "agents.subscription_usage with refresh") {
            guard let record = refreshes().first, case .result = record.outcome else { return false }
            return true
        }
    }
}
