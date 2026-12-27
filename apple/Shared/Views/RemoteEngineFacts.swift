// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import SwiftUI
import KoeWire

/// Keep short values trailing only when their ideal width leaves room
/// for a readable label. Measure the row, including in narrow iPad panes.
struct EngineValueStyle: LabeledContentStyle {
    @Environment(\.dynamicTypeSize) private var size
    @ScaledMetric(relativeTo: .body) private var labelWidth: CGFloat = 150

    private let multiline: Bool

    init(multiline: Bool = false) {
        self.multiline = multiline
    }

    func makeBody(configuration: Configuration) -> some View {
        ViewThatFits(in: .horizontal) {
            if !size.isAccessibilitySize {
                HStack(spacing: 10) {
                    configuration.label
                        .frame(minWidth: labelWidth, idealWidth: labelWidth, maxWidth: .infinity, alignment: .leading)
                    configuration.content
                        .multilineTextAlignment(.trailing)
                        .fixedSize(horizontal: true, vertical: false)
                }
                .frame(minWidth: multiline ? 420 : nil)
            }
            VStack(alignment: .leading, spacing: 6) {
                configuration.label
                    .frame(maxWidth: .infinity, alignment: .leading)
                configuration.content
            }
            .multilineTextAlignment(.leading)
            .fixedSize(horizontal: false, vertical: true)
        }
    }
}

struct EngineRowLabel: View {
    let title: String
    let hint: String

    var body: some View {
        VStack(alignment: .leading, spacing: 3) {
            Text(title)
            if !hint.isEmpty {
                Text(hint).font(.caption).foregroundStyle(.secondary)
                    .fixedSize(horizontal: false, vertical: true)
            }
        }
    }
}

struct EngineVersionRow: View {
    let version: String
    let engine: EngineInfo?

    private var system: String {
        guard let engine else { return "" }
        let name = ["darwin": "macOS", "linux": "Linux", "windows": "Windows"][engine.os] ?? engine.os
        return [name, engine.arch].filter { !$0.isEmpty }.joined(separator: " · ")
    }

    var body: some View {
        LabeledContent { Text(version) } label: {
            EngineRowLabel(title: L10n.engineVersionLabel, hint: system)
        }
        .labeledContentStyle(EngineValueStyle())
    }
}

struct EngineFingerprint: View {
    let hex: String

    var body: some View {
        LabeledContent {
            Text(PairingLink.shortFingerprint(hex: hex))
                .font(.callout.monospaced()).foregroundStyle(.secondary).textSelection(.enabled)
        } label: {
            EngineRowLabel(title: L10n.enginesAddFingerprint, hint: L10n.engineCardPin)
        }
        .labeledContentStyle(EngineValueStyle())
    }
}

struct EngineNameEditor: View {
    let model: EngineName
    @State private var draft: String?
    @FocusState private var editing: Bool

    var body: some View {
        LabeledContent(L10n.engineSettingsName) {
            TextField(L10n.engineNameField, text: Binding(
                get: { draft ?? model.name ?? "" }, set: { draft = $0 }
            ))
            .labelsHidden()
            .multilineTextAlignment(.trailing)
            .textFieldStyle(.plain)
            .disabled(model.name == nil || model.isRenaming)
            .focused($editing)
            .submitLabel(.done)
            .onSubmit { editing = false }
            .onChange(of: editing) { _, active in
                if active { model.clearError() }
                else if let value = draft {
                    draft = nil
                    if value != model.name { Task { _ = await model.rename(value) } }
                }
            }
            #if os(macOS)
            .onExitCommand { draft = nil; editing = false }
            #endif
            if model.isRenaming { ProgressView().controlSize(.small) }
        }
        if let message = model.lastError { Text(message).foregroundStyle(.red) }
    }
}

struct RemoteEngineFacts: View {
    let connection: HostConnection
    let info: EngineConnectionInfo
    let fingerprint: String?
    @State private var status: EngineUpdateStatusResult?
    @State private var confirming = false
    @State private var pending = false
    @State private var result: String?
    @State private var failure: String?

    var body: some View {
        Section {
            if connection.engineName.name != nil {
                EngineNameEditor(model: connection.engineName)
                EngineColorPicker(model: connection.engineName)
            }
            LabeledContent(L10n.enginePageConnection) {
                let route = connection.presentation.route
                HStack(spacing: 6) {
                    Circle().fill(.green).frame(width: 8, height: 8)
                    Text(route == .tailcatRelay ? L10n.engineCardRelay
                         : route == .tailcat ? L10n.enginesRemoteAccess
                         : route == nil ? connection.presentation.liveState.text : L10n.engineCardDirect)
                }
            }
            .labeledContentStyle(EngineValueStyle())
            EngineVersionRow(version: info.engineAppVersion, engine: info.engine)
            if let fingerprint { EngineFingerprint(hex: fingerprint) }
            if let status {
                if status.applying == true { Text(L10n.engineUpdateApplying) }
                if status.waitingIdle == true { Text(L10n.engineUpdateWaitingIdle) }
                if status.restartRequested == true { Text(L10n.engineUpdateRestartRequested) }
                if let version = status.available {
                    if status.held == true { Text(L10n.engineUpdateHeld(version: version)) }
                    LabeledContent(L10n.engineUpdateAvailable, value: version)
                    Button(L10n.engineUpdateNow) { perform(restart: false) }
                        .disabled(pending || status.applying == true || status.waitingIdle == true)
                }
            }
            Button(L10n.engineCardRestart) { confirming = true }
                .disabled(pending || status?.restartRequested == true || status?.applying == true)
                .confirmationDialog(L10n.engineCardRestart, isPresented: $confirming, titleVisibility: .visible) {
                    Button(L10n.engineRestartConfirmButton) { perform(restart: true) }
                    Button(L10n.cancel, role: .cancel) {}
                } message: { Text(L10n.engineRestartWaitsForIdle) }
            if pending { ProgressView() }
            if let result { Text(result).foregroundStyle(.secondary) }
            if let failure { Text(failure).foregroundStyle(.red) }
        } header: {
            Label(L10n.engine, systemImage: "cpu")
        }
        .onAppear { connection.refreshConnectionPath() }
        .task(id: ObjectIdentifier(connection)) { await refresh() }
    }

    private func refresh() async {
        status = try? await connection.client.call(RPCMethods.EngineUpdateStatus.self, .init(), timeout: .seconds(5))
    }

    private func perform(restart: Bool) {
        pending = true
        result = nil
        failure = nil
        Task {
            defer { pending = false }
            do {
                if restart {
                    let reply = try await connection.client.call(RPCMethods.EngineRestartWhenIdle.self, .init(), timeout: .seconds(10))
                    result = reply.outcome == .scheduled ? L10n.engineRestartOutcomeScheduled : L10n.engineRestartOutcomeNow
                } else {
                    let reply = try await connection.client.call(RPCMethods.EngineUpdateApply.self, .init(), timeout: .seconds(60))
                    let version = reply.available ?? reply.installed
                    switch reply.outcome {
                    case .scheduled: result = L10n.engineUpdateOutcomeScheduled(version: version)
                    case .now: result = L10n.engineUpdateOutcomeNow(version: version)
                    case .upToDate: result = L10n.engineUpdateOutcomeUpToDate(version: reply.installed)
                    case .unknown: result = L10n.engineUpdateOutcomeOther
                    }
                }
                await refresh()
            } catch {
                failure = restart ? L10n.engineRestartFailed(error: error.localizedDescription)
                    : L10n.engineUpdateFailed(reason: error.localizedDescription)
            }
        }
    }
}
