// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import Foundation

/// One entry of `THIRD_PARTY_NOTICES` (at the root of the Apple apps' folder, bundled as a
/// resource): a dependency or resource with its license text.
struct ThirdPartyNotice: Identifiable, Equatable {
    var id: String { name }
    let name: String
    let version: String
    /// SPDX identifier (or `LicenseRef-…` for a license without one).
    let license: String
    let source: String
    let copyright: String
    let use: String
    let text: String
}

enum ThirdPartyNotices {
    static let resourceName = "THIRD_PARTY_NOTICES"

    /// Each entry starts with a line of 80 `=`; its `Field: value` lines run up to a line of 80 `-`,
    /// and the license text follows. Text before the first entry is the file's preamble. A license
    /// text may contain shorter rules of `=` or `-`, so only full-width ones count as separators.
    private static let entrySeparator = String(repeating: "=", count: 80)
    private static let textSeparator = String(repeating: "-", count: 80)

    static func parse(_ contents: String) -> [ThirdPartyNotice] {
        let lines = contents.components(separatedBy: "\n")
        var blocks: [[String]] = []
        for line in lines {
            if line == entrySeparator {
                blocks.append([])
            } else if !blocks.isEmpty {
                blocks[blocks.count - 1].append(line)
            }
        }
        return blocks.compactMap { entry($0) }
    }

    private static func entry(_ block: [String]) -> ThirdPartyNotice? {
        guard let split = block.firstIndex(of: textSeparator) else { return nil }
        var fields: [String: String] = [:]
        for line in block[..<split] {
            guard let colon = line.firstIndex(of: ":") else { continue }
            let key = String(line[..<colon])
            let value = line[line.index(after: colon)...].trimmingCharacters(in: .whitespaces)
            fields[key] = value
        }
        guard let name = fields["Name"], let license = fields["License"] else { return nil }
        let text = block[block.index(after: split)...]
            .joined(separator: "\n")
            .trimmingCharacters(in: .whitespacesAndNewlines)
        return ThirdPartyNotice(
            name: name,
            version: fields["Version"] ?? "",
            license: license,
            source: fields["Source"] ?? "",
            copyright: fields["Copyright"] ?? "",
            use: fields["Use"] ?? "",
            text: text
        )
    }

    /// The entries of the copy bundled with the app; empty if the resource is missing.
    static func bundled(in bundle: Bundle = .main) -> [ThirdPartyNotice] {
        guard let url = bundle.url(forResource: resourceName, withExtension: nil),
              let contents = try? String(contentsOf: url, encoding: .utf8) else { return [] }
        return parse(contents)
    }
}
