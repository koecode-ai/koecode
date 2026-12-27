// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import Foundation
import KoeWire
import OSLog
import XCTest
@testable import KoeCode

// A Debug build runs the cut-over unasked, as a Release one does, against the harness engine
// and the test host's own suite; the hidden development setting `engineCutOverDisabled` keeps it
// from running. Every run, failed or done, leaves its account in the app's log (`Logger.cutOver`).

@MainActor
extension CutOverScenarios {
    /// A Debug launch without any setting runs the same cut-over as a first launch; a failed
    /// attempt undoes nothing and the next one does it all; with the marker nothing runs. The log has, for each run, one line per step with its outcome and one on the
    /// keychain key.
    func testDebugRunsTheCutOverUnaskedOnce() async throws {
        let rig = try await cutOverRig()

        let failedMark = markCutOverLog()
        let failed = await rig.launch(CutOverRig.debug, fault: .fail(at: .end(.koe)))
        rig.assertFailedOnTheEngine(failed, failedAt: .koe)
        try await assertSummaryLogged(failed, after: failedMark)

        let doneMark = markCutOverLog()
        let done = await rig.launch(CutOverRig.debug)
        rig.assertCutOverDone(done)
        try await rig.assertNoDuplicates()
        rig.assertNoAppHooks()
        try await assertSummaryLogged(done, after: doneMark)
        let keyLine = "Cut-over keychain key: exported from the keychain; the engine has the app's identity and its devices"
        let whyLine = "Cut-over: runs at this launch (Debug build, no marker)"
        let logged = try await cutOverLog(after: doneMark) { lines in
            lines.contains(keyLine) && lines.contains { $0.contains(whyLine) }
        }
        XCTAssertTrue(logged.contains(keyLine), "the key's line: \(logged)")
        XCTAssertTrue(logged.contains { $0.contains(whyLine) }, "the launch does not say why it ran: \(logged)")

        let rpcs = rig.rpcs.all.count
        let asks = rig.engineAsks
        let again = await rig.launch(CutOverRig.debug)
        XCTAssertNil(again, "the cut-over ran again after the marker")
        XCTAssertEqual(rig.engineAsks, asks, "the engine was asked for")
        XCTAssertTrue(rig.cutOverCalls(from: rpcs).isEmpty,
                      "rpcs of the cut-over: \(rig.cutOverCalls(from: rpcs).map(\.method))")

        // With the marker the hidden setting changes nothing either.
        UserDefaults.standard.set(true, forKey: CutOverLaunch.disableKey)
        let disabled = await rig.launch(CutOverRig.debug)
        XCTAssertNil(disabled, "a launch after the marker did something")
        XCTAssertEqual(rig.engineAsks, asks, "the engine was asked for")
    }

    /// Edge case: a Debug cut-over cut short after step 2 (here once
    /// Koe runs on the engine), then disabled by the hidden setting. The next launch runs
    /// nothing and undoes nothing: Koe and the identity stay, the journal waits, no notice.
    func testDebugAttemptCutShortStaysOnceDisabled() async throws {
        let rig = try await cutOverRig()
        // The fixture puts the setting back as it was in its teardown.
        let cut = await rig.launch(CutOverRig.debug, fault: .abandon(at: .end(.koe)))
        XCTAssertEqual(cut?.abandoned, true)
        XCTAssertTrue(rig.journalPending, "the cut attempt left no journal")

        UserDefaults.standard.set(true, forKey: CutOverLaunch.disableKey)
        let asks = rig.engineAsks
        let rpcs = rig.rpcs.all.count
        let disabled = await rig.launch(CutOverRig.debug)
        XCTAssertNil(disabled, "a disabled launch did something")
        XCTAssertEqual(rig.engineAsks, asks, "the engine was asked for")
        XCTAssertEqual(rig.rpcs.all.count, rpcs, "rpcs: \(rig.rpcs.all.dropFirst(rpcs).map(\.method))")
        XCTAssertFalse(rig.markerWritten)
        XCTAssertTrue(rig.journalPending, "the journal went")
        let tcp = try await rig.tcpStatus()
        XCTAssertEqual(tcp.state, .listening, "the cut attempt's identity went: \(tcp)")
        let running = try await rig.runningEngineSessions()
        XCTAssertTrue(running.contains { $0.isKoe }, "Koe was closed: \(running.map(\.name))")
    }

    /// The run's summary lines, each once, in this process's log after `mark`.
    private func assertSummaryLogged(_ result: CutOverResult?, after mark: String,
                                     file: StaticString = #filePath, line: UInt = #line) async throws {
        let result = try XCTUnwrap(result, file: file, line: line)
        let expected = result.summary.map(\.text)
        let logged = try await cutOverLog(after: mark) { lines in expected.allSatisfy { lines.contains($0) } }
        XCTAssertEqual(expected.count, CutOverStep.allCases.count + 1, file: file, line: line)
        for text in expected {
            XCTAssertEqual(logged.filter { $0 == text }.count, 1, "«\(text)» in the log: \(logged)",
                           file: file, line: line)
        }
        for step in CutOverStep.allCases {
            let lines = logged.filter { $0.hasPrefix("Cut-over step \(step.description):") }
            XCTAssertEqual(lines.count, 1, "lines of step \(step): \(lines)", file: file, line: line)
        }
        XCTAssertEqual(logged.filter { $0.hasPrefix("Cut-over keychain key: ") }.count, 1,
                       "lines on the key: \(logged)", file: file, line: line)
    }

    /// Writes a line of its own to `Logger.cutOver` just before a launch, so the launch's lines
    /// are told apart by their order after it. An instant taken with `Date()` cannot do that:
    /// the store's dates run some hundred milliseconds off the wall clock, and a launch's
    /// first lines fell before it.
    private func markCutOverLog() -> String {
        let mark = "Cut-over test mark \(UUID().uuidString)"
        Logger.cutOver.notice("\(mark, privacy: .public)")
        return mark
    }

    /// The messages `Logger.cutOver` wrote in this process after `mark`, read again for a few
    /// seconds until `complete` holds for them, since the store can lag behind the writer.
    private func cutOverLog(after mark: String, until complete: ([String]) -> Bool) async throws -> [String] {
        var logged: [String] = []
        let deadline = ContinuousClock.now + .seconds(5)
        repeat {
            let store = try OSLogStore(scope: .currentProcessIdentifier)
            let entries = try store.getEntries(at: store.position(date: Date().addingTimeInterval(-600)),
                                               matching: NSPredicate(format: "subsystem == %@ AND category == %@",
                                                                     "ai.koecode", "CutOver"))
            let messages = entries.compactMap { $0 as? OSLogEntryLog }.map(\.composedMessage)
            if let markAt = messages.lastIndex(of: mark) {
                logged = Array(messages[(markAt + 1)...])
                if complete(logged) { return logged }
            }
            try await Task.sleep(for: .milliseconds(200))
        } while ContinuousClock.now < deadline
        return logged
    }
}
