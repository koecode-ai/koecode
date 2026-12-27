// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import XCTest
@testable import KoeCode

/// Who waits for the microphone hears of the start that counts. There is no microphone here: a start ends at once,
/// in the turn of the main actor it was given.
@MainActor
final class AudioCaptureStartTests: XCTestCase {
    private let capture = SharedAudioCapture()

    private func start() {
        capture.audioRouteController(capture.routeController, execute: .startCapture(allowBluetooth: false))
    }

    /// The `startRecording()` calls still waiting once what was asked before this has run.
    private func waiting() -> Task<Int, Never> {
        Task { @MainActor [capture] in capture.startWaiters.count }
    }

    private func wait() -> Task<Void, Never> {
        Task { @MainActor [capture] in await withCheckedContinuation { capture.startWaiters.append($0) } }
    }

    func testAStartThatAnotherReplacedReleasesNoOne() async {
        let caller = wait()
        await Task.yield()
        XCTAssertEqual(capture.startWaiters.count, 1)
        start()
        let afterTheFirst = waiting()
        start()
        let afterTheSecond = waiting()
        let left = await [afterTheFirst.value, afterTheSecond.value]
        XCTAssertEqual(left, [1, 0])
        await caller.value
    }

    func testAStopReleasesThem() async {
        let caller = wait()
        await Task.yield()
        start()
        capture.stopRecording()
        XCTAssertEqual(capture.startWaiters.count, 0)
        await caller.value
    }
}
