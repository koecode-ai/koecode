// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import KoeWire
import SwiftUI

extension RemoteStatus {
    var effectiveState: String {
        switch state {
        case .off: L10n.remoteAccessStateOff
        case .starting: L10n.remoteAccessStateStarting
        case .running: L10n.remoteAccessStateRunning
        case .failed: L10n.remoteAccessStateFailed
        case .unknown: L10n.remoteAccessUnknown
        }
    }

    var explanation: String? { reason.map { EngineText.display($0) } }
}

extension LocalNetworkStatus {
    var listenerState: String {
        switch tcp.state {
        case .awaitingPort: L10n.localNetworkPortTaken(address: tcp.address ?? "")
        case .none: L10n.localNetworkNoPort
        case .awaitingIdentity: L10n.localNetworkAwaitingIdentity
        case .off: L10n.remoteAccessStateOff
        case .listening: L10n.localNetworkListening
        case .unknown: L10n.localNetworkUnknown
        }
    }
}

private extension RelayKind {
    var title: String {
        switch self {
        case .koecode: L10n.remoteAccessKoecode
        case .own: L10n.remoteAccessOwn
        case .none: L10n.hostNone
        case .unknown: L10n.remoteAccessUnknown
        }
    }
}

struct ConnectionWarning: Equatable {
    let edit: EngineConnectionSettings.Edit
    let title: String
    let message: String

    var action: String {
        switch edit {
        case .rotate: L10n.remoteAccessRotateConfirm
        case .relay: L10n.engineCardChange
        default: L10n.engineCardDisable
        }
    }

    @MainActor
    init?(_ edit: EngineConnectionSettings.Edit, settings: EngineConnectionSettings, path: EngineConnectionPath?) {
        self.edit = edit
        let cuts = settings.interrupts(path, edit: edit)
        switch edit {
        case .rotate:
            title = L10n.remoteAccessRotateConfirmTitle
            message = L10n.remoteAccessRotateConfirmMessage
        case .relay:
            title = L10n.engineCardAsk
            message = L10n.engineCardHandover
        case .direct(false), .remote(false):
            if settings.localOnly(after: edit) {
                title = L10n.engineCardLast
                message = cuts ? L10n.engineCardAway : L10n.engineCardLocal
            } else if cuts {
                title = edit == .direct(false) ? L10n.engineCardCutNear : L10n.engineCardCutFar
                message = edit == .direct(false) ? L10n.engineCardLoseNear : L10n.engineCardLoseFar
            } else { return nil }
        default: return nil
        }
    }
}

/// Nil follows the live value. An empty string is a deliberate edit.
struct ConnectionDrafts {
    var url: String?
    var additional: String?
    var rotated = false

    mutating func accepted(_ edit: EngineConnectionSettings.Edit) {
        switch edit {
        case .relay: url = nil
        case .additional: additional = nil
        case .rotate: rotated = true
        default: break
        }
    }
}

struct EngineConnectionsForm: View {
    typealias Edit = EngineConnectionSettings.Edit
    let settings: EngineConnectionSettings
    let path: () -> EngineConnectionPath?
    var body: some View {
        Form { EngineConnectionSections(settings: settings, path: path) }
            .formStyle(.grouped)
    }
}

/// Keep each endpoint selectable as written, including its port. At large
/// text sizes the whole list scrolls together instead of clipping a suffix.
private struct EngineAddressList: View {
    let rows: [DirectAddress]
    @Environment(\.multilineTextAlignment) private var alignment

    private var endpoints: some View {
        VStack(alignment: alignment == .trailing ? .trailing : .leading, spacing: 4) {
            ForEach(rows.indices, id: \.self) { index in
                Text(rows[index].diagnosticEndpoint)
                    #if os(macOS)
                    .font(.callout.monospaced())
                    #else
                    .font(.footnote.monospaced())
                    #endif
                    .foregroundStyle(.secondary)
                    .textSelection(.enabled)
            }
        }
        .fixedSize()
    }

    var body: some View {
        ViewThatFits(in: .horizontal) {
            endpoints
            ScrollView(.horizontal) { endpoints }
        }
    }
}

struct EngineConnectionSections: View {
    typealias Edit = EngineConnectionSettings.Edit
    let settings: EngineConnectionSettings
    let path: () -> EngineConnectionPath?
    @State private var drafts = ConnectionDrafts()
    @State private var warning: ConnectionWarning?

    var body: some View {
        Group {
            Section {
                if !settings.online {
                    Label(L10n.engineOffline, systemImage: "bolt.slash")
                }
                if !settings.readFailures.isEmpty {
                    Text(L10n.connectionSettingsReadFailed)
                    Button(L10n.retry) { Task { await settings.refresh() } }
                        .disabled(!settings.online || settings.pending != nil)
                }
                if settings.pending != nil { ProgressView() }
                if settings.localOnly() {
                    #if os(macOS)
                    Label(L10n.connectionSettingsLocalOnly, systemImage: "exclamationmark.triangle")
                    #endif
                    Text(L10n.connectionSettingsLocalWarning)
                }
                if let error = settings.failure {
                    Label(error, systemImage: "exclamationmark.triangle").foregroundStyle(.red)
                }
                if let direct = settings.direct {
                    network(direct)
                } else if settings.hasConnected {
                    Text(L10n.localNetworkUnknown)
                }
            } header: {
                Label(L10n.engineCardAccept, systemImage: "network")
            }
            Section {
                if let remote = settings.remote {
                    tunnel(remote)
                } else if settings.hasConnected {
                    Text(L10n.remoteAccessUnknown)
                }
            } footer: {
                if path() != .computer { Text(L10n.engineCardScope) }
            }
        }
        .alert(warning?.title ?? "", isPresented: Binding(
            get: { warning != nil }, set: { if !$0 { warning = nil } }
        ), presenting: warning) { shown in
            Button(shown.action) {
                submit(shown.edit, confirmed: shown)
            }
            Button(L10n.cancel, role: .cancel) {
                if case .relay = shown.edit { drafts.url = nil }
            }
        } message: { Text($0.message) }
    }

    private func submit(_ edit: Edit, confirmed: ConnectionWarning? = nil) {
        Task { @MainActor in
            guard settings.canEdit(edit) else { return }
            // A second device or a reconnect can change the risk while the alert is up.
            if let current = ConnectionWarning(edit, settings: settings, path: path()), current != confirmed {
                warning = current
                return
            }
            drafts.rotated = false
            if await settings.apply(edit) { drafts.accepted(edit) }
        }
    }

    @ViewBuilder
    private func tunnel(_ remote: RemoteStatus) -> some View {
        let noRelay = remote.relay?.kind == RelayKind.none
        let active = remote.enabled && !noRelay
        let change: Edit = noRelay ? .relay(Relay(kind: .koecode)) : .remote(!active)
        Toggle(isOn: Binding(get: { active }, set: { _ in submit(change) })) {
            EngineRowLabel(title: L10n.remoteAccess, hint: L10n.engineCardFarHint)
        }
        .accessibilityLabel(L10n.remoteAccess)
        .accessibilityHint(L10n.engineCardFarHint)
        .disabled(!settings.canEdit(change))
        if active {
            if let relay = remote.relay {
                relayMenu(relay, fixed: remote.relayFixed == true)
            }
            if remote.state == .failed || remote.reason != nil {
                Label(remote.explanation ?? remote.effectiveState, systemImage: "exclamationmark.triangle")
                    .foregroundStyle(.secondary)
            }
            Button(L10n.remoteAccessRotate + "…") { submit(.rotate) }.disabled(!settings.canEdit(.rotate))
            if drafts.rotated { Text(L10n.remoteAccessRotated).foregroundStyle(.secondary) }
        }
    }

    @ViewBuilder
    private func relayMenu(_ relay: Relay, fixed: Bool) -> some View {
        let editable = settings.canEdit(.relay(relay))
        LabeledContent {
            Menu(relay.kind == .koecode ? L10n.appName : relay.kind.title) {
                ForEach(RelayKind.knownCases.filter { $0 != .none }, id: \.self) { kind in
                    Button(kind.title) {
                        if kind == .own {
                            drafts.url = relay.url ?? ""
                        } else if kind != relay.kind {
                            submit(.relay(Relay(kind: kind)))
                        } else {
                            drafts.url = nil
                        }
                    }
                }
            }
            .accessibilityLabel(L10n.remoteAccessRelay)
            .accessibilityValue(relay.kind.title)
            .disabled(!editable)
        } label: {
            EngineRowLabel(title: L10n.remoteAccessRelay, hint: L10n.engineCardRelayHint)
        }
        .labeledContentStyle(EngineValueStyle())
        if let url = relay.url {
            LabeledContent(L10n.remoteAccessUrl) {
                Text(url).textSelection(.enabled)
                if editable && drafts.url == nil {
                    Button(L10n.edit) { drafts.url = url }.buttonStyle(.bordered)
                }
            }
            .labeledContentStyle(EngineValueStyle())
        }
        if fixed {
            Text(L10n.remoteAccessFixed).foregroundStyle(.secondary)
        } else if drafts.url != nil {
            editor(L10n.remoteAccessUrl, saved: relay.url ?? "", draft: $drafts.url, enabled: editable) {
                .relay(Relay(kind: .own, url: $0))
            }
        }
    }

    @ViewBuilder
    private func network(_ direct: LocalNetworkStatus) -> some View {
        Toggle(isOn: Binding(get: { direct.enabled }, set: { submit(.direct($0)) })) {
            EngineRowLabel(title: L10n.engineCardNear, hint: L10n.engineCardNearHint)
        }
        .accessibilityLabel(L10n.engineCardNear)
        .accessibilityHint(L10n.engineCardNearHint)
        .disabled(!settings.canEdit(.direct(!direct.enabled)))
        if direct.enabled {
            if direct.tcp.state != .listening {
                LabeledContent(L10n.status, value: direct.listenerState)
            }
            if let rows = direct.addresses, !rows.isEmpty {
                LabeledContent {
                    EngineAddressList(rows: rows)
                } label: {
                    EngineRowLabel(title: L10n.pairingDetailsAddresses, hint: L10n.engineCardAddresses)
                }
                .labeledContentStyle(EngineValueStyle(multiline: rows.count > 1))
            }
            let saved = direct.additionalAddress ?? ""
            if drafts.additional == nil {
                LabeledContent {
                    if !saved.isEmpty { Text(saved).textSelection(.enabled) }
                    Button(saved.isEmpty ? L10n.engineCardWindowAdd : L10n.engineCardWindowChange) {
                        drafts.additional = saved
                    }.disabled(!settings.canEdit(.additional("")))
                } label: {
                    EngineRowLabel(title: L10n.engineCardExtra, hint: L10n.engineCardExtraHint)
                }
                .labeledContentStyle(EngineValueStyle())
            } else {
                editor(L10n.engineCardExtra, saved: saved, draft: $drafts.additional,
                       enabled: settings.canEdit(.additional(""))) { .additional($0) }
            }
        }
    }

    private func editor(_ label: String, saved: String, draft: Binding<String?>, enabled: Bool,
                        edit: @escaping (String) -> Edit) -> some View {
        let field = Binding(get: { draft.wrappedValue ?? saved }, set: { draft.wrappedValue = $0 })
        let value = field.wrappedValue.trimmingCharacters(in: .whitespacesAndNewlines)
        return VStack(alignment: .leading, spacing: 8) {
            TextField(label, text: field)
                .accessibilityLabel(label)
                .autocorrectionDisabled()
                #if os(iOS)
                .textInputAutocapitalization(.never).keyboardType(.URL)
                #endif
            if draft.wrappedValue != nil {
                HStack {
                    Button(L10n.save) { submit(edit(value)) }.disabled(value == saved)
                    Button(L10n.cancel) { draft.wrappedValue = nil }
                }
                .buttonStyle(.bordered)
            }
        }
        .disabled(!enabled)
    }
}
