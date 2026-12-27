// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.
//
// Observable signal that the take is being consolidated (audio mix + video mux if there is one +
// export to the external folder) after pressing Finish.
//
// Deliberate simplification: it does not tell overlapping takes apart (starting a new take before
// the previous one finishes exporting is a rare case that requires holding the voice button again
// within seconds). In that case the indicator may turn off a little before the second take is
// completely done — no data is lost because of it (that is already handled in
// SessionRecordingMixer), only a momentary visual inaccuracy.

import Foundation

@MainActor
@Observable
public final class SessionRecordingProgress {
    public static let shared = SessionRecordingProgress()
    private init() {}

    public private(set) var isProcessing = false

    /// Call it as soon as a take ends, before the mixer's sweep (which waits a while first), so the
    /// indicator shows at once.
    public func begin() {
        isProcessing = true
    }

    /// Call it when the whole sweep (mix, mux and export) ends.
    public func end() {
        isProcessing = false
    }
}
