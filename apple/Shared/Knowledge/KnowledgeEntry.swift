// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.
//
// The knowledge base: curated procedures and notes,
// global or per project. One list per scope; the kind decides whether an
// entry is served to the agent as a Claude Code skill.

import Foundation

nonisolated enum KnowledgeScope: Hashable, Sendable {
    case global
    case project(UUID)

    var projectId: UUID? {
        if case .project(let id) = self { return id }
        return nil
    }

    var wireName: String {
        switch self {
        case .global: "global"
        case .project: "project"
        }
    }
}

nonisolated enum KnowledgeKind: String, Codable, Sendable, CaseIterable {
    /// How to do something: served as a skill.
    case procedure
    /// Information: a decision and its reasons, history, a detail.
    case note
}

nonisolated enum KnowledgeAuthor: Codable, Sendable, Equatable {
    case user
    case orchestrator
    case session(name: String)
}

nonisolated struct KnowledgeEntry: Codable, Identifiable, Sendable, Equatable {
    let id: UUID
    var kind: KnowledgeKind
    /// Folder name and skill name: lowercase, digits and hyphens, unique per
    /// scope across both kinds.
    var slug: String
    var title: String
    /// One line: when to use it. What the agent sees in the index (and the
    /// skill's `description`, which decides when the model loads it).
    var summary: String
    var tags: [String]
    var createdAt: Date
    var updatedAt: Date
    var author: KnowledgeAuthor
    /// False after an agent wrote it; true once the user saved or marked it.
    var reviewed: Bool

    enum CodingKeys: String, CodingKey {
        case id, kind, slug, title, summary = "description", tags, createdAt, updatedAt, author, reviewed
    }

    static let maxSlugLength = 64

    /// "Publicar una versión" → "publicar-una-version".
    static func slug(from text: String) -> String {
        let folded = text.folding(options: [.diacriticInsensitive, .caseInsensitive, .widthInsensitive], locale: Locale(identifier: "en_US_POSIX"))
            .lowercased()
        var result = ""
        var lastWasHyphen = true
        for scalar in folded.unicodeScalars {
            if ("a"..."z").contains(scalar) || ("0"..."9").contains(scalar) {
                result.unicodeScalars.append(scalar)
                lastWasHyphen = false
            } else if !lastWasHyphen {
                result.append("-")
                lastWasHyphen = true
            }
        }
        while result.hasSuffix("-") { result.removeLast() }
        if result.count > maxSlugLength {
            result = String(result.prefix(maxSlugLength))
            while result.hasSuffix("-") { result.removeLast() }
        }
        return result
    }
}
