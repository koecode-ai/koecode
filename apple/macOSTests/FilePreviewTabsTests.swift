// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import Foundation
import XCTest
@testable import KoeCode

/// The Files panel's previews by tab: a copy lives as long as its tab, going back to a tab does
/// not download again, and the Mac's own engine shows the project's file without a copy.
@MainActor
final class FilePreviewTabsTests: XCTestCase {
    private var root: URL!
    private var tabs: FilePreviewTabs!

    override func setUp() async throws {
        root = FileManager.default.temporaryDirectory
            .appendingPathComponent("FilePreviewTabsTests-\(UUID().uuidString)", isDirectory: true)
        tabs = FilePreviewTabs(copies: FilePreviewCopies(root: root))
    }

    override func tearDown() async throws {
        tabs.closeAll()
        try? FileManager.default.removeItem(at: root)
    }

    private var leftovers: [String] {
        (try? FileManager.default.contentsOfDirectory(atPath: root.path)) ?? []
    }

    private static func bytes(_ count: Int) -> Data {
        Data((0..<count).map { UInt8(truncatingIfNeeded: $0 &* 13 &+ 5) })
    }

    private let pdf = URL(fileURLWithPath: "/project/docs/doc.pdf")

    private func openAndWait(_ url: URL, source: RangeSource) async -> URL? {
        tabs.open(url, notice: .binary(bytes: source.content.count), local: false, source: source)
        await tabs.download(for: url)?.value
        guard case .ready(let file, _) = tabs.entry(for: url)?.state else { return nil }
        return file
    }

    func testClosingTheTabRemovesItsCopy() async throws {
        let content = Self.bytes(1_200_000)
        let file = await openAndWait(pdf, source: RangeSource(content: content))
        let copy = try XCTUnwrap(file)
        XCTAssertEqual(try Data(contentsOf: copy), content)
        XCTAssertEqual(leftovers.count, 1)

        tabs.close(pdf)
        XCTAssertNil(tabs.entry(for: pdf))
        XCTAssertFalse(FileManager.default.fileExists(atPath: copy.path))
        XCTAssertEqual(leftovers, [])
    }

    func testGoingBackToATabDoesNotDownloadAgain() async throws {
        let source = RangeSource(content: Self.bytes(1000))
        _ = await openAndWait(pdf, source: source)
        let asked = source.offsets.count
        tabs.open(pdf, notice: .binary(bytes: 1000), local: false, source: source)
        XCTAssertNil(tabs.download(for: pdf))
        XCTAssertEqual(source.offsets.count, asked)
    }

    func testCancelKeepsTheTabWithItsNoticeAndNoCopy() async throws {
        let source = RangeSource(content: Self.bytes(2_000_000))
        source.onRead = { [unowned self] offset in
            if offset > 0 { self.tabs.cancel(self.pdf) }
        }
        tabs.open(pdf, notice: .tooLarge(bytes: 2_000_000), local: false, source: source)
        let task = tabs.download(for: pdf)
        await task?.value
        XCTAssertEqual(tabs.entry(for: pdf)?.state, .stopped(failed: false))
        XCTAssertEqual(leftovers, [])

        source.onRead = { _ in }
        tabs.retry(pdf, source: source)
        await tabs.download(for: pdf)?.value
        guard case .ready = tabs.entry(for: pdf)?.state else { return XCTFail("\(String(describing: tabs.entry(for: pdf)))") }
    }

    func testOpeningAnotherFileStopsADownloadInFlight() async throws {
        let source = RangeSource(content: Self.bytes(2_000_000))
        let other = URL(fileURLWithPath: "/project/clip.mov")
        source.onRead = { [unowned self] offset in
            if offset > 0 { self.tabs.cancelDownloads(except: other) }
        }
        tabs.open(pdf, notice: .binary(bytes: 2_000_000), local: false, source: source)
        await tabs.download(for: pdf)?.value
        XCTAssertEqual(tabs.entry(for: pdf)?.state, .stopped(failed: false))
        XCTAssertEqual(leftovers, [])
    }

    func testAFailedDownloadShowsTheNoticeWithFailure() async throws {
        let source = RangeSource(content: Self.bytes(1_100_000))
        source.failAt = FilePreviewCopies.chunkLength
        tabs.open(pdf, notice: .binary(bytes: 1_100_000), local: false, source: source)
        await tabs.download(for: pdf)?.value
        XCTAssertEqual(tabs.entry(for: pdf)?.state, .stopped(failed: true))
        XCTAssertEqual(leftovers, [])
    }

    func testANewVersionReplacesTheCopyAndRemovesTheOldOne() async throws {
        let source = RangeSource(content: Self.bytes(1000))
        let opened = await openAndWait(pdf, source: source)
        let first = try XCTUnwrap(opened)

        // The same version: nothing is downloaded again.
        tabs.fileChanged(pdf, source: source)
        await tabs.download(for: pdf)?.value
        XCTAssertEqual(tabs.entry(for: pdf)?.state, .ready(file: first, revision: 0))

        source.content = Self.bytes(3000)
        source.modifiedAt += 1000
        tabs.fileChanged(pdf, source: source)
        await tabs.download(for: pdf)?.value
        await tabs.download(for: pdf)?.value
        guard case .ready(let second, _) = tabs.entry(for: pdf)?.state else {
            return XCTFail("\(String(describing: tabs.entry(for: pdf)))")
        }
        XCTAssertNotEqual(first, second)
        XCTAssertFalse(FileManager.default.fileExists(atPath: first.path))
        XCTAssertEqual(try Data(contentsOf: second).count, 3000)
        XCTAssertEqual(leftovers.count, 1)
    }

    func testTheMacsOwnEngineShowsTheFileWhereItIs() async throws {
        let source = RangeSource(content: Self.bytes(1000))
        let project = FileManager.default.temporaryDirectory
            .appendingPathComponent("FilePreviewTabsTests-project-\(UUID().uuidString).pdf")
        try Data("%PDF-1.4".utf8).write(to: project)
        defer { try? FileManager.default.removeItem(at: project) }

        tabs.open(project, notice: .tooLarge(bytes: 50_000_000), local: true, source: source)
        XCTAssertEqual(tabs.entry(for: project)?.state, .ready(file: project, revision: 0))
        XCTAssertNil(tabs.download(for: project))
        XCTAssertEqual(source.offsets, [])
        XCTAssertEqual(leftovers, [])

        tabs.close(project)
        XCTAssertTrue(FileManager.default.fileExists(atPath: project.path))
    }
}
