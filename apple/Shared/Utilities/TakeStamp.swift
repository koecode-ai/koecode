// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.
//
// Timestamp of the recording takes. Single definition of the format: the audio tracks
// (SharedAudioCapture), the video (SessionVideoRecordingHook) and the exporter's cut-off write it,
// and SessionRecordingMixer reads it to match the audio and the video by tolerance.

import Foundation

nonisolated public enum TakeStamp {
    /// With milliseconds, to align the take with the glasses' video, and in an order that sorts as
    /// text: stamps are compared without parsing their dates.
    private static let format = "yyyyMMdd-HHmmss-SSS"

    /// Shared: DateFormatter is thread-safe, and `string()` is also called from the audio queues.
    private static let formatter: DateFormatter = {
        let formatter = DateFormatter()
        formatter.locale = Locale(identifier: "en_US_POSIX")
        formatter.dateFormat = format
        return formatter
    }()

    public static func string(from date: Date = Date()) -> String {
        formatter.string(from: date)
    }

    public static func date(from stamp: String) -> Date? {
        formatter.date(from: stamp)
    }
}
