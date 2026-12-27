// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import XCTest
@testable import KoeCode

/// Voice turned off and on again while its models load.
@MainActor
final class VoiceServicesLoadingTests: XCTestCase {
    private struct NoModel: Error {}

    /// A capture whose first load waits until told, and then fails or ends; the next ones fail at once.
    private final class SlowCapture: SharedAudioCapture {
        private(set) var loads = 0
        var firstFails = false
        private var waiting: CheckedContinuation<Void, Never>?
        var isWaiting: Bool { waiting != nil }

        override func initializeVAD() async throws {
            loads += 1
            guard loads == 1 else { throw NoModel() }
            await withCheckedContinuation { waiting = $0 }
            if firstFails { throw NoModel() }
        }

        func finish() {
            waiting?.resume()
            waiting = nil
        }
    }

    private func loads(turnedOff: Bool, firstFails: Bool) async throws -> Int {
        let capture = SlowCapture()
        capture.firstFails = firstFails
        let services = VoiceServicesContainer(audioCapture: capture, asrService: SharedASRService(), ttsService: SharedTTSService(),
                                              headphoneService: HeadphoneControlService(), feedbackSounds: FeedbackSounds())
        let first = Task { await services.initializeIfNeeded() }
        while !capture.isWaiting { await Task.yield() }
        if turnedOff { first.cancel() }
        let second = Task { await services.initializeIfNeeded() }
        try await Task.sleep(for: .milliseconds(50))
        capture.finish()
        _ = await (first.value, second.value)
        XCTAssertEqual(services.lastInitError, L10n.voiceInitFailed)
        return capture.loads
    }

    func testTurnedOnAgainWhileTheFirstLoadEndsItLoadsThem() async throws {
        for firstFails in [false, true] {
            let loads = try await loads(turnedOff: true, firstFails: firstFails)
            XCTAssertEqual(loads, 2, "the first one was given up, which is no failure")
        }
    }

    func testAFailedLoadIsTheAnswerOfWhoWaitedForIt() async throws {
        let loads = try await loads(turnedOff: false, firstFails: true)
        XCTAssertEqual(loads, 1)
    }
}
