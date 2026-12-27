// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import SwiftUI

/// A file of a working tree as a Git detail shows it, with what its session has: the unsaved text, the same one
/// Files has, and where it is read and saved.
struct GitWorkingFile {
    let path: String
    let repo: URL
    let edits: UnsavedEdits
    let source: GitDiffDataSource

    var url: URL { repo.appendingPathComponent(path) }

    /// The file as it is now, and what `other` reads to show with it. One read while a save of the file ended may be
    /// from before that save, so it is read again; the save may also end while `other` is still on its way.
    @MainActor
    func read<Other: Sendable>(with other: @escaping @MainActor @Sendable () async -> Other) async -> (GitFileContent, Other) {
        async let along = other()
        while true {
            let saves = edits.saves(of: url)
            let content = await source.fileContent(.working, path: path, repo: repo)
            let read = await along
            if edits.saves(of: url) == saves || Task.isCancelled { return (content, read) }
        }
    }

    @MainActor
    func read() async -> GitFileContent { await read {}.0 }
}

/// The text a Git detail gives its editor. The editor may still have an earlier one, while the detail reads another
/// file: what it says of a text goes to the file of that text.
@MainActor
struct GitEditorText {
    /// A file of the working tree on screen; nil with any other text, which is `readOnly`.
    private var mounted: MountedText?
    private var readOnly = (text: "", revision: 0)
    /// What was asked for could not be read, and there is nothing unsaved of it to show instead.
    private(set) var isUnreadable = false
    /// The files given, each with its text. Of a file read again, only the last one.
    private var given: [(file: GitWorkingFile, mounted: MountedText)] = []

    var text: String { mounted?.text ?? readOnly.text }

    /// Changes with each text given, so the editor takes it and says which one it speaks of.
    var revision: Int { mounted?.revision ?? readOnly.revision }

    /// The text on screen can be edited: it is a file of the working tree, and it was read.
    var isEditable: Bool { mounted?.isDiscarded == false }

    /// The revision on screen, when what was unsaved of it was discarded and the file is to be read again.
    var discardedRevision: Int? { mounted?.isDiscarded == true ? revision : nil }

    /// Shows `file`: what is unsaved of it or, without that, what was read. An editor that already has it keeps it, with
    /// its cursor and what is being typed.
    mutating func show(_ read: GitFileContent, of file: GitWorkingFile) {
        if let mounted, !mounted.isDiscarded, given.contains(where: { $0.mounted === mounted && $0.file.edits === file.edits }),
           mounted.file == file.url, file.edits.text(of: file.url) != nil || read.text == mounted.text {
            isUnreadable = false
            return file.edits.read(mounted, version: read.version)
        }
        given.removeAll { $0.file.url == file.url && $0.file.edits === file.edits }
        guard file.edits.text(of: file.url) != nil || read.text != nil else { return showReadOnly(read) }
        let mounted = file.edits.mount(file.url, text: read.text ?? "", version: read.version)
        self.mounted = mounted
        isUnreadable = false
        given.append((file, mounted))
    }

    /// Shows a text that is not a file of the working tree, or a file that is not there.
    mutating func showReadOnly(_ read: GitFileContent) {
        mounted = nil
        readOnly = (read.text ?? "", MountedText.nextRevision())
        isUnreadable = read == .unreadable
    }

    /// The user edited the text given as `revision`.
    func edited(_ text: String, revision: Int) {
        guard let given = given.first(where: { $0.mounted.revision == revision }) else { return }
        given.file.edits.edit(given.mounted, text: text)
    }

    /// The file to save when the user asks for it on the text given as `revision`; nil without anything typed.
    func fileToSave(revision: Int) -> GitWorkingFile? {
        guard let file = given.first(where: { $0.mounted.revision == revision })?.file,
              file.edits.files.contains(file.url) else { return nil }
        return file
    }
}

extension UnsavedEdits {
    /// Discards the changes git has of `paths` in `repo`, with what is unsaved of those left with none, which are read
    /// again.
    func discard(_ paths: [String], of repo: URL, by action: GitDiffAction, in source: GitDiffDataSource) async {
        await source.perform(action, repo: repo)
        guard let changes = try? await source.loadAllChanges(repo: repo) else { return }
        let left = Set(changes.unstaged.map(\.path) + changes.untracked.map(\.path))
        for path in paths where !left.contains(path) { discard(repo.appendingPathComponent(path)) }
    }
}

/// The mark of a file with unsaved changes.
struct UnsavedFileDot: View {
    var body: some View {
        Circle()
            .fill(Color.orange)
            .frame(width: 6, height: 6)
    }
}
