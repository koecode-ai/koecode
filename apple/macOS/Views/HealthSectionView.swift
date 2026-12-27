// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.
//
// Debug panel section with HealthMonitor's gauges and captures.

#if DEBUG
import SwiftUI
import AppKit

struct HealthSectionView: View {

    var body: some View {
        TimelineView(.periodic(from: .now, by: 2)) { _ in
            content(HealthMonitor.shared.snapshot())
        }
    }

    private func content(_ snapshot: HealthMonitor.Snapshot) -> some View {
        let gauges = snapshot.gauges
        return VStack(alignment: .leading, spacing: 6) {
            HStack {
                Text(L10n.debugHealthTitle)
                    .font(.caption.bold())
                Spacer()
                if !snapshot.activeTriggers.isEmpty {
                    Text(L10n.debugHealthStuck)
                        .font(.caption2.bold())
                        .foregroundColor(.red)
                }
            }
            row(L10n.debugHealthThreads, "\(gauges.threads)")
            row(L10n.debugHealthChildren, gauges.children
                .sorted { $0.value > $1.value }
                .map { "\($0.key) \($0.value)" }
                .joined(separator: " · "))
            row(L10n.debugHealthDescriptors, L10n.debugHealthOfLimit(value: gauges.openDescriptors, limit: gauges.descriptorLimit))
            row(L10n.debugHealthMemory, L10n.debugHealthMegabytes(megabytes: Int(gauges.footprintMB)))
            row(L10n.debugHealthMainThread, milliseconds(snapshot.mainPendingMs ?? snapshot.mainWorstMsLastMinute),
                alert: snapshot.activeTriggers.contains(.mainThread))
            row(L10n.debugHealthCooperativePool, milliseconds(snapshot.cooperativeProbeMs),
                alert: snapshot.activeTriggers.contains(.cooperativePool))
            row(L10n.debugHealthDispatchPool, milliseconds(snapshot.dispatchProbeMs),
                alert: snapshot.activeTriggers.contains(.dispatchPool))
            row(L10n.debugHealthEngineClient,
                snapshot.engineClientIdleMs.map(L10n.debugHealthMilliseconds) ?? L10n.debugHealthNotConnected,
                alert: snapshot.activeTriggers.contains(.engineClient))
            row(L10n.debugHealthBlockingWork, "\(gauges.blockingWorkInFlight)")

            HStack {
                Text(L10n.debugHealthCaptures)
                    .font(.caption2.bold())
                Spacer()
                if let directory = HealthMonitor.shared.directory, !snapshot.captures.isEmpty {
                    Button(L10n.showInFinder) {
                        NSWorkspace.shared.open(directory)
                    }
                    .font(.caption2)
                    .buttonStyle(.plain)
                    .foregroundColor(.accentColor)
                }
            }
            .padding(.top, 4)
            if snapshot.captures.isEmpty {
                Text(L10n.debugHealthNoCaptures)
                    .font(.caption2)
                    .foregroundColor(.secondary)
            } else {
                ForEach(snapshot.captures.prefix(5), id: \.self) { name in
                    Text(name)
                        .font(.system(.caption2, design: .monospaced))
                        .foregroundColor(.secondary)
                        .lineLimit(1)
                        .truncationMode(.middle)
                }
            }
        }
        .padding(8)
        .background(Color.secondary.opacity(0.08))
        .cornerRadius(6)
    }

    private func row(_ title: String, _ value: String, alert: Bool = false) -> some View {
        HStack {
            Text(title)
                .font(.caption2)
                .foregroundColor(.secondary)
            Spacer()
            Text(value)
                .font(.system(.caption2, design: .monospaced))
                .foregroundColor(alert ? .red : .primary)
        }
    }

    private func milliseconds(_ value: Int?) -> String {
        value.map(L10n.debugHealthMilliseconds) ?? "–"
    }
}
#endif
