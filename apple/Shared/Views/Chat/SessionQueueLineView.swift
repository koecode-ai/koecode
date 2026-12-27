// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import KoeWire
import SwiftUI

/// «N messages waiting: from A, B…» above the chat's text field, and the waiting entries when
/// it is expanded. It follows the shown session's queue for as long as it is on screen.
struct SessionQueueLineView: View {
    let sessionId: UUID
    /// The session's own count (`Session.queued_messages`): only past the 50 entries the
    /// queue carries does it say more than the entries.
    let queuedMessages: Int
    /// The engine of the session; nil shows nothing.
    let engine: EngineClientProvider?
    /// Entries to show instead of following the engine: the demo scenes and the view captures.
    var previewEntries: [QueueEntry]?

    @State private var follower = SessionQueueFollower()
    @State private var isExpanded: Bool

    init(sessionId: UUID, queuedMessages: Int, engine: EngineClientProvider?,
         previewEntries: [QueueEntry]? = nil, startsExpanded: Bool = false) {
        self.sessionId = sessionId
        self.queuedMessages = queuedMessages
        self.engine = engine
        self.previewEntries = previewEntries
        _isExpanded = State(initialValue: startsExpanded)
    }

    private static let listMaxHeight: CGFloat = 240

    var body: some View {
        let summary = SessionQueueSummary(entries: previewEntries ?? follower.entries, queuedMessages: queuedMessages)
        Group {
            if let line = summary.line {
                content(summary: summary, line: line)
            }
        }
        .task(id: sessionId) {
            guard previewEntries == nil else { return }
            isExpanded = false
            guard let engine else { return }
            await follower.follow(sessionId: sessionId, engine: engine)
        }
        .onChange(of: summary.count) { _, count in
            if count == 0 { isExpanded = false }
        }
    }

    private func content(summary: SessionQueueSummary, line: String) -> some View {
        VStack(alignment: .leading, spacing: 0) {
            Button {
                withAnimation(.easeInOut(duration: 0.2)) { isExpanded.toggle() }
            } label: {
                HStack(spacing: 6) {
                    Image(systemName: "tray.full")
                        .foregroundStyle(.teal)
                    Text(line)
                        .lineLimit(1)
                        .truncationMode(.tail)
                    Spacer(minLength: 4)
                    Image(systemName: "chevron.down")
                        .rotationEffect(.degrees(isExpanded ? 180 : 0))
                        .foregroundStyle(.secondary)
                }
                .font(.footnote)
                .foregroundStyle(.primary)
                .padding(.horizontal, 12)
                .padding(.vertical, 7)
                .contentShape(Rectangle())
            }
            .buttonStyle(.plain)
            .accessibilityHint(isExpanded ? L10n.queueListHide : L10n.queueListShow)

            if isExpanded {
                Divider()
                ScrollView {
                    VStack(alignment: .leading, spacing: 10) {
                        ForEach(summary.entries) { entry in
                            SessionQueueEntryRow(entry: entry)
                        }
                    }
                    .padding(.horizontal, 12)
                    .padding(.vertical, 8)
                    .frame(maxWidth: .infinity, alignment: .leading)
                }
                .frame(maxHeight: Self.listMaxHeight)
                .fixedSize(horizontal: false, vertical: true)
                .transition(.opacity)
            }
        }
        .background(Color.teal.opacity(0.06))
        .overlay(alignment: .top) { Divider() }
    }
}

/// One waiting entry: who sent it and when, an order's mark, the excerpt folded like a peer
/// message, and for the first one what it waits for.
private struct SessionQueueEntryRow: View {
    let entry: SessionQueueSummary.Entry

    @State private var isUnfolded = false

    private static let foldedLines = 4

    private var isLong: Bool {
        entry.excerpt.count > 280 || entry.excerpt.filter({ $0 == "\n" }).count >= Self.foldedLines
    }

    var body: some View {
        VStack(alignment: .leading, spacing: 3) {
            HStack(spacing: 6) {
                Text(entry.sender)
                    .font(.caption.weight(.semibold))
                    .lineLimit(1)
                Text(entry.queuedAt, style: .time)
                    .font(.caption2)
                    .foregroundStyle(.secondary)
            }
            Text(entry.excerpt)
                .font(.callout)
                .lineLimit(isUnfolded ? nil : Self.foldedLines)
                .fixedSize(horizontal: false, vertical: true)
                .macTextSelection()
            if isLong {
                Button(isUnfolded ? L10n.peerMessageShowLess : L10n.peerMessageShowMore) {
                    isUnfolded.toggle()
                }
                .buttonStyle(.plain)
                .font(.caption)
                .foregroundStyle(Color.accentColor)
            }
            if let waitsFor = entry.waitsFor {
                Label(waitsFor, systemImage: "clock")
                    .font(.caption)
                    .foregroundStyle(.secondary)
            }
        }
    }
}
