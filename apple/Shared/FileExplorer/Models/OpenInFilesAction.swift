// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.
//
// «Abrir en Archivos» of the chat's work thread: the one action, the same on
// the Mac, the iPad and the iPhone, that opens a file the agent touched in the session's Files.

import Foundation

/// Brings a session's Files on screen where `.openFileRequested` alone does not: the iPhone's
/// Files screen, the iPad's Files panel. The Mac's window answers the notice itself.
struct ShowSessionFiles {
    let show: @MainActor (UUID) -> Void
}

/// Opens a file of a session in that session's Files: an `OpenFileRequest` published by
/// `.openFileRequested`, which the session's `FileExplorerView` listens to, as the agent's
/// `open_file` does.
@MainActor
struct OpenInFilesAction {
    /// The session of the row the action is on.
    let sessionId: UUID
    /// The session's folder, absolute (`ObservedSession.fullPath`); empty while unknown.
    let projectFolder: String
    /// Brings the session's Files on screen where the notice alone does not: the iPhone pushes its
    /// Files screen, the iPad shows its Files panel. Nil on the Mac, whose window already shows
    /// Files on `.openFileRequested` (`ContentView`).
    var showFiles: ShowSessionFiles?
    var center: NotificationCenter = .default
    /// `EditorStateRegistry.shared` when nil.
    var registry: EditorStateRegistry?

    /// The request for a path as KoeWire gives it, relative to the session's folder, with its line
    /// when the call's `locations` bring one. Nil for a path outside the project (KoeWire gives it
    /// absolute) or while the folder is unknown: the action does not exist for it.
    func request(path: String, line: Int? = nil) -> OpenFileRequest? {
        guard !projectFolder.isEmpty, let path = ThreadFormat.projectPath(path) else { return nil }
        let folder = URL(enginePath: projectFolder, isDirectory: true)
        return OpenFileRequest(sessionId: sessionId, fileURL: folder.engineChild(path),
                               line: line.map { max(1, $0) })
    }

    /// Whether the action exists for a path: the button shows only then.
    func opens(path: String) -> Bool {
        request(path: path) != nil
    }

    func link(to location: ThreadLocation?) -> (() -> Void)? {
        guard let location, opens(path: location.path) else { return nil }
        return { self(path: location.path, line: location.line) }
    }

    /// Opens the file; nothing for a path the action does not exist for.
    func callAsFunction(path: String, line: Int? = nil) {
        guard let request = request(path: path, line: line) else { return }
        Self.publish(request, center: center, registry: registry)
        showFiles?.show(sessionId)
    }

    /// Publishes a request to open a file. It is left in the registry before the notice goes out:
    /// if the session's explorer is not mounted (another tab or screen was shown), it reads the
    /// pending request once it is.
    static func publish(_ request: OpenFileRequest, center: NotificationCenter = .default,
                        registry: EditorStateRegistry? = nil) {
        (registry ?? .shared).setPendingOpen(sessionId: request.sessionId, request: request)
        center.post(name: .openFileRequested, object: nil, userInfo: ["request": request])
    }
}
