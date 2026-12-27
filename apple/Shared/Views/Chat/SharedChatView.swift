// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.
//
// Chat view shared between iOS and macOS
// Shows the message list with automatic scrolling anchored to the bottom

import SwiftUI

extension EnvironmentValues {
    @Entry var chatDisclosure = ChatDisclosureAction()
}

/// Opens or closes a row's detail, with the chat holding its place. Every row reads it and the chat makes it again
/// each time it draws, so two of the same chat are equal: rows whose message did not change are left alone. What
/// it runs must read its chat's state when called, never values of the draw that made it.
struct ChatDisclosureAction: Equatable {
    private let chat: ObjectIdentifier?
    private let perform: (() -> Void) -> Void

    /// Outside a chat: just the change.
    init() {
        chat = nil
        perform = { $0() }
    }

    init(chat: AnyObject, perform: @escaping (() -> Void) -> Void) {
        self.chat = ObjectIdentifier(chat)
        self.perform = perform
    }

    func callAsFunction(_ change: () -> Void) { perform(change) }

    nonisolated static func == (lhs: Self, rhs: Self) -> Bool { lhs.chat == rhs.chat }
}

/// The chat's scroll view: it reports to `ChatFollowRule` all that happens to where the chat is, and
/// keeps the line being read in place while the chat does not follow its end.
struct ChatScrollView<Content: View>: View {
    @Binding var position: ScrollPosition
    @Binding var follow: ChatFollowRule.State
    /// Rows are being added over the ones on screen, which keep their distance to the end.
    var prepending = false
    /// The reader got near the top.
    var onNearTop: () -> Void = {}
    var onPrepended: () -> Void = {}
    @ViewBuilder var content: () -> Content

    /// The scroll view's measures. `containerSize` comes without the insets.
    private struct Geometry: Equatable {
        struct Layout: Equatable {
            let content: CGSize
            let viewport: CGSize
            let insets: EdgeInsets
        }

        let layout: Layout
        /// How much of the content is above the viewport.
        let above: CGFloat
        let place: ChatFollowRule.Place

        init(_ geometry: ScrollGeometry) {
            layout = Layout(content: geometry.contentSize, viewport: geometry.containerSize, insets: geometry.contentInsets)
            above = geometry.contentOffset.y + geometry.contentInsets.top
            place = ChatFollowRule.Place(geometry)
        }
    }

    /// Read when a row opens. A reference: moving must not redraw the thread.
    private final class Last {
        var above: CGFloat = 0
        /// The space a row that opens or closes added over the thread, until it is laid out.
        var addedSpace: CGFloat = 0
    }

    @State private var last = Last()
    /// The space over a short thread, which sits at the bottom, and what of it became content so a
    /// row opens downwards.
    @State private var freeSpace: CGFloat = 0
    @State private var leadingSpace: CGFloat = 0

    var body: some View {
        ScrollView {
            content()
                .padding(.top, follow.following ? 0 : leadingSpace)
                .onGeometryChange(for: CGFloat.self) { proxy in
                    max(0, (proxy.bounds(of: .scrollView)?.height ?? 0) - proxy.size.height)
                } action: { freeSpace = $0 }
                .environment(\.chatDisclosure, ChatDisclosureAction(chat: last) { change in
                    withTransaction(\.scrollContentOffsetAdjustmentBehavior, .disabled) {
                        let above = max(0, last.above)
                        leadingSpace = (follow.following ? 0 : leadingSpace) + freeSpace
                        last.addedSpace = freeSpace
                        apply(.disclosed)
                        position.scrollTo(y: above)
                        change()
                    }
                })
        }
        .scrollPosition($position)
        .defaultScrollAnchor(.bottom, for: .alignment)
        .defaultScrollAnchor(.bottom, for: .initialOffset)
        .defaultScrollAnchor(keepsEnd || prepending ? .bottom : .top, for: .sizeChanges)
        .onScrollGeometryChange(for: Geometry.self) { Geometry($0) } action: { old, new in
            last.above = new.above
            let sameViewport = old.layout.viewport == new.layout.viewport && old.layout.insets == new.layout.insets
            if prepending, old.layout.content.height != new.layout.content.height {
                onPrepended()
                // With the viewport changed too, it was no reader who reached the top.
                if sameViewport || !follow.following {
                    apply(.wentBack)
                    position.scrollTo(y: max(0, old.above + new.layout.content.height - old.layout.content.height))
                    return
                }
            }
            let sameLayout = old.layout == new.layout
            if sameLayout {
                apply(.moved(from: old.place, to: new.place))
            } else if sameViewport {
                let addedSpace = last.addedSpace
                last.addedSpace = 0
                // The Mac lays that space out first, alone: the row's detail is still to come, and it decides.
                if follow.disclosing, addedSpace > 0,
                   abs(new.layout.content.height - old.layout.content.height - addedSpace) < 1 { return }
                apply(.contentChanged(from: old.place, to: new.place))
            } else {
                apply(.viewportChanged(new.place))
            }
            if !prepending, sameLayout || follow.touching, new.above < 120, !new.place.isNearEnd { onNearTop() }
            if !follow.following, !follow.touching, old.layout.viewport.height > 0, old.layout.viewport.height != new.layout.viewport.height {
                // The last line on screen stays the last one.
                position.scrollTo(y: max(0, old.above + old.layout.viewport.height - new.layout.viewport.height))
            }
        }
        .onScrollPhaseChange { _, phase, context in
            let place = ChatFollowRule.Place(context.geometry)
            switch phase {
            case .interacting, .decelerating:
                if !follow.touching { apply(.touchBegan(place)) }
            case .idle, .animating:
                if follow.touching { apply(.touchEnded(place)) }
            case .tracking:
                break
            @unknown default:
                break
            }
        }
        .onAppear { apply(.shown) }
    }

    /// Whether rows that arrive leave the end where it is, before the rule moves the chat.
    private var keepsEnd: Bool {
        #if os(macOS)
        // NSScrollView scrolls to offsets it worked out when the gesture's event came. Moved under it,
        // the chat goes back to them, which looks like the reader going up by all that arrived.
        follow.following && !follow.touching
        #else
        follow.following
        #endif
    }

    private func apply(_ event: ChatFollowRule.Event) {
        follow.apply(event, to: $position)
    }
}

extension ChatFollowRule.Place {
    init(_ geometry: ScrollGeometry) {
        self.init(bottom: geometry.visibleRect.maxY, end: geometry.contentSize.height + geometry.contentInsets.bottom,
                  screen: geometry.visibleRect.height)
    }
}

extension ChatFollowRule.State {
    /// The one place that moves the chat for the rule.
    @MainActor mutating func apply(_ event: ChatFollowRule.Event, to position: Binding<ScrollPosition>) {
        let (next, action) = ChatFollowRule.decide(self, event)
        ViewDebugRelay.emit(fsm: "scroll", from: following ? "following" : "reading",
                            event: String(describing: event), to: "\(next.following ? "following" : "reading") \(action)")
        if next != self { self = next }
        switch action {
        case .none:
            break
        case .toEnd(let animated):
            if animated {
                withAnimation(.easeOut(duration: 0.2)) { position.wrappedValue.scrollTo(edge: .bottom) }
            } else {
                position.wrappedValue.scrollTo(edge: .bottom)
            }
        case .toBlock(let id):
            withAnimation(.easeOut(duration: 0.25)) { position.wrappedValue.scrollTo(id: id, anchor: .bottom) }
        }
    }
}

/// The chat's messages. Each platform adds its own text field and voice controls.
///
/// How it scrolls:
/// - `ScrollPosition(edge: .bottom)`: while the position is anchored to the bottom edge, the system
///   keeps the last message visible as the content grows. It needs a VStack that is not lazy, whose
///   heights are all real (see the VStack in `body`).
/// - `ChatFollowRule` decides when the chat goes to its end, and `ChatScrollView` applies it.
///   The shrinking of the content matters too: replacing the messages at once or removing
///   «thinking» can leave an offset past the new end, with the messages pushed up over a gap.
struct SharedChatView: View {
    let messages: [ChatMessage]

    /// Draws «thinking» at the end. A flag and not a message of `messages`: a fake message would force
    /// the real ones to be inserted in the middle of the list.
    var isThinking: Bool = false
    var usesACPToolTitles = false

    /// The turn in course is the engine's own (`turn_origin: background`): a discreet grey
    /// line stands where «thinking» would, since nobody is waiting for this answer.
    var isBackgroundTurn: Bool = false

    /// Ends the chat with what the user is saying in voice mode (`ProvisionalUserBubble`): only
    /// the session voice talks to.
    var showsLiveTranscript: Bool = false

    /// The chat's session and its folder (`ObservedSession.fullPath`), for «Abrir en Archivos»
    /// of its edits. Without them, the thread offers no such action.
    var sessionId: UUID?
    var projectFolder: String = ""

    /// The session's pending permission (`ObservedSession.threadPendingPermission`): its card goes
    /// in the thread, where its call is. Its buttons answer through the environment's
    /// `answerPermission`.
    var pendingPermission: ThreadPendingPermission?

    /// The session is starting, and its agent may be asking in its terminal: the chat says so, in
    /// the middle when it is empty and at its end otherwise.
    var isStarting = false
    /// Shows the agent's terminal; nil for an agent without one.
    var onViewTerminal: (() -> Void)?

    static let backgroundTurnMessage = ChatMessage(id: "background-turn-indicator",
                                                   text: L10n.workingInBackground, type: .status)

    // Slice only after composing steps and their footers. While reading, keep the first
    // section by identity so an incoming reply cannot evict rows above the viewport.
    private static let pageSize = 20
    @State private var prepending = false
    @State private var firstSection: String?

    private func prepend(_ sections: ArraySlice<ThreadSection>) {
        guard !sections.isEmpty, !prepending else { return }
        prepending = true
        firstSection = sections.suffix(Self.pageSize).first?.id
    }

    /// «Abrir en Archivos» of this chat's session.
    private var openInFiles: OpenInFilesAction? {
        sessionId.map { OpenInFilesAction(sessionId: $0, projectFolder: projectFolder, showFiles: showSessionFiles) }
    }

    @Environment(\.showSessionFiles) private var showSessionFiles

    /// Folded messages start unfolded (capture scenes only).
    @Environment(\.chatUnfoldsMessages) private var unfoldsMessages

    #if os(iOS)
    /// The iPhone's keyboard rule: called for a
    /// tap on the conversation that nothing there answers. `nil` (the iPad, which has no text
    /// field) leaves the conversation without the gesture.
    var onUnansweredTap: (() -> Void)? = nil

    @Environment(\.horizontalSizeClass) private var horizontalSizeClass

    /// Tells the tap that stops a scroll still in motion from a tap on a chat at rest: the
    /// first one must only stop the scroll. A reference, not view state: it changes in the
    /// middle of a gesture and nothing is drawn from it.
    private final class ScrollCatch {
        /// A touch landed on the moving chat and has not been released yet.
        var isHeld = false
        var releasedAt = Date.distantPast

        /// How long after that touch's release a tap still counts as the same one: the tap
        /// gesture and the scroll's return to rest arrive in no fixed order.
        static let sameTouchWindow: TimeInterval = 0.25

        func phaseChanged(from old: ScrollPhase, to new: ScrollPhase) {
            let wasMoving = old == .decelerating || old == .animating
            switch new {
            case .tracking, .interacting:
                if wasMoving { isHeld = true }
            case .idle:
                if isHeld { releasedAt = Date() }
                isHeld = false
            default:
                // The touch turned into a new fling: no tap comes out of it.
                isHeld = false
            }
        }

        /// Whether the tap just recognised is the one that stopped the scroll. Consumes it.
        func consumeTap() -> Bool {
            let caught = isHeld || Date().timeIntervalSince(releasedAt) < Self.sameTouchWindow
            isHeld = false
            releasedAt = .distantPast
            return caught
        }
    }

    @State private var scrollCatch = ScrollCatch()
    #endif

    @State private var scrollPosition = ScrollPosition(edge: .bottom)
    @State private var follow = ChatFollowRule.State()

    /// Maximum width of the content: the whole width on the iPhone, 700 pt on the iPad and the Mac so
    /// the lines stay readable.
    private var maxContentWidth: CGFloat? {
        #if os(macOS)
        return 700
        #else
        // Only the iPad has a regular size class to limit.
        return horizontalSizeClass == .regular ? 700 : nil
        #endif
    }

    var body: some View {
        // The work thread's one rule, once per drawing, with the session's
        // pending permission where its card goes.
        let blocks = ChatThread.blocks(of: messages, pending: pendingPermission?.permission, working: isThinking)
        let cardBlockId = ChatThread.cardBlockId(in: blocks, waiting: pendingPermission != nil)
        let showsTurnLine = blocks.contains { if case .meta(let meta) = $0 { return meta.working } else { return false } }
        let sections = ThreadSection.compose(blocks, isBackgroundTurn: isBackgroundTurn)
        let tail = max(0, sections.count - Self.pageSize)
        let start = min(tail, firstSection.flatMap { id in sections.firstIndex { $0.id == id } } ?? tail,
                        cardBlockId.flatMap { id in sections.firstIndex { $0.id == id } } ?? tail)
        let earlier = sections[..<start]
        let thread = Group {
            // Not a LazyVStack: that one estimates the rows off screen from the visible ones, so a
            // long message inflates the content's size and the anchor to the bottom lands on empty
            // space until the user scrolls over it. Measuring every row avoids the estimate, and
            // `pageSize` keeps the number of rows down.
            VStack(spacing: 12) {
                if !earlier.isEmpty {
                    earlierMessagesHeader(earlier)
                }
                ForEach(sections[start...]) { section in
                    ChatThreadBlockView(section: section, isBackgroundTurn: isBackgroundTurn,
                                        startsUnfolded: unfoldsMessages,
                                        pendingPermission: section.id == cardBlockId ? pendingPermission : nil)
                        .equatable()
                        // The target of `ChatFollowRule.Action.toBlock`.
                        .id(section.id)
                }
                // After the thread: the prompt it becomes is added there.
                if showsLiveTranscript {
                    ProvisionalUserBubble()
                }
                // The turn's own line says it works, or that it is the engine's: this one only
                // stands for a turn that has no line (it waits on a permission).
                if isBackgroundTurn && !showsTurnLine {
                    SharedChatBubbleView(message: Self.backgroundTurnMessage)
                }
                if isStarting && !messages.isEmpty {
                    SessionStartingView(onViewTerminal: onViewTerminal)
                        .padding(.vertical, 12)
                }
            }
            .environment(\.openInFiles, openInFiles)
            .environment(\.usesACPToolTitles, usesACPToolTitles)
            .padding(.horizontal, 12)
            .padding(.vertical, 8)
            #if os(macOS)
            .padding(.bottom, 8)
            #endif
            .frame(maxWidth: maxContentWidth)
            .frame(maxWidth: .infinity)
        }
        return ChatScrollView(position: $scrollPosition, follow: $follow, prepending: prepending,
                              onNearTop: { prepend(earlier) }, onPrepended: { prepending = false }) { thread }
        // Keep scrolling to the first word. A discarded sound should never pull someone
        // away from earlier messages. The bottom anchor already follows the meter.
        .background {
            if showsLiveTranscript {
                LiveTranscriptStartObserver { follow.apply(.spoke, to: $scrollPosition) }
            }
        }
        .overlay {
            if isStarting && messages.isEmpty {
                SessionStartingView(onViewTerminal: onViewTerminal)
            }
        }
        #if os(iOS)
        .scrollDismissesKeyboard(.interactively)
        // On the scroll view, not on its content: an empty or short chat must answer over its
        // whole area. A parent's gesture loses to its children's, so buttons, links and cards
        // keep their taps, and a long press or a scroll never ends as a tap. The mask (not an
        // `if`) keeps the view's identity, and with it the scroll position.
        .gesture(
            TapGesture().onEnded {
                if !scrollCatch.consumeTap() {
                    onUnansweredTap?()
                }
            },
            including: onUnansweredTap == nil ? .subviews : .all
        )
        .onScrollPhaseChange { oldPhase, newPhase in scrollCatch.phaseChanged(from: oldPhase, to: newPhase) }
        #endif
        .onChange(of: follow) { _, state in
            // While reading, the first row on screen stays the first one.
            firstSection = state.following && !state.touching ? nil : sections[start...].first?.id
        }
        // Sending always goes back to the end. By the last id, not the count: at the stored
        // messages' cap an append drops the oldest one.
        .onChange(of: messages.last?.id) { _, _ in
            if messages.last?.type == .user { follow.apply(.spoke, to: $scrollPosition) }
        }
        .onChange(of: cardBlockId) { _, id in
            if let id { follow.apply(.permissionArrived(blockId: id), to: $scrollPosition) }
        }
    }

    private func earlierMessagesHeader(_ earlier: ArraySlice<ThreadSection>) -> some View {
        Button {
            prepend(earlier)
        } label: {
            Text(L10n.showEarlierMessages(count: earlier.count))
                .font(.caption)
        }
        #if os(macOS)
        .buttonStyle(.link)
        #else
        .font(.caption2)
        .foregroundColor(.secondary)
        #endif
        .padding(.vertical, 8)
    }
}

/// «Starting session…» and the way to the agent's terminal, where whatever it asks before it
/// starts is read and answered.
private struct SessionStartingView: View {
    var onViewTerminal: (() -> Void)?

    var body: some View {
        VStack(spacing: 14) {
            Text(L10n.startingSession)
                .font(.callout)
                .foregroundStyle(.secondary)
            if let onViewTerminal {
                Button(action: onViewTerminal) {
                    HStack(spacing: 8) {
                        SessionViewIcon(view: .terminal)
                        Text(L10n.viewTerminal)
                    }
                    .font(.callout)
                }
                .buttonStyle(.bordered)
                .buttonBorderShape(.capsule)
                .tint(.primary)
                .accessibilityIdentifier("starting-view-terminal")
            }
        }
    }
}

/// Calls `onStart` when the first words arrive, as sending does, so the chat scrolls to it.
/// A view of its own: it observes the transcript's text, which changes with every partial
/// result, and the chat itself must not.
private struct LiveTranscriptStartObserver: View {
    private var transcript = LiveTranscript.shared
    let onStart: () -> Void

    init(onStart: @escaping () -> Void) {
        self.onStart = onStart
    }

    var body: some View {
        Color.clear
            .onChange(of: transcript.text.isEmpty) { _, isEmpty in
                if !isEmpty { onStart() }
            }
    }
}
