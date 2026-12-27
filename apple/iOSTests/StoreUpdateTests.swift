// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

#if os(iOS)
import XCTest
@testable import iOS

@MainActor
final class StoreUpdateTests: XCTestCase {
    func testStorefront() {
        XCTAssertEqual(StoreUpdate.country("ESP"), "ES")
        XCTAssertEqual(StoreUpdate.country("USA"), "US")
        XCTAssertNil(StoreUpdate.country("ZZZ"))
    }

    private func response(_ version: String) -> Data {
        Data(#"{"resultCount":1,"results":[{"trackId":6758522991,"version":"\#(version)"}]}"#.utf8)
    }

    func testOnlyNewerStoreVersions() async {
        for version in ["3.10", "3.9", "3.9.0", "3.8", "3..11", "4beta", "4.0.0.1"] {
            let name = UUID().uuidString
            let defaults = UserDefaults(suiteName: name)!
            defer { defaults.removePersistentDomain(forName: name) }
            let update = StoreUpdate(defaults: defaults)
            await update.check(installed: "3.9") { self.response(version) }
            XCTAssertEqual(update.pending, version == "3.10" ? version : nil, version)
        }
    }

    func testFailedAttemptsAndAcknowledgementSurviveRelaunch() async {
        let name = UUID().uuidString
        let defaults = UserDefaults(suiteName: name)!
        defer { defaults.removePersistentDomain(forName: name) }
        let start = Date.now
        func check(_ day: Double, _ lookup: () async throws -> Data) async -> StoreUpdate {
            let update = StoreUpdate(defaults: defaults)
            await update.check(now: start.addingTimeInterval(day * 86400), installed: "3", lookup: lookup)
            return update
        }
        let offline = await check(0) { throw URLError(.notConnectedToInternet) }
        XCTAssertNil(offline.pending)
        _ = await check(0.5) { XCTFail("Repeated lookup"); return Data() }
        let malformed = await check(1) { Data("{}".utf8) }
        XCTAssertNil(malformed.pending)
        let available = await check(2) { self.response("4") }
        XCTAssertEqual(available.pending, "4")
        await available.check(now: start.addingTimeInterval(2.5 * 86400), installed: "3") {
            XCTFail("Repeated lookup")
            return Data()
        }
        XCTAssertEqual(available.pending, "4")
        let repeated = await check(3) { self.response("4.0") }
        XCTAssertEqual(repeated.pending, "4.0")
        repeated.acknowledge("4.0")
        XCTAssertNil(repeated.pending)
        let acknowledged = await check(4) { self.response("4") }
        XCTAssertNil(acknowledged.pending)
        let next = await check(5) { self.response("4.1") }
        XCTAssertEqual(next.pending, "4.1")
    }
}
#endif
