// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import CryptoKit
import Foundation
import KoeWire
import XCTest
@testable import KoeCode

/// The Files panel's preview copies over a real engine: the app's own download code
/// (`FilePreviewCopies.download`) brings a file far above `files.read`'s 10 MB limit through
/// `files.read_range`, and the copy is the project's file, byte for byte.
extension IOSClientScenarios {
    @MainActor
    func testMacFilePreview_aLargeFileDownloadsWhole() async throws {
        let engine = try await startTCPEngine(try agentEngineOptions())
        let mac = unixClient(engine, name: "Mac preview")
        try await connectOrFail(mac, engine)
        let project = try await createProject("VistaPrevia", on: engine, with: mac)
        let session = try await createSession("vista", in: project, with: mac)
        let sessionID = try XCTUnwrap(EngineID.app(session.id))
        let root = URL(fileURLWithPath: session.fullPath, isDirectory: true)

        // 52 MiB of varied bytes, not a multiple of the engine's range: the last range is short.
        let video = root.appendingPathComponent("grabación.mov")
        try writeVariedFile(video, size: 52 * 1_048_576 + 12_345)
        let expected = try sha256(of: video)

        // The registries reach the engine through `gitFiles`: it must outlive the download.
        let gitFiles = EngineGitFiles { mac }
        defer { withExtendedLifetime(gitFiles) {} }
        let files = gitFiles.fileExplorers.dataSource(for: sessionID)
        let tooLarge = await files.readFile(at: video)
        guard case .tooLarge = tooLarge else {
            return XCTFail("files.read gave \(tooLarge), not the too-large notice the preview replaces")
        }

        let copies = FilePreviewCopies(root: FileManager.default.temporaryDirectory
            .appendingPathComponent("FilePreviewScenario-\(UUID().uuidString)", isDirectory: true))
        defer { copies.removeAll() }
        var lastProgress: (received: Int64, total: Int64) = (0, 0)
        var progressCalls = 0
        let outcome = await copies.download(video, from: files) { received, total in
            lastProgress = (received, total)
            progressCalls += 1
        }
        guard case .copy(let copy) = outcome else {
            return XCTFail("the download ended as \(outcome), not a copy")
        }
        let size = try XCTUnwrap(FileManager.default.attributesOfItem(atPath: video.path)[.size] as? Int64)
        XCTAssertEqual(copy.size, size)
        XCTAssertEqual(copy.fileURL.lastPathComponent, "grabación.mov")
        XCTAssertEqual(lastProgress.received, size)
        XCTAssertEqual(lastProgress.total, size)
        XCTAssertGreaterThan(progressCalls, Int(size / FilePreviewCopies.chunkLength) - 1, "progress after every range")
        XCTAssertEqual(try sha256(of: copy.fileURL), expected, "the copy is the project's file, byte for byte")

        copies.remove(copy)
        XCTAssertFalse(FileManager.default.fileExists(atPath: copy.folder.path))
    }

    // MARK: Helpers

    /// Writes `size` bytes that differ from block to block, a megabyte at a time.
    private func writeVariedFile(_ url: URL, size: Int) throws {
        FileManager.default.createFile(atPath: url.path, contents: nil)
        let handle = try FileHandle(forWritingTo: url)
        defer { try? handle.close() }
        var generator = SystemRandomNumberGenerator()
        var written = 0
        while written < size {
            let count = min(1_048_576, size - written)
            var block = [UInt8](repeating: 0, count: count)
            for i in stride(from: 0, to: count, by: 8) {
                let word = generator.next() as UInt64
                for j in 0..<min(8, count - i) { block[i + j] = UInt8(truncatingIfNeeded: word >> (j * 8)) }
            }
            try handle.write(contentsOf: block)
            written += count
        }
    }

    /// The file's SHA-256, read a megabyte at a time.
    private func sha256(of url: URL) throws -> String {
        let handle = try FileHandle(forReadingFrom: url)
        defer { try? handle.close() }
        var hasher = SHA256()
        while let data = try handle.read(upToCount: 1_048_576), !data.isEmpty {
            hasher.update(data: data)
        }
        return hasher.finalize().map { String(format: "%02x", $0) }.joined()
    }
}
