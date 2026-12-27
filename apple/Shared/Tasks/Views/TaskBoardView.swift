// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.
//
// Kanban of a project's tasks: Pendiente ·
// En curso · Finalizado. Shared so iPad and iPhone can reuse it;
// the host brings the store, which tasks to show and the project's areas.

import SwiftUI

extension TaskStatus {
    /// Board columns, left to right.
    static let boardColumns: [TaskStatus] = [.pending, .inProgress, .done]

    var boardTitle: String {
        switch self {
        case .pending: L10n.taskBoardColumnPending
        case .inProgress: L10n.taskBoardColumnInProgress
        case .done: L10n.taskBoardColumnDone
        }
    }
}

struct TaskBoardView: View {
    let store: TaskStore
    let scope: TaskBoardScope
    /// Areas of the project (its tasks' and its sessions' defaults), for the
    /// area menus.
    let areas: [String]
    /// The spelling a typed area already has in the project. By default it is
    /// matched against `areas`, which come from the same sources.
    var resolveArea: ((String) -> String?)?
    /// Area of the tasks added while the board shows every area: a session's
    /// default one, nil (general) on the project's main session.
    var defaultArea: String?

    @State private var newTaskTitle = ""
    @State private var targetedColumn: TaskStatus?
    @State private var targetedCard: UUID?
    @State private var areaPromptTaskId: UUID?
    @State private var newAreaName = ""
    @FocusState private var isAddFocused: Bool
    #if os(iOS)
    @Environment(\.horizontalSizeClass) private var horizontalSizeClass
    @State private var compactStatus: TaskStatus = .pending
    #endif

    #if os(iOS)
    // Lets a portrait iPad show the three columns without scrolling.
    private static let minColumnWidth: CGFloat = 180
    #else
    private static let minColumnWidth: CGFloat = 220
    #endif
    private static let columnSpacing: CGFloat = 10

    /// The area shown, and whether its finished tasks are still to come.
    private struct FinishedNeed: Equatable {
        let scope: TaskBoardScope
        let isLacking: Bool
    }

    var body: some View {
        layout
            .onChange(of: FinishedNeed(scope: scope, isLacking: store.lacksFinished(in: scope)), initial: true) { _, need in
                if need.isLacking { store.showFirstFinished(in: need.scope) }
            }
            .alert(L10n.taskBoardNewAreaTitle, isPresented: Binding(
                get: { areaPromptTaskId != nil },
                set: { if !$0 { areaPromptTaskId = nil } }
            )) {
                TextField(L10n.taskBoardNewAreaPlaceholder, text: $newAreaName)
                Button(L10n.cancel, role: .cancel) { newAreaName = "" }
                Button(L10n.create) {
                    if let id = areaPromptTaskId, let area = resolve(newAreaName) {
                        store.setArea(id, area: area)
                    }
                    newAreaName = ""
                }
            } message: {
                Text(L10n.taskBoardNewAreaMessage)
            }
    }

    @ViewBuilder
    private var layout: some View {
        #if os(iOS)
        if horizontalSizeClass == .compact {
            compactBoard
        } else {
            columnsBoard
        }
        #else
        columnsBoard
        #endif
    }

    private var columnsBoard: some View {
        GeometryReader { geo in
            let columns = CGFloat(TaskStatus.boardColumns.count)
            let available = geo.size.width - Self.columnSpacing * (columns - 1)
            let width = max(Self.minColumnWidth, available / columns)
            ScrollView(.horizontal) {
                HStack(alignment: .top, spacing: Self.columnSpacing) {
                    ForEach(TaskStatus.boardColumns, id: \.self) { status in
                        column(status)
                            .frame(width: width)
                    }
                }
                .frame(height: geo.size.height)
            }
            .scrollDisabled(width * columns <= available + 0.5)
        }
    }

    // MARK: - Columns

    private func tasks(in status: TaskStatus) -> [TaskItem] {
        store.tasks(withStatus: status).filter { scope.includes(area: $0.area) }
    }

    /// A column's count, with the finished tasks not loaded; nil while the list is not: no tasks
    /// to show is not «0».
    private func count(_ tasks: [TaskItem], in status: TaskStatus) -> Int? {
        guard store.isLoaded else { return nil }
        return tasks.count + (status == .done ? store.moreFinished(in: scope) : 0)
    }

    /// The end of «Finalizado» while the engine has more finished tasks than the board.
    @ViewBuilder
    private func moreFinished(_ status: TaskStatus) -> some View {
        if status == .done, store.moreFinished(in: scope) > 0 {
            Group {
                if store.isLoadingMore {
                    ProgressView()
                        .controlSize(.small)
                } else {
                    Button(L10n.taskBoardShowMore) { store.showMoreFinished(in: scope) }
                        .buttonStyle(.borderless)
                        .font(.callout)
                }
            }
            .frame(maxWidth: .infinity)
            .padding(.vertical, 4)
        }
    }

    private func column(_ status: TaskStatus) -> some View {
        let items = tasks(in: status)
        let isTargeted = targetedColumn == status
        return VStack(spacing: 0) {
            columnHeader(status, count: count(items, in: status))
            ScrollView {
                LazyVStack(spacing: 8) {
                    ForEach(items) { task in
                        card(task)
                    }
                    moreFinished(status)
                }
                .padding(8)
            }
            if status == .pending {
                addField
                    .padding(8)
            }
        }
        .background(RoundedRectangle(cornerRadius: 10).fill(Color.primary.opacity(isTargeted ? 0.08 : 0.04)))
        .overlay(
            RoundedRectangle(cornerRadius: 10)
                .strokeBorder(Color.accentColor.opacity(isTargeted ? 0.6 : 0), lineWidth: 1.5)
        )
        .contentShape(RoundedRectangle(cornerRadius: 10))
        .dropDestination(for: String.self) { ids, _ in
            drop(ids, into: status)
        } isTargeted: { targeted in
            if targeted {
                targetedColumn = status
            } else if targetedColumn == status {
                targetedColumn = nil
            }
        }
    }

    private func columnHeader(_ status: TaskStatus, count: Int?) -> some View {
        HStack(spacing: 6) {
            Image(systemName: status.icon)
                .font(.caption)
                .foregroundStyle(status.color)
            Text(status.boardTitle)
                .font(.subheadline.weight(.semibold))
                .lineLimit(1)
            if let count {
                Text("\(count)")
                    .font(.caption)
                    .foregroundStyle(.secondary)
            }
            Spacer(minLength: 4)
        }
        .padding(.horizontal, 12)
        .padding(.top, 10)
        .padding(.bottom, 2)
    }

    @ViewBuilder
    private func card(_ task: TaskItem) -> some View {
        let card = TaskCardView(
            task: task,
            store: store,
            areas: areas,
            showsAreaChip: task.area.map(scope.showsChip(for:)) ?? false,
            resolveArea: resolve,
            onNewArea: { areaPromptTaskId = task.id }
        )
        if task.status == .pending {
            // Dropping on a pending card puts the dragged one right above it:
            // manual order only exists in this column.
            card
                .overlay(alignment: .top) {
                    if targetedCard == task.id {
                        Capsule()
                            .fill(Color.accentColor)
                            .frame(height: 3)
                            .offset(y: -6)
                    }
                }
                .dropDestination(for: String.self) { ids, _ in
                    drop(ids, into: .pending, before: task.id)
                } isTargeted: { targeted in
                    if targeted {
                        targetedCard = task.id
                    } else if targetedCard == task.id {
                        targetedCard = nil
                    }
                }
        } else {
            card
        }
    }

    // MARK: - Compact (iPhone)

    #if os(iOS)
    /// One column at a time: three don't fit a phone, nor a narrow iPad split.
    private var compactBoard: some View {
        let items = tasks(in: compactStatus)
        return VStack(spacing: 8) {
            columnPicker
            // A List, not the board's stack, for the swipe actions.
            List {
                ForEach(items) { task in
                    card(task)
                        .listRowInsets(EdgeInsets(top: 4, leading: 8, bottom: 4, trailing: 8))
                        .listRowSeparator(.hidden)
                        .listRowBackground(Color.clear)
                        .swipeActions(edge: .leading, allowsFullSwipe: true) {
                            if let next = nextColumn(after: task.status) {
                                Button {
                                    withAnimation { store.setStatus(task.id, status: next) }
                                } label: {
                                    Label(next.boardTitle, systemImage: next.icon)
                                }
                                .tint(next.color)
                            }
                        }
                        .swipeActions(edge: .trailing) {
                            Button(role: .destructive) {
                                withAnimation { store.deleteTask(task.id) }
                            } label: {
                                Label(L10n.tasksDeleteTask, systemImage: "trash")
                            }
                        }
                }
                moreFinished(compactStatus)
                    .listRowSeparator(.hidden)
                    .listRowBackground(Color.clear)
            }
            .listStyle(.plain)
            .scrollContentBackground(.hidden)
            .background(RoundedRectangle(cornerRadius: 10).fill(Color.primary.opacity(0.04)))
            .clipShape(RoundedRectangle(cornerRadius: 10))
            addField
        }
    }

    /// Segmented control with each column's count. Hand-made: the system one
    /// truncates «Finalizado 300» at phone width. Its segments also take drops,
    /// so a card can still be dragged to another column.
    private var columnPicker: some View {
        HStack(spacing: 2) {
            ForEach(TaskStatus.boardColumns, id: \.self) { status in
                let isSelected = compactStatus == status
                let isTargeted = targetedColumn == status
                let count = count(tasks(in: status), in: status).map(String.init)
                Button {
                    compactStatus = status
                } label: {
                    VStack(spacing: 1) {
                        Text(count ?? "–")
                            .font(.subheadline.weight(.semibold).monospacedDigit())
                            .foregroundStyle(isSelected ? status.color : Color.secondary)
                        Text(status.boardTitle)
                            .font(.caption2)
                            .lineLimit(1)
                            .minimumScaleFactor(0.75)
                            .foregroundStyle(isSelected ? Color.primary : Color.secondary)
                    }
                    .frame(maxWidth: .infinity)
                    .padding(.vertical, 5)
                    .background(RoundedRectangle(cornerRadius: 7).fill(Color.accentColor.opacity(isSelected ? 0.15 : 0)))
                    .overlay(
                        RoundedRectangle(cornerRadius: 7)
                            .strokeBorder(Color.accentColor.opacity(isTargeted ? 0.6 : 0), lineWidth: 1.5)
                    )
                    .contentShape(Rectangle())
                }
                .buttonStyle(.plain)
                .accessibilityLabel(status.boardTitle)
                .accessibilityValue(Text(count ?? ""))
                .accessibilityAddTraits(isSelected ? .isSelected : [])
                .dropDestination(for: String.self) { ids, _ in
                    drop(ids, into: status)
                } isTargeted: { targeted in
                    if targeted {
                        targetedColumn = status
                    } else if targetedColumn == status {
                        targetedColumn = nil
                    }
                }
            }
        }
        .padding(2)
        .background(RoundedRectangle(cornerRadius: 9).fill(Color.primary.opacity(0.06)))
    }

    private func nextColumn(after status: TaskStatus) -> TaskStatus? {
        guard let index = TaskStatus.boardColumns.firstIndex(of: status),
              index + 1 < TaskStatus.boardColumns.count else { return nil }
        return TaskStatus.boardColumns[index + 1]
    }
    #endif

    // MARK: - Add

    private var addField: some View {
        HStack(spacing: 6) {
            Image(systemName: "plus")
                .font(.caption.weight(.semibold))
                .foregroundStyle(isAddFocused ? Color.accentColor : Color.secondary)
            TextField(L10n.tasksNewPlaceholder, text: $newTaskTitle)
                .textFieldStyle(.plain)
                .font(.callout)
                .focused($isAddFocused)
                .onSubmit(addTask)
        }
        .padding(.horizontal, 10)
        .padding(.vertical, 8)
        .background(RoundedRectangle(cornerRadius: 7).fill(Color.primary.opacity(0.05)))
        .contentShape(Rectangle())
        .onTapGesture { isAddFocused = true }
    }

    private func addTask() {
        let title = newTaskTitle.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !title.isEmpty else { return }
        withAnimation {
            _ = store.addTask(title: title, area: newTaskArea)
        }
        newTaskTitle = ""
        isAddFocused = true
        #if os(iOS)
        // On a phone the new task would land in a column out of sight.
        compactStatus = .pending
        #endif
    }

    // MARK: - Actions

    private func drop(_ ids: [String], into status: TaskStatus, before target: UUID? = nil) -> Bool {
        let moved = ids.compactMap(UUID.init(uuidString:)).filter { id in store.tasks.contains { $0.id == id } }
        guard !moved.isEmpty else { return false }
        withAnimation {
            for id in moved {
                store.setStatus(id, status: status)
            }
            if status == .pending, let target {
                for id in moved where id != target {
                    movePending(id, before: target)
                }
            }
        }
        return true
    }

    /// Works on the whole pending list, so hidden tasks of other areas don't
    /// shift the indexes.
    private func movePending(_ id: UUID, before target: UUID) {
        let pending = store.pendingTasks(in: .all)
        guard let from = pending.firstIndex(where: { $0.id == id }),
              let to = pending.firstIndex(where: { $0.id == target }) else { return }
        // `movePendingTasks` inserts at `destination` once the source is removed.
        store.movePendingTasks(from: IndexSet(integer: from), to: from < to ? to - 1 : to, in: .all)
    }

    private var newTaskArea: String? {
        switch scope {
        case .all: defaultArea
        case .area(let area): area
        }
    }

    private func resolve(_ typed: String) -> String? {
        guard let area = TaskItem.normalizedArea(typed) else { return nil }
        if let resolveArea { return resolveArea(area) }
        return areas.first { TaskItem.sameArea($0, area) } ?? area
    }
}

// MARK: - Areas

/// An area's label in its own stable color.
struct TaskAreaChip: View {
    let area: String

    var body: some View {
        let color = Self.color(for: area)
        Text(area)
            .font(.caption2.weight(.medium))
            .lineLimit(1)
            .padding(.horizontal, 6)
            .padding(.vertical, 2)
            .foregroundStyle(color)
            .background(Capsule().fill(color.opacity(0.15)))
    }

    private static let palette: [Color] = [.blue, .green, .orange, .pink, .purple, .teal, .indigo, .brown, .mint, .cyan]

    /// FNV-1a of the lowercased label: `hashValue` is seeded per launch, and an
    /// area must keep its color.
    static func color(for area: String) -> Color {
        var hash: UInt64 = 0xcbf2_9ce4_8422_2325
        for byte in area.lowercased().utf8 {
            hash ^= UInt64(byte)
            hash = hash &* 0x0000_0100_0000_01b3
        }
        return palette[Int(hash % UInt64(palette.count))]
    }
}

/// Items of an area menu: none, the project's areas and "New…", which the
/// host answers by asking for a name.
struct TaskAreaMenuItems: View {
    let areas: [String]
    let current: String?
    let onSelect: (String?) -> Void
    let onNew: () -> Void

    var body: some View {
        item(L10n.taskBoardNoArea, isSelected: current == nil) { onSelect(nil) }
        if !areas.isEmpty {
            Divider()
        }
        ForEach(areas, id: \.self) { area in
            item(area, isSelected: TaskItem.sameArea(current, area)) { onSelect(area) }
        }
        Divider()
        Button(L10n.taskBoardNewArea, action: onNew)
    }

    @ViewBuilder
    private func item(_ title: String, isSelected: Bool, action: @escaping () -> Void) -> some View {
        Button(action: action) {
            if isSelected {
                Label(title, systemImage: "checkmark")
            } else {
                Text(title)
            }
        }
    }
}

/// Area filter of the project board: Todas · General · each area.
struct TaskAreaFilterBar: View {
    let areas: [String]
    @Binding var selection: TaskBoardScope

    var body: some View {
        ScrollView(.horizontal, showsIndicators: false) {
            HStack(spacing: 6) {
                chip(L10n.taskBoardFilterAll, color: .accentColor, scope: .all)
                chip(L10n.taskBoardFilterGeneral, color: .secondary, scope: .area(nil))
                ForEach(areas, id: \.self) { area in
                    chip(area, color: TaskAreaChip.color(for: area), scope: .area(area))
                }
            }
        }
    }

    private func chip(_ title: String, color: Color, scope: TaskBoardScope) -> some View {
        let isSelected = selection.isSelected(scope)
        return Button {
            selection = scope
        } label: {
            Text(title)
                .font(.callout)
                .lineLimit(1)
                .padding(.horizontal, 10)
                .padding(.vertical, 4)
                .foregroundStyle(isSelected ? color : Color.primary)
                .background(Capsule().fill(isSelected ? color.opacity(0.18) : Color.primary.opacity(0.05)))
                .overlay(Capsule().strokeBorder(isSelected ? color.opacity(0.6) : Color.clear))
                .contentShape(Capsule())
        }
        .buttonStyle(.plain)
    }
}
