// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import XCTest
@testable import KoeCode

/// The device tools' shared logic: on the Mac, always through the
/// doubles.
@MainActor
final class MacDeviceActionsTests: XCTestCase {
    private let session = UUID()

    // MARK: Clipboard

    func testClipboardIsTheMacs() {
        let rig = MacDeviceRig()
        rig.actions.copyToClipboard("línea 1\nlínea 2")
        XCTAssertEqual(rig.sinks.copied, ["línea 1\nlínea 2"])
    }

    // MARK: Web view

    func testOpenWebviewOpensTheSystemBrowser() throws {
        let rig = MacDeviceRig()
        let url = try XCTUnwrap(URL(string: "http://localhost:5173/"))
        rig.actions.openWebview(sessionId: session, url: url)
        XCTAssertEqual(rig.sinks.openedURLs, [url])
        XCTAssertEqual(rig.clearedWebViews, [session])
    }

    func testTheWebPreviewToolsSayNoDeviceIsActive() {
        XCTAssertEqual(MacDeviceActionError.message(for: MacDeviceActionError.noActiveDevice),
                       MacDeviceActionError.noRemoteWebviewMessage)
    }

    // MARK: Editor

    func testOpenFileResolvesAgainstTheSessionFolder() throws {
        let folder = try temporaryFolder()
        let file = folder.appendingPathComponent("Sources/main.swift")
        try FileManager.default.createDirectory(at: file.deletingLastPathComponent(), withIntermediateDirectories: true)
        try "print(1)\n".write(to: file, atomically: true, encoding: .utf8)
        let rig = MacDeviceRig(sessions: [session: folder])

        let resolved = try rig.actions.openFile(sessionId: session, path: "Sources/main.swift",
                                                line: 12, column: 0, endLine: nil, endColumn: nil)
        XCTAssertEqual(resolved.path, file.standardizedFileURL.path)
        let request = try XCTUnwrap(rig.sinks.openedFiles.first)
        XCTAssertEqual(request.sessionId, session)
        XCTAssertEqual(request.fileURL, file.standardizedFileURL)
        XCTAssertEqual(request.line, 12)
        XCTAssertNil(request.column, "a column below 1 is dropped, as today")
    }

    func testOpenFileErrorsTouchNoSink() throws {
        let folder = try temporaryFolder()
        let rig = MacDeviceRig(sessions: [session: folder])
        XCTAssertThrowsError(try rig.actions.openFile(sessionId: UUID(), path: "a", line: nil, column: nil,
                                                      endLine: nil, endColumn: nil)) {
            XCTAssertEqual($0 as? MacDeviceActionError, .sessionNotFound)
        }
        XCTAssertThrowsError(try rig.actions.openFile(sessionId: session, path: "missing.txt", line: nil, column: nil,
                                                      endLine: nil, endColumn: nil)) {
            XCTAssertEqual($0 as? MacDeviceActionError,
                           .fileNotFound(path: folder.appendingPathComponent("missing.txt").standardizedFileURL.path))
        }
        XCTAssertThrowsError(try rig.actions.openFile(sessionId: session, path: folder.path, line: nil, column: nil,
                                                      endLine: nil, endColumn: nil)) {
            XCTAssertEqual($0 as? MacDeviceActionError, .isDirectory(path: folder.standardizedFileURL.path))
        }
        XCTAssertTrue(rig.sinks.isUntouched)
    }

    func testEditorStateReportsTheOpenFile() async throws {
        let rig = MacDeviceRig()
        let root = URL(fileURLWithPath: "/tmp/proyecto")
        let none = await rig.actions.editorState(sessionId: session)
        XCTAssertNil(none)

        rig.sinks.editors[session] = EditorSnapshot(
            fileURL: root.appendingPathComponent("src/app.ts"), workingDirectory: root,
            state: MonacoEditorState(line: 3, column: 5, selectionStartLine: 3, selectionStartColumn: 1,
                                     selectionEndLine: 3, selectionEndColumn: 5, selectedText: "let ",
                                     language: "typescript"))
        let reported = await rig.actions.editorState(sessionId: session)
        let report = try XCTUnwrap(reported)
        XCTAssertEqual(report.path, "/tmp/proyecto/src/app.ts")
        XCTAssertEqual(report.relativePath, "src/app.ts")
        XCTAssertEqual(report.details?.language, "typescript")
        XCTAssertEqual(report.details?.cursor, .init(line: 3, column: 5))
        XCTAssertEqual(report.details?.isEmpty, false)
        XCTAssertEqual(report.details?.text, "let ")

        rig.sinks.editors[session] = EditorSnapshot(fileURL: URL(fileURLWithPath: "/elsewhere/notes.md"),
                                                       workingDirectory: root, state: nil)
        let outsideReport = await rig.actions.editorState(sessionId: session)
        let outside = try XCTUnwrap(outsideReport)
        XCTAssertEqual(outside.relativePath, "notes.md")
        XCTAssertNil(outside.details)

        // A folder beside the session's, whose name starts with the same letters.
        rig.sinks.editors[session] = EditorSnapshot(fileURL: URL(fileURLWithPath: "/tmp/proyecto-notas/b.md"),
                                                       workingDirectory: root, state: nil)
        let besideReport = await rig.actions.editorState(sessionId: session)
        XCTAssertEqual(besideReport?.relativePath, "b.md")
    }

    private func temporaryFolder() throws -> URL {
        let folder = FileManager.default.temporaryDirectory
            .appendingPathComponent("MacDeviceActionsTests-\(UUID().uuidString)", isDirectory: true)
        try FileManager.default.createDirectory(at: folder, withIntermediateDirectories: true)
        addTeardownBlock { try? FileManager.default.removeItem(at: folder) }
        return folder.resolvingSymlinksInPath()
    }
}
