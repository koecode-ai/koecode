// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import XCTest
@testable import KoeCode

/// «New project» offers a logo found in the chosen folder as one click.
final class NewProjectLogoTests: XCTestCase {
    private var root: URL!

    override func setUpWithError() throws {
        root = FileManager.default.temporaryDirectory.appendingPathComponent(UUID().uuidString, isDirectory: true)
        try FileManager.default.createDirectory(at: root, withIntermediateDirectories: true)
        addTeardownBlock { [root] in try? FileManager.default.removeItem(at: root!) }
    }

    private func touch(_ path: String, bytes: Int = 1) throws {
        let url = root.appendingPathComponent(path)
        try FileManager.default.createDirectory(at: url.deletingLastPathComponent(), withIntermediateDirectories: true)
        try Data(count: bytes).write(to: url)
    }

    func testAFolderWithoutALogoOffersNone() throws {
        try touch("README.md")
        XCTAssertNil(ProjectLogoFinder.logo(in: root))
    }

    func testALogoAtTheRootComesBeforeOneInAnAssetFolder() throws {
        try touch("public/favicon.png")
        XCTAssertEqual(ProjectLogoFinder.logo(in: root)?.lastPathComponent, "favicon.png")
        try touch("logo.png")
        XCTAssertEqual(ProjectLogoFinder.logo(in: root)?.standardizedFileURL,
                       root.appendingPathComponent("logo.png").standardizedFileURL)
    }

    func testTheLargestImageOfAnAppIconSetOutsideDependencies() throws {
        try touch("App/Assets.xcassets/AppIcon.appiconset/icon-64.png", bytes: 64)
        try touch("App/Assets.xcassets/AppIcon.appiconset/icon-1024.png", bytes: 1024)
        try touch("node_modules/pkg/AppIcon.appiconset/huge.png", bytes: 4096)
        XCTAssertEqual(ProjectLogoFinder.logo(in: root)?.lastPathComponent, "icon-1024.png")
    }
}
