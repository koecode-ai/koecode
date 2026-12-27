// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import Foundation

/// What an attempt of the cut-over keeps on disk: a folder of its own in the
/// app's data folder, never in a project's. It is written before step 2 changes the engine and
/// removed once the cut-over is done, so a launch that finds it knows an earlier attempt failed
/// or was cut short; the next one runs over what it left. What step 1 imported is written as it
/// goes, so that the next attempt does not import it again.
///
/// It also keeps a copy of every `settings.local.json` step 4 changes, written before the
/// change: the old app's hooks are not put back (there is no hook server to answer
/// them), but the user can recover a file from it until the cut-over is done.
struct CutOverJournal: Sendable {
    let folder: URL

    /// One folder's `settings.local.json` as it was before step 4 took the app's hooks out.
    struct HookBackup: Codable, Equatable, Sendable {
        let folder: URL
        let original: Data
    }

    private var attemptFile: URL { folder.appendingPathComponent("attempt-in-progress") }
    var hooksFolder: URL { folder.appendingPathComponent("hooks", isDirectory: true) }

    /// An attempt went past step 1 and did not finish.
    var isPending: Bool { FileManager.default.fileExists(atPath: attemptFile.path) }

    func begin() throws {
        try FileManager.default.createDirectory(at: folder, withIntermediateDirectories: true)
        let started = ISO8601DateFormatter().string(from: Date())
        try Data(started.utf8).write(to: attemptFile, options: .atomic)
    }

    /// The global import in `imported`; a project's is its id as the engine writes it.
    static let globalImport = "global"
    private var importedFile: URL { folder.appendingPathComponent("imported.json") }

    /// What the attempts so far imported.
    func imported() throws -> Set<String> {
        guard FileManager.default.fileExists(atPath: importedFile.path) else { return [] }
        return try JSONDecoder().decode(Set<String>.self, from: Data(contentsOf: importedFile))
    }

    func noteImported(_ what: String) throws {
        let all = try imported().union([what])
        try FileManager.default.createDirectory(at: folder, withIntermediateDirectories: true)
        try JSONEncoder().encode(all).write(to: importedFile, options: .atomic)
    }

    /// Saves the copy and returns its file, so a change that does not happen can drop it.
    /// Numbered in the order they were taken, across attempts.
    @discardableResult
    func saveHookBackup(_ backup: HookBackup) throws -> URL {
        try FileManager.default.createDirectory(at: hooksFolder, withIntermediateDirectories: true)
        let next = (try hookBackupFiles().last.flatMap { Int($0.deletingPathExtension().lastPathComponent) } ?? 0) + 1
        let file = hooksFolder.appendingPathComponent(String(format: "%06d.json", next))
        try JSONEncoder().encode(backup).write(to: file, options: .atomic)
        return file
    }

    /// Every copy on disk, oldest first.
    func hookBackups() throws -> [HookBackup] {
        try hookBackupFiles().map { try JSONDecoder().decode(HookBackup.self, from: Data(contentsOf: $0)) }
    }

    private func hookBackupFiles() throws -> [URL] {
        guard FileManager.default.fileExists(atPath: hooksFolder.path) else { return [] }
        return try FileManager.default
            .contentsOfDirectory(at: hooksFolder, includingPropertiesForKeys: nil)
            .filter { $0.pathExtension == "json" }
            .sorted { $0.lastPathComponent < $1.lastPathComponent }
    }

    /// The whole folder goes, once the cut-over is done.
    func clear() throws {
        guard FileManager.default.fileExists(atPath: folder.path) else { return }
        try FileManager.default.removeItem(at: folder)
    }
}
