// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.
//
// Chat bubble view for messages - shared between iOS and macOS

import SwiftUI
import KoeWire
#if canImport(AppKit)
import AppKit
#else
import UIKit
#endif

struct SharedChatBubbleView: View, Equatable {
    let message: ChatMessage

    @Environment(\.chatDisclosure) private var chatDisclosure
    @State private var rowVisible = false
    @State private var isPeerExpanded: Bool

    /// `startsUnfolded` opens a folded message (a subagent's report, a long peer message) from
    /// the start: only the capture scenes ask for it.
    init(message: ChatMessage, startsUnfolded: Bool = false) {
        self.message = message
        _isPeerExpanded = State(initialValue: startsUnfolded)
    }

    /// Lets the list skip the bubbles whose message did not change when a new
    /// one arrives (`.equatable()`). `ChatMessage ==` leaves out the timestamp,
    /// which the bubble draws.
    nonisolated static func == (lhs: SharedChatBubbleView, rhs: SharedChatBubbleView) -> Bool {
        lhs.message == rhs.message && lhs.message.timestamp == rhs.message.timestamp
    }

    /// Copies the whole message to the device's clipboard. For a fragment, the agent has the MCP tool
    /// `copy_to_clipboard`.
    private func copyMessageText() {
        #if canImport(AppKit)
        NSPasteboard.general.clearContents()
        NSPasteboard.general.setString(message.text, forType: .string)
        #else
        UIPasteboard.general.string = message.text
        #endif
    }

    /// The user's text as basic Markdown (bold, italics, code, links),
    /// parsed once per message id + text through the shared cache.
    private var markdownText: Text {
        if let attributed = MarkdownRenderCache.shared.attributedString(id: message.id, text: message.text, inBubble: true) {
            return Text(attributed)
        }
        return Text(message.text)
    }

    var body: some View {
        HStack {
            if message.type == .user {
                Spacer(minLength: 60)
            }

            VStack(alignment: message.type == .user ? .trailing : .leading, spacing: 4) {
                switch message.type {
                case .user:
                    userBubble
                case .assistant:
                    assistantBubble
                case .thinking:
                    SharedThinkingIndicatorView()
                case .tool(let name, let success):
                    toolBubble(name: name, success: success)
                case .status:
                    statusBubble
                case .info:
                    infoBubble
                case .permission:
                    permissionBubble
                // The work thread's views draw these; `SharedChatView` leaves them out.
                case .threadItem:
                    EmptyView()
                case .peer(let name, let outgoing):
                    if message.isSubagentReport, !outgoing {
                        subagentReportCard
                    } else {
                        peerBubble(name: name, outgoing: outgoing)
                    }
                }
            }

            // The agent's text takes the whole column; the other rows keep a margin at the right.
            if message.type != .user && message.type != .assistant {
                Spacer(minLength: 20)
            }
        }
    }

    // MARK: - User Bubble

    private var userBubble: some View {
        VStack(alignment: .trailing, spacing: 4) {
            if !message.imageIDs.isEmpty || !message.pendingImages.isEmpty {
                ScrollView(.horizontal, showsIndicators: false) {
                    HStack {
                        ForEach(message.imageIDs, id: \.self) { id in
                            ConversationPhoto(id: id, rowVisible: rowVisible)
                        }
                        ForEach(message.pendingImages) { attachment in
                            ConversationPhoto(id: message.id, local: attachment.image.data)
                        }
                    }
                }
                .frame(height: 110)
                .defaultScrollAnchor(.trailing, for: .alignment)
                .onScrollVisibilityChange(threshold: 0.01) { rowVisible = $0 }
            }
            if !message.text.isEmpty {
                markdownText
                .font(.callout)
                .foregroundColor(.white)
                .macTextSelection()
                .padding(.horizontal, 14)
                .padding(.vertical, 10)
                .background(message.status == .cancelled || message.status == .failed ? Color.gray : Color.blue)
                .cornerRadius(18)
                .contextMenu {
                    Button(action: copyMessageText) {
                        Label(L10n.copyMessage, systemImage: "doc.on.doc")
                    }
                }

            }
            // No time (the turn's line has it) and no mark for a message on its way: only what
            // there is to say (`ThreadDeliveryMark`).
            if let mark = ThreadDeliveryMark(message.status) {
                SharedDeliveryMarkView(mark: mark, message: message)
            }
        }
    }

    // MARK: - Agent's text

    /// The agent's text, without a bubble: the system's body across the chat's column, with its
    /// Markdown (headings, lists, tables, code…), selection and copy.
    private var assistantBubble: some View {
        MarkdownDocumentView(text: message.text, style: .message(id: message.id))
            .font(.body)
            .foregroundColor(.primary)
            .padding(.vertical, 2)
            .contentShape(Rectangle())
            .contextMenu {
                Button(action: copyMessageText) {
                    Label(L10n.copyMessage, systemImage: "doc.on.doc")
                }
            }
    }

    // MARK: - Tool Bubble

    @ViewBuilder
    private func toolBubble(name: String, success: Bool) -> some View {
        VStack(alignment: .leading, spacing: 4) {
            // A background subagent outlives its Agent call: the card follows
            // the subagent, not the tool row.
            if let subagent = message.subagent {
                subagentCard(subagent)
            }
            else if message.isComplete, let diffData = message.diffData {
                DiffView(diff: diffData)
                    .transition(.opacity.combined(with: .scale(scale: 0.95, anchor: .top)))
            }
            else if message.isComplete, let toolData = message.toolDetailData {
                ToolDetailView(data: toolData)
                    .transition(.opacity.combined(with: .scale(scale: 0.95, anchor: .top)))
            }
            else {
                HStack(spacing: 6) {
                    // Fixed frame, so the change from spinner to icon does not move the row.
                    Group {
                        if message.isComplete {
                            Image(systemName: ToolHelper.iconForTool(name))
                                .font(.caption)
                                .foregroundColor(success ? .green : .red)
                                .transition(.scale.combined(with: .opacity))
                        } else {
                            // Core Animation, not a ProgressView: see ChatActivityIndicators.swift.
                            ChatToolSpinnerView()
                                .frame(width: ChatToolSpinnerView.size.width, height: ChatToolSpinnerView.size.height)
                                .transition(.scale.combined(with: .opacity))
                        }
                    }
                    .frame(width: 12, height: 12)

                    Text(message.text)
                        .font(.caption)
                }
                .foregroundColor(.secondary)
                .padding(.horizontal, 10)
                .padding(.vertical, 5)
                .background(Color.gray.opacity(0.1))
                .cornerRadius(10)
            }
        }
        .animation(.easeOut(duration: 0.25), value: message.isComplete)

        if message.isComplete, let reason = message.denialReason {
            toolBlockedNote(reason)
        }

        HStack(spacing: 6) {
            Text(message.timestamp, style: .time)
            // The engine approved it on its own: a quiet mark instead of a permission card,
            // whatever the row shows above (tag, diff or detail).
            if message.autoApproved {
                Label(L10n.toolApprovedAutomatically, systemImage: "checkmark.shield")
                    .labelStyle(.titleAndIcon)
                    .imageScale(.small)
                    .help(L10n.toolApprovedAutomatically)
            }
        }
        .font(.caption2)
        .foregroundColor(.secondary)
    }

    /// The agent's automatic mode blocked the call: said so, with the engine's reason under it,
    /// verbatim (never parsed as markdown: it is the classifier's own text).
    private func toolBlockedNote(_ reason: String) -> some View {
        HStack(alignment: .top, spacing: 6) {
            Image(systemName: "hand.raised.fill")
                .font(.caption2)
                .foregroundColor(.orange)
            VStack(alignment: .leading, spacing: 2) {
                Text(L10n.toolBlockedByAutoMode)
                    .font(.caption.weight(.semibold))
                    .foregroundColor(.primary)
                Text(verbatim: reason)
                    .font(.caption)
                    .foregroundColor(.secondary)
                    .fixedSize(horizontal: false, vertical: true)
                    .macTextSelection()
            }
        }
        .padding(.horizontal, 10)
        .padding(.vertical, 6)
        .background(RoundedRectangle(cornerRadius: 10).fill(Color.orange.opacity(0.08)))
        .overlay(RoundedRectangle(cornerRadius: 10).stroke(Color.orange.opacity(0.3), lineWidth: 1))
        .accessibilityElement(children: .combine)
    }

    // MARK: - Subagent Card

    private func subagentCard(_ subagent: SubagentActivity) -> some View {
        var details = [subagent.isRunning ? L10n.subagentWorking : L10n.subagentFinished]
        if subagent.isRunning, let tool = subagent.currentTool {
            details.append(ToolHelper.displayName(tool))
        }
        if subagent.toolCount > 0 {
            details.append(L10n.subagentToolCount(count: subagent.toolCount))
        }

        return HStack(alignment: .top, spacing: 8) {
            Group {
                if subagent.isRunning {
                    ChatToolSpinnerView()
                        .frame(width: ChatToolSpinnerView.size.width, height: ChatToolSpinnerView.size.height)
                } else {
                    Image(systemName: ToolHelper.iconForTool("agent"))
                        .font(.caption)
                        .foregroundColor(.green)
                }
            }
            .frame(width: 14, height: 14)

            VStack(alignment: .leading, spacing: 2) {
                Text(L10n.subagentTypeLabel(subagent.type))
                    .font(.caption2.weight(.semibold))
                    .foregroundColor(.secondary)
                if !(subagent.description ?? message.text).isEmpty {
                    Text(subagent.description ?? message.text)
                        .font(.caption)
                        .foregroundColor(.primary)
                }
                Text(details.joined(separator: " · "))
                    .font(.caption2)
                    .foregroundColor(.secondary)
                    .monospacedDigit()
            }
        }
        .padding(.horizontal, 10)
        .padding(.vertical, 6)
        .background(Color.gray.opacity(0.1))
        .cornerRadius(10)
        .animation(.easeOut(duration: 0.25), value: subagent.isRunning)
    }

    // MARK: - Subagent Report

    /// A subagent's message to this session, above all its final report: folded to one line,
    /// in the subagent card's style, with its text when unfolded. The session's agent reads
    /// it; the user opens it only to see what the subagent said.
    private var subagentReportCard: some View {
        VStack(alignment: .leading, spacing: 4) {
            VStack(alignment: .leading, spacing: 8) {
                Button {
                    chatDisclosure { withAnimation(.easeOut(duration: 0.2)) { isPeerExpanded.toggle() } }
                } label: {
                    HStack(spacing: 6) {
                        Image(systemName: ToolHelper.iconForTool("agent"))
                            .font(.caption)
                            .frame(width: 14, height: 14)
                        Text(L10n.subagentReportTitle)
                            .font(.caption.weight(.semibold))
                        Image(systemName: "chevron.right")
                            .font(.caption2.weight(.semibold))
                            .rotationEffect(.degrees(isPeerExpanded ? 90 : 0))
                    }
                    .foregroundColor(.secondary)
                    .contentShape(Rectangle())
                }
                .buttonStyle(.plain)
                .accessibilityLabel(Text(L10n.subagentReportTitle))
                .accessibilityValue(Text(isPeerExpanded ? L10n.peerMessageShowLess : L10n.peerMessageShowMore))

                if isPeerExpanded {
                    markdownText
                        .font(.callout)
                        .foregroundColor(.primary)
                        .fixedSize(horizontal: false, vertical: true)
                        .macTextSelection()
                        .transition(.opacity)
                }
            }
            .padding(.horizontal, 10)
            .padding(.vertical, 6)
            .background(Color.gray.opacity(0.1))
            .cornerRadius(10)
            .contextMenu {
                Button(action: copyMessageText) {
                    Label(L10n.copyMessage, systemImage: "doc.on.doc")
                }
            }

            Text(message.timestamp, style: .time)
                .font(.caption2)
                .foregroundColor(.secondary)
        }
    }

    // MARK: - Status Bubble

    private var statusBubble: some View {
        VStack(alignment: .leading, spacing: 4) {
            HStack(spacing: 4) {
                Image(systemName: "info.circle")
                    .font(.caption2)
                Text(message.text)
                    .font(.caption)
            }
            .foregroundColor(.secondary)
            .padding(.horizontal, 12)
            .padding(.vertical, 6)
            .background(Color.gray.opacity(0.15))
            .cornerRadius(12)

            Text(message.timestamp, style: .time)
                .font(.caption2)
                .foregroundColor(.secondary)
        }
    }

    // MARK: - Info Bubble

    private var infoBubble: some View {
        VStack(alignment: .leading, spacing: 4) {
            HStack(spacing: 4) {
                Image(systemName: "info.circle")
                    .font(.caption2)
                Text(message.text)
                    .font(.caption)
            }
            .foregroundColor(.secondary)
            .padding(.horizontal, 10)
            .padding(.vertical, 5)
            .background(Color.gray.opacity(0.1))
            .cornerRadius(10)

            Text(message.timestamp, style: .time)
                .font(.caption2)
                .foregroundColor(.secondary)
        }
    }

    // MARK: - Peer Message Bubble

    /// Koe's messages: the system indigo, near Koe's avatar and adapted to dark mode.
    private static let koeTint = Color.indigo

    /// Collapsed peer messages show this many lines.
    private static let peerCollapsedLineLimit = 4

    static func canFoldPeerText(_ text: String) -> Bool {
        text.prefix(281).count > 280 || text.lazy.filter { $0 == "\n" || $0 == "\r\n" }.prefix(peerCollapsedLineLimit).count == peerCollapsedLineLimit
    }

    /// A message from or to another Claude Code session: never a user or
    /// assistant bubble, so it is clear who is talking.
    private func peerBubble(name: String?, outgoing: Bool) -> some View {
        let peer = name ?? L10n.peerMessageUnknownSession
        let shape = RoundedRectangle(cornerRadius: 14)
        return VStack(alignment: .leading, spacing: 4) {
            VStack(alignment: .leading, spacing: 6) {
                if message.isFromKoe {
                    // Koe's own words to the session: its fox, never a session's arrow.
                    HStack(spacing: 6) {
                        KoePixelView(fitting: 16, paws: false)
                            .still()
                            .accessibilityHidden(true)
                        Text(outgoing ? L10n.koeMessageTo : L10n.koeMessageFrom)
                            .font(.caption.weight(.semibold))
                    }
                    .foregroundColor(Self.koeTint)
                } else {
                    HStack(spacing: 6) {
                        Image(systemName: outgoing ? "arrow.up.right.circle" : "arrow.down.left.circle")
                            .font(.caption)
                        Text(outgoing ? L10n.peerMessageTo(name: peer) : L10n.peerMessageFrom(name: peer))
                            .font(.caption.weight(.semibold))
                    }
                    .foregroundColor(.teal)
                }

                markdownText
                    .font(.callout)
                    .foregroundColor(.primary)
                    .lineLimit(isPeerExpanded ? nil : Self.peerCollapsedLineLimit)
                    .macTextSelection()

                WholeItemLoad(items: [message.clippedItem].compactMap(\.self))

                if Self.canFoldPeerText(message.text) {
                    Button(isPeerExpanded ? L10n.peerMessageShowLess : L10n.peerMessageShowMore) {
                        chatDisclosure { isPeerExpanded.toggle() }
                    }
                    .buttonStyle(.plain)
                    .font(.caption)
                    .foregroundColor(.accentColor)
                }
            }
            .padding(.horizontal, 12)
            .padding(.vertical, 8)
            .background(shape.fill((message.isFromKoe ? Self.koeTint : Color.teal).opacity(0.08)))
            .overlay(shape.stroke((message.isFromKoe ? Self.koeTint : Color.teal).opacity(0.35), lineWidth: 1))
            .contextMenu {
                Button(action: copyMessageText) {
                    Label(L10n.copyMessage, systemImage: "doc.on.doc")
                }
            }

            Text(message.timestamp, style: .time)
                .font(.caption2)
                .foregroundColor(.secondary)
        }
    }

    // MARK: - Permission Bubble

    private var permissionBubble: some View {
        VStack(alignment: .leading, spacing: 4) {
            HStack(spacing: 6) {
                Image(systemName: "exclamationmark.shield")
                    .font(.caption)
                    .foregroundColor(.orange)
                Text(message.text)
                    .font(.caption)
            }
            .padding(.horizontal, 12)
            .padding(.vertical, 6)
            .background(Color.orange.opacity(0.15))
            .cornerRadius(12)

            Text(message.timestamp, style: .time)
                .font(.caption2)
                .foregroundColor(.secondary)
        }
    }
}

// MARK: - Thinking Indicator View

/// Three pulsing dots while the agent thinks. Core Animation moves them: see
/// ChatActivityIndicators.swift.
struct SharedThinkingIndicatorView: View {
    var body: some View {
        ChatThinkingDotsView()
            .frame(width: ChatThinkingDotsView.size.width, height: ChatThinkingDotsView.size.height)
            .frame(height: 12)
            .padding(.horizontal, 10)
            .padding(.vertical, 5)
            .background(Color.gray.opacity(0.1))
            .cornerRadius(10)
    }
}

// MARK: - Delivery mark

/// «Reintentar» of a user's message that was not sent.
struct RetryMessageAction {
    let retry: @MainActor (ChatMessage) -> Void
}

/// What a user's message says under its bubble when there is something to say: «En cola», «No
/// enviado» in red with «Reintentar», or «Cancelado».
struct SharedDeliveryMarkView: View {
    let mark: ThreadDeliveryMark
    let message: ChatMessage

    @Environment(\.retryMessage) private var retryMessage

    var body: some View {
        HStack(spacing: 8) {
            switch mark {
            case .queued:
                Label(mark.text, systemImage: "clock")
                    .labelStyle(.titleAndIcon)
                    .foregroundColor(.secondary)
            case .notSent:
                Label(mark.text, systemImage: "exclamationmark.circle")
                    .labelStyle(.titleAndIcon)
                    .foregroundColor(.red)
            case .cancelled:
                Text(mark.text)
                    .foregroundColor(.secondary)
            }
            if let title = mark.retryTitle, let retryMessage {
                Button(title) { retryMessage.retry(message) }
                    .buttonStyle(.plain)
                    .foregroundColor(.accentColor)
            }
        }
        .font(.caption2)
    }
}

extension EnvironmentValues {
    /// Sends again a prompt that was not sent («Reintentar»); nil where the chat cannot.
    @Entry var retryMessage: RetryMessageAction?
}

// MARK: - Text selection, only on macOS

extension View {
    /// Free text selection only on macOS, where dragging with the mouse gets in nobody's way. On iOS
    /// `.textSelection` starts with a long press, the gesture of the copy menu, and fights the chat's
    /// scroll. There the menu copies the whole message, and the agent can copy a fragment
    /// (`copy_to_clipboard`).
    @ViewBuilder func macTextSelection() -> some View {
        #if os(macOS)
        self.textSelection(.enabled)
        #else
        self
        #endif
    }
}

/// Whether the chat's folded messages start unfolded: only the capture scenes set it, to show
/// a subagent's report open.
private struct ChatUnfoldsMessagesKey: EnvironmentKey {
    static let defaultValue = false
}

extension EnvironmentValues {
    var chatUnfoldsMessages: Bool {
        get { self[ChatUnfoldsMessagesKey.self] }
        set { self[ChatUnfoldsMessagesKey.self] = newValue }
    }
}

extension EnvironmentValues {
    @Entry var imageSession: ObservedSession?
}

private struct ConversationPhoto: View {
    let id: String
    var rowVisible = true
    var local: Data?
    @Environment(\.imageSession) private var session
    private struct Request: Equatable {
        let visible: Bool
        let generation: Int?
        let retry: Int
    }
    @State private var retry = 0
    @State private var downloaded: Data?
    @State private var problem: String?
    @State private var showing = false
    @State private var visible = false

    var body: some View {
        Group {
            if let bytes = local ?? downloaded {
                ChatPhoto(data: bytes, showing: $showing)
                    .frame(width: 144, height: 110).clipped()
            } else if let problem {
                if problem == L10n.chatImageExpired {
                    Text(problem).font(.caption).foregroundStyle(.secondary)
                } else {
                    Button { retry += 1 } label: {
                        Label(problem, systemImage: "arrow.clockwise").font(.caption)
                    }.buttonStyle(.plain)
                }
            } else {
                ProgressView()
            }
        }
        .frame(width: 144, height: 110)
        .background(.quaternary, in: RoundedRectangle(cornerRadius: 12))
        .clipShape(RoundedRectangle(cornerRadius: 12))
        .onScrollVisibilityChange(threshold: 0.01) { visible = $0 }
        .task(id: Request(visible: rowVisible && visible && session?.loadChatImage != nil,
                          generation: session?.imageConnection, retry: retry)) {
            guard rowVisible && visible else {
                if !showing { downloaded = nil }
                return
            }
            guard local == nil, downloaded == nil, let load = session?.loadChatImage else { return }
            problem = nil
            do {
                let result = try await load(id)
                guard !Task.isCancelled else { return }
                if result.expired { problem = L10n.chatImageExpired }
                else { downloaded = result.data }
            } catch { if !Task.isCancelled { problem = L10n.chatImageLoadFailed } }
        }
    }
}
