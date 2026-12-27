// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.
//
import SwiftUI
import KoeWire

extension MCPServerDefinition {
    var editableLine: String {
        guard transport == .stdio else { return url }
        return ([command] + args).map { word in
            if !word.isEmpty && word.allSatisfy({ $0.isLetter || $0.isNumber || "-_./:@=".contains($0) }) {
                return word
            }
            return "'" + word.replacingOccurrences(of: "'", with: "'\\''") + "'"
        }.joined(separator: " ")
    }

    private func sameDestination(as other: Self) -> Bool {
        guard transport == other.transport else { return false }
        if transport == .stdio { return command == other.command }
        guard let a = URLComponents(string: url), let b = URLComponents(string: other.url),
              let host = a.host else { return false }
        return host.lowercased() == b.host?.lowercased() && a.port == b.port && a.scheme == b.scheme
    }

    mutating func changeEndpoint(to endpoint: Self) {
        var next = endpoint
        if transport == .sse && next.transport == .http { next.transport = .sse }
        let same = sameDestination(as: next)
        var keys = transport == .stdio ? env : headers
        if !same {
            for i in keys.indices { keys[i].value = "" }
        }
        next.env = next.transport == .stdio ? keys : []
        next.headers = next.transport == .stdio ? [] : keys
        if same { next.extra = extra }
        self = next
    }

    func needsReplacement(from original: Self) -> Bool {
        !sameDestination(as: original) && (env + headers).contains { $0.value.isEmpty || $0.value == "••••" }
    }
}

/// What the editor opens on and where it saves.
struct MCPEditorRequest: Identifiable {
    enum Destination {
        /// The project's own, kept by the engine.
        case engine
        case local, project, user
    }

    let id = UUID()
    let destination: Destination
    var name = ""
    var definition = MCPServerDefinition()
    /// Name of the server being edited; nil for a new one.
    var original: String?
    /// The key of `env` or `headers` whose value the editor opens on: a value that is missing.
    var focusKey: String?

    /// The editor on a server of the project, saved in its own scope, on its first missing value
    /// if it lacks one; nil for a global server, edited in Settings, and for the built-in one.
    static func editing(_ server: MCPEffectiveServer) -> MCPEditorRequest? {
        let destination: Destination
        switch server.scope {
        case .engine: destination = .engine
        case .local: destination = .local
        case .project: destination = .project
        case .user, .builtIn: return nil
        }
        return MCPEditorRequest(destination: destination, name: server.name, definition: server.definition,
                                original: server.name, focusKey: server.missingValues.first)
    }
}

struct MCPFormSheet<Content: View>: View {
    let title: String
    var cancelTitle = L10n.cancel
    let cancel: () -> Void
    let actionTitle: String?
    let canConfirm: Bool
    let confirm: () -> Void
    @ViewBuilder let content: () -> Content

    var body: some View {
        #if os(macOS)
        VStack(alignment: .leading, spacing: 0) {
            Text(title).font(.headline).lineLimit(1).padding([.horizontal, .top], 20)
            content()
            HStack {
                Spacer()
                Button(cancelTitle, action: cancel).keyboardShortcut(.cancelAction)
                if let actionTitle {
                    Button(actionTitle, action: confirm).keyboardShortcut(.defaultAction).disabled(!canConfirm)
                }
            }.padding(16)
        }
        #else
        NavigationStack {
            content()
                .navigationBarTitleDisplayMode(.inline)
                .navigationTitle(title)
                .toolbar {
                    ToolbarItem(placement: .cancellationAction) {
                        Button(cancelTitle, action: cancel)
                    }
                    if let actionTitle {
                        ToolbarItem(placement: .confirmationAction) {
                            Button(actionTitle, action: confirm).disabled(!canConfirm)
                        }
                    }
                }
        }
        #endif
    }
}

struct MCPServerEditorSheet: View {
    let request: MCPEditorRequest
    let save: (String, MCPServerDefinition) async throws -> Void

    @Environment(\.dismiss) private var dismiss
    @State private var name = ""
    @State private var definition = MCPServerDefinition()
    var parse: (String) async throws -> [McpServer]
    var remove: (() async throws -> Void)?
    var finished: (() -> Void)?
    #if DEBUG
    var demoDestination = false
    var demoRemoval = false
    #endif
    @State private var line = ""
    @State private var checked: String?
    @State private var confirming = false
    @State private var initialized = false
    @State private var error: String?
    @State private var isSaving = false

    private var title: String {
        if !request.name.isEmpty { return request.name }
        return request.destination == .user ? L10n.mcpImportTitle : L10n.mcpEditorNewTitle
    }

    var body: some View {
        MCPFormSheet(title: title, cancel: finish,
                     actionTitle: request.original == nil ? L10n.mcpImportAdd : L10n.save,
                     canConfirm: canSave, confirm: { commit() }) {
            Form {
                Section {
                    TextField(L10n.mcpFieldName, text: $name).labelsHidden()
                } header: {
                    Text(L10n.mcpFieldName)
                } footer: {
                    if request.destination != .user { Text(destinationNote) }
                    else if request.original == nil { Text(L10n.mcpImportReview) }
                }
                Section(definition.transport == .stdio ? L10n.mcpFieldCommand : L10n.mcpAddress) {
                    TextEditor(text: $line).font(.body.monospaced()).frame(minHeight: 66)
                        #if os(macOS)
                        .scrollContentBackground(.hidden)
                        .frame(maxWidth: .infinity)
                        #endif
                }
                if definition.needsReplacement(from: request.definition) {
                    Label(L10n.mcpChangeKeys, systemImage: "exclamationmark.triangle").foregroundStyle(.orange)
                }
                if definition.transport == .stdio {
                    Section(L10n.mcpFieldEnv) {
                        MCPKeyValueRows(addTitle: L10n.mcpAddVariable, rows: $definition.env, focusKey: request.focusKey)
                    }
                } else {
                    Section(L10n.mcpFieldHeaders) {
                        MCPKeyValueRows(addTitle: L10n.mcpAddHeader, rows: $definition.headers, focusKey: request.focusKey)
                    }
                }
                if request.destination == .project, !normalized.literalSecretKeys.isEmpty {
                    Text(L10n.mcpLiteralSecretsWarning(keys: normalized.literalSecretKeys.joined(separator: ", ")))
                        .foregroundStyle(.orange)
                }
                if let message = error ?? validationError { Text(message).foregroundStyle(.red) }
                if remove != nil {
                    Section {
                        Button(L10n.mcpRemove, role: .destructive) { confirming = true }
                            #if os(macOS)
                            .buttonStyle(.borderless)
                            .foregroundStyle(.red)
                            #endif
                            .confirmationDialog(L10n.mcpGlobalRemove(name: request.name),
                                                isPresented: $confirming, titleVisibility: .visible) {
                                Button(L10n.mcpRemove, role: .destructive) { commit(removing: true) }
                                Button(L10n.cancel, role: .cancel) {}
                            } message: { Text(L10n.mcpGlobalRemoveDetail) }
                    }
                }
            }
            .formStyle(.grouped)
            .autocorrectionDisabled()
            #if os(iOS)
            .textInputAutocapitalization(.never)
            #endif
        }
        .disabled(isSaving)
        .interactiveDismissDisabled(isSaving)
        #if os(macOS)
        .frame(width: 540, height: 600)
        #endif
        .onAppear {
            guard !initialized else { return }
            initialized = true
            name = request.name
            definition = request.definition
            #if DEBUG
            confirming = demoRemoval
            if demoDestination { definition.changeEndpoint(to: .init(transport: .http, url: "https://new.example.com/mcp")) }
            #endif
            line = definition.editableLine
            checked = line
        }
        .task(id: line) { await validate(line) }
    }

    private func finish() {
        if let finished { finished() } else { dismiss() }
    }

    private func validate(_ input: String) async {
        guard initialized, input == line, input != checked else { return }
        checked = nil
        error = nil
        guard !input.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty else { return }
        do {
            try await Task.sleep(for: .milliseconds(260))
            let servers = try await parse(input)
            guard !Task.isCancelled, input == line else { return }
            guard servers.count == 1, let first = servers.first else { error = L10n.mcpOneCommand; return }
            let parsed = EngineMCPConfigWire.definition(first.definition)
            guard parsed.env.isEmpty, parsed.headers.isEmpty, parsed.extra.isEmpty else {
                error = L10n.mcpOneCommand
                return
            }
            definition.changeEndpoint(to: parsed)
            checked = input
        } catch {
            if !Task.isCancelled, input == line { self.error = error.mcpMessage }
        }
    }

    private var destinationNote: String {
        switch request.destination {
        case .engine: L10n.mcpDestinationEngine
        case .local: L10n.mcpDestinationLocal
        case .project: L10n.mcpDestinationProject
        case .user: L10n.mcpDestinationUser
        }
    }

    private var trimmedName: String {
        name.trimmingCharacters(in: .whitespacesAndNewlines)
    }

    /// The definition as it will be saved: empty rows dropped, edges trimmed.
    private var normalized: MCPServerDefinition {
        var result = definition
        result.command = result.command.trimmingCharacters(in: .whitespacesAndNewlines)
        result.url = result.url.trimmingCharacters(in: .whitespacesAndNewlines)
        let clean = { (rows: [MCPKeyValue]) in
            rows.map { MCPKeyValue(id: $0.id, key: $0.key.trimmingCharacters(in: .whitespaces), value: $0.value) }
                .filter { !$0.key.isEmpty }
        }
        result.env = clean(result.env)
        result.headers = clean(result.headers)
        return result
    }

    private var canSave: Bool {
        validationError == nil && checked == line && !definition.needsReplacement(from: request.definition)
    }

    private var validationError: String? {
        if trimmedName.isEmpty { return L10n.mcpErrorNameRequired }
        // The name ends up in tool names (`mcp__<name>__<tool>`) and in CLI arguments.
        if trimmedName.rangeOfCharacter(from: CharacterSet.alphanumerics.union(CharacterSet(charactersIn: "_-.")).inverted) != nil {
            return L10n.mcpErrorNameInvalid
        }
        switch definition.transport {
        case .stdio where normalized.command.isEmpty: return L10n.mcpErrorCommandRequired
        case .http where normalized.url.isEmpty, .sse where normalized.url.isEmpty: return L10n.mcpErrorUrlRequired
        default: return nil
        }
    }

    private func commit(removing: Bool = false) {
        guard removing || canSave else { return }
        let name = trimmedName
        let definition = normalized
        isSaving = true
        error = nil
        Task {
            do {
                if removing { try await remove?() }
                else { try await save(name, definition) }
                finish()
            } catch {
                self.error = error.mcpMessage
            }
            isSaving = false
        }
    }
}

/// `env` or `headers` rows: the key in clear, the value masked until revealed. The value of
/// `focusKey`'s row, a missing one, has the focus when the editor opens.
private struct MCPKeyValueRows: View {
    let addTitle: String
    @Binding var rows: [MCPKeyValue]
    var focusKey: String?
    @FocusState private var focusedRow: MCPKeyValue.ID?

    var body: some View {
        ForEach($rows) { $row in
            HStack(spacing: 8) {
                TextField(L10n.mcpFieldKey, text: $row.key)
                    .labelsHidden()
                    .font(.body.monospaced())
                    .frame(maxWidth: 170)
                MCPSecretField(value: $row.value, focus: $focusedRow, row: row.id)
                    .onAppear {
                        if !row.key.isEmpty, row.key == focusKey { focusedRow = row.id }
                    }
                Button {
                    rows.removeAll { $0.id == row.id }
                } label: {
                    Image(systemName: "minus.circle")
                }
                .buttonStyle(.borderless)
                .help(L10n.mcpRemoveRow)
            }
        }
        Button(addTitle, systemImage: "plus") {
            rows.append(MCPKeyValue(key: "", value: ""))
        }
        .buttonStyle(.borderless)
        .frame(maxWidth: .infinity, alignment: .leading)
    }
}

/// A value hidden by default (`••••`) with an eye button to reveal it; `row` is its row in the
/// section's focus.
private struct MCPSecretField: View {
    @Binding var value: String
    var focus: FocusState<MCPKeyValue.ID?>.Binding
    let row: MCPKeyValue.ID
    @State private var isRevealed = false

    // A linked engine sends a placeholder. Typing must replace it, never append to it.
    private var entry: Binding<String> {
        Binding(get: { value == "••••" ? "" : value }, set: { value = $0 })
    }

    var body: some View {
        HStack(spacing: 4) {
            Group {
                if isRevealed {
                    TextField(value == "••••" ? "••••" : L10n.mcpFieldValue, text: entry)
                } else {
                    #if os(macOS)
                    // Grouped Mac forms hide the label, so the mask needs an explicit prompt.
                    SecureField(L10n.mcpFieldValue, text: entry,
                                prompt: Text(value == "••••" ? "••••" : L10n.mcpFieldValue))
                    #else
                    SecureField(value == "••••" ? "••••" : L10n.mcpFieldValue, text: entry)
                    #endif
                }
            }
            .labelsHidden()
            .font(.body.monospaced())
            .focused(focus, equals: row)
            Button {
                isRevealed.toggle()
            } label: {
                Image(systemName: isRevealed ? "eye.slash" : "eye")
            }
            .buttonStyle(.borderless)
            .disabled(value == "••••")
            .help(isRevealed ? L10n.mcpHideValue : L10n.mcpRevealValue)
        }
    }
}
