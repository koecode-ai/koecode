// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.
//
// A task on the board: card, context menu and the detail popover where it is
// edited.

import SwiftUI

struct TaskCardView: View {
    let task: TaskItem
    let store: TaskStore
    let areas: [String]
    let showsAreaChip: Bool
    let resolveArea: (String) -> String?
    /// "New…" in the area menu: the board asks for the name.
    let onNewArea: () -> Void

    @State private var showsDetail = false
    @State private var isHovered = false
    #if os(iOS)
    @Environment(\.horizontalSizeClass) private var horizontalSizeClass
    #endif

    /// In compact width the popover is shown as a sheet.
    private var detailIsSheet: Bool {
        #if os(iOS)
        horizontalSizeClass == .compact
        #else
        false
        #endif
    }

    private var resolutionExcerpt: String? {
        guard task.status == .done, let resolution = task.resolution ?? task.resolutionExcerpt else { return nil }
        let text = TaskItem.displayText(resolution).trimmingCharacters(in: .whitespacesAndNewlines)
        return text.isEmpty ? nil : text
    }

    var body: some View {
        VStack(alignment: .leading, spacing: 6) {
            HStack(alignment: .firstTextBaseline, spacing: 6) {
                if task.priority != .none {
                    Text(task.priority.label)
                        .font(.caption2.weight(.bold))
                        .foregroundStyle(task.priority.color)
                }
                Text(task.title)
                    .font(.callout)
                    .lineLimit(4)
                    .frame(maxWidth: .infinity, alignment: .leading)
            }
            if let resolutionExcerpt {
                TaskRichText(text: resolutionExcerpt)
                    .font(.caption)
                    .foregroundStyle(.secondary)
                    .lineLimit(3)
                    .frame(maxWidth: .infinity, alignment: .leading)
                    .padding(6)
                    .background(RoundedRectangle(cornerRadius: 4).fill(Color.green.opacity(0.08)))
            }
            footer
        }
        .padding(10)
        .background(RoundedRectangle(cornerRadius: 8).fill(.background))
        .overlay(alignment: .leading) {
            if task.status == .inProgress {
                // Matches the plan graph's status bar: what is being worked on
                // stands out in a column of several.
                UnevenRoundedRectangle(topLeadingRadius: 8, bottomLeadingRadius: 8)
                    .fill(task.status.color)
                    .frame(width: 3)
            }
        }
        .overlay(RoundedRectangle(cornerRadius: 8).strokeBorder(Color.primary.opacity(isHovered ? 0.22 : 0.1)))
        .contentShape(RoundedRectangle(cornerRadius: 8))
        .onTapGesture { showsDetail = true }
        #if os(macOS)
        .onHover { isHovered = $0 }
        #endif
        .contextMenu { contextMenuItems }
        .draggable(task.id.uuidString)
        .popover(isPresented: $showsDetail, arrowEdge: .trailing) {
            TaskDetailView(store: store, taskId: task.id, areas: areas, resolveArea: resolveArea, isSheet: detailIsSheet)
        }
    }

    @ViewBuilder
    private var footer: some View {
        let area = showsAreaChip ? task.area : nil
        if area != nil || task.hasNotes {
            HStack(spacing: 6) {
                if let area {
                    TaskAreaChip(area: area)
                }
                if task.hasNotes {
                    Image(systemName: "note.text")
                        .font(.caption2)
                        .foregroundStyle(.secondary)
                        .help(L10n.taskBoardHasNotes)
                        .accessibilityLabel(L10n.taskBoardHasNotes)
                }
            }
        }
    }

    @ViewBuilder
    private var contextMenuItems: some View {
        Menu {
            ForEach(TaskStatus.boardColumns.filter { $0 != task.status }, id: \.self) { status in
                Button {
                    withAnimation { store.setStatus(task.id, status: status) }
                } label: {
                    Label(status.boardTitle, systemImage: status.icon)
                }
            }
        } label: {
            Label(L10n.taskBoardMoveTo, systemImage: "arrow.right.square")
        }
        Menu {
            TaskPriorityMenuItems { priority in
                withAnimation { store.setPriority(task.id, priority: priority) }
            }
        } label: {
            Label(L10n.tasksPriority, systemImage: "flag")
        }
        Menu {
            TaskAreaMenuItems(
                areas: areas,
                current: task.area,
                onSelect: { store.setArea(task.id, area: $0) },
                onNew: onNewArea
            )
        } label: {
            Label(L10n.taskBoardArea, systemImage: "tag")
        }
        Divider()
        Button(role: .destructive) {
            withAnimation { store.deleteTask(task.id) }
        } label: {
            Label(L10n.tasksDeleteTask, systemImage: "trash")
        }
    }
}

// MARK: - Detail

/// Everything editable of a task. Text is committed when the popover closes
/// (or on Return in the title), so typing doesn't save on every keystroke.
/// The notes and the resolution are asked for when the list left them out, and
/// are neither shown nor saved until they arrive.
struct TaskDetailView: View {
    let store: TaskStore
    let taskId: UUID
    let areas: [String]
    let resolveArea: (String) -> String?
    /// Read from the presenter: inside an iPad popover the size class is
    /// compact too, so the detail can't tell by itself.
    var isSheet = false

    @Environment(\.dismiss) private var dismiss
    @State private var title = ""
    @State private var notes = ""
    @State private var resolution = ""
    /// The task whole as the editors show it: what `commit` compares them with.
    @State private var opened: TaskItem?
    @State private var loadFailed = false
    @State private var isNamingArea = false
    @State private var newAreaName = ""
    @FocusState private var isAreaFieldFocused: Bool

    private var task: TaskItem? {
        store.tasks.first { $0.id == taskId }
    }

    var body: some View {
        if let task {
            let detail = content(task)
                .padding(16)
                .onAppear { title = task.title }
                .task { await load() }
                .onDisappear(perform: commit)
            if isSheet {
                detail
                    .padding(.top, 8)
                    .frame(maxWidth: .infinity, maxHeight: .infinity, alignment: .top)
                    .presentationDetents([.medium, .large])
                    .presentationDragIndicator(.visible)
            } else {
                detail
                    .frame(width: 380)
            }
        }
    }

    private func content(_ task: TaskItem) -> some View {
        VStack(alignment: .leading, spacing: 12) {
            TextField(L10n.taskBoardTitlePlaceholder, text: $title, axis: .vertical)
                .textFieldStyle(.plain)
                .font(.headline)
                .lineLimit(1...4)
                .onSubmit(commit)

            HStack(spacing: 8) {
                statusMenu(task)
                priorityMenu(task)
                areaMenu(task)
                Spacer(minLength: 0)
            }
            .menuStyle(.button)
            .buttonStyle(.bordered)
            .controlSize(.small)

            if isNamingArea {
                TextField(L10n.taskBoardNewAreaPlaceholder, text: $newAreaName)
                    .textFieldStyle(.roundedBorder)
                    .focused($isAreaFieldFocused)
                    .onAppear { isAreaFieldFocused = true }
                    .onSubmit(commitNewArea)
                    #if os(macOS)
                    .onExitCommand { isNamingArea = false }
                    #endif
            }

            if opened != nil {
                editor(L10n.taskBoardNotes, text: $notes, minHeight: 80, tint: .secondary)
                if !task.isOpen || !resolution.isEmpty {
                    editor(L10n.tasksResolution, text: $resolution, minHeight: 60, tint: .green)
                }
            } else {
                textsPlaceholder
            }

            HStack {
                Spacer()
                Button(role: .destructive) {
                    store.deleteTask(taskId)
                    dismiss()
                } label: {
                    Label(L10n.tasksDeleteTask, systemImage: "trash")
                }
            }
        }
    }

    /// In the place of the editors while the task's texts are on their way, or did not come.
    private var textsPlaceholder: some View {
        HStack(spacing: 8) {
            if loadFailed {
                Text(L10n.taskBoardTextsFailed)
                    .frame(maxWidth: .infinity, alignment: .leading)
                Button(L10n.retry) { Task { await load() } }
                    .controlSize(.small)
            } else {
                ProgressView()
                    .controlSize(.small)
            }
        }
        .font(.callout)
        .foregroundStyle(.secondary)
        .frame(maxWidth: .infinity, minHeight: 80)
    }

    private func editor(_ label: String, text: Binding<String>, minHeight: CGFloat, tint: Color) -> some View {
        VStack(alignment: .leading, spacing: 4) {
            Text(label)
                .font(.caption.weight(.semibold))
                .foregroundStyle(tint)
            TextEditor(text: text)
                .font(.callout)
                .scrollContentBackground(.hidden)
                .padding(6)
                .frame(minHeight: minHeight, maxHeight: 200)
                .background(RoundedRectangle(cornerRadius: 6).fill(Color.primary.opacity(0.05)))
        }
    }

    private func statusMenu(_ task: TaskItem) -> some View {
        Menu {
            ForEach(TaskStatus.boardColumns, id: \.self) { status in
                Button {
                    store.setStatus(taskId, status: status)
                } label: {
                    Label(status.boardTitle, systemImage: status == task.status ? "checkmark" : status.icon)
                }
            }
        } label: {
            Label(task.status.boardTitle, systemImage: task.status.icon)
        }
        .fixedSize()
        .help(L10n.taskBoardMoveTo)
    }

    private func priorityMenu(_ task: TaskItem) -> some View {
        Menu {
            TaskPriorityMenuItems { store.setPriority(taskId, priority: $0) }
        } label: {
            Label(
                task.priority == .none ? L10n.tasksNoPriority : task.priority.label,
                systemImage: task.priority == .none ? "flag.slash" : "flag.fill"
            )
        }
        .fixedSize()
        .help(L10n.tasksPriority)
    }

    private func areaMenu(_ task: TaskItem) -> some View {
        Menu {
            TaskAreaMenuItems(
                areas: areas,
                current: task.area,
                onSelect: { store.setArea(taskId, area: $0) },
                onNew: {
                    newAreaName = ""
                    isNamingArea = true
                }
            )
        } label: {
            Label(task.area ?? L10n.taskBoardNoArea, systemImage: "tag")
        }
        .fixedSize()
        .help(L10n.taskBoardArea)
    }

    // MARK: - Drafts

    private func load() async {
        guard opened == nil else { return }
        loadFailed = false
        do {
            guard let whole = try await store.whole(taskId) else { return }
            notes = TaskItem.displayText(whole.notes ?? "")
            resolution = TaskItem.displayText(whole.resolution ?? "")
            opened = whole
        } catch {
            guard !(error is CancellationError) else { return }
            loadFailed = true
        }
    }

    private func commit() {
        guard let task else { return }
        let trimmedTitle = title.trimmingCharacters(in: .whitespacesAndNewlines)
        if !trimmedTitle.isEmpty, trimmedTitle != task.title {
            store.updateTitle(taskId, title: trimmedTitle)
        }
        guard let opened else { return }
        // Compared with what the editor showed, so opening a task whose text
        // has escaped newlines doesn't rewrite it.
        if Self.trimmed(notes) != Self.trimmed(TaskItem.displayText(opened.notes ?? "")) {
            store.updateNotes(taskId, notes: notes)
            self.opened?.notes = notes
        }
        if Self.trimmed(resolution) != Self.trimmed(TaskItem.displayText(opened.resolution ?? "")) {
            store.updateResolution(taskId, resolution: resolution)
            self.opened?.resolution = resolution
        }
    }

    private func commitNewArea() {
        if let area = TaskItem.normalizedArea(newAreaName) {
            store.setArea(taskId, area: resolveArea(area))
        }
        isNamingArea = false
    }

    private static func trimmed(_ text: String) -> String {
        text.trimmingCharacters(in: .whitespacesAndNewlines)
    }
}

// MARK: - Shared pieces

extension TaskItem {
    /// Notes and resolutions written by agents sometimes carry escaped
    /// newlines ("\\n") instead of real ones.
    static func displayText(_ raw: String) -> String {
        raw.replacingOccurrences(of: "\\n", with: "\n")
    }
}

/// Markdown when it parses, plain text otherwise.
struct TaskRichText: View {
    let text: String

    var body: some View {
        if let markdown = MarkdownSanitizer.renderMarkdown(text) {
            Text(markdown)
        } else {
            Text(text)
        }
    }
}

/// Items of a priority menu (card context menu and detail).
struct TaskPriorityMenuItems: View {
    let onSelect: (TaskPriority) -> Void

    var body: some View {
        ForEach(TaskPriority.allCases, id: \.self) { priority in
            Button(action: { onSelect(priority) }) {
                Label(
                    priority == .none ? L10n.tasksNoPriority : priority.label,
                    systemImage: priority == .none ? "flag.slash" : "flag.fill"
                )
            }
            .tint(priority == .none ? .secondary : priority.color)
        }
    }
}
