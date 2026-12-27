// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.
//
// Global switches for features in development/validation.

import Foundation

public enum FeatureFlags {
    /// Live video inset (back/front camera and the glasses) during a take.
    public static let liveVideoSourceEnabled = true

    /// Video codec for the Ray-Ban Meta glasses stream (see
    /// `GlassesVideoSource.start()`). `false` = `.raw` (decoded by the SDK);
    /// `true` = `.hvc1` (compressed H.265, decoded by the source itself with
    /// `GlassesFrameDecoder`/VTDecompressionSession).
    ///
    /// `true` is not only about quality: the glasses' video and hands-free
    /// audio share the SAME Bluetooth link (Meta's documentation: the stream
    /// goes over Bluetooth Classic and the audio over the standard BT
    /// profiles, there is no Wi-Fi transport), so `.hvc1` leaves much more
    /// of the link for the audio. The resolution follows the codec in
    /// `GlassesVideoSource` (`.medium` with hvc1, `.low` with raw).
    public static let glassesVideoCodecCompressed = true

    /// Live RTMP streaming: the antenna button (Overlay view and voice bar) and the services
    /// section in settings. Hidden because it has only been tested against a local server
    /// (mediamtx), not in a real live stream. The code is complete.
    public static let liveStreamingEnabled = false

    /// "Overlay/streaming" mode of the app's own compositor: replaces ReplayKit with direct camera/glasses
    /// input plus a hand-drawn real terminal, composed in real time. Turning
    /// it off brings back the plain ReplayKit screen capture, which stays as
    /// the alternative path.
    public static let contentOverlayRecordingEnabled = true

    /// Write one already-mixed audio track (mic + Koe) in overlay takes, instead of two
    /// separate tracks: many editors and every direct-upload platform use only the first
    /// audio track, so Koe's voice would not be heard. `false` writes the two separate tracks
    /// (useful to mix by hand when editing). Only affects the overlay path: on the ReplayKit
    /// path Koe's voice arrives as an `.audioApp` CMSampleBuffer (not PCM) and stays on its
    /// own track.
    public static let singleMixedAudioTrack = true
}
