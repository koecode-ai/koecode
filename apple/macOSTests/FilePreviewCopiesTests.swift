// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import Foundation
import KoeWire
import XCTest
@testable import KoeCode

/// The Files panel's preview copies: which viewer shows each file, and the download of a
/// remote file range by range into the copies' folder, which never keeps a partial copy or one
/// mixed from two versions.
@MainActor
final class FilePreviewCopiesTests: XCTestCase {
    private var root: URL!
    private var copies: FilePreviewCopies!

    override func setUp() async throws {
        root = FileManager.default.temporaryDirectory
            .appendingPathComponent("FilePreviewCopiesTests-\(UUID().uuidString)", isDirectory: true)
        copies = FilePreviewCopies(root: root)
    }

    override func tearDown() async throws {
        try? FileManager.default.removeItem(at: root)
    }

    private var leftovers: [String] {
        (try? FileManager.default.contentsOfDirectory(atPath: root.path)) ?? []
    }

    private static func bytes(_ count: Int) -> Data {
        Data((0..<count).map { UInt8(truncatingIfNeeded: $0 &* 31 &+ 7) })
    }

    private let pdf = URL(fileURLWithPath: "/project/docs/doc.pdf")

    // MARK: Which files

    func testPDFsGoToPDFKitDocumentsMediaAndImagesToQuickLookAndUnknownBinariesToNone() {
        func viewer(_ name: String) -> FilePreviewViewer? {
            FilePreviewViewer.viewer(for: URL(fileURLWithPath: "/p/\(name)"))
        }
        for name in ["doc.pdf", "MANUAL.PDF", "escaneo.Pdf"] {
            XCTAssertEqual(viewer(name), .pdf, name)
        }
        let quickLook = ["informe.docx", "datos.xlsx", "charla.pptx", "a.doc", "b.xls", "c.ppt",
                         "notas.pages", "cuentas.numbers", "charla.key", "carta.rtf", "demo.mp4", "clip.mov",
                         "clip.m4v", "voz.mp3", "voz.m4a", "voz.wav", "voz.aac", "foto.heic", "foto.png",
                         "FOTO.JPG", "dibujo.svg", "foto.webp", "scan.tiff"]
        for name in quickLook {
            XCTAssertEqual(viewer(name), .quickLook, name)
        }
        for name in ["firmware", "blob.bin", "cache.sqlite", "app.db", "lib.so", "archive.o", "pdf"] {
            XCTAssertNil(viewer(name), name)
        }
    }

    // MARK: Download

    func testADownloadWritesTheExactBytesUnderTheFilesName() async throws {
        let content = Self.bytes(1_300_000)
        let source = RangeSource(content: content)
        var progress: [Int64] = []
        let outcome = await copies.download(pdf, from: source) { received, total in
            XCTAssertEqual(total, Int64(content.count))
            progress.append(received)
        }
        guard case .copy(let copy) = outcome else { return XCTFail("\(outcome)") }
        XCTAssertEqual(copy.fileURL.lastPathComponent, "doc.pdf")
        XCTAssertEqual(copy.sourceURL, pdf)
        XCTAssertEqual(copy.size, Int64(content.count))
        XCTAssertEqual(try Data(contentsOf: copy.fileURL), content)
        XCTAssertEqual(progress, [524_288, 1_048_576, 1_300_000])
        XCTAssertEqual(source.offsets, [0, 524_288, 1_048_576])

        copies.remove(copy)
        XCTAssertEqual(leftovers, [])
    }

    func testTwoFilesWithTheSameNameGetTheirOwnCopies() async throws {
        let first = await copies.download(URL(fileURLWithPath: "/p/a/doc.pdf"), from: RangeSource(content: Self.bytes(10)))
        let second = await copies.download(URL(fileURLWithPath: "/p/b/doc.pdf"), from: RangeSource(content: Self.bytes(20)))
        guard case .copy(let a) = first, case .copy(let b) = second else { return XCTFail("\(first) \(second)") }
        XCTAssertNotEqual(a.fileURL, b.fileURL)
        XCTAssertEqual(try Data(contentsOf: a.fileURL).count, 10)
        XCTAssertEqual(try Data(contentsOf: b.fileURL).count, 20)
    }

    func testAnEmptyFileGivesAnEmptyCopy() async throws {
        let outcome = await copies.download(pdf, from: RangeSource(content: Data()))
        guard case .copy(let copy) = outcome else { return XCTFail("\(outcome)") }
        XCTAssertEqual(try Data(contentsOf: copy.fileURL), Data())
    }

    func testCancellingHalfWayStopsAskingAndLeavesNoCopy() async throws {
        let source = RangeSource(content: Self.bytes(5_000_000))
        var task: Task<FilePreviewDownloadOutcome, Never>!
        source.onRead = { offset in
            if offset == 1_048_576 { task.cancel() }
        }
        task = Task { await copies.download(pdf, from: source) }
        let outcome = await task.value
        XCTAssertEqual(outcome, .cancelled)
        XCTAssertEqual(source.offsets, [0, 524_288, 1_048_576])
        XCTAssertEqual(leftovers, [])
    }

    func testAFailedReadLeavesNoCopy() async {
        let source = RangeSource(content: Self.bytes(2_000_000))
        source.failAt = 524_288
        let outcome = await copies.download(pdf, from: source)
        XCTAssertEqual(outcome, .failed)
        XCTAssertEqual(leftovers, [])
    }

    func testAnUnreadableFileLeavesNoCopy() async {
        let source = RangeSource(content: Self.bytes(10))
        source.unreadable = true
        let outcome = await copies.download(pdf, from: source)
        XCTAssertEqual(outcome, .unreadable)
        XCTAssertEqual(leftovers, [])
    }

    func testAVersionChangeHalfWayStartsOverAndNeverMixesVersions() async throws {
        let old = Data(repeating: 0xAA, count: 1_500_000)
        let new = Data(repeating: 0xBB, count: 1_200_000)
        let source = RangeSource(content: old)
        source.onRead = { offset in
            if offset == 524_288, source.content == old {
                source.content = new
                source.modifiedAt += 1
            }
        }
        let outcome = await copies.download(pdf, from: source)
        guard case .copy(let copy) = outcome else { return XCTFail("\(outcome)") }
        XCTAssertEqual(try Data(contentsOf: copy.fileURL), new)
        XCTAssertEqual(copy.size, Int64(new.count))
        XCTAssertEqual(leftovers.count, 1)
    }

    func testAFileThatNeverSettlesIsGivenUpWithNoCopy() async {
        let source = RangeSource(content: Self.bytes(1_500_000))
        source.onRead = { offset in
            if offset > 0 { source.modifiedAt += 1 }
        }
        let outcome = await copies.download(pdf, from: source)
        XCTAssertEqual(outcome, .failed)
        XCTAssertEqual(leftovers, [])
    }

    func testRemoveAllClearsLeftovers() async {
        _ = await copies.download(pdf, from: RangeSource(content: Self.bytes(10)))
        XCTAssertEqual(leftovers.count, 1)
        copies.removeAll()
        XCTAssertFalse(FileManager.default.fileExists(atPath: root.path))
    }

    func testListPreservesEnginePathBytes() async throws {
        let fake = FakeEngine()
        fake.rpcResponder = { rpc in
            RPCResult(id: rpc.id, RPCMethods.FilesList.self, result: FilesListResult(entries: [
                .init(name: "é", isDir: true), .init(name: "e\u{301}", isDir: true)
            ]))
        }
        let client = EngineClient(configuration: fake.configuration())
        _ = await client.connect()
        addTeardownBlock { await client.disconnect() }
        let registry = EngineFileExplorerRegistry()
        registry.engine = { client }
        let source = registry.dataSource(for: UUID())
        let path = "/COMIT\u{C9}S"
        var session = SessionSnapshot(id: UUID())
        session.fullPath = path
        let nodes = await source.children(of: session.workingDirectory, depth: 0)
        XCTAssertEqual(Set(nodes.map(\.url)).count, 2)
        for node in nodes { await node.loadChildrenIfNeeded(using: source) }
        let paths = fake.transports.flatMap(\.sentFrames).compactMap { frame -> String? in
            guard case .rpc(let rpc) = frame.message else { return nil }
            return try? rpc.params(RPCMethods.FilesList.self).path
        }
        XCTAssertEqual(paths.map { Array($0.utf8) }, [path, path + "/é", path + "/e\u{301}"].map { Array($0.utf8) })
    }

    // MARK: The engine's source

    func testTheEngineSourceReadsTheFileByRanges() async throws {
        let content = Self.bytes(700_000)
        let fake = FakeEngine()
        fake.rpcResponder = { rpc in
            guard let params = try? rpc.params(RPCMethods.FilesReadRange.self) else { return nil }
            let start = Int(params.offset)
            let end = min(content.count, start + Int(min(params.length, FilePreviewCopies.chunkLength)))
            return RPCResult(id: rpc.id, RPCMethods.FilesReadRange.self, result: FilesReadRangeResult(
                kind: .file, data: content.subdata(in: start..<end), size: Int64(content.count),
                modifiedAt: 1_700_000_000_000, eof: end == content.count))
        }
        let client = EngineClient(configuration: fake.configuration())
        _ = await client.connect()
        addTeardownBlock { await client.disconnect() }
        let registry = EngineFileExplorerRegistry()
        registry.engine = { client }

        let outcome = await copies.download(pdf, from: registry.dataSource(for: UUID()))
        let asked = fake.transports.flatMap(\.sentFrames).filter {
            guard case .rpc(let rpc) = $0.message else { return false }
            return rpc.method == RPCMethods.FilesReadRange.name
        }
        guard case .copy(let copy) = outcome else { return XCTFail("\(outcome)") }
        XCTAssertEqual(try Data(contentsOf: copy.fileURL), content)
        XCTAssertEqual(asked.count, 2)
    }
}

/// A file served by ranges the way the engine does: at most `chunkLength` per read, with the
/// file's size and date at each read.
@MainActor
final class RangeSource: FileExplorerDataSource {
    var content: Data
    var modifiedAt: Int64 = 1_700_000_000_000
    var unreadable = false
    var failAt: Int64?
    /// Called with each read's offset before it is answered.
    var onRead: (Int64) -> Void = { _ in }
    private(set) var offsets: [Int64] = []

    init(content: Data) {
        self.content = content
    }

    func readRange(at url: URL, offset: Int64, length: Int64) async -> FileRangeOutcome {
        offsets.append(offset)
        onRead(offset)
        if unreadable { return .unreadable }
        if offset == failAt { return .failed }
        let start = min(Int(offset), content.count)
        let end = min(content.count, start + Int(min(length, FilePreviewCopies.chunkLength)))
        return .chunk(FileChunk(data: content.subdata(in: start..<end), size: Int64(content.count),
                                modifiedAt: modifiedAt, eof: end == content.count))
    }

    func children(of directory: URL, depth: Int) async -> [FileExplorerNode] { [] }
    func readFile(at url: URL) async -> FileReadOutcome { .binary(bytes: content.count) }
    func writeFile(at url: URL, content: String, replacing version: String?) async -> FileWriteOutcome { .saved() }
    func gitStatus(workingDirectory: URL, invalidate: Bool) async -> [URL: KoeCode.GitFileStatus]? { [:] }
    func watchChanges(workingDirectory: URL, onChange: @escaping @MainActor ([URL]) -> Void) -> FileExplorerWatchToken? { nil }
}
