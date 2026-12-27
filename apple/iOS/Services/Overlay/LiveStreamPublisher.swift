// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.
//
// Publishes over RTMP the frames already composed by `ContentOverlayCompositor`. It is ONE MORE
// CONSUMER of `addFrameConsumer`, alongside the take's file and the preview, and captures nothing.
//
// HaishinKit receives the composed CMSampleBuffers as in its Screencast example: a MediaMixer in
// manual mode with passthrough, and appends through a Task to the mixer's actor.
//
// Audio is a single track with mic and Koe mixed in real time. The SharedAudioCapture taps forward
// to `SessionVideoRecordingHook.streamMic/streamKoe`, independent of the take's hooks, so a live
// stream needs no open take. `StreamAudioPipeline` sums them and stamps them with the host clock, the
// same time domain as the compositor's frames, so audio and video stay aligned.

import AVFoundation
import CoreMedia
import Foundation
import HaishinKit
import Observation
import RTMPHaishinKit
import VideoToolbox
import os

@MainActor
@Observable
final class LiveStreamPublisher {
    enum State: Equatable {
        case idle
        case connecting
        case publishing
        /// The session dropped while publishing and is being retried with backoff. Frames
        /// are DROPPED meanwhile, not queued, so the stream is still live when it returns.
        case reconnecting
        case failed
    }

    static let shared = LiveStreamPublisher()

    /// Why the last attempt ended in `.failed`, shown in the status pill. It is an
    /// `Error` only because `Result` requires it; it is never thrown.
    enum FailureReason: Error {
        /// `start()` with no live compositor: recording mode is not active.
        case notReady
        case noServiceConfigured
        /// The service syncs through iCloud but its key stays in the original device's
        /// keychain: the NORMAL state on a new device.
        case missingStreamKey
        /// The keychain does not give the key now, as with the device locked.
        case unreadableStreamKey
        case invalidURL
        case connectFailed
        /// The reconnection ran out of attempts.
        case connectionLost
    }

    private(set) var state: State = .idle
    private(set) var failureReason: FailureReason?
    var isActive: Bool { state == .connecting || state == .publishing || state == .reconnecting }

    /// Localized text of the failure, for the view's pill.
    var failureText: String? {
        guard state == .failed, let failureReason else { return nil }
        switch failureReason {
        case .notReady: return L10n.streamingErrorNotReady
        case .noServiceConfigured: return L10n.streamingErrorNoService
        case .missingStreamKey: return L10n.streamingErrorMissingKey
        case .unreadableStreamKey: return L10n.streamingErrorUnreadableKey
        case .invalidURL: return L10n.streamingErrorInvalidUrl
        case .connectFailed: return L10n.streamingErrorConnectFailed
        case .connectionLost: return L10n.streamingErrorConnectionLost
        }
    }

    /// Manual mode: no AVCaptureSession of its own, all frames come in through `append`.
    private let mixer = MediaMixer(captureSessionMode: .manual)
    private var session: (any HaishinKit.Session)?
    /// The stream attached to the mixer NOW, to detach it before attaching a new session's
    /// when reconnecting; otherwise the mixer would accumulate dead outputs.
    private var attachedStream: (any StreamConvertible)?
    private var consumerToken: UUID?
    private weak var compositor: ContentOverlayCompositor?
    /// Output size taken at the start, so reconnecting does not depend on the compositor.
    private var outputSize: CGSize = .zero
    private var currentURL: URL?
    private var reconnectAttempt = 0
    /// With the 2s→30s backoff, about 3.5 minutes of attempts before giving up.
    private static let maxReconnectAttempts = 10
    private var reconnectTask: Task<Void, Never>? {
        didSet { oldValue?.cancel() }
    }
    /// The RTMP session factory is registered only once per process.
    private static var factoryRegistered = false

    /// SERIAL chain of lifecycle operations (connect, reconnect, teardown): each waits for the
    /// previous one before touching the mixer or the session. It prevents two races: a `stop()`
    /// during the connect running its teardown BEFORE `openSession` resumes, which would then
    /// publish a session nobody closes; and a `start()` right after `stop()` calling
    /// `mixer.startRunning()` before the old teardown's `stopRunning()`, which would leave the
    /// stream mute.
    private var lifecycleChain: Task<Void, Never>?
    /// The connect in flight. `stop()` cancels it, best effort, to avoid waiting for the network
    /// timeout.
    private var connectTask: Task<Void, Never>?
    /// Lifecycle generation: `start()` and `stop()` increase it and each operation captures it when
    /// queued. The chain serializes but does NOT identify: after a quick stop and start, an old
    /// connect would take the NEW start's `.connecting` for its own. Operations compare it besides
    /// the state.
    private var generation = 0
    /// `mixer.startRunning()` done and not undone: the teardown can run twice for the same stop and
    /// must not stop a mixer already stopped.
    private var mixerRunning = false

    @discardableResult
    private func enqueueLifecycle(_ op: @escaping @MainActor () async -> Void) -> Task<Void, Never> {
        let previous = lifecycleChain
        let task = Task { @MainActor in
            await previous?.value
            await op()
        }
        lifecycleChain = task
        return task
    }

    /// Bound of appends in flight to the mixer's actor: if the encoder cannot keep up, the frame is
    /// dropped instead of queueing Tasks without limit.
    private var pendingAppends = 0
    private var droppedFrames = 0
    private var submittedFrames = 0

    private var audioPipeline: StreamAudioPipeline?

    // MARK: - HUD metrics

    private var startedAt: Date?
    private var hudBitrateKbps = 0
    private var hudStreamFPS: UInt16 = 0
    private var metricsTask: Task<Void, Never>? {
        didSet { oldValue?.cancel() }
    }

    /// Line for the compositor's HUD (`refreshHUDIfDue`), empty with no stream. Diagnostic text, left
    /// out of L10n on purpose.
    var hudLine: String {
        switch state {
        case .idle, .failed:
            return ""
        case .connecting:
            return "conectando…"
        case .reconnecting:
            return "reconectando #\(reconnectAttempt)"
        case .publishing:
            let elapsed = Int(Date().timeIntervalSince(startedAt ?? Date()))
            var line = String(format: "%d kbps · %d fps · %d:%02d", hudBitrateKbps, hudStreamFPS, elapsed / 60, elapsed % 60)
            if droppedFrames > 0 {
                line += " · drop \(droppedFrames)"
            }
            return line
        }
    }

    /// Reads the RTMP stream's counters (outgoing bytes/s and fps, kept by HaishinKit) every second
    /// while the stream is active. Only the RTMP factory is registered, so the cast succeeds.
    private func startMetricsSampling() {
        metricsTask = Task { [weak self] in
            while let self, self.isActive, !Task.isCancelled {
                if self.state == .publishing, let rtmpStream = self.attachedStream as? RTMPStream {
                    let info = await rtmpStream.info
                    self.hudBitrateKbps = info.currentBytesPerSecond * 8 / 1000
                    self.hudStreamFPS = await rtmpStream.currentFPS
                }
                try? await Task.sleep(nanoseconds: 1_000_000_000)
            }
        }
    }

    private init() {}

    // MARK: - Lifecycle

    func start(sessionId: UUID) {
        guard !isActive else { return }
        guard let compositor = ContentOverlayCompositor.instance(for: sessionId) else {
            Logger.contentOverlay.error("LiveStreamPublisher.start sin compositor vivo — ¿modo grabación activo?")
            fail(.notReady)
            return
        }
        let destination: (url: URL, name: String)
        switch Self.resolveDestination() {
        case .success(let resolved):
            destination = resolved
        case .failure(let reason):
            fail(reason)
            return
        }
        self.compositor = compositor
        outputSize = compositor.outputSize
        currentURL = destination.url
        state = .connecting
        failureReason = nil
        reconnectAttempt = 0
        droppedFrames = 0
        submittedFrames = 0
        generation += 1
        let gen = generation
        // Only host and service name: the full URL carries the stream key, which must not reach the
        // logs.
        Logger.contentOverlay.notice("Stream RTMP: conectando a \(destination.name, privacy: .public) (\(destination.url.host ?? "?", privacy: .public))")

        connectTask = enqueueLifecycle { [weak self] in
            await self?.connectAndPublish(url: destination.url, compositor: compositor, generation: gen)
        }
    }

    private func fail(_ reason: FailureReason) {
        failureReason = reason
        state = .failed
    }

    private func connectAndPublish(url: URL, compositor: ContentOverlayCompositor, generation: Int) async {
        // The user may have stopped, or stopped and started again, while this operation waited in the
        // chain.
        guard generation == self.generation, state == .connecting else { return }
        do {
            try await openSession(url: url, generation: generation)
        } catch {
            // The error has no `privacy: .public`: RTMP failures can carry the server's status with the
            // full path, and in RTMP the stream name IS the stream key. The error's type is enough to
            // diagnose.
            Logger.contentOverlay.error("Stream RTMP: fallo al conectar/publicar (\(String(describing: type(of: error)), privacy: .public)): \(error)")
            if generation == self.generation, state == .connecting { fail(.connectFailed) }
            await teardown()
            return
        }
        guard generation == self.generation, state == .connecting else {
            // stop(), or stop and start, came during the connect and the cancellation was too late: the
            // new session is already publishing, so CLOSE it. A new start runs LATER in the chain and
            // rebuilds everything.
            await teardown()
            return
        }
        // Set it again: an earlier teardown in this chain may have cleared it after start() assigned
        // it.
        self.compositor = compositor
        state = .publishing
        startedAt = Date()
        attachConsumer(to: compositor)
        attachAudio()
        startMetricsSampling()
        Logger.contentOverlay.notice("Stream RTMP: publicando \(Int(self.outputSize.width))×\(Int(self.outputSize.height))")
    }

    func stop() {
        guard state != .idle else { return }
        Logger.contentOverlay.notice("Stream RTMP: parado (\(self.submittedFrames) fotogramas enviados, \(self.droppedFrames) descartados por cota)")
        // Invalidates any operation in flight, even if a later start brings back the `state` it
        // expected.
        generation += 1
        state = .idle
        failureReason = nil
        reconnectTask = nil
        metricsTask = nil
        startedAt = nil
        hudBitrateKbps = 0
        hudStreamFPS = 0
        // Best effort: if the cancellation comes too late, `connectAndPublish` sees the change and
        // closes what it opened.
        connectTask?.cancel()
        connectTask = nil
        enqueueLifecycle { [weak self] in await self?.teardown() }
    }

    /// Builds a new session for `url`, configures it (video, audio, passthrough), connects and
    /// publishes. Shared by the start and each reconnection attempt.
    private func openSession(url: URL, generation: Int) async throws {
        if !Self.factoryRegistered {
            await SessionBuilderFactory.shared.register(RTMPSessionFactory())
            Self.factoryRegistered = true
        }
        guard let session = try await SessionBuilderFactory.shared.make(url).build() else {
            throw SessionBuilderFactory.Error.notFound
        }
        self.session = session

        let stream = await session.stream
        var videoMixerSettings = await mixer.videoMixerSettings
        videoMixerSettings.mode = .passthrough
        await mixer.setVideoMixerSettings(videoMixerSettings)

        var videoSettings = await stream.videoSettings
        videoSettings.videoSize = outputSize
        videoSettings.bitRate = outputSize.width >= 1080 ? 4_000_000 : 2_500_000
        // Main and not Baseline: better quality at the same bitrate (CABAC and B-frames), and the usual
        // RTMP services accept it.
        videoSettings.profileLevel = kVTProfileLevel_H264_Main_AutoLevel as String
        videoSettings.expectedFrameRate = Double(CloudSettingsService.shared.contentOverlayFrameRate)
        try await stream.setVideoSettings(videoSettings)
        await stream.setVideoInputBufferCounts(5)

        var audioSettings = await stream.audioSettings
        audioSettings.bitRate = 128_000
        try await stream.setAudioSettings(audioSettings)

        await mixer.startRunning()
        mixerRunning = true
        if let previous = attachedStream {
            await mixer.removeOutput(previous)
        }
        await mixer.addOutput(stream)
        attachedStream = stream
        try await session.connect { [weak self] in
            // The callback carries its generation: the disconnection of an OLD session, such as the
            // teardown's own close, must not trigger a reconnection of the new stream.
            Task { @MainActor [weak self] in self?.handleDisconnect(generation: generation) }
        }
    }

    // MARK: - Reconnection

    /// RTMPSession's `connect` already retries while establishing. This covers a session that drops
    /// while publishing: exponential backoff (2s, up to 30s) until it recovers, runs out of attempts
    /// or the user stops.
    private func handleDisconnect(generation: Int) {
        guard generation == self.generation, state == .publishing else { return }
        Logger.contentOverlay.error("Stream RTMP: conexión caída (\(self.submittedFrames) fotogramas enviados) — reintentando")
        scheduleReconnect()
    }

    private func scheduleReconnect() {
        guard state == .publishing || state == .reconnecting else { return }
        state = .reconnecting
        reconnectAttempt += 1
        guard reconnectAttempt <= Self.maxReconnectAttempts else {
            Logger.contentOverlay.error("Stream RTMP: agotados \(Self.maxReconnectAttempts) reintentos — directo perdido")
            fail(.connectionLost)
            metricsTask = nil
            enqueueLifecycle { [weak self] in await self?.teardown() }
            return
        }
        let delay = min(pow(2, Double(reconnectAttempt)), 30)
        let gen = generation
        Logger.contentOverlay.notice("Stream RTMP: reintento \(self.reconnectAttempt) en \(Int(delay))s")
        reconnectTask = Task { [weak self] in
            try? await Task.sleep(nanoseconds: UInt64(delay * 1_000_000_000))
            guard !Task.isCancelled else { return }
            // Through the chain, so a retry cannot overlap a stop or start in flight.
            self?.enqueueLifecycle { [weak self] in await self?.performReconnect(generation: gen) }
        }
    }

    private func performReconnect(generation: Int) async {
        guard generation == self.generation, state == .reconnecting, let url = currentURL else { return }
        // Audio must NOT reach the new session before publishing completes: a buffer that arrives
        // earlier fixes the RTMPStream's audio format without sending the sequence header, so the
        // following messages go out as type 1 chunks with no type 0 before them and the server cuts the
        // connection ("received type 1 chunk without previous chunk"). The pipeline is attached again
        // after publishing.
        detachAudio()
        let previous = session
        session = nil
        if let previous { try? await previous.close() }
        do {
            try await openSession(url: url, generation: generation)
        } catch {
            // No `privacy: .public`: the error can carry the stream key (see connectAndPublish).
            Logger.contentOverlay.error("Stream RTMP: reintento fallido (\(String(describing: type(of: error)), privacy: .public)): \(error)")
            scheduleReconnect()
            return
        }
        guard generation == self.generation, state == .reconnecting else {
            // stop(), or stop and start, came during the retry: close the session just opened.
            await teardown()
            return
        }
        state = .publishing
        reconnectAttempt = 0
        attachAudio()
        Logger.contentOverlay.notice("Stream RTMP: directo recuperado")
    }

    /// Idempotent, because it can run twice for the same stop: the connect closes what it opened when
    /// it sees the state changed, and then the teardown queued by `stop()` runs.
    private func teardown() async {
        if let token = consumerToken {
            compositor?.removeFrameConsumer(token)
            consumerToken = nil
        }
        compositor = nil
        detachAudio()
        let session = self.session
        self.session = nil
        if let attachedStream {
            await mixer.removeOutput(attachedStream)
            self.attachedStream = nil
        }
        if mixerRunning {
            await mixer.stopRunning()
            mixerRunning = false
        }
        try? await session?.close()
    }

    // MARK: - Frames

    private func attachConsumer(to compositor: ContentOverlayCompositor) {
        consumerToken = compositor.addFrameConsumer { [weak self] sampleBuffer in
            self?.submit(sampleBuffer)
        }
    }

    private func submit(_ sampleBuffer: CMSampleBuffer) {
        guard state == .publishing else { return }
        guard pendingAppends < 3 else {
            droppedFrames += 1
            return
        }
        pendingAppends += 1
        Task {
            await mixer.append(sampleBuffer)
            pendingAppends -= 1
            submittedFrames += 1
        }
    }

    // MARK: - Audio

    /// Bound of audio appends in flight to the mixer's actor, like `pendingAppends` for video. A
    /// Sendable `let`, so the pipeline's delivery queue can read it without the MainActor.
    private let pendingAudioAppends = OSAllocatedUnfairLock(initialState: 0)

    private func attachAudio() {
        let pipeline = StreamAudioPipeline { [weak self] sampleBuffer in
            guard let self else { return }
            // Checked BEFORE creating the Task: with the MainActor overloaded, each chunk would otherwise
            // queue another Task without limit. This closure runs on the pipeline's delivery queue, not
            // on the audio thread.
            let admitted = self.pendingAudioAppends.withLock { (count: inout Int) -> Bool in
                guard count < 3 else { return false }
                count += 1
                return true
            }
            guard admitted else { return }
            // Chunks that arrive outside `.publishing` are dropped (see `performReconnect()`). About 12
            // actor hops per second, a negligible cost.
            Task { @MainActor [weak self] in
                guard let self else { return }
                defer { self.pendingAudioAppends.withLock { $0 -= 1 } }
                guard self.state == .publishing else { return }
                await self.mixer.append(sampleBuffer, track: 0)
            }
        }
        audioPipeline = pipeline
        // The hooks are called from the real-time audio threads; the pipeline is thread-safe and only
        // reaches the MainActor once per mixed chunk.
        SessionVideoRecordingHook.streamMic = { [weak pipeline] buffer, _ in pipeline?.submitMic(buffer) }
        SessionVideoRecordingHook.streamKoe = { [weak pipeline] buffer, _ in pipeline?.submitKoe(buffer) }
    }

    private func detachAudio() {
        SessionVideoRecordingHook.streamMic = nil
        SessionVideoRecordingHook.streamKoe = nil
        audioPipeline = nil
    }

    // MARK: - Destination

    /// The configured service (the last used, or the first) with its stream key from the keychain. With
    /// none configured, Debug builds use a test bench: the `debug.liveStreamURL` default, or mediamtx on
    /// the session's own Mac.
    private static func resolveDestination() -> Result<(url: URL, name: String), FailureReason> {
        if let service = StreamingServiceStore.defaultService() {
            // Without the key of this server, do NOT stream to the bare URL: the server would reject it with no useful
            // error.
            let key: String
            switch StreamingServiceStore.keys.key(for: service) {
            case .found(let saved): key = saved
            case .missing:
                Logger.contentOverlay.error("RTMP stream: \(service.name, privacy: .public) has no stream key on this device")
                return .failure(.missingStreamKey)
            case .unreadable:
                Logger.contentOverlay.error("RTMP stream: the keychain does not give the key of \(service.name, privacy: .public)")
                return .failure(.unreadableStreamKey)
            }
            var urlString = service.url
            // Joined by hand: appendingPathComponent would percent-encode the "?bandwidthtest=true" of
            // Twitch's test keys.
            urlString += urlString.hasSuffix("/") ? key : "/" + key
            guard let url = URL(string: urlString) else {
                Logger.contentOverlay.error("Stream RTMP: URL de servicio inválida para \(service.name, privacy: .public)")
                return .failure(.invalidURL)
            }
            StreamingServiceStore.markUsed(service.id)
            return .success((url, service.name.isEmpty ? (url.host ?? "?") : service.name))
        }
        #if DEBUG
        // Debug only: in production these fallbacks would HIDE that no service is configured, because
        // there is always a Mac connected to fall back to.
        if let override = UserDefaults.standard.string(forKey: "debug.liveStreamURL"),
           !override.isEmpty, let url = URL(string: override) {
            return .success((url, "debug.liveStreamURL"))
        }
        if let host = TerminalOverlaySourceHook.host?.currentHost,
           let url = URL(string: "rtmp://\(host):1935/live/koecode") {
            return .success((url, "mediamtx"))
        }
        #endif
        Logger.contentOverlay.error("Stream RTMP: sin servicio de emisión configurado")
        return .failure(.noServiceConfigured)
    }
}

// MARK: - Audio pipeline of the stream

/// Sums mic and Koe into a single track for the live stream, OUTSIDE the MainActor: the
/// `streamMic`/`streamKoe` hooks deliver from the real-time audio threads, with no actor hop per buffer.
/// Each mixed chunk is stamped with the host clock, the same domain as the compositor's frames.
final class StreamAudioPipeline: @unchecked Sendable {
    /// Receives each mixed chunk as a PCM CMSampleBuffer ready for `MediaMixer.append`, on
    /// `deliveryQueue`.
    private let onSampleBuffer: (CMSampleBuffer) -> Void

    /// Guards the formats, the mixer and the time base. Lock order: SimpleAudioMixer's is always taken
    /// BEFORE this one (submit → mixer.lock → onMixed → emit → this lock), and prepareMixer releases this one
    /// before the caller enters the mixer, so there is no deadlock.
    private let lock = NSLock()
    private var mixer: SimpleAudioMixer?
    private var micFormat: AVAudioFormat?
    private var koeFormat: AVAudioFormat?
    /// Host clock instant of the first sample; later chunks advance by accumulated samples. The sample
    /// clock drifts slightly from the host clock over a long stream.
    private var anchor: CMTime?
    private var framesEmitted: CMTimeValue = 0
    /// Largest difference tolerated between the PTS expected by samples and the host clock before
    /// anchoring again. A gap in the audio engine (incoming call, Siri, route change) stops the taps WITHOUT
    /// changing the format, and the audio would stay behind the video for the rest of the stream. 0.5 s is
    /// well above the normal jitter of chunks (~85 ms).
    private static let maxAnchorDriftSeconds = 0.5

    /// Queue that DELIVERS the chunks: `emit` runs on the real-time audio thread and UNDER
    /// `SimpleAudioMixer`'s lock, which both taps contend for, so the Task to the MainActor is created here
    /// instead.
    private let deliveryQueue = DispatchQueue(label: DiagnosticNames.queueLabel("stream-audio-delivery"))

    init(onSampleBuffer: @escaping (CMSampleBuffer) -> Void) {
        self.onSampleBuffer = onSampleBuffer
    }

    func submitMic(_ buffer: AVAudioPCMBuffer) {
        prepareMixer(micFormat: buffer.format, koeFormat: nil)?.submitMic(buffer)
    }

    func submitKoe(_ buffer: AVAudioPCMBuffer) {
        prepareMixer(micFormat: nil, koeFormat: buffer.format)?.submitKoe(buffer)
    }

    /// The mixer is created once BOTH formats are known (the first buffer of each tap, a matter of
    /// milliseconds) and again if either changes (the engine restarts on a route change). Returns nil until
    /// then: those first buffers are dropped on purpose.
    private func prepareMixer(micFormat newMic: AVAudioFormat?, koeFormat newKoe: AVAudioFormat?) -> SimpleAudioMixer? {
        lock.lock()
        defer { lock.unlock() }
        if let newMic, newMic != micFormat {
            micFormat = newMic
            mixer = nil
        }
        if let newKoe, newKoe != koeFormat {
            koeFormat = newKoe
            mixer = nil
        }
        if mixer == nil, let micFormat, let koeFormat {
            let created = SimpleAudioMixer(micFormat: micFormat, koeFormat: koeFormat)
            created.onMixed = { [weak self] mixed in self?.emit(mixed) }
            // A new format may mean a new rate: new time base.
            anchor = nil
            framesEmitted = 0
            mixer = created
            Logger.contentOverlay.notice("StreamAudioPipeline: mezclador a \(Int(koeFormat.sampleRate)) Hz, \(koeFormat.channelCount) canal(es)")
        }
        return mixer
    }

    private func emit(_ buffer: AVAudioPCMBuffer) {
        let sampleRate = CMTimeScale(buffer.format.sampleRate)
        let duration = CMTime(value: CMTimeValue(buffer.frameLength), timescale: sampleRate)
        let now = CMClockGetTime(CMClockGetHostTimeClock())
        var gapSeconds = 0.0
        lock.lock()
        if let currentAnchor = anchor {
            let expected = CMTimeAdd(currentAnchor, CMTime(value: framesEmitted, timescale: sampleRate))
            let drift = CMTimeGetSeconds(CMTimeSubtract(CMTimeSubtract(now, duration), expected))
            // Only POSITIVE drift (the sample clock fell behind: a gap in the engine). Anchoring again on
            // negative drift would move the PTS BACK, and RTMP servers handle non-monotonic timestamps
            // badly. Slow negative drift is tolerated.
            if drift > Self.maxAnchorDriftSeconds {
                // Anchor again as if this were the first chunk (see maxAnchorDriftSeconds).
                gapSeconds = drift
                anchor = nil
                framesEmitted = 0
            }
        }
        if anchor == nil {
            // The first sample played "now minus the chunk's duration".
            anchor = CMTimeSubtract(now, duration)
        }
        guard let anchor else {
            lock.unlock()
            return
        }
        let pts = CMTimeAdd(anchor, CMTime(value: framesEmitted, timescale: sampleRate))
        framesEmitted += CMTimeValue(buffer.frameLength)
        lock.unlock()
        if gapSeconds != 0 {
            Logger.contentOverlay.notice("StreamAudioPipeline: re-anclado tras hueco de \(String(format: "%.2f", gapSeconds), privacy: .public)s del motor de audio")
        }
        guard let sampleBuffer = PCMSampleBufferFactory.makeSampleBuffer(pcmBuffer: buffer, presentationTime: pts) else { return }
        let deliver = onSampleBuffer
        deliveryQueue.async { deliver(sampleBuffer) }
    }
}
