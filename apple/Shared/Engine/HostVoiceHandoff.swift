// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import Foundation
import KoeWire
import os

/// Voice mode between devices over one host: the three notices of `voice.handoff`. The engine
/// relays each to every other authenticated connection, never back to its sender.
///
/// - `request`: another device wants voice mode; this one stops its own and answers `response`.
/// - `response`: the device asked released the audio; the pending activation goes ahead.
/// - `active: true`: another device turned voice mode on (the safety net); this one stops.
///
/// Anything else (`active: false`, no fields, a `handoff` this version does not know) is ignored.
@MainActor
final class HostVoiceHandoff {
    /// Voice mode stops because another device asked for it (`ActionDispatcher.stopVoiceModeForHandoff`).
    var onStopForHandoff: (() -> Void)?
    /// Voice mode stops because another device turned it on (`.stopVoiceMode`).
    var onStopVoice: (() -> Void)?
    /// The device asked released the audio (`VoiceServicesAdapter.handoffResponseReceived`).
    var onResponse: (() -> Void)?
    /// Whether voice mode is still on when a pending `active` notice can finally go out: once
    /// the user turned it off there is nothing to announce (and announcing would stop the
    /// device that has it).
    var isVoiceActive: () -> Bool = { true }

    private let client: EngineClient
    /// The connection is up and trusted, as the core's lifecycle last said.
    private(set) var isAuthenticated = false
    private var pendingActive = false
    private var isStopped = false
    private let follower = EngineMirrorWorker()
    private let writer = EngineMirrorWorker()
    private let output: AsyncStream<VoiceHandoff>.Continuation

    init(client: EngineClient) {
        self.client = client
        let (frames, output) = AsyncStream.makeStream(of: VoiceHandoff.self, bufferingPolicy: .unbounded)
        self.output = output
        writer.start {
            for await frame in frames {
                do {
                    try await client.sendStream(frame)
                } catch {
                    Logger.engine.info("voice.handoff not sent: \(String(describing: error), privacy: .public)")
                }
            }
        }
        follow()
    }

    /// Whether an `active` notice waits for the connection to authenticate; kept after
    /// `stop()`, so the next host's connection can send it instead.
    var hasPendingActive: Bool { pendingActive }

    /// Asks the other devices to release the audio before this one turns voice mode on.
    /// False, at once, without an authenticated connection: the caller activates without waiting.
    func requestHandoff() -> Bool {
        guard isAuthenticated, !isStopped else { return false }
        output.yield(VoiceHandoff(handoff: .request))
        return true
    }

    /// Voice mode turned on here: the other devices turn theirs off. Without an authenticated
    /// connection the notice waits for the next one.
    func announceActive() {
        guard !isStopped else { return }
        if isAuthenticated {
            output.yield(VoiceHandoff(active: true))
        } else {
            pendingActive = true
        }
    }

    /// The host is let go of: nothing more is sent nor acted upon.
    func stop() {
        guard !isStopped else { return }
        isStopped = true
        follower.cancel()
        writer.cancel()
        output.finish()
    }

    // MARK: Engine

    /// The stream is registered before the lifecycle is followed, so a notice that comes
    /// right after the handshake is not missed.
    private func follow() {
        let client = client
        follower.start { [weak self] in
            let frames = await client.streams([.voiceHandoff])
            let reader = Task { [weak self] in
                for await message in frames {
                    guard let self else { return }
                    await self.receive(message)
                }
            }
            let lifecycle = await client.lifecycle()
            await withTaskCancellationHandler {
                for await event in lifecycle {
                    guard let self else { break }
                    await self.handle(event)
                }
            } onCancel: {
                reader.cancel()
            }
            reader.cancel()
        }
    }

    private func handle(_ event: EngineLifecycleEvent) {
        guard !isStopped else { return }
        switch event {
        case .connected(let info):
            isAuthenticated = info.authenticated
            guard info.authenticated, pendingActive else { return }
            pendingActive = false
            if isVoiceActive() { output.yield(VoiceHandoff(active: true)) }
        case .disconnected:
            isAuthenticated = false
        case .reloadNeeded:
            break
        }
    }

    /// One `voice.handoff` of another device. Visible to tests.
    func receive(_ message: Message) {
        guard !isStopped, case .voiceHandoff(let notice) = message else { return }
        switch notice.handoff {
        case .request?:
            onStopForHandoff?()
            output.yield(VoiceHandoff(handoff: .response))
        case .response?:
            onResponse?()
        case .unknown?:
            break
        case nil:
            if notice.active == true { onStopVoice?() }
        }
    }
}
