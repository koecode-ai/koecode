// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.
//
// Pages of the in-app guide. The guide is written once, in the repository's
// assets/guide/, and the build phase «Generate the Guide» (scripts/build-guide.sh) writes the Apple target's
// pages into the bundle's `Guide/` folder: `guide-index.json` (sections, their order, the pages' titles and
// symbols) and one `guide-<page>.<en|es>.md` per page and language. Nothing of it is listed in Swift.

import SwiftUI
#if canImport(AppKit)
import AppKit
#else
import UIKit
#endif

/// A page of the guide, by its id in the source. The code names only the pages it links to (the «?» of the
/// project's screens, the menus); the rest come from the index. `macOSTests` checks that every linked id is in
/// the generated index.
struct GuidePage: RawRepresentable, Hashable, Identifiable, Sendable {
    let rawValue: String

    init(rawValue: String) {
        self.rawValue = rawValue
    }

    var id: String { rawValue }

    static let quickstart = GuidePage(rawValue: "quickstart")
    static let overview = GuidePage(rawValue: "overview")
    /// «Talking to the agent»: the home's voice card.
    static let voice = GuidePage(rawValue: "voice")
    static let projects = GuidePage(rawValue: "projects")
    static let knowledge = GuidePage(rawValue: "knowledge")
    static let mcp = GuidePage(rawValue: "mcp")
    static let plans = GuidePage(rawValue: "plans")
    /// «Koe on its own»: the home's «What Koe can do».
    static let koe = GuidePage(rawValue: "koe")
    /// Version history, built from the bundled what's-new files instead of a page body.
    static let whatsNew = GuidePage(rawValue: "whats-new")

    /// Every page the code links to.
    static let linked: [GuidePage] = [.quickstart, .overview, .voice, .projects, .knowledge, .mcp, .plans, .koe, .whatsNew]

    private var entry: GuideIndex.Page? { GuideIndex.bundled.page(self) }

    /// Whether the bundled guide has the page.
    var exists: Bool { entry != nil }

    var title: String { entry?.title.localized ?? "" }

    var symbol: String { entry?.symbol ?? "book" }

    /// Vector illustration in the shared asset catalog (light + dark SVG).
    var illustration: String { "guide-\(rawValue)" }

    /// The catalog has a header illustration for most pages; the version history's cards carry their own.
    var showsIllustration: Bool {
        guard self != .whatsNew else { return false }
        #if canImport(AppKit)
        return NSImage(named: illustration) != nil
        #else
        return UIImage(named: illustration) != nil
        #endif
    }

    /// Markdown body in the app's current language; nil for a page without one (the version history).
    var markdown: String? {
        guard entry?.body ?? false else { return nil }
        return BundledMarkdown.text("guide-\(rawValue)", subdirectory: GuideIndex.folder)
    }

    /// Pages link to each other with `[Title](koe-guide:<id>)`.
    static let linkScheme = "koe-guide"

    init?(guideURL url: URL) {
        guard url.scheme == Self.linkScheme else { return nil }
        let id = url.absoluteString.dropFirst(Self.linkScheme.count + 1)
            .trimmingCharacters(in: CharacterSet(charactersIn: "/"))
        self.init(rawValue: id)
    }
}

/// A section of the guide's index, with its pages in order.
struct GuideSection: Identifiable {
    let id: String
    let title: String
    let pages: [GuidePage]
}

/// `Guide/guide-index.json`, as the generator writes it for the Apple target (assets/guide/README.md).
struct GuideIndex: Decodable {
    static let folder = "Guide"
    static let fileName = "guide-index"

    struct Text: Decodable {
        let en: String
        let es: String

        /// The text in the app's current language (`BundledMarkdown.language`).
        var localized: String { BundledMarkdown.language == "es" ? es : en }
    }

    struct Page: Decodable {
        let id: String
        let title: Text
        let symbol: String
        /// false for a page whose content is not Markdown (the version history).
        let body: Bool

        private enum CodingKeys: String, CodingKey { case id, title, symbol, body }

        init(from decoder: Decoder) throws {
            let container = try decoder.container(keyedBy: CodingKeys.self)
            id = try container.decode(String.self, forKey: .id)
            title = try container.decode(Text.self, forKey: .title)
            symbol = try container.decode(String.self, forKey: .symbol)
            body = try container.decodeIfPresent(Bool.self, forKey: .body) ?? true
        }
    }

    struct Section: Decodable {
        let id: String
        let title: Text
        let pages: [Page]
    }

    let target: String
    let languages: [String]
    let sections: [Section]

    /// The index bundled in the app; empty when the bundle has none, which only a broken build produces.
    static let bundled: GuideIndex = load(from: .main) ?? GuideIndex(target: "", languages: [], sections: [])

    static func load(from bundle: Bundle) -> GuideIndex? {
        guard let url = bundle.url(forResource: fileName, withExtension: "json", subdirectory: folder),
              let data = try? Data(contentsOf: url) else { return nil }
        return try? JSONDecoder().decode(GuideIndex.self, from: data)
    }

    init(target: String, languages: [String], sections: [Section]) {
        self.target = target
        self.languages = languages
        self.sections = sections
    }

    /// Every page, in the index's order.
    var pages: [Page] { sections.flatMap(\.pages) }

    func page(_ page: GuidePage) -> Page? {
        pages.first { $0.id == page.rawValue }
    }

    /// The sections with their localized titles, for the guide's side index.
    var guideSections: [GuideSection] {
        sections.map { section in
            GuideSection(id: section.id, title: section.title.localized,
                         pages: section.pages.map { GuidePage(rawValue: $0.id) })
        }
    }
}

/// Markdown bundled once per language as `<name>.<es|en>.md`, outside the `.lproj` folders: Xcode's
/// synchronized folders do not copy `.md` files inside them.
enum BundledMarkdown {
    static let languages = ["es", "en"]

    /// The app's current localization, English when it is neither.
    static var language: String {
        let preferred = Bundle.main.preferredLocalizations.first ?? "en"
        return languages.first { preferred.hasPrefix($0) } ?? "en"
    }

    /// The file of `subdirectory` in the current language, else the English one. With `orFlat`, also a file
    /// copied flat into the bundle, as a synchronized folder may do (the what's-new files). The guide's pages
    /// are read only from their folder, which its build phase writes, so a stray file never passes for one.
    static func text(_ name: String, subdirectory: String, orFlat: Bool = false, bundle: Bundle = .main) -> String? {
        let current = language
        for lang in current == "en" ? ["en"] : [current, "en"] {
            let resource = "\(name).\(lang)"
            guard let url = bundle.url(forResource: resource, withExtension: "md", subdirectory: subdirectory)
                    ?? (orFlat ? bundle.url(forResource: resource, withExtension: "md") : nil),
                  let text = try? String(contentsOf: url, encoding: .utf8) else { continue }
            return text
        }
        return nil
    }

    /// Names without language of the bundled files starting with `prefix`. The what's-new files come from a
    /// synchronized folder, which may copy resources flat or keep the subfolder.
    static func names(prefix: String, subdirectory: String) -> Set<String> {
        let urls = (Bundle.main.urls(forResourcesWithExtension: "md", subdirectory: nil) ?? [])
            + (Bundle.main.urls(forResourcesWithExtension: "md", subdirectory: subdirectory) ?? [])
        return Set(urls
            .map { $0.deletingPathExtension() }
            .filter { languages.contains($0.pathExtension) }
            .map { $0.deletingPathExtension().lastPathComponent }
            .filter { $0.hasPrefix(prefix) })
    }
}
