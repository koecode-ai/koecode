// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import KoeWire
import SwiftUI

struct UserMCPServersSection: View {
    let current: SettingsEngine
    let engines: [SettingsEngine]
    @Binding var selection: String
    let source: EngineUserMCPServers?
    var remedy: String?
    @Environment(\.scenePhase) private var phase
    @State private var editor: MCPEditorRequest?
    @State private var adding = false
    @State private var restarting = false
    @State private var error: String?

    private var title: String {
        L10n.settingsEngineTitle(section: L10n.mcpServersTitle,
                                 engine: current.context(count: engines.count) ?? current.name)
    }

    var body: some View {
        Form {
            SettingsEnginePicker(engines: engines, selection: $selection, showUnavailable: true)
            if let error { Text(error).foregroundStyle(.red) }
            if current.state.isConnected, let source {
                if source.status == .ready {
                    if !source.pending.isEmpty { pending(source) }
                    servers(source)
                        .disabled(source.isWorking)
                        .sheet(item: $editor) { request in
                            MCPServerEditorSheet(request: request, save: { name, definition in
                                try await source.save(name: name, definition: definition, original: request.original)
                            }, parse: source.parse, remove: { try await source.remove(request.name) })
                        }
                        .sheet(isPresented: $adding) { MCPImportSheet(source: source) }
                } else if error == nil { ProgressView() }
            } else if case .offline = current.state, engines.count > 1 {
                unavailable(remedy ?? L10n.engineRemedyUnreachable)
            } else { unavailable(current.state.text) }
        }
        .formStyle(.grouped)
        .scrollContentBackground(.hidden)
        .task(id: source?.pending.isEmpty) {
            guard let source else { return }
            while !source.pending.isEmpty && !Task.isCancelled {
                try? await Task.sleep(for: .seconds(5))
                guard !Task.isCancelled, phase == .active, !source.isWorking else { continue }
                do { try await source.load() }
                catch { self.error = error.mcpMessage; return }
            }
        }
        .task(id: phase) {
            guard phase != .background, let source, current.state.isConnected else { return }
            guard !source.isWorking else { return }
            do { try await source.load(); error = nil }
            catch { self.error = error.mcpMessage }
        }
    }

    private func unavailable(_ reason: String) -> some View {
        Section { Text(reason).foregroundStyle(.secondary) } header: {
            Label(title, systemImage: "powerplug")
        }
    }

    private func pending(_ source: EngineUserMCPServers) -> some View {
        Section {
            VStack(alignment: .leading, spacing: 4) {
                Text(L10n.mcpPendingTitle)
                Text(L10n.mcpPendingDetail).foregroundStyle(.secondary)
                if source.pending.count > source.readyToRestart.count {
                    Text(L10n.mcpPendingBusy).foregroundStyle(.orange)
                }
            }
            Button(L10n.mcpPendingAction) { restarting = true }
                .disabled(source.readyToRestart.isEmpty || source.isWorking)
                .confirmationDialog(L10n.mcpPendingQuestion, isPresented: $restarting, titleVisibility: .visible) {
                    Button(L10n.mcpPendingRestart) { run { try await source.restart() } }
                    Button(L10n.cancel, role: .cancel) {}
                } message: { Text(L10n.mcpPendingBusy) }
        } header: { Label(L10n.mcpPending, systemImage: "arrow.clockwise") }
    }

    private var usesRowEditor: Bool {
        #if os(iOS)
        UIDevice.current.userInterfaceIdiom == .phone
        #else
        false
        #endif
    }

    private func serverLabel(_ row: McpServer, definition: MCPServerDefinition) -> some View {
        VStack(alignment: .leading, spacing: 3) {
            Text(row.name)
            Text(definition.summary)
                .font(.callout.monospaced())
                .foregroundStyle(.secondary)
                .lineLimit(usesRowEditor ? 1 : nil)
                .truncationMode(.middle)
                .fixedSize(horizontal: false, vertical: true)
            if row.missingValues?.isEmpty == false {
                Text(L10n.mcpMissingValue).font(.callout).foregroundStyle(.orange)
            }
            if let agents = row.agentsSkipping, !agents.isEmpty {
                Text(L10n.mcpAgentsSkipping(agents, transport: definition.transport))
                    .font(.callout).foregroundStyle(.orange).fixedSize(horizontal: false, vertical: true)
            }
        }
    }

    private func servers(_ source: EngineUserMCPServers) -> some View {
        Section {
            HStack {
                VStack(alignment: .leading) {
                    Text(L10n.appName)
                    Text(L10n.mcpBuiltinServices).font(.callout).foregroundStyle(.secondary)
                }
                Spacer()
                Text(L10n.mcpBuiltinActive).foregroundStyle(.secondary).fixedSize()
            }
            ForEach(source.rows, id: \.name) { row in
                let definition = EngineMCPConfigWire.definition(row.definition)
                let edit = {
                    editor = MCPEditorRequest(destination: .user, name: row.name, definition: definition,
                                              original: row.name, focusKey: row.missingValues?.first)
                }
                HStack {
                    if usesRowEditor {
                        Button(action: edit) {
                            HStack {
                                serverLabel(row, definition: definition)
                                Spacer(minLength: 4)
                                Image(systemName: "chevron.forward")
                                    .font(.footnote.weight(.semibold)).foregroundStyle(.tertiary)
                            }
                            .contentShape(Rectangle())
                        }
                        .buttonStyle(.plain)
                        .accessibilityHint(L10n.mcpGlobalEdit)
                    } else {
                        serverLabel(row, definition: definition)
                        Spacer()
                        Button(L10n.mcpGlobalEdit, action: edit)
                            .fixedSize()
                            #if os(iOS)
                            .buttonStyle(.borderless)
                            #endif
                    }
                    Toggle(row.name, isOn: Binding(get: { row.enabled }, set: { _ in
                        run { try await source.toggle(row) }
                    })).labelsHidden().toggleStyle(.switch).fixedSize()
                }
            }
            Button(L10n.mcpGlobalAdd, systemImage: "plus") { adding = true }
                .buttonStyle(.borderless)
        } header: { Label(title, systemImage: "powerplug") }
          footer: { Text(L10n.mcpGlobalFooter) }
    }

    private func run(_ action: @escaping () async throws -> Void) {
        error = nil
        Task {
            do { try await action() }
            catch { self.error = error.mcpMessage }
        }
    }
}

struct MCPImportSheet: View {
    let source: EngineUserMCPServers
    @Environment(\.dismiss) private var dismiss
    @State var text = ""
    @State var choices: [McpServer] = []
    @State var added = Set<String>()
    @State var selected: McpServer?
    @State var error: String?
    @State private var working = false

    var body: some View {
        if let selected {
            let request = MCPEditorRequest(destination: .user, name: selected.name,
                                           definition: EngineMCPConfigWire.definition(selected.definition))
            MCPServerEditorSheet(request: request, save: { name, definition in
                try await source.save(name: name, definition: definition, original: nil)
                added.insert(selected.name)
            }, parse: source.parse, finished: {
                if choices.count > 1 { self.selected = nil } else { dismiss() }
            })
        } else {
            MCPFormSheet(title: L10n.mcpImportTitle, cancelTitle: added.isEmpty ? L10n.cancel : L10n.done,
                         cancel: { dismiss() }, actionTitle: choices.isEmpty ? L10n.mcpImportNext : nil,
                         canConfirm: !text.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty,
                         confirm: preview) {
                Form {
                    if choices.isEmpty {
                        Section {
                            TextEditor(text: $text).font(.body.monospaced()).frame(minHeight: 140)
                                #if os(macOS)
                                .scrollContentBackground(.hidden)
                                .frame(maxWidth: .infinity)
                                #endif
                                .autocorrectionDisabled()
                                #if os(iOS)
                                .textInputAutocapitalization(.never)
                                #endif
                                .onChange(of: text) { error = nil }
                        } header: { Text(L10n.mcpImportText) } footer: { Text(L10n.mcpImportExample) }
                    } else {
                        Section(L10n.mcpImportChoose) {
                            ForEach(choices, id: \.name) { row in
                                Button { selected = row } label: {
                                    HStack {
                                        VStack(alignment: .leading) {
                                            Text(row.name)
                                            Text(EngineMCPConfigWire.definition(row.definition).summary)
                                                .font(.callout).foregroundStyle(.secondary)
                                        }
                                        Spacer()
                                        if added.contains(row.name) { Text(L10n.mcpImportAdded).foregroundStyle(.secondary) }
                                        else { Image(systemName: "chevron.forward").foregroundStyle(.tertiary) }
                                    }
                                    .contentShape(Rectangle())
                                }
                                .disabled(added.contains(row.name))
                                .buttonStyle(.plain)
                            }
                        }
                    }
                    if let error { Text(error).foregroundStyle(.red) }
                }
                .formStyle(.grouped)
            }
            .disabled(working)
            #if os(macOS)
            .frame(width: 540, height: 390)
            #endif
        }
    }

    private func preview() {
        working = true
        Task {
            defer { working = false }
            do {
                choices = try await source.parse(text)
                text = ""
                if choices.count == 1 { selected = choices.first }
            } catch { self.error = error.mcpMessage }
        }
    }
}

#if DEBUG
struct MCPSettingsDemo: View {
    let scene: String
    let source: EngineUserMCPServers
    let studio = SettingsEngine(id: UUID(), name: "Estudio", state: .connected)
    let laptop = SettingsEngine(id: UUID(), name: "Portátil", state: .offline(nil))
    let rows: [McpServer]

    init(scene: String) {
        self.scene = scene
        rows = [
            .init(name: "docs", origin: .user, definition: .init(type: .stdio, command: "npx", args: ["-y", "docs-mcp", "--local"]),
                  enabled: true, disabled: false, overrides: false),
            .init(name: "events", origin: .user, definition: .init(type: .sse, url: "https://events.example.com/sse"),
                  enabled: true, disabled: false, overrides: false, agentsSkipping: [.codex]),
            .init(name: "reports", origin: .user, definition: .init(type: .http, url: "https://reports.example.com/mcp",
                        headers: ["Token": ""]), enabled: false, disabled: false, overrides: false, missingValues: ["Token"])
        ]
        source = EngineUserMCPServers(engine: { throw CancellationError() })
        source.showForDemo(rows, pending: scene == "mcpPending")
    }

    var body: some View {
        let current = scene == "mcpOffline" ? laptop : studio
        #if os(iOS)
        UserMCPServersSection(current: current, engines: [studio, laptop],
                               selection: .constant(current.id.uuidString), source: source)
            .sheet(isPresented: .constant(showsSheet)) { sheet }
        #else
        if showsSheet { sheet }
        else {
            UserMCPServersSection(current: current, engines: [studio, laptop],
                                   selection: .constant(current.id.uuidString), source: source)
        }
        #endif
    }

    var isEditor: Bool { ["mcpEdit", "mcpDestination", "mcpRemove", "mcpReview"].contains(scene) }

    var showsSheet: Bool { !["mcpList", "mcpOffline", "mcpLegacy", "mcpPending"].contains(scene) }

    @ViewBuilder private var sheet: some View {
        switch scene {
        case "mcpEdit", "mcpDestination", "mcpRemove":
            let definition = MCPServerDefinition(transport: .http, url: "https://docs.example.com/mcp",
                                                  headers: [.init(key: "Token", value: "••••")])
            MCPServerEditorSheet(request: .init(destination: .user, name: "docs", definition: definition, original: "docs"),
                save: { _, _ in }, parse: { _ in [] }, remove: {}, demoDestination: scene == "mcpDestination",
                demoRemoval: scene == "mcpRemove")
        case "mcpMany", "mcpAdded":
            MCPImportSheet(source: source, choices: Array(rows.prefix(2)), added: scene == "mcpAdded" ? ["docs"] : [])
        case "mcpReview":
            MCPImportSheet(source: source, selected: rows.first)
        case "mcpError":
            MCPImportSheet(source: source, text: "{\"mcpServers\":", error: EngineText.display(
                TextType(code: "mcp_paste_invalid", text: "Invalid MCP configuration.")))
        default:
            MCPImportSheet(source: source)
        }
    }
}
#endif
