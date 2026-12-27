// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import SwiftUI

/// Colors of a process state, the same in every place that shows one.
enum ProjectProcessStateStyle {
    static func color(_ state: ProjectProcessState) -> Color {
        switch state {
        case .running: .green
        case .stopping: .orange
        case .exited(let code) where code != 0: .red
        case .idle, .stopped, .exited: .secondary.opacity(0.5)
        }
    }

    /// The colour of a project's processes icon: red when one failed, green while one runs,
    /// the toolbar's own colour otherwise.
    static func tint(_ processes: [ProjectProcessSummary]) -> Color? {
        if processes.hasFailure { return .red }
        return processes.runningCount > 0 ? .green : nil
    }
}

/// Sidebar badge of a project: how many processes run, red if one failed.
struct ProjectProcessesBadge: View {
    let processes: [ProjectProcessSummary]

    var body: some View {
        let running = processes.runningCount
        if running > 0 || processes.hasFailure {
            let tint: Color = processes.hasFailure ? .red : .green
            HStack(spacing: 2) {
                Image(systemName: processes.hasFailure ? "exclamationmark.triangle.fill" : "play.fill")
                    .font(.system(size: 8))
                if running > 0 {
                    Text("\(running)")
                        .font(.system(size: 10, weight: .semibold, design: .monospaced))
                }
            }
            .foregroundStyle(tint)
            .padding(.horizontal, 5)
            .padding(.vertical, 2)
            .background(Capsule().fill(tint.opacity(0.15)))
            .help(L10n.processesRunning(count: running))
        }
    }
}
