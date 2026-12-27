// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.
//
// Process texts that combine the generated L10n accessors with the process
// model's types, like the plan ones.

import Foundation

extension L10n {
    /// The plan's title and its status; the status alone for an untitled plan.
    static func planChip(_ title: String, _ status: String) -> String {
        title.isEmpty ? status : L10n.planChip(title: title, status: status)
    }

    static func processState(_ state: ProjectProcessState) -> String {
        switch state {
        case .idle: L10n.processStateIdle
        case .running: L10n.processStateRunning
        case .stopping: L10n.processStateStopping
        case .stopped: L10n.processStateStopped
        case .exited(let code):
            code == 0
                ? L10n.processStateFinished
                : L10n.processStateFailed(code: Int(code))
        }
    }
}
