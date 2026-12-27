// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import KoeWire
import SwiftUI

extension DirectAddress {
    var diagnosticEndpoint: String {
        host.contains(":") ? "[\(host)]:\(port)" : "\(host):\(port)"
    }
}

struct DeviceAddressDraft: Equatable {
    static let portLabel = L10n.enginesAddPort

    var host: String
    var port: String

    init(_ mac: PairedMac) {
        host = mac.remoteHost ?? ""
        port = String(mac.editablePort)
    }

    var name: String { host.trimmingCharacters(in: .whitespacesAndNewlines) }
    var valid: Bool {
        if name.isEmpty { return true }
        guard let number = UInt16(port) else { return false }
        return EngineRoutes.valid([DirectAddress(kind: .additional, host: name, port: Int64(number))])
    }
}

struct NeedsProEngineSection<SignIn: View>: View {
    let mac: PairedMac
    let name: String
    @ViewBuilder let signIn: () -> SignIn

    var body: some View {
        Section {
            LabeledContent(L10n.engineSettingsName, value: name)
            LabeledContent(L10n.status) {
                #if os(macOS)
                EngineStateBadge(state: .needsPro)
                #else
                EngineStatusLine(state: .needsPro)
                #endif
            }
            LabeledContent(L10n.enginesAddAddress) {
                Text(mac.addressLine).font(.callout).foregroundStyle(.secondary).textSelection(.enabled)
            }
            .labeledContentStyle(EngineValueStyle())
            LabeledContent(L10n.enginePageLastConnected,
                           value: mac.lastConnectedAt?.formatted(date: .abbreviated, time: .shortened)
                               ?? L10n.neverConnected)
            signIn()
        } header: {
            Label(L10n.engine, systemImage: "cpu")
        } footer: {
            Text(L10n.enginesNeedsProHint)
        }
    }
}

struct OfflineEngineSection: View {
    let mac: PairedMac
    let presentation: EnginePresentation
    let actions: EngineNoticeActions
    let save: (String, UInt16) -> Bool

    @State var editing = false
    @State private var draft: DeviceAddressDraft?
    @State private var failed = false

    var body: some View {
        Section {
            let state = presentation.liveState
            LabeledContent(L10n.status) {
                HStack(spacing: 6) {
                    if state.isAttempting { ProgressView().controlSize(.small) }
                    else { Circle().fill(state.color).frame(width: 8, height: 8) }
                    Text(state.isAttempting ? state.text : L10n.engineOffline)
                }
            }
            if editing {
                editor
                Button(L10n.cancel) { closeEditor() }
            } else {
                LabeledContent(L10n.enginesAddAddress) {
                    HStack {
                        Text(mac.addressLine).font(.callout).foregroundStyle(.secondary).textSelection(.enabled)
                        Button(L10n.engineCardWindowChange) { editing = true }
                            .buttonStyle(.bordered).fixedSize()
                    }
                }
                .labeledContentStyle(EngineValueStyle())
            }
            LabeledContent(L10n.enginePageLastConnected,
                           value: (presentation.lostAt ?? mac.lastConnectedAt)?
                            .formatted(date: .abbreviated, time: .shortened) ?? L10n.neverConnected)
            Button(L10n.retry) { actions(.retry) }
            Button(L10n.engineCardPair) { actions(.pairAgain) }
        } header: {
            Label(L10n.engine, systemImage: "cpu")
        }
    }

    private func closeEditor() {
        draft = nil
        failed = false
        editing = false
    }

    private var editor: some View {
        let saved = DeviceAddressDraft(mac)
        let fields = Binding(get: { draft ?? saved }, set: { draft = $0; failed = false })
        let value = fields.wrappedValue
        return VStack(alignment: .leading, spacing: 8) {
            Text(L10n.enginePageOtherAddress).font(.subheadline.bold())
            Text(L10n.enginePageAddressesFooter).font(.caption).foregroundStyle(.secondary)
            Text(L10n.hostRemoteHint).font(.caption).foregroundStyle(.secondary)
                .fixedSize(horizontal: false, vertical: true)
            TextField(L10n.enginesAddAddress, text: fields.host)
                .autocorrectionDisabled()
                #if os(iOS)
                .textInputAutocapitalization(.never).keyboardType(.URL)
                #endif
            if !value.name.isEmpty {
                LabeledContent(DeviceAddressDraft.portLabel) {
                    TextField(DeviceAddressDraft.portLabel, text: fields.port)
                        .labelsHidden().multilineTextAlignment(.trailing)
                        #if os(iOS)
                        .keyboardType(.numberPad)
                        #endif
                }
            }
            if failed || !value.valid {
                Text(failed ? L10n.hostRemoteNotSaved : L10n.localNetworkAddressInvalid)
                    .font(.caption).foregroundStyle(.red)
            }
            Button(L10n.enginePageSaveAddresses) {
                if save(value.name, UInt16(value.port) ?? mac.port) { closeEditor() }
                else { failed = true }
            }
            .buttonStyle(.bordered)
            .disabled(!value.valid || (value.name == saved.name && (value.name.isEmpty || UInt16(value.port) == mac.editablePort)))
        }
    }
}
