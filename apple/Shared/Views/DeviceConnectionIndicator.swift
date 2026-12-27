// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.
//
// Device connection indicator shared between macOS and iOS.
// - macOS: shows connected iOS devices
// - iOS: shows the connection to the Mac

import SwiftUI

/// A device's connection state.
public enum DeviceConnectionState: Equatable {
    case connected(name: String)
    case connectedMultiple(count: Int)
    case engine(name: String, status: String, color: Color, attempting: Bool)
    case connecting
    case disconnected
    case notPaired
}

/// A device's connection, for the sidebar.
public struct DeviceConnectionIndicator: View {
    let state: DeviceConnectionState
    let icon: String
    let onTap: () -> Void

    public init(
        state: DeviceConnectionState,
        icon: String = "iphone",
        onTap: @escaping () -> Void
    ) {
        self.state = state
        self.icon = icon
        self.onTap = onTap
    }

    public var body: some View {
        Button(action: onTap) {
            HStack {
                Image(systemName: icon)
                    .foregroundColor(indicatorColor)
                Text(indicatorText)
                    .foregroundColor(indicatorColor)
                    .lineLimit(2)
                Spacer()
                trailingIndicator
            }
            .padding(.horizontal, 12)
            .padding(.vertical, 8)
            .background(indicatorBackground)
            .cornerRadius(6)
        }
        .buttonStyle(.plain)
    }

    // MARK: - Computed Properties

    private var indicatorColor: Color {
        switch state {
        case .engine(_, _, let color, _): return color
        case .connected, .connectedMultiple:
            return .green
        case .connecting:
            return .orange
        case .disconnected:
            return .secondary
        case .notPaired:
            return .blue
        }
    }

    private var indicatorText: String {
        switch state {
        case .engine(let name, let status, _, _): return L10n.engineStatusLabel(engine: name, status: status)
        case .connected(let name):
            return name
        case .connectedMultiple(let count):
            return L10n.devicesConnected(count: count)
        case .connecting:
            return L10n.connecting
        case .disconnected:
            return L10n.noDeviceConnected
        case .notPaired:
            return L10n.pairDevice
        }
    }

    private var indicatorBackground: Color {
        switch state {
        case .engine(_, _, let color, _): return color.opacity(0.1)
        case .connected, .connectedMultiple:
            return Color.green.opacity(0.1)
        case .connecting:
            return Color.orange.opacity(0.1)
        case .notPaired:
            return Color.blue.opacity(0.05)
        case .disconnected:
            return Color.clear
        }
    }

    @ViewBuilder
    private var trailingIndicator: some View {
        switch state {
        case .engine(_, _, let color, let attempting):
            if attempting {
                ProgressView().controlSize(.small)
            } else {
                Circle().fill(color).frame(width: 6, height: 6)
            }
        case .connected, .connectedMultiple:
            Circle()
                .fill(Color.green)
                .frame(width: 6, height: 6)
        case .connecting:
            ProgressView()
                .scaleEffect(0.6)
        case .notPaired:
            Image(systemName: "plus.circle")
                .foregroundColor(.blue)
        case .disconnected:
            Circle()
                .fill(Color.secondary.opacity(0.5))
                .frame(width: 6, height: 6)
        }
    }
}
