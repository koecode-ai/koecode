// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.
//
// Hook point for the live video inset (back or front camera, or camera glasses) during a take. The
// real implementation is in iOS/Services/LiveVideoSourceManager.swift, registered by iOSServices.
// On macOS nothing is registered, so the calls do nothing.

import CoreMedia
import Foundation

/// Live video sources for the picture-in-picture inset.
public enum LiveVideoSourceKind: String, CaseIterable, Sendable {
    case rearCamera
    case frontCamera
    /// Live streaming from paired Ray-Ban Meta glasses (Meta Wearables Device Access Toolkit).
    /// Unlike the cameras, it is only in `availableKinds` while glasses are connected.
    case glasses
}

extension LiveVideoSourceKind {
    /// SF Symbol of this source. "Off" (nil) is not a case, so each caller handles it (typically
    /// with "video.slash").
    public var iconName: String {
        switch self {
        case .rearCamera: return "camera.fill"
        // Not "camera.rotate.fill": that is the usual icon for the action of flipping the camera,
        // and this one shows which source is active.
        case .frontCamera: return "person.fill.viewfinder"
        case .glasses: return "eyeglasses"
        }
    }

    public var displayName: String {
        switch self {
        case .rearCamera: return L10n.liveVideoSourceRearCamera
        case .frontCamera: return L10n.liveVideoSourceFrontCamera
        case .glasses: return L10n.liveVideoSourceGlasses
        }
    }
}

@MainActor
public protocol LiveVideoSourceManaging: AnyObject {
    /// The active source, or nil if the inset is off.
    var activeKind: LiveVideoSourceKind? { get }

    /// Sources that can be offered now (glasses may not be connected).
    var availableKinds: [LiveVideoSourceKind] { get }

    /// Switches to a source, or turns the inset off with nil. Asks for camera permission the first
    /// time it is needed.
    func select(_ kind: LiveVideoSourceKind?)

    /// Called on entering recording mode. It turns on no camera or glasses, only the watch for
    /// connected glasses, so that people who never record are not asked for Bluetooth when the app
    /// starts.
    func prepareForTake()

    /// Turns off the active source, like `select(nil)`, but keeps watching for glasses, so they are
    /// still offered for the next take.
    func stopSource()

    /// Turns off the active source and stops watching for glasses. Called only when recording mode
    /// ends, not after each take: the glasses would disappear from the sources.
    func stopForTake()

    /// Sets who receives each frame of the active source, for the video compositor. It is a second
    /// consumer: the on-screen preview is not affected. nil to stop.
    func setFrameOutputHandler(_ handler: (@MainActor (CMSampleBuffer) -> Void)?)
}

@MainActor
public enum LiveVideoSourceHook {
    /// Registered by the platform that supports it (only iOS).
    public static weak var manager: LiveVideoSourceManaging?
}

/// Bluetooth names of the camera glasses seen by Meta's SDK (such as "RB Meta 01XG").
/// `GlassesVideoSource` registers them and SharedAudioCapture's microphone selection reads them:
/// the glasses also offer a hands-free microphone, and nothing else in `availableInputs` tells it
/// from AirPods or a car. Kept in UserDefaults because the SDK is only watched in recording mode,
/// while the microphone is chosen in every voice conversation.
public enum WearableCameraDevices {
    private static let defaultsKey = "knownWearableCameraDeviceNames"

    public static func register(names: [String]) {
        guard !names.isEmpty else { return }
        let known = Set(UserDefaults.standard.stringArray(forKey: defaultsKey) ?? [])
        let merged = known.union(names)
        guard merged != known else { return }
        UserDefaults.standard.set(merged.sorted(), forKey: defaultsKey)
    }

    /// Whether the audio port belongs to known camera glasses. Compares the port's name with the
    /// SDK's `Device.name`.
    public static func isKnownCamera(portName: String) -> Bool {
        (UserDefaults.standard.stringArray(forKey: defaultsKey) ?? []).contains(portName)
    }
}
