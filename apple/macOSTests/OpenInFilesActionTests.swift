// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import Foundation
import XCTest
@testable import KoeCode

/// «Abrir en Archivos» of the work thread (`OpenInFilesAction`): the one action of the Mac, the
/// iPad and the iPhone. A path inside the project gives an `OpenFileRequest` for the row's session,
/// published by `.openFileRequested` (which `FileExplorerView` listens to); a path outside it gives
/// none. Where the platform must bring Files on screen (the iPhone's screen, the iPad's panel),
/// the same action does it.
@MainActor
final class OpenInFilesActionTests: XCTestCase {
    private let sessionId = UUID()
    private let folder = "/work/recetas"
    private var center: NotificationCenter!
    private var recorder: Recorder!
    private var received: [OpenFileRequest] { recorder.requests }
    private var observer: NSObjectProtocol?

    /// What `.openFileRequested` brought; the center posts on the test's thread.
    private final class Recorder: @unchecked Sendable {
        var requests: [OpenFileRequest] = []
    }

    func testOpenKeepsMixedUnicodeAndLiteralEscapes() throws {
        let action = OpenInFilesAction(sessionId: sessionId, projectFolder: "/É")
        let path = "e\u{301}/100%23 #?.txt"
        let request = try XCTUnwrap(action.request(path: path))
        XCTAssertEqual(Array(request.fileURL.standardized.path.utf8), Array(("/É/" + path).utf8))
    }

    override func setUp() {
        super.setUp()
        center = NotificationCenter()
        let recorder = Recorder()
        self.recorder = recorder
        observer = center.addObserver(forName: .openFileRequested, object: nil, queue: nil) { note in
            guard let request = note.userInfo?["request"] as? OpenFileRequest else { return }
            recorder.requests.append(request)
        }
    }

    override func tearDown() {
        if let observer { center.removeObserver(observer) }
        _ = EditorStateRegistry.shared.takePendingOpen(sessionId: sessionId)
        super.tearDown()
    }

    private func action(showFiles: (@MainActor (UUID) -> Void)? = nil, folder: String? = nil) -> OpenInFilesAction {
        OpenInFilesAction(sessionId: sessionId, projectFolder: folder ?? self.folder,
                          showFiles: showFiles.map(ShowSessionFiles.init(show:)), center: center)
    }

    func testARelativePathOpensThatFileInsideTheProjectAtItsLine() {
        action()(path: "src/api/busqueda.ts", line: 14)

        XCTAssertEqual(received.count, 1)
        let request = try? XCTUnwrap(received.first)
        XCTAssertEqual(request?.sessionId, sessionId)
        XCTAssertEqual(request?.fileURL.path, "/work/recetas/src/api/busqueda.ts")
        XCTAssertEqual(request?.line, 14)
        // Left for an explorer that is not mounted yet, which reads it when it is.
        XCTAssertEqual(EditorStateRegistry.shared.takePendingOpen(sessionId: sessionId)?.id, request?.id)
    }

    func testWithoutALineItOpensTheFileAtItsTop() {
        action()(path: "README.md")

        XCTAssertEqual(received.map(\.fileURL.path), ["/work/recetas/README.md"])
        XCTAssertNil(received.first?.line)
    }

    func testAnAbsolutePathOutsideTheProjectHasNoActionAndSendsNothing() {
        var shown: [UUID] = []
        let action = action(showFiles: { shown.append($0) })
        for path in ["/etc/hosts", "C:\\Users\\dev\\notas.txt", "~/notas.txt", ""] {
            XCTAssertFalse(action.opens(path: path), path)
            XCTAssertNil(action.request(path: path), path)
            action(path: path, line: 3)
        }
        XCTAssertTrue(received.isEmpty)
        XCTAssertTrue(shown.isEmpty)
        XCTAssertNil(EditorStateRegistry.shared.takePendingOpen(sessionId: sessionId))
    }

    func testWithoutTheSessionsFolderThereIsNoAction() {
        let action = action(folder: "")
        XCTAssertFalse(action.opens(path: "src/app.ts"))
        action(path: "src/app.ts")
        XCTAssertTrue(received.isEmpty)
    }

    /// iOS brings the session's Files on screen (the iPhone pushes its screen, the iPad shows its
    /// panel) from the same action, after the request is out, so the explorer that mounts finds it.
    func testTheSameActionBringsTheSessionsFilesOnScreen() {
        var shown: [UUID] = []
        var pendingWhenShown: OpenFileRequest?
        let action = action(showFiles: { id in
            shown.append(id)
            pendingWhenShown = EditorStateRegistry.shared.takePendingOpen(sessionId: id)
        })

        action(path: "src/app.ts", line: 2)

        XCTAssertEqual(shown, [sessionId])
        XCTAssertEqual(received.count, 1)
        XCTAssertEqual(pendingWhenShown?.id, received.first?.id)
    }

    /// The edit row gives the action its line: the call's location for the diff's path.
    func testTheEditRowCarriesTheLineOfItsPath() {
        let diff = AgentDiffData(filePath: "src/app.ts", hunks: [])
        let thread = ToolThreadData(kind: .edit, locations: [ThreadLocation(path: "otro.ts", line: 1),
                                                             ThreadLocation(path: "./src//app.ts", line: 12)])
        let call = ChatMessage.toolCall(name: "Edit", inputJSON: nil, id: "e1", success: true, isComplete: true,
                                        diffData: diff, thread: thread, timestamp: Date())
        let row = ThreadEditRow(ChatThreadToolStep(call: call, permission: nil, opensByDefault: true))
        XCTAssertEqual(row.path, "src/app.ts")
        XCTAssertEqual(row.line, 12)
        let open = action()
        open.link(to: row.location)?()
        open.link(to: row.location)?()
        XCTAssertEqual(received.map(\.line), [12, 12])
    }

    func testReadLinkRequiresAnInsideLocation() {
        let open = action()
        for path in ["../outside", "a/../../outside", "a\\..\\outside", "/etc/hosts"] {
            XCTAssertNil(open.link(to: ThreadLocation(path: path)))
        }
        XCTAssertNil(open.link(to: nil))
        XCTAssertNil(action(folder: "").link(to: ThreadLocation(path: "file")))
        XCTAssertTrue(received.isEmpty)
        let thread = ToolThreadData(kind: .read, locations: [ThreadLocation(path: "read.ts", line: 3)])
        let call = ChatMessage.toolCall(name: "Read", inputJSON: nil, id: "r", success: true, isComplete: true,
                                        thread: thread, timestamp: Date())
        let entry = ThreadGroupRow(ChatThreadGroup(calls: [call])).entries.first
        open.link(to: entry?.location)?()
        XCTAssertEqual(received.first?.line, 3)
        XCTAssertEqual(received.first?.sessionId, sessionId)
    }
}
