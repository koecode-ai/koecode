// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.
//
// The Quick Look previews of one Files panel, one per open tab: what each tab shows (its
// download, its file, or a notice with «Show preview») and the copy it owns. A copy lives
// as long as its tab: closing the tab, a newer version, or the panel going away removes it.

import Foundation
import Observation

/// The Files panel's previews, by the file's URL on the engine. The panel keeps one for the
/// session it shows and empties it when the session changes or the panel goes away.
@MainActor
@Observable
final class FilePreviewTabs {
    /// Why the file is not shown as text, kept to show again after a cancel or a failure.
    enum Notice: Equatable {
        case binary(bytes: Int)
        case tooLarge(bytes: Int)

        var bytes: Int {
            switch self {
            case .binary(let bytes), .tooLarge(let bytes): bytes
            }
        }
    }

    enum State: Equatable {
        case downloading(received: Int64, total: Int64)
        /// `revision` changes when the same file must be shown again (a local file that changed).
        case ready(file: URL, revision: Int)
        /// Cancelled (`failed` false) or failed: the notice with «Show preview».
        case stopped(failed: Bool)
        case unreadable
    }

    struct Entry: Equatable {
        var notice: Notice
        var state: State
        /// Set for a remote file; a local one is shown where it is.
        fileprivate(set) var copy: FilePreviewCopy?
        fileprivate var localModifiedAt: Date?
        fileprivate var downloadID: UUID?
    }

    /// A download of 1 MB or more shows its progress; a smaller one only a spinner.
    static let progressThreshold: Int64 = 1_048_576

    private(set) var entries: [URL: Entry] = [:]
    @ObservationIgnored private var tasks: [URL: Task<Void, Never>] = [:]
    @ObservationIgnored let copies: FilePreviewCopies

    /// Nil is the app's copies (a default argument could not read them off the main actor).
    init(copies: FilePreviewCopies? = nil) {
        self.copies = copies ?? .standard
    }

    func entry(for url: URL) -> Entry? { entries[url] }

    /// The download in flight for `url`, for a caller that waits for it.
    func download(for url: URL) -> Task<Void, Never>? { tasks[url] }

    /// Shows `url` in its tab. A tab that already has its preview (or its download, or its
    /// notice after a cancel) keeps it: going back to a tab never downloads again.
    /// `local` opens the project's file where it is, without a copy (the Mac's own engine).
    func open(_ url: URL, notice: Notice, local: Bool, source: FileExplorerDataSource) {
        if var entry = entries[url] {
            entry.notice = notice
            entries[url] = entry
            return
        }
        if local {
            entries[url] = Entry(notice: notice, state: .ready(file: url, revision: 0),
                                 localModifiedAt: Self.modificationDate(of: url))
            return
        }
        entries[url] = Entry(notice: notice, state: .downloading(received: 0, total: Int64(notice.bytes)))
        startDownload(url, source: source)
    }

    /// «Show preview» after a cancel or a failure.
    func retry(_ url: URL, source: FileExplorerDataSource) {
        guard var entry = entries[url], case .stopped = entry.state else { return }
        entry.state = .downloading(received: 0, total: Int64(entry.notice.bytes))
        entries[url] = entry
        startDownload(url, source: source)
    }

    /// «Cancel»: no more ranges are asked for and the partial copy goes; the tab stays with
    /// its notice.
    func cancel(_ url: URL) {
        guard var entry = entries[url], case .downloading = entry.state else { return }
        stopTask(url)
        entry.downloadID = nil
        entry.state = .stopped(failed: false)
        entries[url] = entry
    }

    /// Another file was opened: a download still running for any other tab stops.
    func cancelDownloads(except url: URL?) {
        for (other, entry) in entries where other != url {
            if case .downloading = entry.state { cancel(other) }
        }
    }

    /// The tab closed: its download stops and its copy goes.
    func close(_ url: URL) {
        stopTask(url)
        guard let entry = entries.removeValue(forKey: url) else { return }
        if let copy = entry.copy { copies.remove(copy) }
    }

    /// The session changed or the panel went away.
    func closeAll() {
        for url in Array(entries.keys) { close(url) }
    }

    /// The panel's change observer says `url` may have changed. A shown file is checked
    /// against its version and, if it changed, shown again: a remote one downloads anew and
    /// its previous copy goes. A download in flight already restarts on a new version.
    func fileChanged(_ url: URL, source: FileExplorerDataSource) {
        guard let entry = entries[url], case .ready(let file, let revision) = entry.state else { return }
        guard let copy = entry.copy else {
            let date = Self.modificationDate(of: url)
            guard date != entry.localModifiedAt else { return }
            var updated = entry
            updated.localModifiedAt = date
            updated.state = .ready(file: file, revision: revision + 1)
            entries[url] = updated
            return
        }
        let id = UUID()
        var probing = entry
        probing.downloadID = id
        entries[url] = probing
        tasks[url] = Task { @MainActor [weak self] in
            // One byte tells the version without bringing the file again.
            let probe = await source.readRange(at: url, offset: 0, length: 1)
            guard let self, !Task.isCancelled, var current = self.entries[url],
                  current.downloadID == id, current.copy == copy else { return }
            self.tasks[url] = nil
            current.downloadID = nil
            switch probe {
            case .chunk(let chunk):
                guard chunk.size != copy.size || chunk.modifiedAt != copy.modifiedAt else {
                    self.entries[url] = current
                    return
                }
                self.copies.remove(copy)
                current.copy = nil
                current.state = .downloading(received: 0, total: chunk.size)
                self.entries[url] = current
                self.startDownload(url, source: source)
            case .unreadable:
                self.copies.remove(copy)
                current.copy = nil
                current.state = .unreadable
                self.entries[url] = current
            case .failed:
                // The connection may be gone; the copy shown is still a whole version.
                self.entries[url] = current
            }
        }
    }

    // MARK: - Download

    private func startDownload(_ url: URL, source: FileExplorerDataSource) {
        stopTask(url)
        let id = UUID()
        entries[url]?.downloadID = id
        let copies = copies
        tasks[url] = Task { @MainActor [weak self] in
            let outcome = await copies.download(url, from: source) { received, total in
                guard let self, self.entries[url]?.downloadID == id else { return }
                self.entries[url]?.state = .downloading(received: received, total: total)
            }
            guard let self else {
                if case .copy(let copy) = outcome { copies.remove(copy) }
                return
            }
            self.finish(url, id: id, outcome: outcome)
        }
    }

    private func finish(_ url: URL, id: UUID, outcome: FilePreviewDownloadOutcome) {
        // A tab closed or a download replaced meanwhile: a copy nobody holds goes at once.
        guard var entry = entries[url], entry.downloadID == id else {
            if case .copy(let copy) = outcome { copies.remove(copy) }
            return
        }
        tasks[url] = nil
        entry.downloadID = nil
        switch outcome {
        case .copy(let copy):
            if let old = entry.copy { copies.remove(old) }
            entry.copy = copy
            entry.state = .ready(file: copy.fileURL, revision: 0)
        case .unreadable:
            entry.state = .unreadable
        case .cancelled:
            entry.state = .stopped(failed: false)
        case .failed:
            entry.state = .stopped(failed: true)
        }
        entries[url] = entry
    }

    private func stopTask(_ url: URL) {
        tasks.removeValue(forKey: url)?.cancel()
    }

    private static func modificationDate(of url: URL) -> Date? {
        (try? FileManager.default.attributesOfItem(atPath: url.path))?[.modificationDate] as? Date
    }
}
