// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import Foundation
import KoeWire
import os

// The knowledge entries of the engine as the app's, read by
// `EngineKnowledgeSource` on the Mac and the iPhone.
// The app's types (`KnowledgeEntry`, `KnowledgeKind`, `KnowledgeScope`) shadow KoeWire's
// here; the engine's are written `KoeWire.…`.

// Main-actor on iOS (its default isolation), as the app types it builds.
enum EngineKnowledgeWire {
    static func entry(_ wire: KoeWire.KnowledgeEntry) -> KnowledgeEntry? {
        guard let id = EngineID.app(wire.id), let kind = kind(wire.kind) else {
            Logger.engine.error("Engine knowledge entry this app cannot show: \(wire.id, privacy: .public) \(wire.kind.rawValue, privacy: .public)")
            return nil
        }
        return KnowledgeEntry(id: id, kind: kind, slug: wire.slug, title: wire.title, summary: wire.description,
                              tags: wire.tags, createdAt: EngineTaskWire.date(wire.createdAt),
                              updatedAt: EngineTaskWire.date(wire.updatedAt), author: author(wire),
                              reviewed: wire.reviewed)
    }

    /// In the order the knowledge browser lists a scope: by title.
    static func sorted(_ entries: [KoeWire.KnowledgeEntry]) -> [KnowledgeEntry] {
        entries.compactMap { entry($0) }.sorted { $0.title.localizedCaseInsensitiveCompare($1.title) == .orderedAscending }
    }

    static func kind(_ kind: KoeWire.KnowledgeKind) -> KnowledgeKind? {
        switch kind {
        case .procedure: return .procedure
        case .note: return .note
        case .unknown: return nil
        }
    }

    static func kind(_ kind: KnowledgeKind) -> KoeWire.KnowledgeKind {
        switch kind {
        case .procedure: return .procedure
        case .note: return .note
        }
    }

    /// An engine error worded for the user.
    static func userMessage(_ error: Error) -> String {
        if EngineDataError.isNotFound(error) { return L10n.knowledgeErrorNotFound }
        return EngineDataError.message(error)
    }

    static func author(_ wire: KoeWire.KnowledgeEntry) -> KnowledgeAuthor {
        switch wire.author {
        case .user: return .user
        case .orchestrator: return .orchestrator
        case .session, .unknown: return .session(name: wire.authorSession ?? "agent")
        }
    }
}
