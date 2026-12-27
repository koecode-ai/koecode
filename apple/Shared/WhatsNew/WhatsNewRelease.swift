// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.
//
// What's new per version. Each version is one Markdown file per language,
// `Resources/WhatsNew/whatsnew-<version>.<es|en>.md`, generated from the
// repository's assets/whatsnew. The format is shared with
// `scripts/whatsnew.py`, which validates it and turns it into the Sparkle and
// App Store notes: keep both parsers in step.

import Foundation

enum WhatsNewPlatform: String, CaseIterable, Sendable {
    case mac
    case ipad
    case iphone

    var title: String {
        switch self {
        case .mac: L10n.whatsNewPlatformMac
        case .ipad: L10n.whatsNewPlatformIpad
        case .iphone: L10n.whatsNewPlatformIphone
        }
    }

    var symbol: String {
        switch self {
        case .mac: "laptopcomputer"
        case .ipad: "ipad"
        case .iphone: "iphone"
        }
    }

    /// Platforms listed in an attribute (`platforms=mac,ipad`); none means all.
    static func list(_ value: String?) -> [WhatsNewPlatform] {
        guard let value else { return allCases }
        let found = value.split(separator: ",").compactMap {
            WhatsNewPlatform(rawValue: $0.trimmingCharacters(in: .whitespaces).lowercased())
        }
        return found.isEmpty ? allCases : allCases.filter(found.contains)
    }
}

/// One thing the user can do now that they could not before.
struct WhatsNewFeature: Identifiable, Hashable, Sendable {
    let id: String
    let title: String
    /// First paragraph: what the user can do now, shown on the card.
    let summary: String
    /// The rest, in Markdown: how to use it. May be empty.
    let details: String
    let platforms: [WhatsNewPlatform]
    /// Asset name of the illustration, only for the big features.
    let illustration: String?
    /// SF Symbol for cards without an illustration.
    let symbol: String?
    let guidePage: GuidePage?
}

/// A minor change: one line.
struct WhatsNewItem: Hashable, Sendable {
    let text: String
    let platforms: [WhatsNewPlatform]
}

struct WhatsNewRelease: Identifiable, Hashable, Sendable {
    let version: String
    let date: Date?
    /// Not reviewed yet: only debug builds show it.
    let isDraft: Bool
    let features: [WhatsNewFeature]
    let items: [WhatsNewItem]

    var id: String { version }
    var appVersion: AppVersion? { AppVersion(version) }
}

/// Dotted numeric version ("2.1", "2.1.0"); missing parts count as zero.
struct AppVersion: Comparable, Hashable, Sendable {
    let parts: [Int]
    let string: String

    init?(_ string: String) {
        let parts = string.split(separator: ".").map { Int($0) }
        guard !parts.isEmpty, !parts.contains(nil) else { return nil }
        self.parts = parts.compactMap { $0 }
        self.string = string
    }

    static var current: AppVersion? {
        (Bundle.main.infoDictionary?["CFBundleShortVersionString"] as? String).flatMap { AppVersion($0) }
    }

    static func < (lhs: AppVersion, rhs: AppVersion) -> Bool {
        for index in 0..<max(lhs.parts.count, rhs.parts.count) {
            let left = index < lhs.parts.count ? lhs.parts[index] : 0
            let right = index < rhs.parts.count ? rhs.parts[index] : 0
            if left != right { return left < right }
        }
        return false
    }

    static func == (lhs: AppVersion, rhs: AppVersion) -> Bool {
        !(lhs < rhs) && !(rhs < lhs)
    }

    func hash(into hasher: inout Hasher) {
        var trimmed = parts
        while trimmed.last == 0 { trimmed.removeLast() }
        hasher.combine(trimmed)
    }
}

/// Every version's notes bundled in the app, newest first.
enum WhatsNewCatalog {
    static let resourcePrefix = "whatsnew-"

    static let releases: [WhatsNewRelease] = load()

    private static func load() -> [WhatsNewRelease] {
        // Each version is resolved in the app's current language, like the guide.
        let names = BundledMarkdown.names(prefix: resourcePrefix, subdirectory: "WhatsNew")
        let releases = names.compactMap { name -> WhatsNewRelease? in
            guard let text = BundledMarkdown.text(name, subdirectory: "WhatsNew", orFlat: true) else { return nil }
            return WhatsNewParser.parse(text, version: String(name.dropFirst(resourcePrefix.count)))
        }
        #if DEBUG
        let shown = releases
        #else
        let shown = releases.filter { !$0.isDraft }
        #endif
        return shown.sorted { lhs, rhs in
            switch (lhs.appVersion, rhs.appVersion) {
            case let (left?, right?): return left > right
            default: return lhs.version > rhs.version
            }
        }
    }
}

/// Parses one version file:
///
///     ---
///     version: 2.2.0
///     date: 2026-10-24
///     status: reviewed
///     ---
///     ## Title {#id platforms=mac,ipad image=asset symbol=sf.name guide=page}
///     Summary paragraph.
///
///     How to use it, in Markdown.
///
///     ## More changes {#more}
///     - One line. {platforms=mac}
///
/// HTML comments are reviewer notes and are dropped.
enum WhatsNewParser {
    static let moreId = "more"

    static func parse(_ rawText: String, version: String) -> WhatsNewRelease {
        var text = rawText.replacingOccurrences(of: "\r\n", with: "\n")
        text = text.replacingOccurrences(of: "<!--[\\s\\S]*?-->", with: "", options: .regularExpression)
        var lines = text.components(separatedBy: "\n")

        var meta: [String: String] = [:]
        if lines.first?.trimmingCharacters(in: .whitespaces) == "---",
           let end = lines.dropFirst().firstIndex(where: { $0.trimmingCharacters(in: .whitespaces) == "---" }) {
            for line in lines[1..<end] {
                guard let colon = line.firstIndex(of: ":") else { continue }
                let key = line[..<colon].trimmingCharacters(in: .whitespaces).lowercased()
                meta[key] = line[line.index(after: colon)...].trimmingCharacters(in: .whitespaces)
            }
            lines.removeSubrange(0...end)
        }

        var features: [WhatsNewFeature] = []
        var items: [WhatsNewItem] = []
        var heading: (title: String, attributes: [String: String])?
        var body: [String] = []

        func flush() {
            guard let current = heading else { return }
            let id = current.attributes["#"] ?? ""
            if id == moreId {
                items += body.compactMap { item($0) }
            } else if !id.isEmpty {
                let (summary, details) = splitSummary(body)
                features.append(WhatsNewFeature(
                    id: id,
                    title: current.title,
                    summary: summary,
                    details: details,
                    platforms: WhatsNewPlatform.list(current.attributes["platforms"]),
                    illustration: current.attributes["image"],
                    symbol: current.attributes["symbol"],
                    guidePage: current.attributes["guide"].map { GuidePage(rawValue: $0) }
                ))
            }
            body = []
        }

        for line in lines {
            if line.hasPrefix("## ") {
                flush()
                heading = attributed(String(line.dropFirst(3)))
            } else if heading != nil {
                body.append(line)
            }
        }
        flush()

        let formatter = DateFormatter()
        formatter.locale = Locale(identifier: "en_US_POSIX")
        formatter.dateFormat = "yyyy-MM-dd"
        return WhatsNewRelease(
            version: meta["version"].flatMap { $0.isEmpty ? nil : $0 } ?? version,
            date: meta["date"].flatMap(formatter.date(from:)),
            isDraft: meta["status"]?.lowercased() != "reviewed",
            features: features,
            items: items
        )
    }

    /// Text and trailing `{…}` attributes: `#id` for the id (stored under "#"),
    /// `key=value` for the rest.
    static func attributed(_ line: String) -> (title: String, attributes: [String: String]) {
        let trimmed = line.trimmingCharacters(in: .whitespaces)
        guard trimmed.hasSuffix("}"), let open = trimmed.lastIndex(of: "{") else {
            return (trimmed, [:])
        }
        var attributes: [String: String] = [:]
        let inner = trimmed[trimmed.index(after: open)..<trimmed.index(before: trimmed.endIndex)]
        for token in inner.split(whereSeparator: \.isWhitespace) {
            if token.hasPrefix("#") {
                attributes["#"] = String(token.dropFirst())
            } else if let equals = token.firstIndex(of: "=") {
                attributes[String(token[..<equals]).lowercased()] = String(token[token.index(after: equals)...])
            }
        }
        return (trimmed[..<open].trimmingCharacters(in: .whitespaces), attributes)
    }

    private static func item(_ line: String) -> WhatsNewItem? {
        let trimmed = line.trimmingCharacters(in: .whitespaces)
        guard trimmed.hasPrefix("- ") || trimmed.hasPrefix("* ") else { return nil }
        let (text, attributes) = attributed(String(trimmed.dropFirst(2)))
        guard !text.isEmpty else { return nil }
        return WhatsNewItem(text: text, platforms: WhatsNewPlatform.list(attributes["platforms"]))
    }

    /// The first paragraph (joined into one line) and the Markdown after it.
    private static func splitSummary(_ lines: [String]) -> (String, String) {
        var remaining = lines.drop { $0.trimmingCharacters(in: .whitespaces).isEmpty }
        var summary: [String] = []
        while let line = remaining.first, !line.trimmingCharacters(in: .whitespaces).isEmpty {
            summary.append(line.trimmingCharacters(in: .whitespaces))
            remaining = remaining.dropFirst()
        }
        let details = remaining.joined(separator: "\n").trimmingCharacters(in: .whitespacesAndNewlines)
        return (summary.joined(separator: " "), details)
    }
}
