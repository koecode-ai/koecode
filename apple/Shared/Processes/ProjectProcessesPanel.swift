// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.
//
// Processes panel docked at the bottom of a session, in the style of an IDE
// run tool window: one tab per process, a column
// of actions for the selected one, and its output filling the rest. The same
// view on macOS and iOS; each platform brings its actions and its terminal.

import SwiftUI
#if os(macOS)
import AppKit
#endif

/// What the processes UI can do; the engine runs it.
struct ProjectProcessActions {
    var start: (UUID) -> Void
    var stop: (UUID) -> Void
    var restart: (UUID) -> Void
    var remove: (UUID) -> Void
    /// Returns the error to show in the editor, or nil when accepted.
    var save: (ProjectProcess) -> String?
    var openURL: (String) -> Void
    /// False while iOS is disconnected from the engine.
    var isEnabled = true
}

struct ProjectProcessesPanel<Output: View>: View {
    let processes: [ProjectProcessSummary]
    @Binding var selection: UUID?
    @Binding var actionError: String?
    let actions: ProjectProcessActions
    /// Nil: always open and filling the available height (iPhone sheet).
    var isExpanded: Binding<Bool>? = nil
    /// Height of the open panel, changed by dragging its top edge.
    var height: Binding<Double>? = nil
    /// Output of a process that has run at least once since the Mac started.
    @ViewBuilder let output: (ProjectProcessSummary) -> Output

    @State private var editing: ProjectProcess?
    @State private var deleting: ProjectProcessSummary?
    /// Vertical drag of the top edge in progress. The live height stays here
    /// so the bound height (an `@AppStorage` of the window on macOS) is only
    /// written on release instead of re-running its owner on every tick.
    @GestureState private var dragTranslation: Double = 0

    private static var minHeight: Double { 120 }
    private static var maxHeight: Double { 700 }

    private var expanded: Bool { isExpanded?.wrappedValue ?? true }
    private var selected: ProjectProcessSummary? { processes.first { $0.id == selection } }

    var body: some View {
        content
            .onAppear(perform: normalizeSelection)
            .onChange(of: processes.map(\.id)) { _, _ in normalizeSelection() }
            .sheet(item: $editing, content: editor)
            .confirmationDialog(
                deleting.map { L10n.processDeleteConfirm(name: $0.name) } ?? "",
                isPresented: isDeleting,
                titleVisibility: .visible
            ) {
                Button(L10n.delete, role: .destructive) {
                    if let process = deleting { actions.remove(process.id) }
                }
                Button(L10n.cancel, role: .cancel) {}
            }
            .alert(L10n.planActionFailed, isPresented: hasActionError) {
                Button(L10n.close) {}
            } message: {
                Text(actionError ?? "")
            }
    }

    private var content: some View {
        VStack(spacing: 0) {
            topEdge
            tabBar
            if expanded {
                Divider()
                mainArea(height: height.map { CGFloat(draggedHeight($0.wrappedValue, translation: dragTranslation)) })
            }
        }
    }

    @ViewBuilder
    private func mainArea(height: CGFloat?) -> some View {
        let main = HStack(spacing: 0) {
            if let selected {
                toolbar(selected)
                Divider()
            }
            selectedOutput
        }
        if let height {
            main.frame(height: height)
        } else {
            main.frame(maxHeight: .infinity)
        }
    }

    // MARK: - Top edge (resize)

    @ViewBuilder
    private var topEdge: some View {
        if let height, expanded {
            Divider()
                #if os(macOS)
                .frame(height: SessionSplit.dragArea)
                #endif
                .overlay {
                    Color.clear
                        #if !os(macOS)
                        .frame(height: 8)
                        #endif
                        .contentShape(Rectangle())
                        #if os(macOS)
                        .modifier(DividerPointer(axis: .vertical))
                        #endif
                        .gesture(
                            DragGesture(minimumDistance: 1, coordinateSpace: .global)
                                .updating($dragTranslation) { value, state, _ in
                                    state = value.translation.height
                                }
                                .onEnded { value in
                                    height.wrappedValue = draggedHeight(height.wrappedValue, translation: value.translation.height)
                                }
                        )
                }
                .zIndex(1)
        } else if isExpanded != nil {
            Divider()
        }
    }

    private func draggedHeight(_ start: Double, translation: Double) -> Double {
        min(max(start - translation, Self.minHeight), Self.maxHeight)
    }

    // MARK: - Tabs

    private var tabBar: some View {
        HStack(spacing: 6) {
            Button(action: toggleExpanded) {
                Label(L10n.projectTabProcesses, systemImage: "play.rectangle")
                    .font(.system(size: 11, weight: .semibold))
                    .foregroundStyle(.secondary)
                    .contentShape(Rectangle())
            }
            .buttonStyle(.plain)
            .disabled(isExpanded == nil)

            SlidingRow {
                HStack(spacing: 2) {
                    ForEach(processes) { process in
                        tab(process)
                    }
                    Button {
                        editing = ProjectProcess(name: "", command: "")
                    } label: {
                        Image(systemName: "plus")
                            .font(.system(size: 11, weight: .medium))
                            .frame(width: 24, height: 22)
                            .contentShape(Rectangle())
                    }
                    .buttonStyle(.plain)
                    .foregroundStyle(.secondary)
                    .disabled(!actions.isEnabled)
                    .help(L10n.processAdd)
                }
            }

            if isExpanded != nil {
                Button(action: toggleExpanded) {
                    Image(systemName: expanded ? "chevron.down" : "chevron.up")
                        .font(.system(size: 10, weight: .semibold))
                        .frame(width: 24, height: 22)
                        .contentShape(Rectangle())
                }
                .buttonStyle(.plain)
                .foregroundStyle(.secondary)
            }
        }
        .padding(.horizontal, 8)
        .frame(height: 30)
    }

    private func tab(_ process: ProjectProcessSummary) -> some View {
        let isSelected = process.id == selection
        return Button {
            selection = process.id
            if let isExpanded, !isExpanded.wrappedValue { isExpanded.wrappedValue = true }
        } label: {
            HStack(spacing: 6) {
                Circle()
                    .fill(ProjectProcessStateStyle.color(process.state))
                    .frame(width: 7, height: 7)
                Text(process.name)
                    .font(.system(size: 11, weight: isSelected ? .semibold : .regular))
                    .foregroundStyle(process.state.isFailure ? Color.red : (isSelected ? Color.primary : Color.secondary))
                    .lineLimit(1)
            }
            .padding(.horizontal, 10)
            .frame(height: 22)
            .background(RoundedRectangle(cornerRadius: 5).fill(isSelected && expanded ? Color.primary.opacity(0.09) : Color.clear))
            .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .help(L10n.processState(process.state))
        .contextMenu {
            if process.state.isAlive {
                Button(L10n.processStop) { actions.stop(process.id) }
                Button(L10n.processRestart) { actions.restart(process.id) }
            } else {
                Button(L10n.processStart) { actions.start(process.id) }
            }
            Divider()
            Button(L10n.processEdit) { editing = process.definition }
            Button(L10n.delete, role: .destructive) { deleting = process }
        }
    }

    // MARK: - Toolbar

    private func toolbar(_ process: ProjectProcessSummary) -> some View {
        VStack(spacing: 4) {
            if process.state.isAlive {
                toolButton("stop.fill", L10n.processStop, disabled: process.state == .stopping) { actions.stop(process.id) }
                toolButton("arrow.clockwise", L10n.processRestart, disabled: process.state == .stopping) { actions.restart(process.id) }
            } else {
                toolButton("play.fill", L10n.processStart) { actions.start(process.id) }
            }
            if let url = process.url {
                toolButton("safari", L10n.processOpenUrl, needsMac: false) { actions.openURL(url) }
            }
            Divider().frame(width: 18)
            toolButton("pencil", L10n.processEdit) { editing = process.definition }
            toolButton("trash", L10n.delete) { deleting = process }
            Spacer(minLength: 0)
        }
        .padding(.vertical, 6)
        .frame(width: 34)
    }

    private func toolButton(_ symbol: String, _ help: String, disabled: Bool = false, needsMac: Bool = true, action: @escaping () -> Void) -> some View {
        Button(action: action) {
            Image(systemName: symbol)
                .font(.system(size: 12))
                .frame(width: 26, height: 24)
                .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .foregroundStyle(.secondary)
        .disabled(disabled || (needsMac && !actions.isEnabled))
        .help(help)
    }

    // MARK: - Output

    @ViewBuilder
    private var selectedOutput: some View {
        if processes.isEmpty {
            placeholder {
                Text(L10n.processesEmpty)
                    .foregroundStyle(.secondary)
                    .multilineTextAlignment(.center)
                    .frame(maxWidth: 420)
            }
        } else if let process = selected {
            if process.state == .idle {
                placeholder {
                    Button {
                        actions.start(process.id)
                    } label: {
                        Label(L10n.processStart, systemImage: "play.fill")
                    }
                    .disabled(!actions.isEnabled)
                }
            } else {
                output(process)
                    .id(process.id)
                    .padding(.leading, 6)
                    .frame(maxWidth: .infinity, maxHeight: .infinity)
                    .background(Color(red: 0.102, green: 0.102, blue: 0.118))
            }
        } else {
            placeholder { Text(L10n.processesSelectHint).foregroundStyle(.secondary) }
        }
    }

    private func placeholder<Content: View>(@ViewBuilder _ content: () -> Content) -> some View {
        content()
            .padding()
            .frame(maxWidth: .infinity, maxHeight: .infinity)
    }

    // MARK: - Helpers

    private var isDeleting: Binding<Bool> {
        Binding(get: { deleting != nil }, set: { if !$0 { deleting = nil } })
    }

    private var hasActionError: Binding<Bool> {
        Binding(get: { actionError != nil }, set: { if !$0 { actionError = nil } })
    }

    private func toggleExpanded() {
        guard let isExpanded else { return }
        isExpanded.wrappedValue.toggle()
    }

    private func normalizeSelection() {
        if let selection, processes.contains(where: { $0.id == selection }) { return }
        selection = processes.first(where: { $0.state.isAlive })?.id ?? processes.first?.id
    }

    private func editor(for process: ProjectProcess) -> ProjectProcessEditorSheet {
        ProjectProcessEditorSheet(
            process: process,
            isNew: !processes.contains(where: { $0.id == process.id }),
            save: submit
        )
    }

    private func submit(_ process: ProjectProcess) -> String? {
        if let error = Self.validate(process, among: processes) { return error }
        if let error = actions.save(process) { return error }
        selection = process.id
        isExpanded?.wrappedValue = true
        return nil
    }

    /// Checks done before saving on both platforms, so iOS can answer without
    /// a round trip to the engine.
    static func validate(_ process: ProjectProcess, among processes: [ProjectProcessSummary]) -> String? {
        let name = process.name.trimmingCharacters(in: .whitespacesAndNewlines)
        if name.isEmpty { return ProjectProcessError.nameRequired.localizedMessage }
        if process.command.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty {
            return ProjectProcessError.commandRequired.localizedMessage
        }
        if processes.contains(where: { $0.id != process.id && $0.name.caseInsensitiveCompare(name) == .orderedSame }) {
            return ProjectProcessError.nameTaken(name).localizedMessage
        }
        return nil
    }
}

// MARK: - Editor

struct ProjectProcessEditorSheet: View {
    @State var process: ProjectProcess
    let isNew: Bool
    /// Returns the error to show, or nil when saved.
    let save: (ProjectProcess) -> String?

    @Environment(\.dismiss) private var dismiss
    @State private var error: String?

    var body: some View {
        #if os(macOS)
        VStack(alignment: .leading, spacing: 16) {
            Text(title)
                .font(.title3.weight(.semibold))
            fields
                .formStyle(.columns)
            errorText
            HStack {
                Spacer()
                Button(L10n.cancel) { dismiss() }
                    .keyboardShortcut(.cancelAction)
                Button(L10n.save, action: submit)
                    .keyboardShortcut(.defaultAction)
            }
        }
        .padding(20)
        .frame(width: 480)
        #else
        NavigationStack {
            fields
                .safeAreaInset(edge: .bottom) { errorText.padding() }
                .navigationTitle(title)
                .navigationBarTitleDisplayMode(.inline)
                .toolbar {
                    ToolbarItem(placement: .cancellationAction) {
                        Button(L10n.cancel) { dismiss() }
                    }
                    ToolbarItem(placement: .confirmationAction) {
                        Button(L10n.save, action: submit)
                    }
                }
        }
        #endif
    }

    private var title: String { isNew ? L10n.processAdd : L10n.processEdit }

    private var fields: some View {
        Form {
            TextField(L10n.processFieldName, text: $process.name, prompt: Text(L10n.processNamePlaceholder))
            TextField(L10n.processFieldCommand, text: $process.command, prompt: Text(L10n.processCommandPlaceholder))
                .font(.system(.body, design: .monospaced))
                .autocorrectionDisabled()
            #if os(iOS)
                .textInputAutocapitalization(.never)
            #endif
            TextField(L10n.processFieldFolder, text: optional(\.folder), prompt: Text(L10n.processFolderPlaceholder))
                .autocorrectionDisabled()
            #if os(iOS)
                .textInputAutocapitalization(.never)
            #endif
            TextField(L10n.processFieldUrl, text: optional(\.url), prompt: Text(L10n.processUrlPlaceholder))
                .autocorrectionDisabled()
            #if os(iOS)
                .keyboardType(.URL)
                .textInputAutocapitalization(.never)
            #endif
        }
    }

    @ViewBuilder
    private var errorText: some View {
        if let error {
            Text(error)
                .font(.callout)
                .foregroundStyle(.red)
        }
    }

    private func submit() {
        error = save(process)
        if error == nil { dismiss() }
    }

    private func optional(_ keyPath: WritableKeyPath<ProjectProcess, String?>) -> Binding<String> {
        Binding(
            get: { process[keyPath: keyPath] ?? "" },
            set: { process[keyPath: keyPath] = $0 }
        )
    }
}
