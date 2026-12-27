// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import Foundation

/// A text of a file that an editor has, with the version of the file it comes from. Files and Git may show one file at
/// once, each with its own, given by `UnsavedEdits.mount`; what is typed in one goes on in the other.
@MainActor
@Observable
final class MountedText {
    let file: URL
    /// What the editor has, with what the user typed in it. No view draws it.
    @ObservationIgnored fileprivate(set) var text: String
    @ObservationIgnored fileprivate(set) var version: String?
    /// Which text it is, unlike that of any other one. It changes when another editor of the file is typed in, and this
    /// one has to take `text`; what the user types here does not change it.
    private(set) var revision = MountedText.nextRevision()
    /// What was unsaved of the file is no longer this text: this takes no edit until its editor reads the file again.
    fileprivate(set) var isDiscarded = false

    private static var lastRevision = 0

    static func nextRevision() -> Int {
        lastRevision += 1
        return lastRevision
    }

    fileprivate init(file: URL, text: String, version: String?) {
        self.file = file
        self.text = text
        self.version = version
    }

    fileprivate func follow(_ other: MountedText, base: String?) {
        text = other.text
        version = base
        isDiscarded = false
        revision = MountedText.nextRevision()
    }
}

/// The files of a session that the user edited, in Files or in Git, and has not saved, with their text.
///
/// It belongs to the session, not to the panel (`EditorStateRegistry.edits(for:)`): the editor
/// sends every edit here as it happens, so there is nothing to collect when the panel goes away
/// or shows another session, and a save that ends later still finds the session it was for.
@MainActor
@Observable
final class UnsavedEdits {
    /// The files with unsaved text.
    private(set) var files: Set<URL> = []
    /// Why each file was not saved the last time, until it is.
    private(set) var saveErrors: [URL: String] = [:]
    /// The files whose save found another program's changes: the user has to choose.
    private(set) var conflicts: Set<URL> = []
    /// Changes on every keystroke, and no view draws it.
    @ObservationIgnored private var drafts: [URL: Draft] = [:]
    /// The texts the editors have, while they have them.
    @ObservationIgnored private var mounted: [URL: [Mounted]] = [:]
    /// How many times each file was saved.
    @ObservationIgnored private var saves: [URL: Int] = [:]
    @ObservationIgnored private var queues: [URL: SaveQueue] = [:]

    private struct Mounted { weak var text: MountedText? }

    /// An unsaved text and the version it was typed over, not a later one the user has not seen.
    private struct Draft {
        var text: String
        var base: String?
    }

    /// The saves of one file, which go one at a time: `next` is the newest text still to write.
    private final class SaveQueue {
        struct Save {
            let text: String
            let overwrites: Bool
            let write: @MainActor (String, String?) async -> FileWriteOutcome
            let ended: @MainActor (FileWriteOutcome) -> Void
        }

        var next: Save?
        var isRunning = false
        /// The user closed the file: what is being written says nothing of it any more.
        var isDiscarded = false
    }

    /// The unsaved text of `file`; nil without changes.
    func text(of file: URL) -> String? { drafts[file]?.text }

    /// How many times `file` was saved: a read that saw it change may be from before.
    func saves(of file: URL) -> Int { saves[file] ?? 0 }

    /// What an editor is to show of `file`: what is unsaved or, without that, `text`, read as `version`. A `text` that
    /// `wasUnsaved` when the editor went away and is no more was discarded or saved meanwhile: the file is read again.
    func mount(_ file: URL, text: String, version: String?, wasUnsaved: Bool = false) -> MountedText {
        let draft = drafts[file]
        let new = MountedText(file: file, text: draft?.text ?? text, version: draft.map(\.base) ?? version)
        new.isDiscarded = wasUnsaved && draft == nil
        mounted[file] = (mounted[file] ?? []).filter { $0.text != nil } + [Mounted(text: new)]
        return new
    }

    /// The file still has the text of `mounted`, in `version`.
    func read(_ mounted: MountedText, version: String?) {
        if !mounted.isDiscarded, drafts[mounted.file] == nil { mounted.version = version }
    }

    /// The user edited `mounted`, whose whole text is now `text`. The other editors of the file take it.
    func edit(_ mounted: MountedText, text: String) {
        guard !mounted.isDiscarded else { return }
        let file = mounted.file
        mounted.text = text
        let base = drafts[file].map(\.base) ?? mounted.version
        drafts[file] = Draft(text: text, base: base)
        if !files.contains(file) { files.insert(file) }
        for other in texts(mountedOf: file) where other !== mounted { other.follow(mounted, base: base) }
    }

    private func texts(mountedOf file: URL) -> [MountedText] { mounted[file]?.compactMap(\.text) ?? [] }

    /// Saves what is unsaved of `file` with `write`, which gets the text and the version it may replace (nil, only with
    /// `overwrites`, is any). A text of an unknown version is not written: it counts as changed, and the user is asked.
    /// Saves of one file never cross: each waits for the one before it, replaces what that one wrote, and only the
    /// newest of those waiting is written.
    func save(_ file: URL, overwrites: Bool = false,
              write: @escaping @MainActor (String, String?) async -> FileWriteOutcome,
              ended: @escaping @MainActor (FileWriteOutcome) -> Void = { _ in }) {
        guard let text = text(of: file) else { return }
        conflicts.remove(file)
        let queue = queues[file] ?? SaveQueue()
        queues[file] = queue
        queue.isDiscarded = false
        queue.next = .init(text: text, overwrites: overwrites, write: write, ended: ended)
        guard !queue.isRunning else { return }
        queue.isRunning = true
        Task {
            while let save = queue.next {
                queue.next = nil
                let base = drafts[file]?.base
                var outcome = FileWriteOutcome.changed
                if save.overwrites || base != nil {
                    outcome = await save.write(save.text, save.overwrites ? nil : base)
                }
                // Closed meanwhile, and perhaps open again: the next read says what it is.
                if queue.isDiscarded, queue.next == nil { break }
                settle(file, save.text, outcome, isLast: queue.next == nil)
                if outcome == .changed { queue.next = nil }
                save.ended(outcome)
            }
            queue.isRunning = false
            queues[file] = nil
        }
    }

    private func settle(_ file: URL, _ text: String, _ outcome: FileWriteOutcome, isLast: Bool) {
        switch outcome {
        case .saved(let version):
            saves[file, default: 0] += 1
            clearSaveError(of: file)
            for shown in texts(mountedOf: file) where !shown.isDiscarded { shown.version = version }
            drafts[file]?.base = version
            // What the user typed after sending it is still unsaved.
            guard isLast, drafts[file]?.text == text else { return }
            drafts.removeValue(forKey: file)
            files.remove(file)
        case .changed:
            clearSaveError(of: file)
            conflicts.insert(file)
        case .failed(let message):
            saveFailed(file, message: message)
        }
    }

    /// The user goes on editing `file` instead of writing over the other version.
    func keepEditing(_ file: URL) { conflicts.remove(file) }

    func saveFailed(_ file: URL, message: String) { saveErrors[file] = message }

    func clearSaveError(of file: URL) {
        if saveErrors[file] != nil { saveErrors.removeValue(forKey: file) }
    }

    /// The user closed `file` without saving it, or discarded its changes: the editors that have it read it again.
    func discard(_ file: URL) {
        queues[file]?.next = nil
        queues[file]?.isDiscarded = true
        conflicts.remove(file)
        drafts.removeValue(forKey: file)
        for text in texts(mountedOf: file) { text.isDiscarded = true }
        files.remove(file)
        clearSaveError(of: file)
    }
}
