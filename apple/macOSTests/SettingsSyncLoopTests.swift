// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import CloudKit
import XCTest
@testable import KoeCode

@MainActor
final class SettingsSyncLoopTests: XCTestCase {
    private func error(_ code: CKError.Code, after seconds: Double? = nil) -> CKError {
        CKError(code, userInfo: seconds.map { [CKErrorRetryAfterKey: $0] } ?? [:])
    }

    /// CloudKit attaches three seconds to a container the app may not open: obeying them never ended.
    func testAPermanentErrorWaitsForARequestAndIsReportedOnce() async {
        var passes = 0, reports = 0
        let loop = SettingsSyncLoop(pass: { passes += 1; throw self.error(.badContainer, after: 3) },
                                    report: { _, _ in reports += 1 })
        loop.request()
        await loop.finishPass()
        XCTAssertFalse(loop.isWaitingToRetry)
        XCTAssertEqual(passes, 1)

        loop.request()
        await loop.finishPass()
        XCTAssertFalse(loop.isWaitingToRetry)
        XCTAssertEqual(passes, 2)
        XCTAssertEqual(reports, 1)
    }

    func testTheDelayOfCloudKitIsNotCutShortByARequest() async {
        var passes = 0
        var delays: [TimeInterval] = []
        let (gate, release) = AsyncStream<Void>.makeStream()
        let asleep = expectation(description: "asleep"), recovered = expectation(description: "recovered")
        let loop = SettingsSyncLoop(
            pass: {
                passes += 1
                if passes == 1 { throw self.error(.requestRateLimited, after: 40) }
                recovered.fulfill()
            },
            report: { _, _ in },
            sleep: { seconds in
                delays.append(seconds)
                asleep.fulfill()
                for await _ in gate { return }
            })
        loop.request()
        await fulfillment(of: [asleep], timeout: 10)
        loop.request()
        await loop.finishPass()
        XCTAssertEqual(passes, 1)

        release.yield()
        await fulfillment(of: [recovered], timeout: 10)
        XCTAssertEqual(delays, [40])
        XCTAssertEqual(passes, 2)
    }

    func testARequestComesBeforeADelayOfOurOwn() async {
        var passes = 0
        let loop = SettingsSyncLoop(
            pass: { passes += 1; if passes == 1 { throw self.error(.networkFailure) } },
            report: { _, _ in }, sleep: { _ in try await Task.sleep(for: .seconds(3600)) })
        loop.request()
        await loop.finishPass()
        XCTAssertTrue(loop.isWaitingToRetry)
        loop.request()
        await loop.finishPass()
        XCTAssertFalse(loop.isWaitingToRetry)
        XCTAssertEqual(passes, 2)
    }

    func testRecoveryFollowsTheKindOfError() {
        let cases: [(CKError, Int, SettingsSyncLoop.Recovery)] = [
            (error(.serviceUnavailable, after: 12), 0, .wait(12)),
            (error(.zoneBusy), 0, .backOff(5)),
            (error(.zoneBusy), 2, .backOff(20)),
            (error(.networkUnavailable), 100, .backOff(600)),
            (error(.serverRecordChanged), 0, .now),
            (error(.serverRecordChanged), 1, .backOff(10)),
            (error(.zoneNotFound, after: 3), 0, .now),
            (error(.zoneNotFound, after: 3), 1, .onRequest),
            (error(.missingEntitlement, after: 3), 0, .onRequest),
            (error(.notAuthenticated, after: 3), 0, .onRequest),
            (error(.accountTemporarilyUnavailable, after: 3), 0, .onRequest),
            (error(.quotaExceeded, after: 3), 0, .onRequest),
        ]
        for (error, failures, expected) in cases {
            XCTAssertEqual(SettingsSyncLoop.recovery(from: error, failures: failures), expected,
                           "CloudKit \(error.code.rawValue), \(failures) failures")
        }
        XCTAssertEqual(SettingsSyncLoop.recovery(from: SettingsReplica.PayloadError.malformed, failures: 0), .onRequest)
    }
}
