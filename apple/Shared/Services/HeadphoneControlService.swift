// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.
//
// Service to control the app via headphones/media keys (physical buttons)
// - Next/Previous track: Skip TTS
// - Play/Pause: Mute/Unmute
//
// Works on iOS (Bluetooth/Lightning headphones) and macOS (media keys)

import Foundation
import MediaPlayer
import os

#if os(iOS)
import AVFoundation
#endif

@MainActor
public class HeadphoneControlService {
    private var isConfigured = false

    /// The targets registered in MPRemoteCommandCenter. They must be removed on disable(), or the
    /// next configure() doubles the handlers and each press skips twice.
    private var commandTargets: [(command: MPRemoteCommand, token: Any)] = []

    // Callbacks
    public var onSkipTTS: (() -> Void)?
    public var onToggleMute: (() -> Void)?

    public init() {}

    public func configure() {
        guard !isConfigured else { return }

        #if os(iOS)
        // iOS delivers these events only to an app with an active audio session. SharedAudioCapture
        // sets this same category when it starts recording, so act only if it has not, and off the
        // main thread: setCategory and setActive can block for seconds while Bluetooth HFP
        // negotiates.
        let audioSession = AVAudioSession.sharedInstance()
        if audioSession.category != .playAndRecord {
            DispatchQueue.global(qos: .userInitiated).async {
                do {
                    try audioSession.setCategory(.playAndRecord, mode: .default, options: [.allowBluetoothHFP, .defaultToSpeaker])
                    try audioSession.setActive(true)
                } catch {
                    Logger.headphoneControl.error("Error configuring audio session: \(error, privacy: .public)")
                }
            }
        }
        #endif

        let commandCenter = MPRemoteCommandCenter.shared()

        // Next track = Skip TTS
        commandCenter.nextTrackCommand.isEnabled = true
        let nextToken = commandCenter.nextTrackCommand.addTarget { [weak self] _ in
            Logger.headphoneControl.debug("Next track pressed - Skip TTS")
            Task { @MainActor in
                self?.onSkipTTS?()
            }
            return .success
        }
        commandTargets.append((commandCenter.nextTrackCommand, nextToken))

        // Previous track = Skip TTS too, for convenience
        commandCenter.previousTrackCommand.isEnabled = true
        let prevToken = commandCenter.previousTrackCommand.addTarget { [weak self] _ in
            Logger.headphoneControl.debug("Previous track pressed - Skip TTS")
            Task { @MainActor in
                self?.onSkipTTS?()
            }
            return .success
        }
        commandTargets.append((commandCenter.previousTrackCommand, prevToken))

        // Play/Pause = Toggle Mute
        commandCenter.togglePlayPauseCommand.isEnabled = true
        let playPauseToken = commandCenter.togglePlayPauseCommand.addTarget { [weak self] _ in
            Logger.headphoneControl.debug("Play/Pause pressed - Toggle Mute")
            Task { @MainActor in
                self?.onToggleMute?()
            }
            return .success
        }
        commandTargets.append((commandCenter.togglePlayPauseCommand, playPauseToken))

        // The system shows the controls only for an app with "Now Playing" info.
        updateNowPlayingInfo()

        isConfigured = true
        Logger.headphoneControl.info("Headphone/media key controls configured")
    }

    public func disable() {
        guard isConfigured else { return }

        let commandCenter = MPRemoteCommandCenter.shared()
        commandCenter.nextTrackCommand.isEnabled = false
        commandCenter.previousTrackCommand.isEnabled = false
        commandCenter.togglePlayPauseCommand.isEnabled = false

        for (command, token) in commandTargets {
            command.removeTarget(token)
        }
        commandTargets.removeAll()

        MPNowPlayingInfoCenter.default().nowPlayingInfo = nil
        #if os(macOS)
        MPNowPlayingInfoCenter.default().playbackState = .stopped
        #endif

        isConfigured = false
        Logger.headphoneControl.info("Headphone/media key controls disabled")
    }

    public func updateNowPlayingInfo(isListening: Bool = true) {
        var info = [String: Any]()
        info[MPMediaItemPropertyTitle] = isListening ? L10n.listening : L10n.appName
        info[MPMediaItemPropertyArtist] = L10n.appName
        info[MPNowPlayingInfoPropertyPlaybackRate] = isListening ? 1.0 : 0.0

        MPNowPlayingInfoCenter.default().nowPlayingInfo = info

        #if os(macOS)
        // macOS sends media keys and AirPods gestures only to an app whose playbackState is
        // .playing; iOS infers it from the active audio.
        MPNowPlayingInfoCenter.default().playbackState = isListening ? .playing : .paused
        #endif
    }
}
