// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.
//
// Weak link to the active Mac's connection, whose terminals the content
// overlay shows in the bottom band of the video. Same pattern as
// `SessionVideoRecordingHook` and `LiveVideoSourceHook`: `SessionVideoRecorder`
// does not have to receive it.

import Foundation

@MainActor
enum TerminalOverlaySourceHook {
    static weak var host: HostConnection?
}
