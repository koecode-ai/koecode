// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.
//
// In-memory registry of the active editors per session. `FileExplorerView` registers on appear and
// unregisters on disappear. The agent's `get_editor_state` and `open_file` go through it to know
// which file the user has open and to reach its editor without depending on the view hierarchy.

import Foundation

@MainActor
public final class EditorStateRegistry {
    public static let shared = EditorStateRegistry()

    public struct Entry {
        public weak var controller: MonacoEditorController?
        public var openFileURL: URL?
        public var workingDirectory: URL
    }

    private var entries: [UUID: Entry] = [:]
    /// Open requests per session that arrived while its explorer was not mounted (the user was on the
    /// agent's tab, say). The explorer takes them when it appears.
    private var pendingOpenRequests: [UUID: OpenFileRequest] = [:]
    /// The explorer's state per session, restored on coming back to the panel: SwiftUI unmounts it
    /// when the user goes to another tab.
    private var snapshots: [UUID: ExplorerSnapshot] = [:]
    /// What the user has not saved, per session. Not in the snapshot: the session's panels share one
    /// object.
    private var edits: [UUID: UnsavedEdits] = [:]

    public struct ExplorerSnapshot: Equatable {
        public var selectedURL: URL?
        public var expanded: Set<URL> = []
        public var mountedURL: URL?
        public var mountedContent: String = ""
        /// The version of the file `mountedContent` is.
        public var mountedVersion: String?
        /// `mountedContent` was unsaved.
        public var isMountedUnsaved = false
        public var formattedFiles: Set<URL> = []
        public var savedViewStates: [URL: String] = [:]
        public var sidebarWidth: CGFloat = 280
        /// Tabs of the open files, in the order they were opened, and the active one.
        public var openTabs: [URL] = []
        public var activeTabURL: URL?
        public var isSidebarCollapsed: Bool = false
    }

    private init() {}

    public func setPendingOpen(sessionId: UUID, request: OpenFileRequest) {
        pendingOpenRequests[sessionId] = request
    }

    public func takePendingOpen(sessionId: UUID) -> OpenFileRequest? {
        pendingOpenRequests.removeValue(forKey: sessionId)
    }

    func edits(for sessionId: UUID) -> UnsavedEdits {
        if let existing = edits[sessionId] { return existing }
        let new = UnsavedEdits()
        edits[sessionId] = new
        return new
    }

    /// The files of `sessionId` whose changes would go with the app, by name.
    func unsavedFiles(of sessionId: UUID) -> [URL] {
        (edits[sessionId]?.files ?? []).sorted { $0.path.localizedStandardCompare($1.path) == .orderedAscending }
    }

    public func snapshot(for sessionId: UUID) -> ExplorerSnapshot? {
        snapshots[sessionId]
    }

    public func storeSnapshot(_ snapshot: ExplorerSnapshot, for sessionId: UUID) {
        snapshots[sessionId] = snapshot
    }

    /// Session switch inside a mounted explorer (the Mac keeps one explorer,
    /// and its Monaco, across sessions): keeps the outgoing session's state
    /// and returns the incoming one's, empty if it never opened the panel.
    public func handOverSnapshot(
        _ outgoing: ExplorerSnapshot,
        from oldSessionId: UUID,
        to newSessionId: UUID
    ) -> ExplorerSnapshot {
        snapshots[oldSessionId] = outgoing
        return snapshots[newSessionId] ?? ExplorerSnapshot()
    }

    public func register(
        sessionId: UUID,
        controller: MonacoEditorController,
        workingDirectory: URL,
        openFile: URL?
    ) {
        entries[sessionId] = Entry(controller: controller, openFileURL: openFile, workingDirectory: workingDirectory)
    }

    /// The panel of `controller` goes away. The session's next panel may be registered already: its
    /// entry stays.
    public func unregister(sessionId: UUID, controller: MonacoEditorController) {
        guard entries[sessionId]?.controller === controller else { return }
        entries.removeValue(forKey: sessionId)
    }

    public func updateOpenFile(sessionId: UUID, url: URL?) {
        guard var entry = entries[sessionId] else { return }
        entry.openFileURL = url
        entries[sessionId] = entry
    }

    public func entry(for sessionId: UUID) -> Entry? {
        entries[sessionId]
    }
}

// MARK: - What `editor.state` reports

extension EditorStateRegistry {
    /// What the session's editor shows, as `editor.state` reads it on the Mac, the iPhone and the
    /// iPad; nil when no explorer is mounted for the session or no file is open in it.
    func editorSnapshot(sessionId: UUID) async -> EditorSnapshot? {
        guard let entry = entry(for: sessionId), let controller = entry.controller,
              let openURL = entry.openFileURL else { return nil }
        let state = await controller.getEditorState()
        return EditorSnapshot(fileURL: openURL, workingDirectory: entry.workingDirectory, state: state)
    }
}

/// The raw state of a session's editor, as the file explorer keeps it.
struct EditorSnapshot {
    let fileURL: URL
    let workingDirectory: URL
    /// nil when the editor has not loaded yet (Monaco not ready).
    let state: MonacoEditorState?
}

/// The editor's state, ready to report.
struct EditorReport: Equatable {
    struct Position: Equatable {
        let line: Int
        let column: Int
    }

    let path: String
    /// The path from the session's folder; the file's name for a file outside it.
    let relativePath: String
    /// nil when the editor has not loaded yet: then only the file is known.
    let details: Details?

    struct Details: Equatable {
        let language: String
        let cursor: Position
        let selectionStart: Position
        let selectionEnd: Position
        let isEmpty: Bool
        let text: String
    }

    init(_ snapshot: EditorSnapshot) {
        let rootPath = snapshot.workingDirectory.standardized.path
        let itemPath = snapshot.fileURL.standardized.path
        let folder = rootPath.hasSuffix("/") ? rootPath : rootPath + "/"
        if itemPath.hasPrefix(folder) {
            relativePath = String(itemPath.dropFirst(folder.count))
        } else {
            relativePath = snapshot.fileURL.lastPathComponent
        }
        path = snapshot.fileURL.path
        details = snapshot.state.map { state in
            Details(language: state.language,
                    cursor: .init(line: state.line, column: state.column),
                    selectionStart: .init(line: state.selectionStartLine, column: state.selectionStartColumn),
                    selectionEnd: .init(line: state.selectionEndLine, column: state.selectionEndColumn),
                    isEmpty: !state.hasSelection,
                    text: state.selectedText)
        }
    }
}
