// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.
//
// The files the Files panel previews when `files.read` gives them as binary or too large (PDFs
// with PDFKit, the rest with Quick Look), and their copies: the bytes of a remote engine's file
// come a range at a time (`FileExplorerDataSource.readRange`) and go straight to a file in the
// app's caches, so a large video never sits whole in memory. The one decision of which viewer
// shows a file is here, for the Mac, the iPhone and the iPad alike.

import Foundation
import UniformTypeIdentifiers

/// The viewer of a file in the Files panel's preview tab: PDFKit for a PDF (zoom, pages,
/// thumbnails, search), Quick Look for the rest it shows. The decision is by name, before any
/// byte is asked for: a type Quick Look would only show as an icon (no extension, `.bin`,
/// `.sqlite`) has no viewer, shows a notice and downloads nothing. It says what can be
/// shown, not what is safe: the only barrier is the engine's, which hands out files inside the
/// project's folder only.
enum FilePreviewViewer: Equatable, Sendable {
    case pdf
    case quickLook

    /// Office and iWork documents, by extension: their declared types vary between systems
    /// (and an iWork file may be declared as a package), while the extension does not.
    private static let documentExtensions: Set<String> = [
        "rtf", "doc", "docx", "xls", "xlsx", "ppt", "pptx", "pages", "numbers", "key",
    ]
    /// Videos, audio and images, by the families of their declared types.
    private static let quickLookFamilies: [UTType] = [.rtf, .audiovisualContent, .image]

    /// The viewer of `url`, nil for a file the panel does not preview.
    static func viewer(for url: URL) -> FilePreviewViewer? {
        let ext = url.pathExtension.lowercased()
        guard !ext.isEmpty else { return nil }
        if ext == "pdf" { return .pdf }
        if documentExtensions.contains(ext) { return .quickLook }
        guard let type = UTType(filenameExtension: ext) else { return nil }
        if type.conforms(to: .pdf) { return .pdf }
        return quickLookFamilies.contains { type.conforms(to: $0) } ? .quickLook : nil
    }
}

/// A complete copy of an engine's file, the one the viewer opens. Its folder is its own, so two
/// files with the same name never share a copy, and the copy keeps the file's name, which
/// the viewers read for the type and the title.
struct FilePreviewCopy: Equatable, Sendable {
    /// The copy on this device.
    let fileURL: URL
    /// The file on the engine.
    let sourceURL: URL
    /// The version of the file the copy holds.
    let size: Int64
    let modifiedAt: Int64

    var folder: URL { fileURL.deletingLastPathComponent() }
}

/// How a download ended. Anything but `.copy` leaves nothing in the copies' folder.
enum FilePreviewDownloadOutcome: Equatable, Sendable {
    case copy(FilePreviewCopy)
    /// The engine says the file cannot be read (gone, not a regular file).
    case unreadable
    /// The connection, the engine or the disk failed; trying again may work.
    case failed
    /// The task was cancelled: no more ranges were asked for.
    case cancelled
}

/// The copies of the Files panel's previews: one folder in the app's caches, one subfolder per
/// copy. A copy lives as long as its tab; whatever a crash left behind goes at the next launch.
struct FilePreviewCopies: Sendable {
    /// The engine's largest range: asking for more only gets this much.
    static let chunkLength: Int64 = 524_288
    /// A file that keeps changing while it downloads is given up after this many fresh starts;
    /// the panel's change observer brings the new version once it settles.
    static let maxRestarts = 3

    /// The app's copies. The Mac's caches folder is shared by every app, so it goes under the
    /// bundle id: the test host (another id) never touches the app's copies.
    static let standard = FilePreviewCopies(root: FileManager.default
        .urls(for: .cachesDirectory, in: .userDomainMask)[0]
        .appendingPathComponent(Bundle.main.bundleIdentifier ?? "KoeCode", isDirectory: true)
        .appendingPathComponent("FilePreviewCopies", isDirectory: true))

    let root: URL

    /// Removes every copy: at launch no tab holds one yet.
    func removeAll() {
        try? FileManager.default.removeItem(at: root)
    }

    func remove(_ copy: FilePreviewCopy) {
        try? FileManager.default.removeItem(at: copy.folder)
    }

    /// Downloads `url` into a new copy, range after range, each written to disk as it comes.
    /// `onProgress` gets the bytes received and the file's size after each range. A version
    /// that changes on the way discards what came and starts over, so a copy never mixes two
    /// versions.
    @MainActor
    func download(
        _ url: URL,
        from source: FileExplorerDataSource,
        onProgress: (_ received: Int64, _ total: Int64) -> Void = { _, _ in }
    ) async -> FilePreviewDownloadOutcome {
        if Task.isCancelled { return .cancelled }
        let folder = root.appendingPathComponent(UUID().uuidString, isDirectory: true)
        let file = folder.appendingPathComponent(url.lastPathComponent)
        var outcome = FilePreviewDownloadOutcome.failed
        do {
            try FileManager.default.createDirectory(at: folder, withIntermediateDirectories: true)
            for _ in 0...Self.maxRestarts {
                guard let pass = await downloadPass(url, into: file, from: source, onProgress: onProgress) else {
                    continue
                }
                outcome = pass
                break
            }
        } catch {
            outcome = .failed
        }
        if case .copy = outcome {} else {
            try? FileManager.default.removeItem(at: folder)
        }
        return outcome
    }

    /// One download from the start. Nil when the file changed on the way.
    @MainActor
    private func downloadPass(
        _ url: URL,
        into file: URL,
        from source: FileExplorerDataSource,
        onProgress: (Int64, Int64) -> Void
    ) async -> FilePreviewDownloadOutcome? {
        guard FileManager.default.createFile(atPath: file.path, contents: nil),
              let handle = try? FileHandle(forWritingTo: file) else { return .failed }
        defer { try? handle.close() }
        var received: Int64 = 0
        var version: (size: Int64, modifiedAt: Int64)?
        while true {
            if Task.isCancelled { return .cancelled }
            let read = await source.readRange(at: url, offset: received, length: Self.chunkLength)
            // The read itself may not stop for a cancel: its answer is dropped instead.
            if Task.isCancelled { return .cancelled }
            let chunk: FileChunk
            switch read {
            case .chunk(let value): chunk = value
            case .unreadable: return .unreadable
            case .failed: return .failed
            }
            if let version, version.size != chunk.size || version.modifiedAt != chunk.modifiedAt { return nil }
            version = (chunk.size, chunk.modifiedAt)
            do {
                try handle.write(contentsOf: chunk.data)
            } catch {
                return .failed
            }
            received += Int64(chunk.data.count)
            onProgress(received, chunk.size)
            if chunk.eof {
                // The engine gives a file that shrank under the read the size of what it read; a
                // copy that does not hold that much is not the version it claims.
                guard received == chunk.size else { return nil }
                return .copy(FilePreviewCopy(fileURL: file, sourceURL: url, size: chunk.size,
                                             modifiedAt: chunk.modifiedAt))
            }
            // A range with nothing that is not the end would ask for the same range forever.
            if chunk.data.isEmpty { return .failed }
        }
    }
}
