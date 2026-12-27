// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import KoeWire
import SwiftUI

#if os(macOS)
struct AgentsSettingsView: View {
    var mcp = false
    @Environment(MacOSServices.self) private var services
    @Environment(MacOpenPanels.self) private var manager
    @AppStorage("agentsSettingsEngine") private var saved = ""

    var body: some View {
        let hosts = services.macEngines
        let local = SettingsEngine(id: MacEngines.localKey, name: L10n.enginesThisComputer,
                                   state: manager.engineHost == nil ? .offline(nil) : .connected)
        let engines = [local] + hosts.remoteRows(localName: manager.actions.localEngineDisplayName).map {
            SettingsEngine(id: $0.id, name: $0.name, state: $0.state)
        }
        let current = SettingsEngine.selected(saved, in: engines) ?? local
        let remote = hosts.connection(for: current.id)
        let localHost = current.id == local.id ? manager.engineHost : nil
        let selection = Binding(get: { current.id.uuidString }, set: { saved = $0 })
        if mcp {
            UserMCPServersSection(current: current, engines: engines, selection: selection,
                                  source: current.id == local.id ? services.projectData.userMCPServers()
                                      : remote?.projectData.userMCPServers(), remedy: remote?.status.remedy)
                .id(current.id.uuidString + current.title)
        } else if current.state.isConnected, let catalog = localHost?.agentCatalog ?? remote?.agentCatalog,
           let settings = localHost?.agentSettings ?? remote?.agentSettings {
            AgentsEngineSettingsView(catalog: catalog, settings: settings, remote: remote,
                                     engines: engines, selection: selection)
                .id(current.id)
        } else {
            UnavailableAgentsView(current: current, engines: engines, selection: selection,
                                  remedy: remote?.status.remedy)
        }
    }
}

#endif

struct UnavailableAgentsView: View {
    let current: SettingsEngine
    let engines: [SettingsEngine]
    @Binding var selection: String
    var remedy: String?

    var body: some View {
        Form {
            SettingsEnginePicker(engines: engines, selection: $selection)
            Section {
                if case .offline = current.state, engines.count > 1 {
                    Text(remedy ?? L10n.engineRemedyUnreachable).foregroundStyle(.secondary)
                } else {
                    Text(current.state.text).foregroundStyle(.secondary)
                }
            } header: {
                Label(current.context(count: engines.count).map { L10n.agentsInEngine(engine: $0) } ?? L10n.agentsSettingsTitle,
                      systemImage: "sparkles")
            }
        }
        .formStyle(.grouped)
        .scrollContentBackground(.hidden)
    }
}

struct AgentsEngineSettingsView: View {
    let catalog: EngineAgentCatalog
    let settings: EngineAgentSettings
    var remote: HostConnection?
    var engines: [SettingsEngine] = []
    var selection: Binding<String> = .constant("")

    private var context: String? {
        SettingsEngine.selected(selection.wrappedValue, in: engines)?.context(count: engines.count)
    }

    @State var expanded: Set<String> = []
    @State private var notice: String?
    @State private var showsAddSheet = false
    @State private var unchanged = false
    @State private var checkError: String?

    /// Changes go only while the engine is connected; the page shows why otherwise.
    private var isConnected: Bool { catalog.status.isReady }
    private var agents: [CatalogAgent] { catalog.list.agents }

    var body: some View {
        overview
            .onChange(of: agents.map(\.id)) { _, ids in
                if !expanded.isSubset(of: ids) {
                    expanded.formIntersection(ids)
                    notice = L10n.agentGone
                }
            }
            .sheet(isPresented: $showsAddSheet) {
                AddAgentSheet(catalog: catalog, engine: context)
            }
    }

    private var overview: some View {
        let overview = AgentSettingsOverview(agents: agents, settings: settings.settings)
        return Form {
            SettingsEnginePicker(engines: engines, selection: selection)
            statusSection

            if catalog.list.isLoaded {
                agentsSection(detected: overview.sections.available,
                              title: context.map { L10n.agentsInEngine(engine: $0) } ?? L10n.agentsSettingsTitle)
                if !overview.sections.unavailable.isEmpty {
                    Section {
                        ForEach(overview.sections.unavailable) { row in agentRow(row) }
                    } header: {
                        Label(L10n.agentsOtherAgents, systemImage: "square.grid.2x2")
                    }
                }
            }

            if let current = settings.settings {
                defaultsSection(overview)
                coAuthorshipSection(current)
            }
        }
        .formStyle(.grouped)
        .scrollContentBackground(.hidden)
    }

    // MARK: Sections

    @ViewBuilder
    private var statusSection: some View {
        let status = catalog.status.message ?? (settings.settings != nil ? settings.status.message : nil)
        if status != nil || notice != nil || settings.lastWriteError != nil {
            Section {
                if let status {
                    Label(status, systemImage: "bolt.horizontal.circle")
                        .foregroundStyle(.secondary)
                }
                if let notice {
                    Label(notice, systemImage: "info.circle")
                        .foregroundStyle(.secondary)
                }
                if let error = settings.lastWriteError {
                    Label(error, systemImage: "exclamationmark.triangle")
                        .foregroundStyle(.red)
                }
            }
        }
    }

    private func agentsSection(detected: [AgentRow], title: String) -> some View {
        Section {
            ForEach(detected) { row in
                agentRow(row)
            }
            HStack {
                Button {
                    Task {
                        let before = Set(AgentRowSections(agents: agents).available.map(\.id))
                        checkError = await catalog.checkAgain()
                        if checkError == nil && AgentRowSections(agents: agents).available.allSatisfy({ before.contains($0.id) }) {
                            unchanged = true
                            try? await Task.sleep(for: .milliseconds(2500))
                            unchanged = false
                        }
                    }
                } label: {
                    HStack(spacing: 6) {
                        if catalog.isChecking {
                            ProgressView().controlSize(.small)
                        }
                        Text(catalog.isChecking ? L10n.agentsSearchingNow : (unchanged ? L10n.agentsNoneNew : L10n.agentsCheckAgain))
                    }
                }
                .disabled(catalog.isChecking || unchanged || !isConnected)

                Button(L10n.agentsAddAgent) {
                    notice = nil
                    showsAddSheet = true
                }
                .disabled(!isConnected)
                Spacer()
            }
            #if os(iOS)
            .buttonStyle(.bordered)
            .controlSize(.small)
            .font(.subheadline)
            .lineLimit(1)
            .minimumScaleFactor(0.8)
            #endif
            if let checkError {
                Text(checkError).font(.caption).foregroundStyle(.red)
            }
        } header: {
            Label(title, systemImage: "sparkles")
        }
    }

    @ViewBuilder private func agentRow(_ row: AgentRow) -> some View {
        if let agent = agents.first(where: { $0.id == row.id }) {
            AgentDisclosureRow(agent: agent, catalog: catalog, settings: settings, isExpanded: Binding(
                get: { expanded.contains(row.id) },
                set: { open in
                    notice = nil
                    if open { expanded.insert(row.id) } else { expanded.remove(row.id) }
                }
            ))
        }
    }

    private func defaultsSection(_ overview: AgentSettingsOverview) -> some View {
        Section {
            defaultPicker(L10n.agentsSessionAgent, detail: L10n.agentsSessionHint, choices: overview.sessionChoices,
                          selected: overview.sessionAgent) { settings.update(.sessionAgent($0)) }
            defaultPicker(L10n.agentsPlanAgent, detail: L10n.agentsPlanHint, choices: overview.planChoices,
                          selected: overview.planAgent) { settings.update(.planAgent($0)) }
            KoeSettingsView(remote: remote)
                .id(remote.map(ObjectIdentifier.init))
        } header: {
            Label(L10n.agentsDefaultsSection, systemImage: "star")
        }
        .disabled(!isConnected)
    }

    private func defaultPicker(_ title: String, detail: String, choices: [AgentChoice], selected: String?,
                               choose: @escaping (String) -> Void) -> some View {
        Picker(selection: Binding(get: { selected ?? "" }, set: { choose($0) })) {
            ForEach(choices) { choice in
                Label {
                    Text(choice.title).lineLimit(1).truncationMode(.tail)
                } icon: {
                    choice.icon.menuImage()
                }
                .tag(choice.id)
                .selectionDisabled(!choice.isSelectable)
            }
        } label: {
            Text(title)
            Text(detail)
        }
        .agentMenu(selection: choices.first { $0.id == selected })
        .accessibilityValue(choices.first(where: { $0.id == selected })?.accessibilityLabel ?? "")
        .agentPickerRow(title, detail: detail)
    }

    private func coAuthorshipSection(_ current: AgentSettings) -> some View {
        Section {
            Toggle(isOn: Binding(
                get: { settings.settings?.coAuthorship ?? current.coAuthorship },
                set: { settings.update(.coAuthorship($0)) }
            )) {
                Text(L10n.agentsCoAuthorshipToggle)
                Text(L10n.agentsCoAuthorshipFooter)
            }
        } header: {
            Label(L10n.agentsCoAuthorship, systemImage: "person.2")
        }
        .disabled(!isConnected)
    }
}

/// «Add agent»: a name and the command line of an ACP agent. The engine checks it; its refusal
/// shows here as it came and the form stays open.
struct AddAgentSheet: View {
    #if os(iOS)
    @Environment(\.horizontalSizeClass) private var sizeClass
    #endif
    let catalog: EngineAgentCatalog
    let engine: String?
    @Environment(\.dismiss) private var dismiss
    @State private var name = ""
    @State private var commandLine = ""
    @State var error: String?
    @State var isAdding = false
    @State private var added = false

    init(catalog: EngineAgentCatalog, engine: String?, error: String? = nil, isAdding: Bool = false) {
        self.catalog = catalog
        self.engine = engine
        _error = State(initialValue: error)
        _isAdding = State(initialValue: isAdding)
    }

    private var canAdd: Bool {
        !isAdding
            && !name.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty
            && !commandLine.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty
    }

    var body: some View {
        #if os(iOS)
        NavigationStack {
            Form {
                if sizeClass == .compact {
                    Text(sheetTitle)
                        .font(.title2.bold())
                        .accessibilityAddTraits(.isHeader)
                        .listRowBackground(Color.clear)
                        .listRowInsets(EdgeInsets())
                }
                if isAdding {
                    ProgressView(L10n.agentsCheckingCommand)
                } else if let reason = error {
                    Section {
                        Label(reason, systemImage: "exclamationmark.triangle").foregroundStyle(.red)
                    }
                } else if added {
                    Section { Text(L10n.agentsAddedHint) }
                } else {
                    Section {
                        TextField(L10n.agentsAddAgentName, text: $name)
                        TextField("", text: $commandLine, prompt: Text(L10n.agentsAddAgentCommand).font(.body))
                            .accessibilityLabel(L10n.agentsAddAgentCommand)
                            .font(.body.monospaced())
                            .textInputAutocapitalization(.never)
                            .autocorrectionDisabled()
                    } header: {
                        Text(L10n.agentsAddIntro).textCase(nil)
                    } footer: {
                        Text(L10n.agentsAddCommandHint)
                    }
                }
            }
            .navigationTitle(sizeClass == .compact ? "" : sheetTitle)
            .navigationBarTitleDisplayMode(.inline)
            .toolbar {
                if !added && !isAdding {
                    ToolbarItem(placement: .cancellationAction) {
                        Button(L10n.cancel) { dismiss() }
                    }
                }
                ToolbarItem(placement: .confirmationAction) {
                    if added {
                        Button(L10n.done) { dismiss() }
                    } else if error != nil {
                        Button(L10n.retry) { error = nil }
                    } else if !isAdding {
                        Button(L10n.agentsAddAgentConfirm) { add() }.disabled(!canAdd)
                    }
                }
            }
        }
        .presentationDetents([.medium, .large])
        .presentationBackground(Color(uiColor: .systemGroupedBackground))
        .interactiveDismissDisabled(isAdding)
        #else
        VStack(alignment: .leading, spacing: 12) {
            if isAdding {
                HStack { ProgressView().controlSize(.small); Text(L10n.agentsCheckingCommand) }
            } else if let reason = error {
                Text(L10n.agentsCheckFailed).font(.headline)
                Label(reason, systemImage: "exclamationmark.triangle")
                    .foregroundStyle(.red)
                    .fixedSize(horizontal: false, vertical: true)
                HStack {
                    Spacer()
                    Button(L10n.cancel) { dismiss() }.keyboardShortcut(.cancelAction)
                    Button(L10n.retry) { error = nil }.keyboardShortcut(.defaultAction)
                }
            } else if added {
                Text(L10n.agentsCheckSuccess(agent: name)).font(.headline)
                Text(L10n.agentsAddedHint)
                Button(L10n.done) { dismiss() }.keyboardShortcut(.defaultAction)
            } else {
                Text(engine.map { L10n.agentsAddInEngine(engine: $0) } ?? L10n.agentsAddAgent).font(.headline)
                Text(L10n.agentsAddIntro)
                Form {
                    TextField(L10n.agentsAddAgentName, text: $name)
                    TextField(text: $commandLine) {
                        Text(L10n.agentsAddAgentCommand).font(.body)
                    }
                        .font(.body.monospaced())
                }
                Text(L10n.agentsAddCommandHint)
                    .font(.caption)
                    .foregroundStyle(.secondary)
                    .fixedSize(horizontal: false, vertical: true)
                HStack {
                    Spacer()
                    Button(L10n.cancel) { dismiss() }
                        .keyboardShortcut(.cancelAction)
                    Button(L10n.agentsAddAgentConfirm) { add() }
                    .keyboardShortcut(.defaultAction)
                    .disabled(!canAdd)
                }
            }
        }
        .padding(20)
        .frame(width: 420)
        .interactiveDismissDisabled(isAdding)
        #endif
    }

    private var sheetTitle: String {
        if error != nil { return L10n.agentsCheckFailed }
        if added { return L10n.agentsCheckSuccess(agent: name) }
        return engine.map { L10n.agentsAddInEngine(engine: $0) } ?? L10n.agentsAddAgent
    }

    private func add() {
        isAdding = true
        error = nil
        Task {
            let refusal = await catalog.add(name: name, commandLine: commandLine)
            isAdding = false
            if let refusal {
                error = refusal
            } else {
                added = true
            }
        }
    }
}
