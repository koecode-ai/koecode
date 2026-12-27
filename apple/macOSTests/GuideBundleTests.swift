// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.
//
// The guide the app bundles, as its build phase generates it from the repository's assets/guide: exactly the
// pages of its generated index in English and Spanish, the pages the code links to, and the pages the
// what's-new notes link to.

import Foundation
import XCTest
@testable import KoeCode

final class GuideBundleTests: XCTestCase {
    private func guideFolder() throws -> URL {
        try XCTUnwrap(Bundle.main.resourceURL).appendingPathComponent(GuideIndex.folder)
    }

    private func index() throws -> GuideIndex {
        try XCTUnwrap(GuideIndex.load(from: .main), "the app has no Guide/guide-index.json")
    }

    func testTheIndexIsTheAppleTargetsInBothLanguages() throws {
        let index = try index()
        XCTAssertEqual(index.target, "apple")
        XCTAssertEqual(Set(index.languages), Set(BundledMarkdown.languages))
        XCTAssertFalse(index.sections.isEmpty)
        for section in index.sections {
            XCTAssertFalse(section.pages.isEmpty, section.id)
            XCTAssertFalse(section.title.en.isEmpty, section.id)
            XCTAssertFalse(section.title.es.isEmpty, section.id)
        }
    }

    func testTheBundleHasExactlyThePagesOfTheIndex() throws {
        let index = try index()
        var expected: Set<String> = ["guide-index.json"]
        for page in index.pages where page.body {
            for language in BundledMarkdown.languages {
                expected.insert("guide-\(page.id).\(language).md")
            }
        }
        let bundled = try FileManager.default.contentsOfDirectory(atPath: try guideFolder().path)
        XCTAssertEqual(Set(bundled), expected)
        // No page of the guide outside its folder: the app reads them only from there.
        let flat = Bundle.main.urls(forResourcesWithExtension: "md", subdirectory: nil) ?? []
        XCTAssertEqual(flat.map(\.lastPathComponent).filter { $0.hasPrefix("guide-") }, [])
    }

    func testEveryPageTheCodeLinksToIsInTheGuide() throws {
        let index = try index()
        for page in Set(GuidePage.linked + SettingsCategory.allCases.map(\.guidePage)) {
            let entry = try XCTUnwrap(index.page(page), "\(page.rawValue) is not in the guide's index")
            for language in BundledMarkdown.languages where entry.body {
                let file = try guideFolder().appendingPathComponent("guide-\(page.rawValue).\(language).md")
                XCTAssertTrue(FileManager.default.fileExists(atPath: file.path), file.lastPathComponent)
            }
        }
        for page in [GuidePage.plans, .knowledge, .mcp] {
            XCTAssertNotNil(BundledMarkdown.text("guide-\(page.rawValue)", subdirectory: GuideIndex.folder),
                            page.rawValue)
        }
    }

    /// The «?» of each Settings section opens the page about that section.
    func testEverySettingsSectionOpensItsOwnPage() {
        let pages = Dictionary(uniqueKeysWithValues: SettingsCategory.allCases.map { ($0, $0.guidePage.rawValue) })
        XCTAssertEqual(pages, [
            .general: "general", .account: "account", .conversation: "conversation",
            .notifications: "notifications", .engines: "engines", .agent: "agents", .mcp: "mcp", .help: "help",
        ])
    }

    func testEveryWhatsNewLinkOpensAPageOfTheGuide() throws {
        let index = try index()
        let urls = (Bundle.main.urls(forResourcesWithExtension: "md", subdirectory: nil) ?? [])
            + (Bundle.main.urls(forResourcesWithExtension: "md", subdirectory: "WhatsNew") ?? [])
        let notes = urls.filter { $0.lastPathComponent.hasPrefix(WhatsNewCatalog.resourcePrefix) }
        XCTAssertFalse(notes.isEmpty, "the app has no what's-new notes")
        var linked = 0
        for url in notes {
            let text = try String(contentsOf: url, encoding: .utf8)
            let release = WhatsNewParser.parse(text, version: "0")
            for page in release.features.compactMap(\.guidePage) {
                linked += 1
                XCTAssertNotNil(index.page(page), "\(url.lastPathComponent) links to «\(page.rawValue)», not in the guide")
            }
        }
        XCTAssertGreaterThan(linked, 0, "no what's-new note links to the guide")
    }

    func testAGuideLinkNamesItsPage() throws {
        XCTAssertEqual(GuidePage(guideURL: try XCTUnwrap(URL(string: "koe-guide:plans"))), .plans)
        XCTAssertNil(GuidePage(guideURL: try XCTUnwrap(URL(string: "https://example.com/plans"))))
    }
}
