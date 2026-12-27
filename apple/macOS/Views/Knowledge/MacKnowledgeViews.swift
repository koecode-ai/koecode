// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.
//
// The knowledge base on the Mac: the shared
// browser fed by the engine's knowledge of one scope. A project's entries live in
// its Contexto tab, under the project context; the global ones in the Koe
// session's Conocimiento tab, since only Koe and the user write them.

import SwiftUI

/// The shared browser for one scope, over the engine's knowledge.
struct MacKnowledgeBrowser<PinnedRow: View, PinnedDetail: View>: View {
    let scope: KnowledgeScope
    @Binding var state: KnowledgeBrowserState
    let pinned: KnowledgePinnedItem<PinnedRow, PinnedDetail>?
    var footnote: String?

    @Environment(MacOSServices.self) private var services
    /// A remote engine's project reads that engine's knowledge.
    @Environment(\.engineProjectData) private var remoteData

    init(
        scope: KnowledgeScope,
        state: Binding<KnowledgeBrowserState>,
        pinned: KnowledgePinnedItem<PinnedRow, PinnedDetail>?,
        footnote: String? = nil
    ) {
        self.scope = scope
        _state = state
        self.pinned = pinned
        self.footnote = footnote
    }

    var body: some View {
        let engine = (remoteData ?? services.projectData).knowledge(for: scope)
        VStack(spacing: 0) {
            // Connecting, or the engine's state over a list already shown; an error
            // before the first list goes in its place, with «retry».
            if engine.isLoaded || engine.status == .loading {
                EngineDataStatusBanner(status: engine.status)
            }
            KnowledgeBrowserView(
                scope: scope,
                entries: engine.entries,
                actions: engine.actions,
                state: $state,
                pinned: pinned,
                footnote: footnote,
                listStatus: engine.listStatus
            )
        }
    }
}

extension MacKnowledgeBrowser where PinnedRow == EmptyView, PinnedDetail == EmptyView {
    init(scope: KnowledgeScope, state: Binding<KnowledgeBrowserState>, footnote: String? = nil) {
        self.init(scope: scope, state: state, pinned: nil, footnote: footnote)
    }
}

/// The Koe session's Conocimiento tab: the global knowledge base.
struct GlobalKnowledgeTabView: View {
    @Binding var state: KnowledgeBrowserState

    var body: some View {
        VStack(alignment: .leading, spacing: 16) {
            KnowledgeGlobalHeader()
            Divider()
            MacKnowledgeBrowser(scope: .global, state: $state)
        }
        .padding(.horizontal, 24)
        .padding(.vertical, 20)
        .frame(maxWidth: .infinity, maxHeight: .infinity, alignment: .topLeading)
    }
}
