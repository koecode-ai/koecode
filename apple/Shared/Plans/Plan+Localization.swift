// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.
//
// Plan texts that combine the generated L10n accessors with the plan model's
// types, which the widget and watch targets do not have.

import Foundation

extension L10n {
    /// A launched plan of the project works in the same folders.
    static func planOverlapBlocksStart(_ title: String, _ status: PlanStatus, _ folders: String) -> String {
        L10n.planOverlapBlocksStart(title: title, status: planStatus(status), folders: folders)
    }

    /// A byte count as Finder shows it («23,5 GB»).
    static func planBytes(_ bytes: Int64) -> String {
        ByteCountFormatter.string(fromByteCount: bytes, countStyle: .file)
    }

    static func planDiskWaiting(need: Int64, free: Int64, minimum: Int64) -> String {
        L10n.planDiskWaiting(need: planBytes(need), free: planBytes(free), minimum: planBytes(minimum))
    }

    static func planDiskPaused(need: Int64, free: Int64, minimum: Int64) -> String {
        L10n.planDiskPaused(free: planBytes(free), need: planBytes(need), minimum: planBytes(minimum))
    }

    static func planStatus(_ status: PlanStatus) -> String {
        switch status {
        case .drafting: L10n.planStatusDrafting
        case .running: L10n.planStatusRunning
        case .paused: L10n.planStatusPaused
        case .needsAttention: L10n.planStatusNeedsAttention
        case .completed: L10n.planStatusCompleted
        case .merged: L10n.planStatusMerged
        case .aborted: L10n.planStatusAborted
        case .archived: L10n.planStatusArchived
        }
    }
}
