// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import Foundation

/// Voice mode between this Mac and the devices of its own engine (`voice.handoff`, relayed by
/// the engine to every other connection). `EngineService` installs it on the local engine's
/// connection when it makes it, as it does the device rpcs; the Mac keeps that one connection
/// for the whole run, reconnections included.
///
/// The same three notices as iOS (`HostVoiceHandoff`): an iPhone that turns voice on asks the
/// Mac to release the audio (`request`, answered with `response`) and then announces it
/// (`active: true`); the Mac does the same when the user turns voice on here.
///
/// Remote engines stay out of it: the
/// devices this Mac hands voice to are the ones paired with its own engine.
@MainActor
final class MacVoiceHandoff {
    /// What the handoff does to this Mac's voice mode.
    struct Voice {
        /// Another device asked for the audio (`ActionDispatcher.stopVoiceModeForHandoff`).
        var stopForHandoff: () -> Void
        /// Another device turned voice on (`.stopVoiceMode`).
        var stop: () -> Void
        /// The device asked released the audio (`VoiceServicesAdapter.handoffResponseReceived`).
        var responseReceived: () -> Void
        /// Voice mode is still on (a pending `active` notice is dropped otherwise).
        var isActive: () -> Bool
    }

    private let voice: Voice
    /// The local engine's side of the handoff, once the connection is made.
    private(set) var handoff: HostVoiceHandoff?
    /// Voice turned on before the connection was made: announced once it is.
    private var pendingActive = false

    init(voice: Voice) {
        self.voice = voice
    }

    /// The app's: the dispatcher's voice mode and its adapter's handoff callbacks.
    convenience init(dispatcher: ActionDispatcher, appState: AppState) {
        self.init(voice: Voice(
            stopForHandoff: { [weak dispatcher] in dispatcher?.stopVoiceModeForHandoff() },
            stop: { [weak dispatcher] in dispatcher?.dispatch(.stopVoiceMode) },
            responseReceived: { [weak dispatcher] in dispatcher?.voiceFSMAdapter?.handoffResponseReceived() },
            isActive: { [weak appState] in appState?.isVoiceModeActive ?? false }))
        let adapter = dispatcher.voiceFSMAdapter
        adapter?.onVoiceActivated = { [weak self] in self?.voiceActivated() }
        adapter?.onHandoffRequest = { [weak self] in self?.requestHandoff() ?? false }
    }

    /// The local engine's connection, as `EngineService` makes it. A new one replaces the
    /// previous, which stops; an `active` notice still pending moves to it.
    func adopt(_ client: EngineClient) {
        let previous = handoff
        previous?.stop()
        let next = HostVoiceHandoff(client: client)
        next.onStopForHandoff = { [voice] in voice.stopForHandoff() }
        next.onStopVoice = { [voice] in voice.stop() }
        next.onResponse = { [voice] in voice.responseReceived() }
        next.isVoiceActive = { [voice] in voice.isActive() }
        handoff = next
        if pendingActive || previous?.hasPendingActive == true {
            pendingActive = false
            next.announceActive()
        }
    }

    /// Voice turned on in this Mac: the other devices turn theirs off.
    func voiceActivated() {
        if let handoff {
            handoff.announceActive()
        } else {
            pendingActive = true
        }
    }

    /// Asks the other devices to release the audio before voice turns on here. False at once
    /// without an authenticated connection, so voice turns on without waiting.
    func requestHandoff() -> Bool {
        handoff?.requestHandoff() ?? false
    }

    func stop() {
        handoff?.stop()
        handoff = nil
        pendingActive = false
    }
}
