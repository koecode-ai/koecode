// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import Foundation

/// Runs `action` once `delay` after the last `call()`: a burst of calls
/// becomes one run.
@MainActor
final class TrailingDebouncer {
    private let delay: Duration
    private let action: @MainActor () async -> Void
    private var pending: Task<Void, Never>?

    init(delay: Duration, action: @escaping @MainActor () async -> Void) {
        self.delay = delay
        self.action = action
    }

    func call() {
        pending?.cancel()
        pending = Task { [delay, action] in
            try? await Task.sleep(for: delay)
            guard !Task.isCancelled else { return }
            await action()
        }
    }
}
