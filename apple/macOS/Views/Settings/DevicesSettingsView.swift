// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import KoeWire
import SwiftUI

/// The engine's devices (`device.list`), unpaired with `device.revoke`.
struct EngineDevicesSections: View {
    @Environment(MacOSServices.self) private var macOSServices
    @Binding var showPairingSheet: Bool

    private var model: EngineDevicesModel { macOSServices.engineDevices }

    var body: some View {
        PairedDevicesSection(showPairingSheet: $showPairingSheet,
                             count: model.devices.count,
                             onUnpairAll: { Task { await model.revokeAll() } }) {
            switch model.load {
            case .loading:
                ProgressView()
                    .controlSize(.small)
            case .noConnection:
                DevicesPlaceholderText(L10n.engineDataOffline)
            case .loaded where model.devices.isEmpty:
                DevicesPlaceholderText(L10n.noDevicesPaired)
            case .loaded:
                ForEach(model.devices) { device in
                    PairedDeviceRowView(row: PairedDeviceRow(name: device.name, pairedAt: device.pairedAt, lastSeen: device.lastSeen,
                                                             connected: device.connected)) {
                        Task { await model.revoke(device.id) }
                    }
                }
            }

            if let failure = model.failure {
                VStack(alignment: .leading, spacing: 2) {
                    Text(failure.title)
                        .font(.callout)
                        .foregroundColor(.red)
                    if let message = failure.message {
                        Text(message)
                            .font(.caption)
                            .foregroundColor(.secondary)
                    }
                }
            }
        }
        .onAppear { model.begin() }
        .onDisappear { model.end() }
    }
}

// MARK: - Shared pieces

/// A paired device as the list shows it.
private struct PairedDeviceRow: Equatable {
    let name: String
    let pairedAt: Date
    let lastSeen: Date?
    let connected: Bool
}

/// Paired devices and the actions of this computer’s engine.
private struct PairedDevicesSection<Content: View>: View {
    @Binding var showPairingSheet: Bool
    @State private var confirmAll = false
    let count: Int
    let onUnpairAll: () -> Void
    @ViewBuilder let content: Content

    var body: some View {
        Section {
            content

            HStack {
                Button(L10n.pairDevice) { showPairingSheet = true }
                    .buttonStyle(.bordered)

                if count > 0 {
                    Spacer()
                    Button(L10n.unpairAll + "…") { confirmAll = true }
                        .buttonStyle(.bordered)
                        .confirmationDialog(L10n.unpairAll, isPresented: $confirmAll) {
                            Button(L10n.unpairAll, role: .destructive, action: onUnpairAll)
                        } message: { Text(L10n.devicesUnpairAllMessage(count: count)) }
                }
            }
        } header: {
            Label(L10n.devicesSection, systemImage: "iphone")
        }
    }
}

private struct PairedDeviceRowView: View {
    let row: PairedDeviceRow
    let onUnpair: () -> Void
    @State private var confirm = false

    var body: some View {
        HStack {
            VStack(alignment: .leading, spacing: 3) {
                Text(row.name)
                if row.connected {
                    Text(L10n.connected).font(.caption).foregroundStyle(.secondary)
                } else if let lastSeen = row.lastSeen {
                    Text(lastSeen.formatted(date: .abbreviated, time: .shortened))
                        .font(.caption).foregroundStyle(.secondary)
                } else {
                    Text(L10n.pairedOn(date: row.pairedAt.formatted(date: .abbreviated, time: .shortened)))
                        .font(.caption).foregroundStyle(.secondary)
                }
            }
            Spacer()
            Button(L10n.unpair + "…") { confirm = true }
                .confirmationDialog(L10n.unpairDevice, isPresented: $confirm) {
                    Button(L10n.unpairDevice, role: .destructive, action: onUnpair)
                } message: { Text(L10n.devicesUnpairMessage(device: row.name)) }
        }
    }
}

/// A line in place of the list: nothing paired, or the engine not reachable.
private struct DevicesPlaceholderText: View {
    let text: String

    init(_ text: String) {
        self.text = text
    }

    var body: some View {
        Text(text)
            .font(.callout)
            .foregroundColor(.secondary)
    }
}
