// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.
//
// The knowledge base list and editor: one list
// per scope, optionally led by a pinned item (the project context), and the
// selected item's editor beside it. The views get the entries and the actions
// as values, so the Mac and iOS (both through the engine's `knowledge.*`)
// feed the same views.

import SwiftUI

// MARK: - What the views exchange with their owner

/// What the user saves from the editor; nil keeps the stored value.
nonisolated struct KnowledgeEdit: Sendable {
    /// nil creates the entry.
    var id: UUID?
    /// The id of the entry it creates, the editor's (`CreationID`); nil lets the engine make it.
    var newId: UUID?
    var kind: KnowledgeKind
    var slug: String?
    var title: String
    var summary: String
    var tags: [String]
    var body: String?
}

nonisolated struct KnowledgeEntryContent: Sendable, Equatable {
    var body: String
    /// Attached files, relative to the entry's folder.
    var files: [String]
}

/// An error already worded for the user: the store's own messages are
/// English, for agents.
nonisolated struct KnowledgeUIError: LocalizedError, Sendable {
    let message: String
    var errorDescription: String? { message }
}

struct KnowledgeActions {
    var load: @MainActor (UUID) async throws -> KnowledgeEntryContent
    /// The user saved from the editor: they become the author and the entry
    /// counts as reviewed.
    var save: @MainActor (KnowledgeEdit) async throws -> KnowledgeEntry
    /// Procedure ↔ note without touching the text, so it is not a review.
    var setKind: @MainActor (UUID, KnowledgeKind) async throws -> Void
    var markReviewed: @MainActor (UUID) async throws -> Void
    var delete: @MainActor (UUID) async throws -> Void
}

/// A row and a detail shown first in the list, before the entries.
struct KnowledgePinnedItem<Row: View, Detail: View> {
    var row: Row
    var detail: Detail
}

/// Why the list has no entries to show yet: iOS waits for the Mac's index.
enum KnowledgeListStatus {
    case loading
    case failed(String, retry: () -> Void)
}

// MARK: - Browser state

nonisolated enum KnowledgeSelection: Hashable, Sendable {
    case pinned
    case entry(UUID)
    /// The entry being created (the draft has no id yet).
    case new
}

nonisolated struct KnowledgeEntryFields: Equatable, Sendable {
    var kind: KnowledgeKind
    var title = ""
    var summary = ""
    /// Comma separated, as typed.
    var tags = ""
    var slug = ""
    var body = ""

    init(kind: KnowledgeKind) {
        self.kind = kind
    }

    init(entry: KnowledgeEntry, body: String) {
        kind = entry.kind
        title = entry.title
        summary = entry.summary
        tags = entry.tags.joined(separator: ", ")
        slug = entry.slug
        self.body = body
    }

    var tagList: [String] {
        tags.split(separator: ",")
            .map { $0.trimmingCharacters(in: .whitespacesAndNewlines) }
            .filter { !$0.isEmpty }
    }

    /// The slug the entry will get: the typed one, or the one derived from
    /// the title as the store does.
    var effectiveSlug: String {
        let typed = slug.trimmingCharacters(in: .whitespacesAndNewlines)
        return KnowledgeEntry.slug(from: typed.isEmpty ? title : typed)
    }
}

/// The open editor of one entry, kept by the browser's owner so unsaved text
/// survives tab switches (like `ProjectContextDraft`).
nonisolated struct KnowledgeEntryDraft: Equatable, Sendable {
    /// nil while creating.
    let entryId: UUID?
    var fields: KnowledgeEntryFields
    private(set) var original: KnowledgeEntryFields
    /// The entry's `updatedAt` when editing began: a later one means an agent
    /// (or another device) saved it meanwhile.
    private(set) var baseUpdatedAt: Date?

    init(newOf kind: KnowledgeKind) {
        entryId = nil
        fields = KnowledgeEntryFields(kind: kind)
        original = fields
    }

    init(entry: KnowledgeEntry, body: String) {
        entryId = entry.id
        fields = KnowledgeEntryFields(entry: entry, body: body)
        original = fields
        baseUpdatedAt = entry.updatedAt
    }

    var hasChanges: Bool { fields != original }

    var canSave: Bool {
        let trimmed = { (text: String) in text.trimmingCharacters(in: .whitespacesAndNewlines) }
        guard !trimmed(fields.title).isEmpty, !trimmed(fields.summary).isEmpty else { return false }
        if entryId == nil { return !trimmed(fields.body).isEmpty }
        return hasChanges
    }

    func isStale(against entry: KnowledgeEntry?) -> Bool {
        guard entryId != nil, let entry else { return false }
        return entry.updatedAt != baseUpdatedAt
    }

    /// Starts over from the stored version.
    mutating func reload(entry: KnowledgeEntry, body: String) {
        self = KnowledgeEntryDraft(entry: entry, body: body)
    }

    var edit: KnowledgeEdit {
        let slug = fields.slug.trimmingCharacters(in: .whitespacesAndNewlines)
        return KnowledgeEdit(
            id: entryId,
            kind: fields.kind,
            slug: slug.isEmpty || slug == original.slug ? nil : slug,
            title: fields.title,
            summary: fields.summary,
            tags: fields.tagList,
            body: entryId == nil || fields.body != original.body ? fields.body : nil
        )
    }
}

nonisolated struct KnowledgeBrowserState: Equatable, Sendable {
    var selection: KnowledgeSelection?
    /// The entry being edited or created; nil while only reading.
    var draft: KnowledgeEntryDraft?
    /// In a narrow panel the list and the detail take turns: true shows the detail.
    var showsDetail = false
}

// MARK: - Browser

struct KnowledgeBrowserView<PinnedRow: View, PinnedDetail: View>: View {
    let scope: KnowledgeScope
    let entries: [KnowledgeEntry]
    let actions: KnowledgeActions
    @Binding var state: KnowledgeBrowserState
    private let pinned: KnowledgePinnedItem<PinnedRow, PinnedDetail>?
    /// Under the list, e.g. where the other scope lives.
    var footnote: String?
    /// Shown instead of the entries while there are none to show yet.
    var listStatus: KnowledgeListStatus?

    private enum Navigation: Equatable {
        case select(KnowledgeSelection)
        case new(KnowledgeKind)
    }

    /// Waits for the user to confirm dropping the open editor's changes.
    @State private var pendingNavigation: Navigation?

    /// Below this the list and the detail no longer fit side by side.
    private static var compactWidth: CGFloat { 640 }

    init(
        scope: KnowledgeScope,
        entries: [KnowledgeEntry],
        actions: KnowledgeActions,
        state: Binding<KnowledgeBrowserState>,
        pinned: KnowledgePinnedItem<PinnedRow, PinnedDetail>?,
        footnote: String? = nil,
        listStatus: KnowledgeListStatus? = nil
    ) {
        self.scope = scope
        self.entries = entries
        self.actions = actions
        _state = state
        self.pinned = pinned
        self.footnote = footnote
        self.listStatus = listStatus
    }

    var body: some View {
        GeometryReader { proxy in
            if proxy.size.width < Self.compactWidth {
                if state.showsDetail, selection != nil {
                    VStack(alignment: .leading, spacing: 12) {
                        Button {
                            state.showsDetail = false
                        } label: {
                            Label(L10n.knowledgeSectionTitle, systemImage: "chevron.left")
                        }
                        .buttonStyle(.borderless)
                        detail
                    }
                } else {
                    list
                }
            } else {
                HStack(alignment: .top, spacing: 20) {
                    list
                        .frame(width: min(320, max(240, proxy.size.width * 0.34)))
                    detail
                        .frame(maxWidth: .infinity, maxHeight: .infinity, alignment: .top)
                }
            }
        }
        .confirmationDialog(L10n.projectContextDiscardTitle, isPresented: Binding(
            get: { pendingNavigation != nil },
            set: { if !$0 { pendingNavigation = nil } }
        )) {
            Button(L10n.projectContextDiscard, role: .destructive) {
                if let pendingNavigation {
                    state.draft = nil
                    perform(pendingNavigation)
                }
                pendingNavigation = nil
            }
            Button(L10n.projectContextKeepEditing, role: .cancel) {}
        }
    }

    /// The stored selection when it still exists, else the pinned item, else
    /// the first entry.
    private var selection: KnowledgeSelection? {
        switch state.selection {
        case .entry(let id)? where entries.contains(where: { $0.id == id }):
            return state.selection
        case .new? where state.draft != nil && state.draft?.entryId == nil:
            return .new
        case .pinned? where pinned != nil:
            return .pinned
        default:
            if pinned != nil { return .pinned }
            return entries.first.map { .entry($0.id) }
        }
    }

    private var newDraft: KnowledgeEntryDraft? {
        guard let draft = state.draft, draft.entryId == nil else { return nil }
        return draft
    }

    // MARK: List

    private var list: some View {
        ScrollView {
            VStack(alignment: .leading, spacing: 12) {
                if let pinned {
                    KnowledgeListButton(isSelected: selection == .pinned, action: { navigate(.select(.pinned)) }) {
                        pinned.row
                    }
                    .knowledgeGroup()
                }
                HStack(alignment: .firstTextBaseline) {
                    Text(L10n.knowledgeSectionTitle)
                        .font(.headline)
                    Spacer()
                    newMenu
                }
                if let listStatus, newDraft == nil {
                    KnowledgeListStatusView(status: listStatus)
                } else if entries.isEmpty && newDraft == nil {
                    Text(L10n.knowledgeListNone)
                        .font(.callout)
                        .foregroundStyle(.secondary)
                } else {
                    VStack(spacing: 0) {
                        if let newDraft {
                            KnowledgeListButton(isSelected: selection == .new, action: { navigate(.select(.new)) }) {
                                KnowledgeNewEntryRow(draft: newDraft)
                            }
                        }
                        ForEach(Array(entries.enumerated()), id: \.element.id) { index, entry in
                            if index > 0 || newDraft != nil {
                                Divider().padding(.leading, 40)
                            }
                            KnowledgeListButton(isSelected: selection == .entry(entry.id), action: { navigate(.select(.entry(entry.id))) }) {
                                KnowledgeEntryRow(entry: entry, isEditing: state.draft?.entryId == entry.id)
                            }
                        }
                    }
                    .knowledgeGroup()
                }
                if let footnote {
                    Text(footnote)
                        .font(.caption)
                        .foregroundStyle(.secondary)
                        .fixedSize(horizontal: false, vertical: true)
                }
            }
        }
    }

    private var newMenu: some View {
        Menu {
            ForEach(KnowledgeKind.allCases, id: \.self) { kind in
                Button {
                    navigate(.new(kind))
                } label: {
                    Label(kind.newLabel, systemImage: kind.symbol)
                }
            }
        } label: {
            Label(L10n.knowledgeNew, systemImage: "plus")
        }
        #if os(macOS)
        .menuStyle(.borderlessButton)
        #endif
        .fixedSize()
    }

    // MARK: Detail

    @ViewBuilder
    private var detail: some View {
        switch selection {
        case .pinned?:
            if let pinned {
                pinned.detail
            }
        case .entry(let id)?:
            if let entry = entries.first(where: { $0.id == id }) {
                KnowledgeEntryDetail(scope: scope, entry: entry, draft: $state.draft, actions: actions, onFinished: finished)
                    .id(id)
            }
        case .new?:
            KnowledgeEntryDetail(scope: scope, entry: nil, draft: $state.draft, actions: actions, onFinished: finished)
        case nil:
            // Nothing saved yet is only known once the list arrived.
            if listStatus == nil {
                KnowledgeEmptyDetail(onNew: { navigate(.new($0)) })
            }
        }
    }

    // MARK: Navigation

    private func navigate(_ navigation: Navigation) {
        let target: KnowledgeSelection
        switch navigation {
        case .select(let selection): target = selection
        case .new: target = .new
        }
        // Coming back to the entry being edited keeps its editor.
        if case .select(let selection) = navigation, selection == self.selection {
            state.showsDetail = true
            return
        }
        if let draft = state.draft, draft.hasChanges {
            if case .select(let selection) = navigation, isDraftTarget(selection, draft) {
                state.selection = selection
                state.showsDetail = true
                return
            }
            pendingNavigation = navigation
            return
        }
        if let draft = state.draft, !isDraftTarget(target, draft) {
            state.draft = nil
        }
        perform(navigation)
    }

    private func isDraftTarget(_ selection: KnowledgeSelection, _ draft: KnowledgeEntryDraft) -> Bool {
        switch selection {
        case .entry(let id): draft.entryId == id
        case .new: draft.entryId == nil
        case .pinned: false
        }
    }

    private func perform(_ navigation: Navigation) {
        switch navigation {
        case .select(let selection):
            state.selection = selection
        case .new(let kind):
            state.draft = KnowledgeEntryDraft(newOf: kind)
            state.selection = .new
        }
        state.showsDetail = true
    }

    /// The detail closed its entry: saved as `selection`, deleted or discarded (nil).
    private func finished(_ selection: KnowledgeSelection?) {
        state.selection = selection
        if selection == nil {
            state.showsDetail = false
        }
    }
}

extension KnowledgeBrowserView where PinnedRow == EmptyView, PinnedDetail == EmptyView {
    init(
        scope: KnowledgeScope,
        entries: [KnowledgeEntry],
        actions: KnowledgeActions,
        state: Binding<KnowledgeBrowserState>,
        footnote: String? = nil,
        listStatus: KnowledgeListStatus? = nil
    ) {
        self.init(scope: scope, entries: entries, actions: actions, state: state, pinned: nil, footnote: footnote, listStatus: listStatus)
    }
}

/// What the global knowledge base is, over its list (Koe's Conocimiento).
struct KnowledgeGlobalHeader: View {
    /// Off where the container already names it (the iPhone's screen title).
    var showsTitle = true

    var body: some View {
        ProjectScreenHeader(symbol: SessionTab.knowledge.icon, title: L10n.knowledgeGlobalTitle,
                            subtitle: Self.explanation, guidePage: .knowledge, showsTitle: showsTitle)
    }

    /// The line under the title on the Mac's wide window. The iPhone and the iPad, where it takes
    /// three lines, keep only the «?», which opens the guide's page on the knowledge base.
    private static var explanation: String? {
        #if os(macOS)
        L10n.knowledgeGlobalExplanation
        #else
        nil
        #endif
    }
}

/// The project context as the pinned first row of the project's list.
struct ProjectContextKnowledgeRow: View {
    let context: String?
    var isEditing = false

    var body: some View {
        HStack(alignment: .top, spacing: 10) {
            Image(systemName: "doc.text")
                .foregroundStyle(Color.accentColor)
                .frame(width: 18)
            VStack(alignment: .leading, spacing: 3) {
                HStack(spacing: 6) {
                    Text(L10n.projectContext)
                        .fontWeight(.medium)
                        .lineLimit(1)
                    if isEditing {
                        Image(systemName: "pencil")
                            .font(.caption2)
                            .foregroundStyle(.secondary)
                            .accessibilityLabel(Text(L10n.knowledgeEditing))
                    }
                }
                Text(L10n.knowledgeContextRowSummary)
                    .font(.caption)
                    .foregroundStyle(.secondary)
                    .lineLimit(2)
                if context == nil {
                    Text(L10n.knowledgeContextRowEmpty)
                        .font(.caption2)
                        .foregroundStyle(.tertiary)
                }
            }
        }
    }
}

private struct KnowledgeListStatusView: View {
    let status: KnowledgeListStatus

    var body: some View {
        switch status {
        case .loading:
            HStack(spacing: 8) {
                ProgressView().controlSize(.small)
                Text(L10n.knowledgeRemoteLoading)
                    .font(.callout)
                    .foregroundStyle(.secondary)
            }
        case .failed(let message, let retry):
            VStack(alignment: .leading, spacing: 6) {
                Label(message, systemImage: "exclamationmark.triangle.fill")
                    .font(.callout)
                    .foregroundStyle(.orange)
                    .fixedSize(horizontal: false, vertical: true)
                Button(L10n.retry, action: retry)
            }
        }
    }
}

// MARK: - Rows

/// A selectable row of the list.
private struct KnowledgeListButton<Content: View>: View {
    let isSelected: Bool
    let action: () -> Void
    @ViewBuilder let content: Content

    @State private var isHovered = false

    var body: some View {
        Button(action: action) {
            content
                .padding(.horizontal, 12)
                .padding(.vertical, 9)
                .frame(maxWidth: .infinity, alignment: .leading)
                .background(isSelected ? Color.accentColor.opacity(0.15) : isHovered ? Color.primary.opacity(0.06) : Color.clear)
                .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        #if os(macOS)
        .onHover { isHovered = $0 }
        #endif
    }
}

/// An entry in the list: kind, title, description, tags, the "not reviewed"
/// dot, author and date.
struct KnowledgeEntryRow: View {
    let entry: KnowledgeEntry
    var isEditing = false

    var body: some View {
        HStack(alignment: .top, spacing: 10) {
            KnowledgeKindIcon(kind: entry.kind)
            VStack(alignment: .leading, spacing: 3) {
                HStack(spacing: 6) {
                    Text(entry.title)
                        .fontWeight(.medium)
                        .lineLimit(1)
                    if isEditing {
                        Image(systemName: "pencil")
                            .font(.caption2)
                            .foregroundStyle(.secondary)
                            .accessibilityLabel(Text(L10n.knowledgeEditing))
                    }
                    Spacer(minLength: 4)
                    if !entry.reviewed {
                        KnowledgeUnreviewedDot()
                    }
                }
                Text(entry.summary)
                    .font(.caption)
                    .foregroundStyle(.secondary)
                    .lineLimit(1)
                if !entry.tags.isEmpty {
                    KnowledgeTagsLine(tags: entry.tags)
                }
                Text(L10n.knowledgeByline(author: entry.author.shortName, when: entry.updatedAt.formatted(.relative(presentation: .named))))
                    .font(.caption2)
                    .foregroundStyle(.tertiary)
                    .lineLimit(1)
            }
        }
    }
}

private struct KnowledgeNewEntryRow: View {
    let draft: KnowledgeEntryDraft

    var body: some View {
        HStack(alignment: .top, spacing: 10) {
            KnowledgeKindIcon(kind: draft.fields.kind)
            VStack(alignment: .leading, spacing: 3) {
                let title = draft.fields.title.trimmingCharacters(in: .whitespacesAndNewlines)
                Text(title.isEmpty ? draft.fields.kind.newLabel : title)
                    .fontWeight(.medium)
                    .italic(title.isEmpty)
                    .lineLimit(1)
                Text(L10n.knowledgeNotSavedYet)
                    .font(.caption)
                    .foregroundStyle(.secondary)
                    .lineLimit(1)
            }
        }
    }
}

struct KnowledgeKindIcon: View {
    let kind: KnowledgeKind

    var body: some View {
        Image(systemName: kind.symbol)
            .foregroundStyle(kind.tint)
            .frame(width: 18)
            .help(kind.label)
            .accessibilityLabel(Text(kind.label))
    }
}

struct KnowledgeUnreviewedDot: View {
    var body: some View {
        Circle()
            .fill(Color.orange)
            .frame(width: 7, height: 7)
            .help(L10n.knowledgeNotReviewed)
            .accessibilityLabel(Text(L10n.knowledgeNotReviewed))
    }
}

private struct KnowledgeTagsLine: View {
    let tags: [String]

    var body: some View {
        HStack(spacing: 4) {
            Image(systemName: "tag")
            Text(tags.joined(separator: ", "))
                .lineLimit(1)
        }
        .font(.caption2)
        .foregroundStyle(Color.accentColor)
    }
}

// MARK: - Detail

private struct KnowledgeEmptyDetail: View {
    let onNew: (KnowledgeKind) -> Void

    var body: some View {
        VStack(spacing: 10) {
            Image(systemName: "books.vertical")
                .font(.system(size: 32))
                .foregroundStyle(.tertiary)
                .accessibilityHidden(true)
            HStack {
                ForEach(KnowledgeKind.allCases, id: \.self) { kind in
                    Button {
                        onNew(kind)
                    } label: {
                        Label(kind.newLabel, systemImage: kind.symbol)
                    }
                }
            }
            .padding(.top, 4)
        }
        .padding(24)
        .frame(maxWidth: .infinity)
        .knowledgeGroup()
    }
}

/// One entry, read (rendered Markdown, review mark, actions) or edited.
struct KnowledgeEntryDetail: View {
    let scope: KnowledgeScope
    /// nil while creating.
    let entry: KnowledgeEntry?
    @Binding var draft: KnowledgeEntryDraft?
    let actions: KnowledgeActions
    /// The entry closed: saved (its selection), deleted or discarded (nil).
    let onFinished: (KnowledgeSelection?) -> Void

    @State private var content: KnowledgeEntryContent?
    @State private var loadError: String?
    @State private var actionError: String?
    @State private var creation = CreationID()
    @State private var isWorking = false
    @State private var confirmingDelete = false
    @State private var confirmingDiscard = false

    private struct LoadKey: Hashable {
        let id: UUID?
        let updatedAt: Date?
    }

    var body: some View {
        VStack(alignment: .leading, spacing: 10) {
            if let current = draft, current.entryId == entry?.id {
                // A focused field can still read its binding after the editor closes.
                editor(Binding(get: { draft ?? current }, set: { draft = $0 }))
            } else if let entry {
                reader(entry)
            }
        }
        .frame(maxWidth: .infinity, maxHeight: .infinity, alignment: .topLeading)
        .task(id: LoadKey(id: entry?.id, updatedAt: entry?.updatedAt)) {
            await loadContent()
        }
        .confirmationDialog(
            L10n.knowledgeDeleteTitle(title: entry?.title ?? ""),
            isPresented: $confirmingDelete,
            titleVisibility: .visible
        ) {
            Button(L10n.delete, role: .destructive, action: delete)
            Button(L10n.cancel, role: .cancel) {}
        } message: {
            Text(L10n.knowledgeDeleteMessage)
        }
        .confirmationDialog(L10n.projectContextDiscardTitle, isPresented: $confirmingDiscard) {
            Button(L10n.projectContextDiscard, role: .destructive, action: discard)
            Button(L10n.projectContextKeepEditing, role: .cancel) {}
        }
    }

    // MARK: Reading

    @ViewBuilder
    private func reader(_ entry: KnowledgeEntry) -> some View {
        HStack(alignment: .firstTextBaseline, spacing: 8) {
            KnowledgeKindIcon(kind: entry.kind)
            Text(entry.title)
                .font(.headline)
                .fixedSize(horizontal: false, vertical: true)
            Spacer(minLength: 8)
            if isWorking {
                ProgressView().controlSize(.small)
            }
            Button(action: beginEditing) {
                Label(L10n.edit, systemImage: "pencil")
            }
            .disabled(content == nil || isWorking)
            Menu {
                let other: KnowledgeKind = entry.kind == .procedure ? .note : .procedure
                Button {
                    run { try await actions.setKind(entry.id, other) }
                } label: {
                    Label(other.convertLabel, systemImage: other.symbol)
                }
                Divider()
                Button(role: .destructive) {
                    confirmingDelete = true
                } label: {
                    Label(L10n.delete, systemImage: "trash")
                }
            } label: {
                Image(systemName: "ellipsis.circle")
            }
            #if os(macOS)
            .menuStyle(.borderlessButton)
            .menuIndicator(.hidden)
            #endif
            .fixedSize()
            .disabled(isWorking)
            .accessibilityLabel(Text(L10n.knowledgeMoreActions))
        }
        Text(entry.summary)
            .font(.callout)
            .foregroundStyle(.secondary)
            .fixedSize(horizontal: false, vertical: true)
        metadata(entry)
        if !entry.reviewed {
            reviewBanner(entry)
        }
        errorLine(actionError)
        if let content {
            ScrollView {
                VStack(alignment: .leading, spacing: 14) {
                    MarkdownDocumentView(text: content.body)
                    if !content.files.isEmpty {
                        attachedFiles(content.files)
                    }
                }
                .padding(16)
            }
            .knowledgeGroup()
            .frame(maxHeight: .infinity, alignment: .top)
        } else if let loadError {
            errorLine(loadError)
        } else {
            ProgressView()
                .frame(maxWidth: .infinity, alignment: .center)
                .padding(.top, 20)
        }
    }

    private func metadata(_ entry: KnowledgeEntry) -> some View {
        VStack(alignment: .leading, spacing: 4) {
            HStack(spacing: 8) {
                Text(entry.kind.label)
                    .font(.caption.weight(.semibold))
                    .foregroundStyle(entry.kind.tint)
                    .padding(.horizontal, 6)
                    .padding(.vertical, 1)
                    .background(Capsule().fill(entry.kind.tint.opacity(0.15)))
                if entry.kind == .procedure {
                    Text(Self.skillName(entry.slug, in: scope))
                        .font(.caption.monospaced())
                        .foregroundStyle(.secondary)
                        .textSelection(.enabled)
                        .help(L10n.knowledgeSkillNameHelp)
                }
                if !entry.tags.isEmpty {
                    KnowledgeTagsLine(tags: entry.tags)
                }
            }
            KnowledgeChangeLine(entry: entry)
        }
    }

    private func reviewBanner(_ entry: KnowledgeEntry) -> some View {
        HStack(alignment: .firstTextBaseline, spacing: 8) {
            KnowledgeUnreviewedDot()
            Text(entry.author.unreviewedNote)
                .font(.callout)
                .fixedSize(horizontal: false, vertical: true)
            Spacer(minLength: 8)
            Button(L10n.knowledgeMarkReviewed) {
                run { try await actions.markReviewed(entry.id) }
            }
            .disabled(isWorking)
        }
        .padding(10)
        .background(RoundedRectangle(cornerRadius: 8).fill(Color.orange.opacity(0.1)))
    }

    private func attachedFiles(_ files: [String]) -> some View {
        VStack(alignment: .leading, spacing: 4) {
            Text(L10n.knowledgeAttachedFiles)
                .font(.caption.weight(.semibold))
                .foregroundStyle(.secondary)
            ForEach(files, id: \.self) { file in
                Label(file, systemImage: "doc")
                    .font(.caption.monospaced())
                    .textSelection(.enabled)
            }
        }
    }

    // MARK: Editing

    @ViewBuilder
    private func editor(_ draft: Binding<KnowledgeEntryDraft>) -> some View {
        let current = draft.wrappedValue
        HStack(alignment: .firstTextBaseline, spacing: 8) {
            Text(current.entryId == nil ? current.fields.kind.newLabel : L10n.knowledgeEditTitle)
                .font(.headline)
            Spacer()
            if isWorking {
                ProgressView().controlSize(.small)
            }
            Button(L10n.cancel) {
                if current.hasChanges {
                    confirmingDiscard = true
                } else {
                    discard()
                }
            }
            .keyboardShortcut(.cancelAction)
            Button(L10n.save, action: commit)
                .keyboardShortcut("s", modifiers: .command)
                .buttonStyle(.borderedProminent)
                .disabled(!current.canSave || isWorking)
        }
        if current.isStale(against: entry) {
            HStack(alignment: .firstTextBaseline, spacing: 8) {
                Image(systemName: "exclamationmark.triangle.fill")
                    .foregroundStyle(.orange)
                Text(L10n.knowledgeChangedWhileEditing)
                    .font(.callout)
                    .fixedSize(horizontal: false, vertical: true)
                Spacer(minLength: 8)
                Button(L10n.knowledgeUseNew) {
                    if let entry, let content {
                        draft.wrappedValue.reload(entry: entry, body: content.body)
                    }
                }
                .disabled(content == nil)
            }
        }
        errorLine(actionError)
        VStack(alignment: .leading, spacing: 4) {
            Picker(L10n.knowledgeFieldKind, selection: draft.fields.kind) {
                ForEach(KnowledgeKind.allCases, id: \.self) { kind in
                    Text(kind.label).tag(kind)
                }
            }
            .pickerStyle(.segmented)
            .labelsHidden()
            .fixedSize()
            Text(current.fields.kind == .procedure
                 ? L10n.knowledgeProcedureHelp(skill: Self.skillName(current.fields.effectiveSlug, in: scope))
                 : L10n.knowledgeNoteHelp)
                .font(.caption)
                .foregroundStyle(.secondary)
                .fixedSize(horizontal: false, vertical: true)
        }
        field(L10n.knowledgeFieldTitle) {
            TextField(L10n.knowledgeFieldTitle, text: draft.fields.title, prompt: Text(L10n.knowledgeFieldTitlePrompt))
        }
        field(L10n.knowledgeFieldSummary) {
            TextField(L10n.knowledgeFieldSummary, text: draft.fields.summary, prompt: Text(L10n.knowledgeFieldSummaryPrompt))
        }
        HStack(alignment: .top, spacing: 12) {
            field(L10n.knowledgeFieldTags) {
                TextField(L10n.knowledgeFieldTags, text: draft.fields.tags, prompt: Text(L10n.knowledgeFieldTagsPrompt))
            }
            field(L10n.knowledgeFieldSlug) {
                TextField(L10n.knowledgeFieldSlug, text: draft.fields.slug, prompt: Text(KnowledgeEntry.slug(from: current.fields.title)))
                    .help(L10n.knowledgeFieldSlugHelp)
            }
        }
        VStack(alignment: .leading, spacing: 4) {
            Text(L10n.knowledgeFieldBody)
                .font(.caption.weight(.semibold))
                .foregroundStyle(.secondary)
            // The editor scrolls by itself and takes the remaining height.
            TextEditor(text: draft.fields.body)
                .font(.body)
                .scrollContentBackground(.hidden)
                .padding(8)
                .background(RoundedRectangle(cornerRadius: 8).fill(Color.primary.opacity(0.05)))
                .frame(minHeight: 160, maxHeight: .infinity)
        }
    }

    private func field<Content: View>(_ label: String, @ViewBuilder content: () -> Content) -> some View {
        VStack(alignment: .leading, spacing: 4) {
            Text(label)
                .font(.caption.weight(.semibold))
                .foregroundStyle(.secondary)
            content()
                .textFieldStyle(.roundedBorder)
                .labelsHidden()
        }
        .frame(maxWidth: .infinity, alignment: .leading)
    }

    @ViewBuilder
    private func errorLine(_ message: String?) -> some View {
        if let message {
            Label(message, systemImage: "exclamationmark.triangle.fill")
                .font(.callout)
                .foregroundStyle(.red)
                .fixedSize(horizontal: false, vertical: true)
        }
    }

    static func skillName(_ slug: String, in scope: KnowledgeScope) -> String {
        "/\(scope.wireName):\(slug)"
    }

    // MARK: Actions

    private func loadContent() async {
        guard let entry else {
            content = nil
            return
        }
        do {
            let loaded = try await actions.load(entry.id)
            content = loaded
            loadError = nil
            // An editor without changes of its own follows the stored version.
            if let current = draft, current.entryId == entry.id, !current.hasChanges, current.isStale(against: entry) {
                draft?.reload(entry: entry, body: loaded.body)
            }
        } catch {
            loadError = error.localizedDescription
        }
    }

    private func beginEditing() {
        guard let entry, let content else { return }
        actionError = nil
        draft = KnowledgeEntryDraft(entry: entry, body: content.body)
    }

    private func discard() {
        actionError = nil
        let wasNew = entry == nil
        draft = nil
        if wasNew {
            onFinished(nil)
        }
    }

    private func commit() {
        guard let current = draft, current.canSave, !isWorking else { return }
        var edit = current.edit
        if edit.id == nil {
            edit.newId = creation.id(for: [edit.kind.rawValue, edit.slug, edit.title, edit.summary, edit.body] + edit.tags)
        }
        isWorking = true
        actionError = nil
        Task {
            defer { isWorking = false }
            do {
                let saved = try await actions.save(edit)
                draft = nil
                onFinished(.entry(saved.id))
            } catch {
                actionError = error.localizedDescription
            }
        }
    }

    private func delete() {
        guard let entry else { return }
        let id = entry.id
        run {
            try await actions.delete(id)
            if draft?.entryId == id {
                draft = nil
            }
            onFinished(nil)
        }
    }

    private func run(_ work: @escaping @MainActor () async throws -> Void) {
        guard !isWorking else { return }
        isWorking = true
        actionError = nil
        Task {
            defer { isWorking = false }
            do {
                try await work()
            } catch {
                actionError = error.localizedDescription
            }
        }
    }
}

/// "Changed 2 hours ago by Koe".
struct KnowledgeChangeLine: View {
    let entry: KnowledgeEntry

    var body: some View {
        TimelineView(.periodic(from: .now, by: 60)) { timeline in
            Text(text(now: timeline.date))
                .font(.caption)
                .foregroundStyle(.secondary)
                .help(entry.updatedAt.formatted(date: .abbreviated, time: .shortened))
        }
    }

    private func text(now: Date) -> String {
        // The Mac's clock may be ahead of this device's: never "in 1 minute".
        let formatter = RelativeDateTimeFormatter()
        formatter.dateTimeStyle = .named
        let when = formatter.localizedString(for: min(entry.updatedAt, now), relativeTo: now)
        switch entry.author {
        case .user: return L10n.knowledgeChangedByUser(when: when)
        case .orchestrator: return L10n.knowledgeChangedByOrchestrator(when: when)
        case .session(let name): return L10n.knowledgeChangedBySession(when: when, session: name)
        }
    }
}

// MARK: - Display

extension KnowledgeKind {
    var label: String {
        switch self {
        case .procedure: L10n.knowledgeKindProcedure
        case .note: L10n.knowledgeKindNote
        }
    }

    var newLabel: String {
        switch self {
        case .procedure: L10n.knowledgeNewProcedure
        case .note: L10n.knowledgeNewNote
        }
    }

    /// "Turn into a note" / "Turn into a procedure".
    var convertLabel: String {
        switch self {
        case .procedure: L10n.knowledgeMakeProcedure
        case .note: L10n.knowledgeMakeNote
        }
    }

    var symbol: String {
        switch self {
        case .procedure: "list.number"
        case .note: "note.text"
        }
    }

    var tint: Color {
        switch self {
        case .procedure: .blue
        case .note: .purple
        }
    }
}

extension KnowledgeAuthor {
    var shortName: String {
        switch self {
        case .user: L10n.knowledgeAuthorUser
        case .orchestrator: L10n.orchestratorSessionName
        case .session(let name): name
        }
    }

    var unreviewedNote: String {
        switch self {
        case .user: L10n.knowledgeNotReviewedNote
        case .orchestrator: L10n.knowledgeNotReviewedByOrchestrator
        case .session(let name): L10n.knowledgeNotReviewedBySession(session: name)
        }
    }
}

private extension View {
    /// The rounded, faintly filled box the project tabs group rows in.
    func knowledgeGroup() -> some View {
        background(RoundedRectangle(cornerRadius: 10).fill(Color.primary.opacity(0.04)))
            .clipShape(RoundedRectangle(cornerRadius: 10))
    }
}
