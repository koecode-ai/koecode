// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.
//
// Single pipeline for a take: video (the screen through ReplayKit, or the content overlay's
// compositor) plus mic and Koe (TTS and tones) audio, all inside the SAME AVAssetWriter, with no
// later mux. It registers in SessionVideoRecordingHook and starts and stops together with the take's
// audio recording.
//
// If no video arrives (ReplayKit denied, or any other reason) it falls back to a TakeAudioOnlyWriter
// with the same mic and Koe audio forwarded by SharedAudioCapture: video is best effort and must
// never cost the conversation its audio.

import Foundation
import ReplayKit
@preconcurrency import AVFoundation
import CoreMedia
import UIKit
import os

// MARK: - Unified video and audio writer

/// One `AVAssetWriter` with a video input (HEVC) and AAC audio, either as two
/// tracks (mic and Koe) or, with `mixedAudio`, as a single one with both summed.
///
/// With two tracks each source keeps its own timestamps, so a gap in one (e.g. the
/// audio engine restarting during the take) cannot shift the other, and players mix
/// them on playback.
private final class UnifiedWriter: @unchecked Sendable {
    let url: URL
    private let writer: AVAssetWriter
    private let videoInput: AVAssetWriterInput
    /// With `mixedAudio`, THE audio track of the file (mic and Koe already
    /// summed); without it, only the mic's.
    private let micInput: AVAssetWriterInput
    /// `nil` with `mixedAudio`: there is no second track.
    private let koeInput: AVAssetWriterInput?
    private var sessionStarted = false
    /// Guards EVERY call to the AVAssetWriterInputs: a buffer still in flight from
    /// the audio tap's thread can append just as `finish()` marks the inputs as
    /// finished from another thread, and AVAssetWriterInput crashes on that race.
    /// `isFinishing` drops any submit that loses it.
    ///
    /// An unfair lock and not NSLock because it is held across writer appends from
    /// both the MainActor and the audio tap's thread: os_unfair_lock donates the
    /// waiter's priority to the holder, and NSLock does not. It is not reentrant.
    private let lock = OSAllocatedUnfairLock()
    private var isFinishing = false
    /// Stereo to mono downmix of Koe's audio in overlay mode (see `submitKoe`).
    /// Created with the first buffer's format; only touched under `lock`.
    private var koeDownmix: MonoDownmixConverter?
    /// Whether the first failed append was logged. A single one moves the writer
    /// to `.failed` and everything after it is lost silently.
    private var loggedAppendIssue = false
    private var loggedKoeConvertIssue = false

    // MARK: - Single mixed track (FeatureFlags.singleMixedAudioTrack)

    /// Sums mic and Koe in real time and writes ONE track, so the file is ready to
    /// publish (see the flag). `SimpleAudioMixer` pairs them by accumulated
    /// samples, so the two taps may deliver at different rates.
    private let mixedAudio: Bool
    /// Format of the mixed track, the same the AAC outputSettings declare. As it is
    /// known beforehand, the mixer can be created with the FIRST mic buffer, and
    /// Koe's audio only has to arrive already converted to it.
    private static let mixSampleRate: Double = 44100
    private let mixFormat = AVAudioFormat(standardFormatWithSampleRate: UnifiedWriter.mixSampleRate, channels: 1)!
    private var audioMixer: SimpleAudioMixer?
    /// Mic format the mixer was built with. If it changes during the take (the
    /// engine restarts on a route change) the mixer must be rebuilt, or its
    /// converter would return nil from then on and the take would lose the mic.
    private var mixMicFormat: AVAudioFormat?
    /// PTS of the first mixed sample. The next ones advance by accumulated samples:
    /// the mixer delivers continuous audio, so counting is steadier than stamping
    /// each chunk with the clock.
    private var mixAnchor: CMTime?
    private var mixFramesEmitted: CMTimeValue = 0

    /// `videoSize` is in pixels, not points: the device's screen for ReplayKit, the
    /// compositor's output for overlay mode.
    init(stamp: String, videoSize: CGSize, mixedAudio: Bool) throws {
        self.mixedAudio = mixedAudio
        let dir = SessionRecordingMixer.recordingsDirectory
        try FileManager.default.createDirectory(at: dir, withIntermediateDirectories: true)
        url = dir.appendingPathComponent("\(stamp)-ui.mov")
        writer = try AVAssetWriter(outputURL: url, fileType: .mov)

        let videoSettings: [String: Any] = [
            AVVideoCodecKey: AVVideoCodecType.hevc,
            AVVideoWidthKey: Int(videoSize.width),
            AVVideoHeightKey: Int(videoSize.height),
        ]
        videoInput = AVAssetWriterInput(mediaType: .video, outputSettings: videoSettings)
        videoInput.expectsMediaDataInRealTime = true
        writer.add(videoInput)

        let audioSettings: [String: Any] = [
            AVFormatIDKey: kAudioFormatMPEG4AAC,
            AVSampleRateKey: Self.mixSampleRate,
            AVNumberOfChannelsKey: 1,
        ]
        micInput = AVAssetWriterInput(mediaType: .audio, outputSettings: audioSettings)
        micInput.expectsMediaDataInRealTime = true
        writer.add(micInput)

        if mixedAudio {
            koeInput = nil
        } else {
            let koe = AVAssetWriterInput(mediaType: .audio, outputSettings: audioSettings)
            koe.expectsMediaDataInRealTime = true
            writer.add(koe)
            koeInput = koe
        }
    }

    func submitVideo(_ sampleBuffer: CMSampleBuffer) {
        lock.lock()
        defer { lock.unlock() }
        guard !isFinishing else { return }
        ensureSessionStartedLocked(at: CMSampleBufferGetPresentationTimeStamp(sampleBuffer))
        guard videoInput.isReadyForMoreMediaData else { return }
        noteAppendLocked(videoInput.append(sampleBuffer), track: "video")
    }

    /// ReplayKit's `.audioApp` is already a PCM CMSampleBuffer with the right PTS, so
    /// it goes to its track as is.
    func submitAudioApp(_ sampleBuffer: CMSampleBuffer) {
        lock.lock()
        defer { lock.unlock() }
        guard !isFinishing else { return }
        // Only the ReplayKit path gets here, and it never has a mixed track (see
        // FeatureFlags.singleMixedAudioTrack).
        guard let koeInput else { return }
        ensureSessionStartedLocked(at: CMSampleBufferGetPresentationTimeStamp(sampleBuffer))
        guard koeInput.isReadyForMoreMediaData else { return }
        noteAppendLocked(koeInput.append(sampleBuffer), track: "koe-audioApp")
    }

    /// The mic arrives as `AVAudioPCMBuffer`, so its CMSampleBuffer is built here,
    /// outside the lock because it does not touch the writer.
    ///
    /// `hostTime` is when the tap DELIVERS the buffer, the end of its capture window.
    /// Using it as the PTS would delay the mic by a whole buffer (~100 ms at 4800
    /// frames and 48 kHz) and break lip sync, so the buffer's duration is subtracted
    /// to get the instant of its FIRST sample.
    func submitMic(_ buffer: AVAudioPCMBuffer, hostTime: UInt64) {
        let endOfBufferPts = CMClockMakeHostTimeFromSystemUnits(hostTime)
        let bufferDuration = CMTime(value: CMTimeValue(buffer.frameLength), timescale: CMTimeScale(buffer.format.sampleRate))
        let pts = CMTimeSubtract(endOfBufferPts, bufferDuration)
        if mixedAudio {
            lock.lock()
            defer { lock.unlock() }
            guard !isFinishing else { return }
            // The mix is anchored at the first mic instant: the mixer delivers mic
            // and Koe paired from there.
            if mixAnchor == nil {
                mixAnchor = pts
                ensureSessionStartedLocked(at: pts)
            }
            ensureMixerLocked(micFormat: buffer.format)
            audioMixer?.submitMic(buffer)
            return
        }
        guard let sampleBuffer = PCMSampleBufferFactory.makeSampleBuffer(pcmBuffer: buffer, presentationTime: pts) else { return }
        lock.lock()
        defer { lock.unlock() }
        guard !isFinishing else { return }
        ensureSessionStartedLocked(at: pts)
        guard micInput.isReadyForMoreMediaData else { return }
        noteAppendLocked(micInput.append(sampleBuffer), track: "mic")
    }

    /// Call with `lock` held. Creates the mixer of the single track, or rebuilds it
    /// if the input format changed.
    private func ensureMixerLocked(micFormat: AVAudioFormat) {
        guard audioMixer == nil || mixMicFormat != micFormat else { return }
        audioMixer?.flush()
        let mixer = SimpleAudioMixer(micFormat: micFormat, koeFormat: mixFormat)
        // `onMixed` is called SYNCHRONOUSLY from submitMic, submitKoe and flush, with
        // our lock already held; the lock is not reentrant, so the append does not
        // take it again.
        mixer.onMixed = { [weak self] mixedBuffer in
            self?.appendMixedLocked(mixedBuffer)
        }
        audioMixer = mixer
        mixMicFormat = micFormat
    }

    /// Call with `lock` held (see `ensureMixerLocked`).
    private func appendMixedLocked(_ buffer: AVAudioPCMBuffer) {
        guard !isFinishing, let anchor = mixAnchor else { return }
        let pts = CMTimeAdd(anchor, CMTime(value: mixFramesEmitted, timescale: CMTimeScale(Self.mixSampleRate)))
        mixFramesEmitted += CMTimeValue(buffer.frameLength)
        guard let sampleBuffer = PCMSampleBufferFactory.makeSampleBuffer(pcmBuffer: buffer, presentationTime: pts) else { return }
        guard micInput.isReadyForMoreMediaData else { return }
        noteAppendLocked(micInput.append(sampleBuffer), track: "mix")
    }

    /// Counterpart of `submitMic` for Koe's audio in overlay mode, where there is no
    /// ReplayKit `.audioApp` and it comes from the mainMixerNode tap as
    /// `AVAudioPCMBuffer`. Unlike the mic's, the buffer's duration is NOT subtracted: the
    /// output tap delivers each buffer just BEFORE it plays, so its arrival is already
    /// close to its first sample.
    ///
    /// The buffer goes down to MONO first: the tap delivers non-interleaved stereo, which
    /// makes the append fail (-11800/-12780) on a track declared with one channel, and a
    /// failed append loses the whole file. The conversion runs under the lock: this can be
    /// called at once from the tap's thread and from the drain in `commitToVideo`, and the
    /// converter has state.
    func submitKoe(_ buffer: AVAudioPCMBuffer, hostTime: UInt64) {
        let pts = CMClockMakeHostTimeFromSystemUnits(hostTime)
        lock.lock()
        defer { lock.unlock() }
        guard !isFinishing else { return }
        // Rebuild the converter if the input format changes during the take (the
        // engine restarts on a route change): the old one would return nil from then
        // on and leave Koe silent. The TARGET sample rate is kept, because the track
        // cannot change it with the take open. For the mixed track the audio must
        // arrive ALREADY in the output format, since the mixer does not convert Koe's;
        // otherwise mono at its own rate is enough.
        let koeTargetRate = mixedAudio ? Self.mixSampleRate : buffer.format.sampleRate
        if let existing = koeDownmix {
            if existing.sourceFormat != buffer.format {
                koeDownmix = MonoDownmixConverter(from: buffer.format, targetSampleRate: existing.targetFormat.sampleRate)
            }
        } else {
            koeDownmix = MonoDownmixConverter(from: buffer.format, targetSampleRate: koeTargetRate)
        }
        guard let mono = koeDownmix?.convert(buffer) else {
            if !loggedKoeConvertIssue {
                loggedKoeConvertIssue = true
                Logger.sessionVideoRecorder.error("Downmix de koe fallido (formato \(buffer.format)) — pista de koe sin audio desde aquí")
            }
            return
        }
        if mixedAudio {
            // With no mixer yet (before the first mic buffer) it is dropped: only
            // milliseconds at the start, as both taps live in the same engine.
            audioMixer?.submitKoe(mono)
            return
        }
        guard let koeInput else { return }
        guard let sampleBuffer = PCMSampleBufferFactory.makeSampleBuffer(pcmBuffer: mono, presentationTime: pts) else { return }
        ensureSessionStartedLocked(at: pts)
        guard koeInput.isReadyForMoreMediaData else { return }
        noteAppendLocked(koeInput.append(sampleBuffer), track: "koe-tap")
    }

    /// Call with `lock` held.
    private func ensureSessionStartedLocked(at time: CMTime) {
        guard !sessionStarted else { return }
        writer.startWriting()
        writer.startSession(atSourceTime: time)
        sessionStarted = true
    }

    /// Call with `lock` held. Logs the FIRST failed append with the writer's error.
    private func noteAppendLocked(_ ok: Bool, track: String) {
        guard !ok, !loggedAppendIssue else { return }
        loggedAppendIssue = true
        Logger.sessionVideoRecorder.error("Primer append fallido en pista \(track) status=\(self.writer.status.rawValue) error=\(String(describing: self.writer.error))")
    }

    /// Takes the lock in a synchronous function because Swift 6 does not allow
    /// lock()/unlock() directly in an async context such as `finish()`.
    private func markAsFinishing() -> Bool {
        lock.lock()
        defer { lock.unlock() }
        // Flush the mixer BEFORE marking the input as finished, or the last stretch
        // of audio would be lost (up to ~2 s when the sources are uneven). `flush`
        // calls `onMixed` inline, which needs `isFinishing` still false.
        audioMixer?.flush()
        isFinishing = true
        let wasStarted = sessionStarted
        if wasStarted {
            videoInput.markAsFinished()
            micInput.markAsFinished()
            koeInput?.markAsFinished()
        }
        return wasStarted
    }

    func finish() async -> URL? {
        guard markAsFinishing() else {
            writer.cancelWriting()
            return nil
        }
        await writer.finishWriting()
        if writer.status != .completed {
            Logger.sessionVideoRecorder.error("finishWriting no completado, status=\(self.writer.status.rawValue) error=\(String(describing: self.writer.error))")
        }
        return writer.status == .completed ? url : nil
    }
}

// MARK: - Pipeline of a take (video or audio only)

/// Coordinates the whole take: keeps mic and Koe audio while it is unknown whether
/// video will arrive, then commits to a UnifiedWriter (first frame) or to a
/// TakeAudioOnlyWriter (no video), never both, so a video failure never loses the
/// conversation's audio.
private final class TakeCapturePipeline: @unchecked Sendable {
    private let stamp: String
    private let videoSize: CGSize
    /// `true` in overlay mode: the video comes from the compositor and not from
    /// ReplayKit, so there is no `.audioApp` and Koe's audio must come from the
    /// mainMixerNode tap.
    private let koeFromEngineTap: Bool
    /// Unfair lock for the same reason as `UnifiedWriter`'s: the audio tap's thread and
    /// the MainActor contend for it, and `commitToVideo` drains while holding it.
    private let lock = OSAllocatedUnfairLock()

    private enum Outcome {
        case undecided
        case video(UnifiedWriter)
        case audioOnly(TakeAudioOnlyWriter)
    }
    private var outcome: Outcome = .undecided

    private var pendingMic: [(AVAudioPCMBuffer, UInt64)] = []
    private var pendingKoe: [(AVAudioPCMBuffer, UInt64)] = []
    /// Memory bound while the outcome is unknown: several seconds of buffers, more than
    /// ReplayKit takes to succeed or fail.
    private let maxPending = 200

    init(stamp: String, videoSize: CGSize, koeFromEngineTap: Bool) {
        self.stamp = stamp
        self.videoSize = videoSize
        self.koeFromEngineTap = koeFromEngineTap
    }

    func submitMic(_ buffer: AVAudioPCMBuffer, hostTime: UInt64) {
        lock.lock()
        switch outcome {
        case .undecided:
            pendingMic.append((buffer, hostTime))
            if pendingMic.count > maxPending { pendingMic.removeFirst() }
            lock.unlock()
        case .video(let writer):
            lock.unlock()
            writer.submitMic(buffer, hostTime: hostTime)
        case .audioOnly(let writer):
            lock.unlock()
            writer.submitMic(buffer)
        }
    }

    func submitKoe(_ buffer: AVAudioPCMBuffer, hostTime: UInt64) {
        lock.lock()
        switch outcome {
        case .undecided:
            pendingKoe.append((buffer, hostTime))
            if pendingKoe.count > maxPending { pendingKoe.removeFirst() }
            lock.unlock()
        case .video(let writer):
            lock.unlock()
            // With ReplayKit, Koe's audio arrives through `.audioApp` and this buffer
            // is dropped; in overlay mode this tap IS its source.
            if koeFromEngineTap {
                writer.submitKoe(buffer, hostTime: hostTime)
            }
        case .audioOnly(let writer):
            lock.unlock()
            writer.submitKoe(buffer)
        }
    }

    /// First video frame, or ReplayKit's first `.audioApp`: the take has video.
    /// Idempotent: always returns the same writer once decided.
    func commitToVideo() -> UnifiedWriter? {
        lock.lock()
        switch outcome {
        case .video(let writer):
            lock.unlock()
            return writer
        case .audioOnly:
            lock.unlock()
            return nil
        case .undecided:
            // A single mixed track only on the overlay path, where mic and Koe both
            // arrive as PCM and can be summed (see the flag).
            let mixedAudio = FeatureFlags.singleMixedAudioTrack && koeFromEngineTap
            guard let writer = try? UnifiedWriter(stamp: stamp, videoSize: videoSize, mixedAudio: mixedAudio) else { lock.unlock(); return nil }
            outcome = .video(writer)
            let mic = pendingMic
            pendingMic.removeAll()
            // With ReplayKit the pending Koe audio is dropped, because its track comes
            // from `.audioApp`; in overlay mode it is drained like the mic's.
            let koe = koeFromEngineTap ? pendingKoe : []
            pendingKoe.removeAll()
            // Drain INSIDE the lock: otherwise a concurrent submitMic from the audio
            // thread would see `.video` and slip a NEWER buffer ahead of the pending
            // ones, and out-of-order PTS move the whole AVAssetWriter to `.failed`. The
            // audio thread waits for up to `maxPending` appends per source, once per take.
            for (buffer, hostTime) in mic { writer.submitMic(buffer, hostTime: hostTime) }
            for (buffer, hostTime) in koe { writer.submitKoe(buffer, hostTime: hostTime) }
            lock.unlock()
            return writer
        }
    }

    /// ReplayKit failed before delivering any frame, or the take ended first: falls back
    /// to audio only with what is pending.
    func commitToAudioOnlyIfNeeded() -> TakeAudioOnlyWriter? {
        lock.lock()
        switch outcome {
        case .audioOnly(let writer):
            lock.unlock()
            return writer
        case .video:
            lock.unlock()
            return nil
        case .undecided:
            guard let micFormat = pendingMic.first?.0.format,
                  let koeFormat = pendingKoe.first?.0.format,
                  let writer = try? TakeAudioOnlyWriter(stamp: stamp, micFormat: micFormat, koeFormat: koeFormat) else {
                lock.unlock()
                Logger.sessionVideoRecorder.warning("Vídeo no arrancó y no hay audio en cola todavía: toma sin contenido")
                return nil
            }
            outcome = .audioOnly(writer)
            let mic = pendingMic
            let koe = pendingKoe
            pendingMic.removeAll()
            pendingKoe.removeAll()
            // Inside the lock for the same reason as in commitToVideo().
            for (buffer, _) in mic { writer.submitMic(buffer) }
            for (buffer, _) in koe { writer.submitKoe(buffer) }
            lock.unlock()
            return writer
        }
    }

    /// Synchronous for the same reason as `UnifiedWriter.markAsFinishing()`.
    private func currentOutcomeLocked() -> Outcome {
        lock.lock()
        defer { lock.unlock() }
        return outcome
    }

    func finish() async -> URL? {
        switch currentOutcomeLocked() {
        case .video(let writer):
            return await writer.finish()
        case .audioOnly(let writer):
            return await writer.finish()
        case .undecided:
            guard let writer = commitToAudioOnlyIfNeeded() else { return nil }
            return await writer.finish()
        }
    }
}

// MARK: - SessionVideoRecording

@MainActor
final class SessionVideoRecorder: NSObject, SessionVideoRecording {
    private var pipeline: TakeCapturePipeline?

    /// Not nil only during an overlay take, which is how `stopRecording()` tells which
    /// path to clean up. The compositor does NOT belong to the recorder: it lives as long
    /// as recording mode (see `ContentOverlayCompositor.beginSession`), and the take only
    /// owns the consumer registered in it.
    private var overlayTakeCompositor: ContentOverlayCompositor?
    private var overlayTakeConsumerToken: UUID?

    func prepareOverlay(sessionId: UUID?) {
        guard FeatureFlags.contentOverlayRecordingEnabled, let sessionId else { return }
        ContentOverlayCompositor.beginSession(sessionId)
    }

    func endOverlay() {
        ContentOverlayCompositor.endAllSessions()
    }

    func startRecording(stamp: String, sessionId: UUID?) {
        guard pipeline == nil else {
            Logger.sessionVideoRecorder.warning("startRecording ignorado: ya hay una toma en curso")
            return
        }

        // A take records what is on screen: through the compositor if the Overlay is
        // the session's visible content view, through ReplayKit in Chat or Terminal.
        // An overlay take needs no active source: the camera region shows the
        // placeholder.
        if FeatureFlags.contentOverlayRecordingEnabled,
           let sessionId,
           AppStateOverlayHook.sessionsShowingOverlay.contains(sessionId),
           let compositor = Self.overlayService(for: sessionId) {
            startOverlayRecording(stamp: stamp, compositor: compositor)
        } else {
            startReplayKitRecording(stamp: stamp)
        }
    }

    /// Normally the service already exists (see `prepareOverlay`); if not, this tries to
    /// start it. `nil` (e.g. with no connection to the Mac) sends the take down the
    /// ReplayKit path.
    private static func overlayService(for sessionId: UUID) -> ContentOverlayCompositor? {
        if let instance = ContentOverlayCompositor.instance(for: sessionId) {
            return instance
        }
        ContentOverlayCompositor.beginSession(sessionId)
        return ContentOverlayCompositor.instance(for: sessionId)
    }

    private func startReplayKitRecording(stamp: String) {
        guard let screen = UIScreen.ofApp else {
            Logger.sessionVideoRecorder.error("Toma no iniciada: la app no tiene ventana")
            return
        }
        let scale = screen.scale
        let screenSize = screen.bounds.size
        let videoSize = CGSize(width: screenSize.width * scale, height: screenSize.height * scale)
        let pipeline = TakeCapturePipeline(stamp: stamp, videoSize: videoSize, koeFromEngineTap: false)
        self.pipeline = pipeline

        // Synchronous and BEFORE starting ReplayKit: SharedAudioCapture may forward
        // audio to this pipeline as soon as this method returns.
        SessionVideoRecordingHook.appendMic = { buffer, hostTime in pipeline.submitMic(buffer, hostTime: hostTime) }
        SessionVideoRecordingHook.appendKoe = { buffer, hostTime in pipeline.submitKoe(buffer, hostTime: hostTime) }

        let recorder = RPScreenRecorder.shared()
        recorder.isMicrophoneEnabled = false
        recorder.startCapture(handler: { sampleBuffer, bufferType, error in
            guard error == nil else { return }
            switch bufferType {
            case .video:
                pipeline.commitToVideo()?.submitVideo(sampleBuffer)
            case .audioApp:
                pipeline.commitToVideo()?.submitAudioApp(sampleBuffer)
            default:
                break
            }
        }, completionHandler: { [weak self] error in
            guard let error else { return }
            Logger.sessionVideoRecorder.error("startCapture falló (¿permiso denegado?): \(error.localizedDescription)")
            Task { @MainActor [weak self] in
                // If the take was stopped or replaced, there is nothing to fall back from.
                guard self?.pipeline === pipeline else { return }
                _ = pipeline.commitToAudioOnlyIfNeeded()
            }
        })
        Logger.sessionVideoRecorder.info("Toma iniciada (ReplayKit): \(stamp)")
    }

    /// Overlay take: the camera or glasses feed plus the session's terminal, composed in
    /// real time instead of recording the whole screen. If no composed frame ever arrives,
    /// `TakeCapturePipeline.finish()` falls back to audio only, as with ReplayKit.
    private func startOverlayRecording(stamp: String, compositor: ContentOverlayCompositor) {
        // The service sets the size: the writer must match exactly what the
        // compositor produces.
        let pipeline = TakeCapturePipeline(stamp: stamp, videoSize: compositor.outputSize, koeFromEngineTap: true)
        self.pipeline = pipeline

        SessionVideoRecordingHook.appendMic = { buffer, hostTime in pipeline.submitMic(buffer, hostTime: hostTime) }
        SessionVideoRecordingHook.appendKoe = { buffer, hostTime in pipeline.submitKoe(buffer, hostTime: hostTime) }

        // Recording only adds a consumer to the service that is already composing, so
        // the first frame has a live terminal.
        overlayTakeCompositor = compositor
        overlayTakeConsumerToken = compositor.addFrameConsumer { sampleBuffer in
            pipeline.commitToVideo()?.submitVideo(sampleBuffer)
        }
        Logger.sessionVideoRecorder.info("Toma iniciada (overlay): \(stamp)")
    }

    func stopRecording() {
        guard let pipeline else { return }
        self.pipeline = nil
        SessionVideoRecordingHook.appendMic = nil
        SessionVideoRecordingHook.appendKoe = nil

        func finalize() {
            SessionRecordingMixer.runProtectedInBackground {
                if let url = await pipeline.finish() {
                    Logger.sessionVideoRecorder.info("Toma finalizada: \(url.lastPathComponent)")
                    SessionRecordingExporter.exportFinishedTake(url)
                }
            }
        }

        if let compositor = overlayTakeCompositor {
            // Only our consumer is removed: the service stays alive for the preview and
            // the next takes, and ends with recording mode (`endOverlay`).
            overlayTakeCompositor = nil
            if let token = overlayTakeConsumerToken {
                compositor.removeFrameConsumer(token)
                overlayTakeConsumerToken = nil
            }
            finalize()
            return
        }

        guard RPScreenRecorder.shared().isRecording else {
            // It never really started (audio-only fallback, or stopped before
            // ReplayKit confirmed).
            finalize()
            return
        }
        RPScreenRecorder.shared().stopCapture { error in
            if let error {
                Logger.sessionVideoRecorder.error("stopCapture falló: \(error.localizedDescription)")
            }
            finalize()
        }
    }
}
