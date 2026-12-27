// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.
//
// Hook point for recording the session window on video during a take. The real implementation
// (ReplayKit or the overlay compositor) is in iOS/Services/SessionVideoRecorder.swift, registered
// by iOSServices. On macOS nothing is registered, so the calls do nothing and SharedAudioCapture
// records audio only (see RealtimeAudioMixer.swift).

@preconcurrency import AVFoundation
import Foundation
import os

@MainActor
public protocol SessionVideoRecording: AnyObject {
    /// Called on entering recording mode (long press), before the user presses record. Starts the
    /// overlay's composition service: one compositor per session, alive for the whole recording
    /// mode, which the preview and the takes only consume.
    func prepareOverlay(sessionId: UUID?)

    /// Called on leaving recording mode: stops the overlay's composition service.
    func endOverlay()

    /// `sessionId`: the session being recorded, nil if none is active. It decides whether the take
    /// uses the overlay and which terminal it shows; ReplayKit does not need it.
    func startRecording(stamp: String, sessionId: UUID?)
    func stopRecording()
}

@MainActor
public enum SessionVideoRecordingHook {
    /// Registered by the platform that supports it (only iOS).
    public static weak var recorder: SessionVideoRecording?

    /// Stamp that names the video pipeline's file. Apart from the one of an audio-only take, which
    /// is made when the audio engine opens the take.
    public static func makeStamp() -> String {
        TakeStamp.string()
    }

    // MARK: - Real-time audio forwarding

    /// Send each microphone buffer (copied and ducked by `MicSegmentForwarder`) and each buffer of
    /// the agent's output (TTS and tones, from the main mixer's tap) to the video pipeline while it
    /// has a take open. SharedAudioCapture then writes nothing itself, so a take never has two
    /// writers. nil when there is no such take: SharedAudioCapture uses its own
    /// `TakeAudioOnlyWriter`.
    ///
    /// Outside the main actor: they are called on the real-time audio thread, where a hop to main
    /// per buffer would add latency and jitter.
    ///
    /// Behind an unfair lock and not just `nonisolated(unsafe)`: they are written from the main
    /// actor and read from the audio threads, and a closure is a reference-counted pair (function,
    /// context) that an unsynchronized reader could see half written or keep after its context is
    /// freed. Uncontended, the lock costs nanoseconds per buffer, and unlike NSLock it donates
    /// priority to the writer when the audio thread waits for it.
    ///
    /// The `UInt64` is the host clock (`mach_absolute_time()`) when the buffer reached the tap,
    /// because the input tap's `AVAudioTime.hostTime` can be invalid on a real device. With
    /// ReplayKit the agent's track comes from `.audioApp`, and `appendKoe` only counts if the take
    /// falls back to audio only.
    // The setters take the old closure out and release it outside the lock: releasing its context
    // (possibly a whole pipeline and writer) inside would hold up the audio thread.
    public nonisolated static var appendMic: ((AVAudioPCMBuffer, UInt64) -> Void)? {
        get { recordingHooks.withLockUnchecked { $0.appendMic } }
        set {
            let old = recordingHooks.withLockUnchecked { hooks -> ((AVAudioPCMBuffer, UInt64) -> Void)? in
                let previous = hooks.appendMic
                hooks.appendMic = newValue
                return previous
            }
            _ = old
        }
    }

    public nonisolated static var appendKoe: ((AVAudioPCMBuffer, UInt64) -> Void)? {
        get { recordingHooks.withLockUnchecked { $0.appendKoe } }
        set {
            let old = recordingHooks.withLockUnchecked { hooks -> ((AVAudioPCMBuffer, UInt64) -> Void)? in
                let previous = hooks.appendKoe
                hooks.appendKoe = newValue
                return previous
            }
            _ = old
        }
    }

    /// PARALLEL consumers of the same taps for the live RTMP stream. Unlike `appendMic`/`appendKoe`,
    /// they do not need an open take: the live stream is independent of
    /// takes and needs audio as soon as it is publishing, with or without a
    /// take. Only `LiveStreamPublisher` sets and clears them; same thread
    /// and host-clock conventions as the ones above. The buffers are the
    /// SAME objects the take hooks get (a single copy in the tap): read
    /// only, nobody mutates them after handing them over.
    public nonisolated static var streamMic: ((AVAudioPCMBuffer, UInt64) -> Void)? {
        get { recordingHooks.withLockUnchecked { $0.streamMic } }
        set {
            let old = recordingHooks.withLockUnchecked { hooks -> ((AVAudioPCMBuffer, UInt64) -> Void)? in
                let previous = hooks.streamMic
                hooks.streamMic = newValue
                return previous
            }
            _ = old
        }
    }

    public nonisolated static var streamKoe: ((AVAudioPCMBuffer, UInt64) -> Void)? {
        get { recordingHooks.withLockUnchecked { $0.streamKoe } }
        set {
            let old = recordingHooks.withLockUnchecked { hooks -> ((AVAudioPCMBuffer, UInt64) -> Void)? in
                let previous = hooks.streamKoe
                hooks.streamKoe = newValue
                return previous
            }
            _ = old
        }
    }
}

/// Storage of the hooks. `uncheckedState` below because closures are not Sendable; the lock, the
/// only way in, is what makes it safe.
private nonisolated struct RecordingHooks {
    var appendMic: ((AVAudioPCMBuffer, UInt64) -> Void)?
    var appendKoe: ((AVAudioPCMBuffer, UInt64) -> Void)?
    var streamMic: ((AVAudioPCMBuffer, UInt64) -> Void)?
    var streamKoe: ((AVAudioPCMBuffer, UInt64) -> Void)?
}

/// Explicitly `nonisolated`: the iOS target isolates globals to the main actor by default, and the
/// nonisolated getters above could not reach it.
private nonisolated let recordingHooks = OSAllocatedUnfairLock(uncheckedState: RecordingHooks())
