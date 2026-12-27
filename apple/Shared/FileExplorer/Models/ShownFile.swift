// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import Foundation

/// The file a Files panel has on screen, or is bringing to it, followed on the engine's disk
/// while it is there. A panel tells by identity which of its loads is still the wanted one.
@MainActor
final class ShownFile {
    let url: URL
    /// Its text is on the way: a change told meanwhile is read once that one is here.
    var isReading = true
    var hasChanged = false
    private var token: FileExplorerWatchToken?
    private var isStopped = false

    init(_ url: URL) { self.url = url }

    /// Returns once the source follows the file, so that a read made afterwards misses no change.
    func follow(in source: FileExplorerDataSource, onChange: @escaping @MainActor (ShownFile) -> Void) async {
        let token = await source.watchFile(url) { [weak self] in
            guard let self, !self.isStopped else { return }
            if self.isReading { self.hasChanged = true } else { onChange(self) }
        }
        // The panel went on to another file while the source answered.
        if isStopped { token?.stop() } else { self.token = token }
    }

    func stop() {
        isStopped = true
        token?.stop()
        token = nil
    }
}
