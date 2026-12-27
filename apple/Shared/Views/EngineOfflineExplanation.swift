// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import SwiftUI

/// The owning registry entry (including the Mac's local key), independent
/// of the engine that happens to be focused when a button is pressed.
struct EngineNoticeActions {
    let id: UUID
    let name: String
    let perform: @MainActor (UUID, EngineConnectionNotice.Action) -> Void

    @MainActor func callAsFunction(_ action: EngineConnectionNotice.Action) {
        perform(id, action)
    }
}

/// A session avatar or an engine header. Keep the same button through a
/// change of reason. Removing it on recovery also removes its popover.
struct EngineNoticeButton<Label: View>: View {
    let notice: EngineConnectionNotice
    let actions: EngineNoticeActions
    var isHeader = false
    @ViewBuilder let label: () -> Label
    @State private var showing = false
    #if os(iOS)
    @AccessibilityFocusState private var focused: Bool
    #endif
    #if DEBUG && os(iOS)
    @Environment(\.workPopover) private var workPopover
    #endif

    private var close: (() -> Void)? {
        #if os(iOS)
        {
            showing = false
            focused = true
        }
        #else
        nil
        #endif
    }

    var body: some View {
        Button { showing.toggle() } label: { label() }
            .buttonStyle(.plain)
            #if DEBUG && os(iOS)
            .task {
                if workPopover == (isHeader ? .header : .avatar) {
                    showing = true
                }
            }
            #endif
            .accessibilityLabel(notice.label(engine: actions.name))
            .accessibilityHint(L10n.engineNoticeHint)
            #if os(iOS)
            .accessibilityFocused($focused)
            #endif
            .popover(isPresented: $showing, attachmentAnchor: .rect(.bounds), arrowEdge: .top) {
                let explanation = EngineOfflineExplanation(notice: notice, actions: actions, escape: close) {
                    showing = false
                }
                ViewThatFits(in: .vertical) {
                    explanation.fixedSize(horizontal: false, vertical: true)
                    ScrollView { explanation }
                }
                .lineLimit(nil)
                .padding(16)
                #if os(iOS)
                .frame(idealWidth: 360, maxWidth: 360)
                .presentationCompactAdaptation(.popover)
                #else
                .frame(width: 330)
                .foregroundStyle(Color.primary)
                .font(.body)
                .presentationBackground(Color(nsColor: .windowBackgroundColor))
                #endif
            }
    }
}

// Compact popovers can put a scroll container between the panel and VoiceOver's
// focused element. Bind escape at the element, only inside the popover.
private struct NoticeEscape: ViewModifier {
    let escape: (() -> Void)?

    func body(content: Content) -> some View {
        #if os(iOS)
        if let escape {
            content.accessibilityAction(.escape, escape)
        } else {
            content
        }
        #else
        content
        #endif
    }
}

/// Shared content for the popover, list and settings. The engine's own
/// settings page omits the link back to itself.
struct EngineOfflineExplanation: View {
    private let name: String
    private let notice: EngineConnectionNotice?
    private let fallback: EngineLiveState?
    private let actions: EngineNoticeActions?
    private let showsDetails: Bool
    private let beforeAction: () -> Void
    /// VoiceOver's escape gesture, where it closes something (the iPhone's and iPad's popover).
    private let escape: (() -> Void)?

    init(notice: EngineConnectionNotice, actions: EngineNoticeActions,
         showsDetails: Bool = true, escape: (() -> Void)? = nil, beforeAction: @escaping () -> Void = {}) {
        self.name = actions.name
        self.notice = notice
        self.fallback = nil
        self.actions = actions
        self.showsDetails = showsDetails
        self.beforeAction = beforeAction
        self.escape = escape
    }

    /// Forms that supply their own controls can also report an unreadable
    /// client identity before a connection exists.
    init(name: String, state: EngineLiveState, status: HostConnectionStatus) {
        self.name = name
        self.fallback = state
        self.notice = state.isAttempting ? .attempting(returning: state == .reconnecting)
            : status.isFailure ? .failed(status) : nil
        self.actions = nil
        self.showsDetails = false
        self.beforeAction = {}
        self.escape = nil
    }

    init(name: String, connection: HostConnection?) {
        self.init(name: name, state: EngineLiveState(connection), status: connection?.status ?? .disconnected)
    }

    var body: some View {
        VStack(alignment: .leading, spacing: 8) {
            HStack(alignment: .top, spacing: 10) {
                Group {
                    if let icon = notice?.icon {
                        Image(systemName: icon).foregroundStyle(.red)
                    } else if notice != nil {
                        ProgressView().controlSize(.small)
                    } else {
                        Image(systemName: "bolt.horizontal.circle").foregroundStyle(fallback?.color ?? .gray)
                    }
                }
                .font(.system(size: 18))
                .accessibilityHidden(true)
                VStack(alignment: .leading, spacing: 2) {
                    Text(notice?.title ?? fallback?.text ?? L10n.engineOffline).font(.headline)
                    Text(name).font(.footnote).foregroundStyle(.secondary)
                }
                .accessibilityElement(children: .combine)
                .modifier(NoticeEscape(escape: escape))
            }
            if let notice {
                if let detail = notice.displayDetail {
                    Text(detail).font(.footnote).foregroundStyle(.secondary).modifier(NoticeEscape(escape: escape))
                }
                Text(notice.advice).font(.subheadline).foregroundStyle(.secondary).modifier(NoticeEscape(escape: escape))
                if let actions, showsDetails || notice.reason != nil {
                    ViewThatFits(in: .horizontal) {
                        HStack(spacing: 8) { buttons(notice, actions) }.fixedSize()
                        VStack(alignment: .leading, spacing: 8) { buttons(notice, actions) }
                    }
                    .frame(maxWidth: .infinity, alignment: .leading)
                    .padding(.top, 4)
                }
            }
        }
        .fixedSize(horizontal: false, vertical: true)
    }

    @ViewBuilder
    private func buttons(_ notice: EngineConnectionNotice, _ actions: EngineNoticeActions) -> some View {
        if showsDetails {
            Button(EngineConnectionNotice.Action.details.title) {
                beforeAction()
                actions(.details)
            }
            .buttonStyle(.borderless)
            .modifier(NoticeEscape(escape: escape))
        }
        if let primary = notice.actions.first(where: { $0 != .details }) {
            Button(primary.title) {
                beforeAction()
                actions(primary)
            }
            .buttonStyle(.borderedProminent)
            .buttonBorderShape(.capsule)
            .modifier(NoticeEscape(escape: escape))
        }
    }
}
