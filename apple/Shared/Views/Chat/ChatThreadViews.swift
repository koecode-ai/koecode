// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.
//
// The views of the chat's work thread, the same for the Mac, the iPad and the
// iPhone. They only draw: the blocks come from `ChatThread.blocks` and what each row says and
// whether it opens from the models of `ChatThreadRows.swift`.

import SwiftUI

extension EnvironmentValues {
    /// «Abrir en Archivos» for the chat's session (`OpenInFilesAction`); nil where the chat has no
    /// session's folder.
    @Entry var openInFiles: OpenInFilesAction?
    /// The platform's way to bring a session's Files on screen, for `OpenInFilesAction`.
    @Entry var showSessionFiles: ShowSessionFiles?
    /// What a button of the thread's permission card does; nil where the chat answers none.
    @Entry var answerPermission: AnswerPermissionAction?
}

/// Sends a button's answer of the thread's permission card for the chat's session.
struct AnswerPermissionAction {
    /// The button's answer and the request whose card it is on.
    let answer: (PermissionAnswer, String) -> Void

    /// The one way the Mac, the iPad and the iPhone answer from the card: `option_id`
    /// and its option's decision.
    init(sessionId: UUID, dispatch: @escaping (AppAction) -> Void) {
        answer = { answer, requestId in
            dispatch(.respondPermission(sessionId: sessionId, requestId: requestId, granted: answer.granted,
                                        always: answer.always, optionId: answer.optionId))
        }
    }
}

// MARK: - A block

/// One block of the thread.
struct ChatThreadBlockView: View, Equatable {
    let section: ThreadSection
    /// The turn in course is the engine's own: its line is a grey one.
    var isBackgroundTurn = false
    var startsUnfolded = false
    /// The session's pending permission, for the one block its card goes in
    /// (`ChatThread.cardBlockId`); nil for every other block.
    var pendingPermission: ThreadPendingPermission?

    nonisolated static func == (lhs: ChatThreadBlockView, rhs: ChatThreadBlockView) -> Bool {
        lhs.section == rhs.section && lhs.isBackgroundTurn == rhs.isBackgroundTurn
            && lhs.startsUnfolded == rhs.startsUnfolded
            && lhs.pendingPermission == rhs.pendingPermission
    }

    @Environment(\.answerPermission) private var answerPermission

    #if DEBUG
    @MainActor static var didBuild: ((String) -> Void)?
    #endif

    var body: some View {
        #if DEBUG
        let _ = Self.didBuild?(section.id)
        #endif
        switch section.block {
        case .user(let row), .text(let row), .row(let row):
            SharedChatBubbleView(message: row, startsUnfolded: startsUnfolded)
        case .permission(let pending):
            // Only the session's pending request has a card; an item whose answer is on its way
            // draws nothing until it comes back as a step.
            if let pendingPermission {
                SharedPermissionPromptView(prompt: ThreadPermissionPrompt(pending),
                                           card: pendingPermission.card,
                                           routing: pendingPermission.routing,
                                           onAnswer: { answerPermission?.answer($0, pendingPermission.permission.requestId) })
                    .disabled(answerPermission == nil)
            }
        case .steps(let steps):
            ThreadStepsView(steps: steps, footer: section.footer)
        case .meta(let meta):
            if meta.working && isBackgroundTurn {
                BackgroundTurnLine()
            } else {
                ThreadTurnLineView(meta: meta)
            }
        }
    }
}

// MARK: - Pieces

/// The background of the steps and permission cards.
extension Color {
    static var threadBox: Color {
        #if os(macOS)
        Color(nsColor: .systemGray).opacity(0.08)
        #else
        Color(uiColor: .secondarySystemBackground)
        #endif
    }
}

/// «+12 −3», green and red; nothing for a zero but a lone +0.
struct ThreadCounts: View {
    let additions: Int
    let deletions: Int

    var body: some View {
        HStack(spacing: 4) {
            if additions > 0 || deletions == 0 {
                Text(verbatim: "+\(additions)").foregroundColor(.green)
            }
            if deletions > 0 {
                Text(verbatim: "−\(deletions)").foregroundColor(.red)
            }
        }
        .font(.caption.monospacedDigit())
    }
}

/// The chevron of a row that opens, and of the plan bar.
struct ThreadChevron: View {
    let isOpen: Bool

    var body: some View {
        Image(systemName: "chevron.right")
            .font(.caption2.weight(.semibold))
            .foregroundStyle(.tertiary)
            .rotationEffect(.degrees(isOpen ? 90 : 0))
    }
}

/// Shared by the output, group and diff inside an expanded step.
struct ThreadDetailColors {
    let scheme: ColorScheme

    private func color(light: Int, dark: Int) -> Color {
        let rgb = scheme == .dark ? dark : light
        return Color(.sRGB, red: Double(rgb >> 16) / 255, green: Double((rgb >> 8) & 255) / 255,
                     blue: Double(rgb & 255) / 255)
    }

    var background: Color { color(light: 0xe4e4ea, dark: 0x09090b) }
    var secondary: Color { color(light: 0x505058, dark: 0xb8b8c2) }
    var added: Color { color(light: 0x105c32, dark: 0x72df97) }
    var removed: Color { color(light: 0x92202a, dark: 0xff938c) }
}

extension EnvironmentValues {
    @Entry var threadDetail: ThreadDetailColors?
}

/// The box an opened step shows: a diff, an output, a list.
private struct ThreadDetailBox<Content: View>: View {
    @Environment(\.threadDetail) private var colors
    @ViewBuilder let content: Content

    var body: some View {
        content
            .frame(maxWidth: .infinity, alignment: .leading)
            .background(colors?.background ?? Color.threadBox)
            .clipShape(RoundedRectangle(cornerRadius: 10))
            .overlay(RoundedRectangle(cornerRadius: 10).stroke(Color.secondary.opacity(0.2), lineWidth: 0.5))
    }
}

// MARK: - The steps

struct ThreadStepsView: View {
    let steps: [ChatThreadStep]
    let footer: ChatThreadTurnMeta?
    @State private var disclosure = ThreadRowDisclosure()

    static let iconWidth: CGFloat = 18
    private static let horizontalInset: CGFloat = 14

    var body: some View {
        VStack(alignment: .leading, spacing: 0) {
            ForEach(steps) { step in
                if step.id != steps.first?.id { Divider() }
                ThreadStepView(row: ThreadStepRow(step), clippedItems: step.clippedItems, start: step.runningSince, disclosure: $disclosure)
                    .padding(.horizontal, Self.horizontalInset)
                    .padding(.vertical, ThreadFileName.target > 0 ? 0 : 7)
            }
            if let footer {
                Divider()
                ThreadTurnLineView(meta: footer)
                    .padding(.horizontal, Self.horizontalInset)
                    .padding(.vertical, 8)
            }
        }
        .frame(maxWidth: .infinity, alignment: .leading)
        .background(Color.threadBox)
        .clipShape(RoundedRectangle(cornerRadius: 14))
        .overlay(RoundedRectangle(cornerRadius: 14).stroke(Color.secondary.opacity(0.14), lineWidth: 0.5))
    }
}

extension ThreadStepState {
    func iconColor(in scheme: ColorScheme) -> Color {
        switch self {
        case .running: .blue
        // Deepen the system green against the light card.
        case .succeeded: scheme == .light ? Color.green.mix(with: .black, by: 0.25) : .green
        case .failed: .red
        }
    }

    func accessibilityValue(expanded: Bool?) -> String {
        guard let expanded else { return accessibilityLabel }
        return [accessibilityLabel, expanded ? L10n.expanded : L10n.collapsed].joined(separator: ", ")
    }
}

extension EnvironmentValues {
    @Entry var usesACPToolTitles = false
}

private struct StepClock: View {
    let start: Date
    @Environment(\.scenePhase) private var phase

    var body: some View {
        if phase == .active {
            TimelineView(.periodic(from: start, by: 1)) { context in
                if let elapsed = ThreadFormat.stepDuration(start: start, now: context.date) {
                    Text(elapsed).font(.caption.monospacedDigit()).foregroundStyle(.tertiary)
                }
            }
        }
    }
}

private struct CommandMeasurement: ViewModifier {
    let enabled: Bool
    @Binding var clipped: Bool

    func body(content: Content) -> some View {
        content.background {
            if enabled {
                GeometryReader { available in
                    content.fixedSize().hidden()
                        .onGeometryChange(for: Bool.self) { $0.size.width > available.size.width } action: { clipped = $0 }
                }
            }
        }
    }
}

/// One step: its line, and what it opens to.
private struct ThreadStepView: View {
    @Environment(\.usesACPToolTitles) private var usesACPToolTitles
    let row: ThreadStepRow
    let clippedItems: [String]
    let start: Date?
    @State private var visible = true
    @State private var clipped = false
    /// A step's line, at least: its icon sits in its middle, whatever the text's size.
    @ScaledMetric(relativeTo: .subheadline) private var lineHeight: CGFloat = 26

    @Binding var disclosure: ThreadRowDisclosure
    @Environment(\.openInFiles) private var openInFiles
    @Environment(\.chatUnfoldsMessages) private var unfoldsMessages

    @Environment(\.colorScheme) private var colorScheme
    @Environment(\.accessibilityReduceMotion) private var reduceMotion

    private var result: ThreadResult? { row.result }

    private var opens: Bool { row.opens || prompt != nil }

    private var isOpen: Bool { disclosure.isOpen(row, unfolds: unfoldsMessages, clipped: prompt != nil) }

    private var location: ThreadLocation? {
        switch row {
        case .edit(let edit): return edit.location
        case .tool(let tool): return tool.location
        default: return nil
        }
    }

    @Environment(\.chatDisclosure) private var chatDisclosure
    private func toggle() {
        chatDisclosure {
            withAnimation(.easeOut(duration: 0.2)) { disclosure.toggle(row, unfolds: unfoldsMessages, clipped: prompt != nil) }
        }
    }

    @ViewBuilder
    var body: some View {
        if start != nil {
            step.onScrollVisibilityChange(threshold: 0.01) { visible = $0 }
        } else {
            step
        }
    }

    private var step: some View {
        VStack(alignment: .leading, spacing: 0) {
            if let location, let open = openInFiles?.link(to: location) {
                HStack(spacing: 5) {
                    HStack(spacing: 8) {
                        icon
                        if !usesACPToolTitles {
                            Text(verbatim: look.name).font(.subheadline.weight(.medium)).accessibilityLabel(Text(look.verb ?? look.name))
                        }
                    }
                    .frame(minHeight: height)
                    .contentShape(Rectangle())
                    .onTapGesture { if opens { toggle() } }
                    .accessibilityElement(children: .combine)
                    .accessibilityHidden(opens)
                    // The name goes before the flexible end: it is cut only when the row is full.
                    ThreadFileName(name: usesACPToolTitles ? look.name : ThreadFormat.fileName(location.path), open: open)
                        .font(usesACPToolTitles ? .subheadline.weight(.medium) : .system(.subheadline, design: .monospaced))
                        .foregroundStyle(usesACPToolTitles ? Color.primary : Color.secondary)
                        .layoutPriority(1)
                    disclosure {
                        HStack(spacing: 0) { Spacer(minLength: 0); end }
                    }
                }
            } else {
                disclosure {
                    HStack(spacing: 8) {
                        icon
                        label
                            .layoutPriority(1)
                        Spacer(minLength: 4)
                        end
                    }
                }
            }
            if isOpen {
                VStack(alignment: .leading, spacing: 4) {
                    detail
                    WholeItemLoad(items: clippedItems)
                }
                .environment(\.threadDetail, ThreadDetailColors(scheme: colorScheme))
                .padding(.top, 2)
                .padding(.bottom, 8)
                .transition(.opacity)
            }
        }
    }

    private var height: CGFloat { max(lineHeight, ThreadFileName.target) }

    @ViewBuilder
    private func disclosure<Content: View>(@ViewBuilder content: () -> Content) -> some View {
        if opens {
            Button(action: toggle) {
                content().frame(minWidth: ThreadFileName.target, minHeight: height).contentShape(Rectangle())
            }
            .buttonStyle(.plain)
            .accessibilityValue(Text(state.accessibilityValue(expanded: isOpen)))
            .accessibilityHint(Text(ThreadFormat.disclosureLabel(isOpen: isOpen)))
        } else {
            content().frame(minHeight: height)
                .accessibilityElement(children: .combine)
                .accessibilityValue(Text(state.accessibilityValue(expanded: nil)))
        }
    }

    private var end: some View {
        // The end of the line keeps its whole size: on a narrow screen the object is cut,
        // never the counts, the duration or the option the user chose.
        HStack(alignment: .firstTextBaseline, spacing: 8) {
            trailing
            if let answer {
                Text(answer)
                    .font(.caption)
                    .foregroundStyle(.secondary)
                    .lineLimit(1)
            }
            if let failure = result?.failureText ?? state.failureText(output: nil) {
                Text(failure).font(.caption.weight(.medium)).foregroundStyle(.red)
                    .accessibilityHidden(failure == state.accessibilityLabel)
            }
            if opens {
                ThreadChevron(isOpen: isOpen)
                    .accessibilityLabel(Text([look.verb, location?.path, ThreadFormat.disclosureLabel(isOpen: isOpen)].compactMap { $0 }.joined(separator: ", ")))
            }
        }
        .fixedSize()
    }

    private var look: ThreadStepLook {
        switch row {
        case .group(let group): return ThreadStepLook(icon: group.icon, verb: group.title, name: "")
        case .edit(let edit): return edit.look
        case .command(let command): return command.look
        case .tool(let tool), .permission(let tool): return tool.look
        }
    }

    private var state: ThreadStepState {
        switch row {
        case .group(let group): return group.state
        case .edit(let edit): return edit.state
        case .command(let command): return command.state
        case .tool(let tool), .permission(let tool): return tool.state
        }
    }

    private var answer: String? {
        switch row {
        case .group: return nil
        case .edit(let edit): return edit.answer
        case .command(let command): return command.answer
        case .tool(let tool), .permission(let tool): return tool.answer
        }
    }

    private var icon: some View {
        Image(systemName: look.icon)
            .font(.caption)
            .foregroundStyle(state.iconColor(in: colorScheme))
            .symbolEffect(.pulse, isActive: state == .running && !reduceMotion)
            .frame(width: ThreadStepsView.iconWidth)
            .accessibilityHidden(true)
    }

    @ViewBuilder
    private var label: some View {
        switch row {
        case .group(let group):
            Text(groupLabel(group))
                .font(.subheadline)
                .lineLimit(1)
                .truncationMode(.tail)
            .accessibilityElement(children: .ignore)
            .accessibilityLabel(Text([group.title, group.detail].compactMap { $0 }.joined(separator: " ")))
        case .edit(let edit):
            labelText(look: edit.look, object: edit.name)
        case .command(let command):
            labelText(look: command.look, object: command.command, command: true)
        case .tool(let tool), .permission(let tool):
            labelText(look: tool.look, object: tool.object)
        }
    }

    private func groupLabel(_ group: ThreadGroupRow) -> AttributedString {
        var label = AttributedString()
        if usesACPToolTitles { return AttributedString(group.acpTitle) }
        for part in group.parts {
            if !label.characters.isEmpty { label += AttributedString(" · ") }
            let name = ToolHelper.displayName(part.id)
            var title = AttributedString(name)
            title.font = Font.subheadline.weight(.medium)
            title.foregroundColor = Color.primary
            label += title
            if part.object != name {
                var object = AttributedString(" " + part.object)
                object.foregroundColor = Color.secondary
                label += object
            }
        }
        return label
    }

    private func labelText(look: ThreadStepLook, object: String?, command: Bool = false) -> some View {
        HStack(alignment: .firstTextBaseline, spacing: 5) {
            Text(verbatim: look.name)
                .fontWeight(.medium)
                .foregroundColor(.primary)
                .lineLimit(1)
                .accessibilityLabel(Text(usesACPToolTitles ? [look.verb, look.name].compactMap { $0 }.joined(separator: " ") : look.verb ?? look.name))
                .modifier(CommandMeasurement(enabled: command && object == look.name, clipped: $clipped))
            let object = usesACPToolTitles || object == look.name ? nil : object
            if let object, !object.isEmpty {
                Text(verbatim: object)
                    .font(.system(.subheadline, design: .monospaced))
                    .foregroundColor(.secondary)
                    .lineLimit(1)
                    .truncationMode(.middle)
                    .modifier(CommandMeasurement(enabled: command, clipped: $clipped))
            }
        }
        .font(.subheadline)
    }

    @ViewBuilder
    private var trailing: some View {
        if let start {
            if visible { StepClock(start: start) }
        } else if case .edit(let edit) = row, let additions = edit.additions, let deletions = edit.deletions {
            ThreadCounts(additions: additions, deletions: deletions)
        }
    }

    // MARK: What it opens to

    @ViewBuilder
    private var detail: some View {
        switch row {
        case .group(let group):
            ThreadGroupList(group: group)
        case .edit(let edit):
            if let diff = edit.diff {
                DiffView(diff: diff, thread: diffHeader(edit))
            }
        case .command, .tool, .permission:
            EmptyView()
        }
        if let result, result.text != nil || prompt != nil {
            ThreadOutputView(prompt: prompt, output: result.text, lastLines: result.lastLines)
        }
    }

    private var prompt: String? {
        guard case .command(let command) = row else { return nil }
        let omitted = usesACPToolTitles && command.command != command.look.name
        return clipped || omitted || command.command.contains(where: \.isNewline) ? command.prompt : nil
    }

    private func diffHeader(_ edit: ThreadEditRow) -> DiffThreadHeader {
        let path = edit.path ?? edit.name
        return DiffThreadHeader(path: path, truncatedNotice: edit.truncatedNotice,
                                openInFiles: openInFiles?.link(to: edit.location))
    }
}

/// A group's list: each path read (with its line) and each search (with its result).
private struct ThreadGroupList: View {
    @Environment(\.threadDetail) private var colors
    @Environment(\.openInFiles) private var openInFiles
    let group: ThreadGroupRow

    var body: some View {
        ThreadDetailBox {
            VStack(alignment: .leading, spacing: 3) {
                ForEach(group.entries) { entry in
                    HStack(alignment: .firstTextBaseline, spacing: 8) {
                        Image(systemName: entry.isSearch ? "magnifyingglass" : "doc.text")
                            .font(.caption2)
                            .foregroundStyle(.tertiary)
                        ThreadFileName(name: entry.text, open: openInFiles?.link(to: entry.location))
                            .font(.system(.caption, design: .monospaced))
                            .foregroundColor(.primary)
                            .lineLimit(1)
                            .truncationMode(.middle)
                        Spacer(minLength: 8)
                        if let detail = entry.detail {
                            Text(detail)
                                .font(.caption)
                                .foregroundStyle(colors?.secondary ?? .secondary)
                        }
                    }
                }
            }
            .padding(.horizontal, 10)
            .padding(.vertical, 6)
        }
    }
}

private struct ThreadOutputView: View {
    @Environment(\.threadDetail) private var colors
    let prompt: String?
    let output: String?
    let lastLines: String?

    var body: some View {
        ThreadDetailBox {
            VStack(alignment: .leading, spacing: 0) {
                if prompt != nil || lastLines != nil {
                    HStack(spacing: 8) {
                        if let prompt {
                            Text(verbatim: prompt)
                                .font(.system(.caption, design: .monospaced))
                                .fixedSize(horizontal: false, vertical: true).macTextSelection()
                        }
                        Spacer(minLength: 8)
                        if let lastLines {
                            Text(lastLines).font(.caption).foregroundStyle(colors?.secondary ?? .secondary)
                        }
                    }
                    .padding(.horizontal, 10).padding(.vertical, 6)
                    if output != nil { Divider() }
                }
                if let output {
                    ScrollView(.horizontal, showsIndicators: false) {
                        Text(verbatim: output)
                            .font(.system(.caption, design: .monospaced))
                            .foregroundColor(colors?.secondary ?? .secondary)
                            .fixedSize(horizontal: true, vertical: false)
                            .macTextSelection()
                            .padding(.horizontal, 10).padding(.vertical, 6)
                    }
                }
            }
        }
    }
}

// MARK: - The turn's line

/// The turn's time once, at its end, in tertiary: «9:33–9:37 · 4 min · 9 pasos»; while it works,
/// «Trabajando · 1 min 4 s» with a spinner, counted each second.
private struct ThreadTurnLineView: View {
    let meta: ChatThreadTurnMeta

    var body: some View {
        if meta.working {
            // Only this line is drawn again each second, not the chat.
            TimelineView(.periodic(from: meta.start, by: 1)) { context in
                HStack(spacing: 6) {
                    ChatToolSpinnerView()
                        .frame(width: ChatToolSpinnerView.size.width, height: ChatToolSpinnerView.size.height)
                    Text(ThreadTurnLine(meta, now: context.date).text)
                        .font(.caption.monospacedDigit())
                        .foregroundStyle(.secondary)
                }
                .frame(maxWidth: .infinity, alignment: .leading)
            }
        } else {
            Text(ThreadTurnLine(meta, now: meta.end).text)
                .font(.caption.monospacedDigit())
                .foregroundStyle(.tertiary)
                .frame(maxWidth: .infinity, alignment: .leading)
        }
    }
}

struct BackgroundTurnLine: View {
    @Environment(\.accessibilityReduceMotion) private var reduceMotion

    var body: some View {
        Self.line(reduceMotion: reduceMotion)
    }

    static func line(reduceMotion: Bool) -> some View {
        HStack(spacing: 6) {
            if reduceMotion {
                Image(systemName: "hourglass")
            } else {
                ChatToolSpinnerView()
                    .frame(width: ChatToolSpinnerView.size.width, height: ChatToolSpinnerView.size.height)
            }
            Text(L10n.workingInBackground)
        }
        .font(.caption)
        .foregroundStyle(.secondary)
        .accessibilityElement(children: .ignore)
        .accessibilityLabel(Text(L10n.workingInBackground))
        .frame(maxWidth: .infinity, alignment: .leading)
    }
}
