// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.
//
// The knowledge base on the iPad and the iPhone: the shared browser on the host's `EngineKnowledgeSource`. The project's
// lives under its context (iPad Contexto tab, iPhone ⓘ sheet), the global
// one with Koe (iPad Conocimiento tab, iPhone sheet from Koe's menus).

import SwiftUI

/// The shared browser on one scope of the Mac's knowledge base.
struct RemoteKnowledgeBrowser<PinnedRow: View, PinnedDetail: View>: View {
    let scope: KnowledgeScope
    @Binding var state: KnowledgeBrowserState
    let pinned: KnowledgePinnedItem<PinnedRow, PinnedDetail>?
    var footnote: String?

    @Environment(EngineProjectData.self) private var projectData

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
        let source = projectData.knowledge(for: scope)
        // The pinned context stays reachable while the index is on its way.
        KnowledgeBrowserView(
            scope: scope,
            entries: source.entries,
            actions: source.actions,
            state: $state,
            pinned: pinned,
            footnote: footnote,
            listStatus: source.isLoaded ? nil : (source.listStatus ?? .loading)
        )
    }
}

extension RemoteKnowledgeBrowser where PinnedRow == EmptyView, PinnedDetail == EmptyView {
    init(scope: KnowledgeScope, state: Binding<KnowledgeBrowserState>, footnote: String? = nil) {
        self.init(scope: scope, state: state, pinned: nil, footnote: footnote)
    }
}

/// The global knowledge base: the iPad's Conocimiento tab on Koe, and the
/// body of the iPhone's sheet.
struct RemoteGlobalKnowledgeView: View {
    @Binding var state: KnowledgeBrowserState
    /// The iPhone's sheet names it in its title bar and has less width.
    var isCompact = false

    var body: some View {
        VStack(alignment: .leading, spacing: isCompact ? 12 : 16) {
            KnowledgeGlobalHeader(showsTitle: !isCompact)
            Divider()
            RemoteKnowledgeBrowser(scope: .global, state: $state)
        }
        .padding(.horizontal, isCompact ? 16 : 24)
        .padding(.vertical, isCompact ? 12 : 20)
        .frame(maxWidth: .infinity, maxHeight: .infinity, alignment: .topLeading)
    }
}

/// iPhone: the global knowledge base full screen, pushed from Koe's band in the session list or
/// from the ⋯ menu of Koe's chat. Leaving with an open editor's changes asks first.
struct GlobalKnowledgeScreen: View {
    @State private var state = KnowledgeBrowserState()

    var body: some View {
        AdaptiveScreen(L10n.knowledgeGlobalTitle, hasChanges: hasChanges) {
            RemoteGlobalKnowledgeView(state: $state, isCompact: true)
        }
    }

    private var hasChanges: Bool {
        state.draft?.hasChanges == true
    }
}
