// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import AppKit
import XCTest
@testable import KoeCode

/// Quitting asks before it loses text typed in Files, also in a session that is not on screen.
@MainActor
final class QuitWithUnsavedFilesTests: XCTestCase {
    private let id = UUID()
    private var state: AppState!
    private var delegate: AppDelegate!
    private var asked: [NSAlert] = []
    private var answers: [NSApplication.ModalResponse] = []

    override func setUp() async throws {
        state = AppState()
        var session = SessionSnapshot(id: id)
        session.name = "Recetas"
        state.upsertSession(session)
        delegate = AppDelegate()
        delegate.appState = state
        asked = []
        delegate.ask = { [unowned self] alert in
            asked.append(alert)
            return answers.isEmpty ? .abort : answers.removeFirst()
        }
    }

    private func edit(_ path: String, in session: UUID? = nil) {
        let edits = EditorStateRegistry.shared.edits(for: session ?? id)
        edits.edit(edits.mount(URL(fileURLWithPath: path), text: "", version: "disk"), text: "mío")
    }

    private func quit(answering answers: NSApplication.ModalResponse...) -> NSApplication.TerminateReply {
        self.answers = answers
        return delegate.applicationShouldTerminate(NSApp)
    }

    func testNothingUnsavedQuitsWithoutAsking() {
        XCTAssertEqual(quit(), .terminateNow)
        XCTAssertTrue(asked.isEmpty)
    }

    func testAFileOfASessionThatIsNotOnScreenAsks() throws {
        XCTAssertNil(state.activeSessionId)
        edit("/recetas/menu.md")
        XCTAssertEqual(quit(answering: .alertFirstButtonReturn), .terminateCancel)
        let text = try XCTUnwrap(asked.first).informativeText
        XCTAssertTrue(text.contains("menu.md") && text.contains("Recetas"), text)
        XCTAssertEqual(EditorStateRegistry.shared.edits(for: id).text(of: URL(fileURLWithPath: "/recetas/menu.md")), "mío")

        XCTAssertEqual(quit(answering: .alertSecondButtonReturn), .terminateNow)
    }

    func testStoppingTheSessionsAsksToo() {
        edit("/recetas/menu.md")
        delegate.stopsEngineOnQuit = true
        XCTAssertEqual(quit(answering: .alertFirstButtonReturn), .terminateCancel)
        XCTAssertFalse(delegate.stopsEngineOnQuit, "the next quit does not stop the engine")
    }

    func testThenItAsksAboutTheSessionsThatWork() {
        edit("/recetas/menu.md")
        state.updateSession(id) { $0.isProcessing = true }
        XCTAssertEqual(quit(answering: .alertSecondButtonReturn, .alertSecondButtonReturn), .terminateCancel)
        XCTAssertEqual(asked.count, 2)
    }

    func testASaveInFlightStillAsksAndADeletedSessionDoesNot() async throws {
        let file = URL(fileURLWithPath: "/recetas/menu.md")
        let edits = EditorStateRegistry.shared.edits(for: id)
        edit(file.path)
        var finish: CheckedContinuation<Void, Never>?
        let ended = expectation(description: "saved")
        edits.save(file, write: { _, _ in
            await withCheckedContinuation { finish = $0 }
            return .saved()
        }, ended: { _ in ended.fulfill() })
        while finish == nil { await Task.yield() }
        XCTAssertEqual(quit(answering: .alertFirstButtonReturn), .terminateCancel)
        finish?.resume()
        await fulfillment(of: [ended], timeout: 5)
        XCTAssertEqual(quit(), .terminateNow)

        edit("/otra/lista.md", in: UUID())
        XCTAssertEqual(quit(), .terminateNow, "nobody can save it any more")
    }

    func testALongListIsCut() throws {
        for i in 0..<9 { edit("/recetas/\(i).md") }
        _ = quit(answering: .alertFirstButtonReturn)
        let text = try XCTUnwrap(asked.first).informativeText
        XCTAssertTrue(text.contains("5.md"))
        XCTAssertFalse(text.contains("6.md"))
        XCTAssertTrue(text.contains("3"))
    }
}
