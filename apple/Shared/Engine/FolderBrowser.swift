// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import Foundation
import KoeWire
import Observation
import os

/// The engine's folder browser, where «New project» picks its root folder on the iPad, the
/// iPhone and the Mac with a remote engine: `folders.list` of one folder
/// at a time, from the home of the engine's user. It shows what the engine answers, in its
/// order and whole; which folders are already a project's is the engine's word too. Nothing is
/// created: a new folder is a path, which `project.create` makes.
@MainActor @Observable
final class FolderBrowser {
    nonisolated struct Folder: Identifiable, Equatable, Sendable {
        let name: String
        let path: String
        /// The project whose root it already is: it can neither be chosen nor entered.
        let project: String?
        var id: String { path }
    }

    nonisolated struct Listing: Equatable, Sendable {
        let path: String
        /// The folder above; nil at the root of the file system.
        let parent: String?
        /// The project whose root the open folder already is.
        let project: String?
        let folders: [Folder]
        /// The engine left folders out: there are more than it gives.
        let isTruncated: Bool
    }

    /// One step of where the open folder is, to go back to it.
    nonisolated struct Crumb: Identifiable, Equatable, Sendable {
        let name: String
        let path: String
        let isHome: Bool
        var id: String { path }
    }

    nonisolated struct Failure: Equatable, Sendable {
        /// The folder that did not open; nil for the home.
        let path: String?
        /// The engine's reason, readable.
        let reason: String
    }

    nonisolated enum NewFolder: Equatable, Sendable {
        /// The path to choose: the engine makes the folder with the project.
        case path(String)
        case refused(String)
    }

    /// The open folder: the last one the engine listed. It stays while another one loads or
    /// does not open, so there is always somewhere to go back to.
    private(set) var listing: Listing?
    private(set) var isLoading = false
    private(set) var failure: Failure?
    /// The home of the engine's user, where the browser starts.
    private(set) var home: EngineFolderPath?

    @ObservationIgnored private let engine: EngineClientProvider
    /// The name of one of the engine's projects.
    @ObservationIgnored private let projectName: (UUID) -> String?
    /// The last folder asked for: an answer for an earlier one is dropped.
    @ObservationIgnored private var round = 0

    init(engine: @escaping EngineClientProvider, projectName: @escaping (UUID) -> String?) {
        self.engine = engine
        self.projectName = projectName
    }

    #if DEBUG
    /// The screenshots' folder, with no engine to list it.
    func showForScreenshots(_ result: FoldersListResult, home path: String) {
        home = EngineFolderPath(path)
        listing = listing(of: result)
    }
    #endif

    /// Opens a folder; nil is the home.
    func open(_ path: String?) async {
        round += 1
        let asked = round
        isLoading = true
        failure = nil
        do {
            let result = try await engine().call(RPCMethods.FoldersList.self, .init(path: path),
                                                 timeout: engineRequestTimeout)
            guard asked == round else { return }
            listing = listing(of: result)
            if path == nil { home = EngineFolderPath(result.path) }
        } catch {
            guard asked == round else { return }
            Logger.engine.info("folders.list failed: \(String(describing: error), privacy: .public)")
            failure = Failure(path: path, reason: EngineDataError.message(error))
        }
        isLoading = false
    }

    func enter(_ folder: Folder) async {
        guard folder.project == nil else { return }
        await open(folder.path)
    }

    func goUp() async {
        guard let parent = listing?.parent else { return }
        await open(parent)
    }

    /// The folder that did not open, again (also once the connection is back).
    func retry() async {
        guard let failure else { return }
        await open(failure.path)
    }

    /// Away from the folder that did not open: the one that was open, else the home.
    func goBack() async {
        guard failure != nil else { return }
        guard listing == nil else { return failure = nil }
        await open(nil)
    }

    /// «Use»: the open folder can be a project's root.
    var canUse: Bool {
        listing.map { $0.project == nil } == true && !isLoading && failure == nil
    }

    /// Where the open folder is: from the home when it is inside it, else from the root.
    var crumbs: [Crumb] {
        guard let listing else { return [] }
        let open = EngineFolderPath(listing.path)
        let above = home.flatMap { open.isInside($0) ? $0.names.count : nil } ?? 0
        return open.ancestry.dropFirst(above).map { Crumb(name: $0.name, path: $0.path, isHome: $0 == home) }
    }

    /// The open folder's path for the form, with `~` for the home.
    func shown(_ path: String) -> String {
        EngineFolderPath(path).abbreviated(home: home)
    }

    /// «New folder…» in the open one: the path to choose, or why that name cannot be. A folder
    /// that is already there is chosen like any other, unless it is a project's.
    func newFolder(named typed: String) -> NewFolder {
        let name = typed.trimmingCharacters(in: .whitespacesAndNewlines)
        guard let listing, failure == nil, Self.isFolderName(name, windows: EngineFolderPath(listing.path).isWindows) else {
            return .refused(L10n.folderNameInvalid)
        }
        // Most systems do not tell the case of a name apart.
        if let taken = listing.folders.first(where: { $0.name.lowercased() == name.lowercased() })?.project {
            return .refused(L10n.newProjectFolderTaken(project: taken))
        }
        return .path(EngineFolderPath.child(name, of: listing.path))
    }

    /// One folder's name, not a path; what else a system refuses the engine says when it makes it.
    nonisolated static func isFolderName(_ name: String, windows: Bool) -> Bool {
        guard !name.isEmpty, name != ".", name != ".." else { return false }
        return !name.contains { $0 == "/" || windows && "\\:*?\"<>|".contains($0) || $0.unicodeScalars.contains { $0.value < 32 } }
    }

    private func listing(of result: FoldersListResult) -> Listing {
        Listing(path: result.path, parent: result.parent,
                project: project(result.projectID, at: EngineFolderPath(result.path).name),
                folders: result.folders.map { entry in
                    Folder(name: entry.name, path: EngineFolderPath.child(entry.name, of: result.path),
                           project: project(entry.projectID, at: entry.name))
                },
                isTruncated: result.truncated == true)
    }

    /// The project's name; its folder's while this app does not have the project yet.
    private func project(_ id: String?, at folder: String) -> String? {
        id.map { EngineID.app($0).flatMap(projectName) ?? folder }
    }
}
