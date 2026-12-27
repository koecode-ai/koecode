// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.
//
// The error of a plan edit the app's views can trigger. The engine makes
// every edit (`EnginePlanSource`); this only words what went wrong.

import Foundation

/// `message` is English, as the engine and the agents word it; `userMessage`,
/// when the app's own views can trigger the error, is what their alerts show.
struct PlanEditError: LocalizedError, Equatable {
    let message: String
    let userMessage: String?

    init(_ message: String, user userMessage: String? = nil) {
        self.message = message
        self.userMessage = userMessage
    }

    var errorDescription: String? { userMessage ?? message }
}
