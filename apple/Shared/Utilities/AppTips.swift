// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.
//
// The app's tips (TipKit): a short note shown once where it helps, which the user closes and that
// does not come back, in place of a fixed paragraph. The MCP tab's are in `MCPTips.swift`.

import os
import TipKit

enum AppTips {
    /// Once per process, at launch, before any view shows a tip: without it no tip shows.
    static func configure() {
        do {
            try Tips.configure()
        } catch {
            Logger.ui.error("TipKit not configured: \(String(describing: error), privacy: .public)")
        }
    }
}
