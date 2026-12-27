// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.
//
// «Lo que te espera» on the Mac, the iPad and the iPhone: the counter of the session list, its
// rows, the escalation's detail and where a tap takes the user. What is in the list is the
// engine's (`EngineWaitingBoard`); this file only shows it.

import KoeWire
import SwiftUI

// MARK: - What a row shows

/// A row of «Lo que te espera» in words: what it is (a session, a plan or one of Koe's
/// escalations), its title, why it waits (with the block's reason), its engine when the app
/// follows several, and since when. An escalation is the engine's alert as it comes: its topic
/// as the title and, as its reason, «Decide: …» or «Te toca: …» with the question.
struct WaitingRowData: Equatable {
    enum Kind: Equatable {
        case session, plan, escalation

        var symbol: String {
            switch self {
            case .session: return "bubble.left.and.text.bubble.right"
            case .plan: return "list.bullet.rectangle"
            case .escalation: return "person.crop.circle.badge.questionmark"
            }
        }

        var title: String {
            switch self {
            case .session: return L10n.waitingKindSession
            case .plan: return L10n.waitingKindPlan
            case .escalation: return L10n.waitingKindEscalation
            }
        }
    }

    let kind: Kind
    let title: String
    /// Why it waits; for an escalation, the engine's body.
    let reason: String
    /// The engine's own words for the item (the alert's body), when they say more than its reason.
    let detail: String?
    /// The engine's name, only while several engines serve the list.
    let engine: String?
    let since: Date

    init(_ item: WaitingItem, namesEngines: Bool, builder: PushAlertContentBuilder = PushAlertContentBuilder()) {
        kind = Self.kind(of: item)
        let content = builder.build(item.alert)
        let fallback = item.alert.title.text
        title = (content?.title).flatMap { $0.isEmpty ? nil : $0 } ?? fallback
        let body = content?.body ?? item.alert.body.text
        if kind == .escalation {
            // The engine words an escalation whole (its topic, then «Decide: …»): the app adds nothing.
            reason = body
            detail = nil
        } else {
            reason = Self.reasonText(item)
            detail = body.isEmpty || body == reason ? nil : body
        }
        engine = namesEngines ? item.engineName : nil
        since = item.since
    }

    static func kind(of item: WaitingItem) -> Kind {
        if item.isEscalation { return .escalation }
        if item.sessionID == nil, item.alert.planID != nil { return .plan }
        switch item.reason {
        case .planNeedsYou, .planFinished: return item.alert.planID != nil ? .plan : .session
        default: return .session
        }
    }

    /// Why the item waits, as the session's row and chat say it (an escalation says it in its body).
    static func reasonText(_ item: WaitingItem) -> String {
        switch item.reason {
        case .permission: return L10n.attentionPermission
        case .question: return L10n.attentionQuestion
        case .blocked:
            guard let raw = item.blockReason?.rawValue, let reason = SessionBlockShown(rawValue: raw) else {
                return L10n.sessionBlocked
            }
            return L10n.sessionBlockedWithReason(reason: reason.text)
        case .planNeedsYou, .planFinished: return L10n.waitingReasonPlan
        default: return L10n.attentionWaiting
        }
    }
}

// MARK: - Where a tap goes

/// Where the user goes from «Lo que te espera»: a session's chat or a plan opens as its
/// notification would (each platform's `opener`), and an escalation opens its detail over the
/// list. Also «Siguiente que te necesita» (⌘⇧A), which walks this same list.
@MainActor
@Observable
final class WaitingNavigation {
    static let shared = WaitingNavigation()

    /// An escalation by its engine and id, as notifications and the list name it.
    struct EscalationKey: Equatable {
        let engineID: String
        let decisionID: String
    }

    /// The escalation whose detail is open. It shows while the item is in the list: an answer
    /// from any device takes it out, and the detail closes with it.
    var escalation: EscalationKey? {
        didSet {
            if oldValue != escalation { answer = EscalationAnswer() }
        }
    }

    /// The answer belongs to this decision, even if a notification opens another in the same sheet.
    private(set) var answer = EscalationAnswer()

    /// Opens a session's chat or a plan on its engine; the platform sets it.
    @ObservationIgnored var opener: ((AlertTarget) -> Void)?
    /// Shows «Lo que te espera» (the session list's filter); the platform sets it.
    @ObservationIgnored var showList: (() -> Void)?
    /// The escalation's detail as the engine's decisions mirror has it (context, options, Koe's
    /// recommendation); nil while it has not arrived.
    @ObservationIgnored var decision: ((EscalationKey) -> UserDecision?)?

    /// The item «Siguiente que te necesita» opened last.
    @ObservationIgnored private var lastVisited: String?

    init() {}

    /// What a tap on `item` opens: the same targets as its notification.
    static func target(of item: WaitingItem) -> AlertTarget {
        if item.isEscalation, let decision = item.alert.decisionID {
            return .decision(engineID: item.engineID, decisionID: decision)
        }
        if WaitingRowData.kind(of: item) == .plan, let plan = item.alert.planID {
            return .plan(engineID: item.engineID, planID: plan, projectID: item.alert.projectID)
        }
        if let session = item.alert.sessionID {
            return .session(engineID: item.engineID, sessionID: session)
        }
        return .engine(engineID: item.engineID)
    }

    /// The item after `last` in the list, from the top again after the last one; the first when
    /// `last` already left the list.
    static func next(in items: [WaitingItem], after last: String?) -> WaitingItem? {
        guard !items.isEmpty else { return nil }
        guard let last, let index = items.firstIndex(where: { $0.id == last }) else { return items.first }
        return items[(index + 1) % items.count]
    }

    func open(_ item: WaitingItem) {
        open(Self.target(of: item))
    }

    /// Opens what a notification or a row names; an escalation shows its detail in the list.
    func open(_ target: AlertTarget) {
        if case .decision(let engineID, let decisionID) = target {
            showList?()
            escalation = EscalationKey(engineID: engineID, decisionID: decisionID)
        } else {
            opener?(target)
        }
    }

    /// ⌘⇧A: the next item of «Lo que te espera».
    func openNext() { openNext(in: .shared) }

    func openNext(in board: EngineWaitingBoard) {
        guard let item = Self.next(in: board.items, after: lastVisited) else { return }
        lastVisited = item.id
        open(item)
    }

    /// The open escalation's item while it is in the list.
    func escalationItem(in board: EngineWaitingBoard) -> WaitingItem? {
        guard let escalation else { return nil }
        return board.items.first {
            $0.isEscalation && $0.engineID == escalation.engineID
                && $0.alert.decisionID?.lowercased() == escalation.decisionID.lowercased()
        }
    }
}

// MARK: - The counter

/// How many things wait for the user, on the «Lo que te espera» button of the session list.
struct WaitingCountBadge: View {
    let count: Int

    var body: some View {
        if count > 0 {
            Text(count > 99 ? "99+" : "\(count)")
                .font(.system(size: 9, weight: .bold).monospacedDigit())
                .foregroundStyle(.white)
                .padding(.horizontal, 4)
                .frame(minWidth: 14, minHeight: 14)
                .background(Capsule().fill(Color.red))
                .fixedSize()
                .accessibilityHidden(true)
        }
    }
}

extension SharedSessionListFilter {
    /// The filter's name for VoiceOver, with the counter on «Lo que te espera».
    func accessibilityTitle(count: Int) -> String {
        self == .inbox && count > 0 ? L10n.waitingAccessibilityCount(title: title, count: count) : title
    }
}

// MARK: - The list

/// The rows of «Lo que te espera», newest on top, or its empty state.
struct WaitingListRows: View {
    let style: SessionListRowStyle
    @State private var board = EngineWaitingBoard.shared
    @State private var navigation = WaitingNavigation.shared

    var body: some View {
        if board.items.isEmpty {
            WaitingEmptyStateView(style: style)
                .sessionListRow(style)
        } else {
            ForEach(board.items) { item in
                Button {
                    navigation.open(item)
                } label: {
                    WaitingRowView(data: WaitingRowData(item, namesEngines: board.namesEngines))
                }
                .buttonStyle(.plain)
                .sessionListRow(style)
            }
        }
    }
}

struct WaitingRowView: View {
    let data: WaitingRowData

    var body: some View {
        HStack(alignment: .top, spacing: 10) {
            Image(systemName: data.kind.symbol)
                .font(.system(size: 15))
                .foregroundStyle(data.kind == .escalation ? Color.orange : Color.accentColor)
                .frame(width: 22)
                .accessibilityLabel(Text(data.kind.title))
            VStack(alignment: .leading, spacing: 2) {
                Text(data.title)
                    .font(.body.weight(.medium))
                    .lineLimit(1)
                Text(data.reason)
                    .font(.callout)
                    .foregroundStyle(.secondary)
                    .lineLimit(2)
                if let detail = data.detail {
                    Text(detail)
                        .font(.caption)
                        .foregroundStyle(.secondary)
                        .lineLimit(2)
                }
                HStack(spacing: 4) {
                    if let engine = data.engine {
                        Text(engine)
                        Text("·")
                    }
                    Text(data.since, style: .relative)
                }
                .font(.caption2)
                .foregroundStyle(.tertiary)
            }
            Spacer(minLength: 0)
        }
        .padding(.vertical, 4)
        .contentShape(Rectangle())
        .accessibilityElement(children: .combine)
    }
}

/// Shown when nothing waits for the user.
struct WaitingEmptyStateView: View {
    let style: SessionListRowStyle

    var body: some View {
        VStack(spacing: 8) {
            Image(systemName: "checkmark.circle")
                .font(.title2)
                .foregroundStyle(.secondary)
            Text(L10n.waitingEmptyTitle)
                .font(.headline)
                .foregroundStyle(.secondary)
        }
        .padding(.vertical, style == .card ? 64 : 24)
        .padding(.horizontal, 12)
        .frame(maxWidth: .infinity)
    }
}

// MARK: - The escalation's detail

/// Keep the attempted answer with its sheet. Losing the engine removes its list too,
/// but only a fresh list without the decision confirms it is no longer open.
@MainActor
@Observable
final class EscalationAnswer {
    enum Choice: Equatable {
        case option(Int), words, done
    }

    struct Attempt {
        let item: WaitingItem
        let decision: UserDecision
        let choice: Choice
        var failed = false
    }

    private(set) var attempt: Attempt?
    var sending: Bool { attempt?.failed == false }

    func retained(for key: WaitingNavigation.EscalationKey?, in board: EngineWaitingBoard) -> Attempt? {
        guard let attempt, let key, attempt.item.engineID == key.engineID,
              attempt.item.alert.decisionID?.lowercased() == key.decisionID.lowercased(),
              !board.engineIDs.contains(key.engineID) else { return nil }
        return attempt
    }

    @discardableResult
    func send(_ choice: Choice, item: WaitingItem, decision: UserDecision, text: String,
              board: EngineWaitingBoard, onSuccess: @escaping () -> Void) -> Task<Void, Never>? {
        guard !sending, item.isEscalation, item.alert.decisionID != nil else { return nil }
        attempt = Attempt(item: item, decision: decision, choice: choice)
        let option: Int? = if case .option(let index) = choice { index } else { nil }
        return Task {
            do {
                try await board.answer(item, optionIndex: option, text: choice == .words ? text : nil)
                onSuccess()
            } catch {
                attempt?.failed = true
            }
        }
    }
}

/// One of Koe's escalations: its context, the options with Koe's recommendation and its reason,
/// the answer in words when it takes one, or «Hecho» for something only the user can do, and
/// «Ir a la sesión» when it is tied to one. An answer goes to its engine (`decision.answer`); the
/// item leaves the list when the engine says so, and the detail closes with it.
struct EscalationDetailView: View {
    let item: WaitingItem
    let decision: UserDecision?
    var answer = EscalationAnswer()
    let onClose: () -> Void

    @State private var text = ""

    private var content: WaitingRowData { WaitingRowData(item, namesEngines: EngineWaitingBoard.shared.namesEngines) }

    var body: some View {
        NavigationStack {
            Form {
                Section {
                    Text(decision?.title ?? content.title)
                        .font(.headline)
                    let context = decision?.context ?? content.reason
                    if !context.isEmpty {
                        Text(context)
                            .textSelection(.enabled)
                    }
                    if let engine = content.engine {
                        Text(engine).font(.caption).foregroundStyle(.secondary)
                    }
                }
                if let decision, !decision.options.isEmpty, decision.reply == .choose {
                    Section {
                        ForEach(Array(decision.options.enumerated()), id: \.offset) { index, option in
                            optionButton(option, index: index, recommended: decision.recommendation == index)
                        }
                    } header: {
                        Text(L10n.waitingEscalationOptions)
                    } footer: {
                        if let reason = decision.recommendationReason, !reason.isEmpty, decision.recommendation != nil {
                            Text(reason)
                        }
                    }
                }
                if let decision, Self.takesText(decision) {
                    Section(L10n.waitingEscalationAnswer) {
                        FormTextField(prompt: L10n.waitingEscalationAnswerPlaceholder, text: $text, axis: .vertical)
                            .lineLimit(2...6)
                            .disabled(answer.sending)
                        answerButton(.words) { Text(L10n.waitingEscalationSend) }
                            .disabled(text.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty)
                    }
                }
                // Until its engine's detail arrives the escalation's kind is not known, and an
                // empty answer would close one that takes a choice or words.
                if decision == nil {
                    Section {
                        HStack(spacing: 8) {
                            ProgressView().controlSize(.small)
                            Text(L10n.loading).foregroundStyle(.secondary)
                        }
                    }
                } else if decision?.reply == .done {
                    Section {
                        answerButton(.done) { Text(L10n.waitingEscalationDone) }
                    }
                }
                if item.sessionID != nil || decision?.sessionId != nil {
                    Section {
                        Button(L10n.waitingEscalationGoToSession) { goToSession() }
                    }
                }
            }
            .formStyle(.grouped)
            .navigationTitle(L10n.waitingKindEscalation)
            #if os(iOS)
            .navigationBarTitleDisplayMode(.inline)
            #endif
            .toolbar {
                ToolbarItem(placement: .cancellationAction) {
                    Button(L10n.cancel, action: onClose)
                }
            }
        }
        #if os(macOS)
        .frame(minWidth: 420, idealWidth: 480, minHeight: 360)
        #endif
    }

    /// The answer in words: escalations that choose take one besides their options.
    static func takesText(_ decision: UserDecision) -> Bool {
        decision.reply == .choose
    }

    private func optionButton(_ option: UserDecision.Option, index: Int, recommended: Bool) -> some View {
        answerButton(.option(index)) {
            DecisionOptionLabel(option: option, recommended: recommended,
                                sending: answer.sending && answer.attempt?.choice == .option(index))
        }
        #if os(iOS)
        // The form's separator intercepts touches in the last point of the row.
        // Keep the divider in the background so the button owns that strip too.
        .listRowSeparator(.hidden)
        #endif
    }

    private func answerButton(_ choice: EscalationAnswer.Choice, @ViewBuilder label: () -> some View) -> some View {
        let selected = answer.attempt?.choice == choice
        let isOption = if case .option = choice { true } else { false }
        return Button {
            guard let decision else { return }
            answer.send(choice, item: item, decision: decision, text: text, board: .shared, onSuccess: onClose)
        } label: {
            VStack(alignment: .leading, spacing: isOption ? 10 : 5) {
                // Keep the chosen answer legible while the system dims disabled buttons.
                if selected && answer.sending {
                    label().foregroundStyle(Color.primary)
                } else {
                    label()
                }
                if selected && (!isOption || !answer.sending) {
                    if answer.sending {
                        HStack(spacing: 6) {
                            ProgressView().controlSize(.small)
                            Text(L10n.deliverySending)
                        }
                        .font(.callout.weight(.medium))
                        .foregroundStyle(Color.accentColor)
                    } else {
                        Label(L10n.waitingEscalationAnswerFailed, systemImage: "exclamationmark.triangle")
                            .font(.callout)
                            .foregroundStyle(.red)
                            .fixedSize(horizontal: false, vertical: true)
                    }
                }
            }
            .padding(.vertical, isOption ? 3 : 0)
            .frame(maxWidth: .infinity, alignment: .leading)
            .contentShape(Rectangle())
        }
        .disabled(answer.sending)
        .accessibilityAddTraits(selected && answer.sending ? .isSelected : [])
        #if os(iOS)
        .listRowBackground(
            (selected && answer.sending ? Color.accentColor.opacity(0.12) : Color(uiColor: .secondarySystemGroupedBackground))
                .overlay(alignment: .bottom) {
                    if case .option(let index) = choice, let decision, index + 1 < decision.options.count {
                        Divider().padding(.horizontal, 20)
                    }
                }
                .allowsHitTesting(false)
        )
        #else
        .listRowBackground(selected && answer.sending ? Color.accentColor.opacity(0.12) : nil)
        #endif
    }

    private func goToSession() {
        let session = item.alert.sessionID ?? decision?.sessionId.map(\.uuidString)
        guard let session else { return }
        onClose()
        WaitingNavigation.shared.open(.session(engineID: item.engineID, sessionID: session))
    }
}

struct DecisionOptionLabel: View {
    let option: UserDecision.Option
    let recommended: Bool
    let sending: Bool

    var body: some View {
        HStack(alignment: .top) {
            VStack(alignment: .leading, spacing: 4) {
                Text(option.label)
                if let detail = option.detail, !detail.isEmpty {
                    Text(detail).font(.caption).foregroundStyle(.secondary)
                }
            }
            Spacer(minLength: 8)
            // Measure both badges even when the title wraps at a larger text size.
            ZStack(alignment: .trailing) {
                if recommended {
                    Text(L10n.inboxAnswerRecommended)
                        .opacity(sending ? 0 : 1)
                        .accessibilityHidden(sending)
                }
                HStack(spacing: 4) {
                    ProgressView().controlSize(.mini)
                    Text(L10n.deliverySending)
                }
                .opacity(sending ? 1 : 0)
                .accessibilityHidden(!sending)
            }
            .font(.caption.weight(.semibold))
            .foregroundStyle(Color.accentColor)
            .fixedSize()
        }
        .fixedSize(horizontal: false, vertical: true)
    }
}

/// Presents the open escalation's detail over the window while it is in the list.
struct WaitingEscalationSheet: ViewModifier {
    @State private var navigation = WaitingNavigation.shared
    @State private var board = EngineWaitingBoard.shared

    func body(content: Content) -> some View {
        let answer = navigation.answer
        let retained = answer.retained(for: navigation.escalation, in: board)
        let item = navigation.escalationItem(in: board) ?? retained?.item
        content.sheet(isPresented: Binding(
            get: { item != nil },
            set: { if !$0 { navigation.escalation = nil } }
        )) {
            if let item, let key = navigation.escalation {
                EscalationDetailView(item: item, decision: navigation.decision?(key) ?? retained?.decision, answer: answer) {
                    if navigation.answer === answer { navigation.escalation = nil }
                }
                .id(item.id)
            }
        }
    }
}

extension View {
    func waitingEscalationSheet() -> some View {
        modifier(WaitingEscalationSheet())
    }
}
