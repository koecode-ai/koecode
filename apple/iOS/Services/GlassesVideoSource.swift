// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.
//
// Live video source from paired Ray-Ban Meta glasses, via the Meta Wearables Device Access
// Toolkit (MWDATCore/MWDATCamera).
//
// `VideoFrame.sampleBuffer` gives a reusable `CMSampleBuffer` (compressed or not, depending on
// `FeatureFlags.glassesVideoCodecCompressed`) — it is drawn with its own
// `AVSampleBufferDisplayLayer`, just as `LiveVideoSourceManager` draws the cameras with
// `AVCaptureVideoPreviewLayer`: there is no need to decode to `UIImage` frame by frame; that layer
// decodes (with VideoToolbox, in hardware, if the codec is compressed) and composites directly.
//
// With the compressed codec (`.hvc1`), frames are decoded HERE with `VTDecompressionSession`
// (`GlassesFrameDecoder`, at the end of the file) before being handed to anyone: the overlay
// compositor only consumes pixels, and decoding just once serves both the preview layer and the
// compositor. The compressed codec is used because the glasses' video and hands-free audio share
// the same Bluetooth link, and the raw codec saturated it, leaving the audio without bandwidth.

import AVFoundation
import Darwin
import Foundation
import UIKit
import VideoToolbox
import os

#if KOE_GLASSES
import CoreBluetooth
import MWDATCamera
import MWDATCore

@MainActor
@Observable
public final class GlassesVideoSource {

    // MARK: - State

    /// Layer the incoming frames are drawn on. `LiveVideoSourcePiPView` wraps it
    /// just like the cameras' layer.
    @ObservationIgnored public let displayLayer: AVSampleBufferDisplayLayer = {
        let layer = AVSampleBufferDisplayLayer()
        layer.videoGravity = .resizeAspectFill
        return layer
    }()

    /// True when at least one pair of glasses is paired and connected, whether
    /// or not it is streaming. `LiveVideoSourceManager.availableKinds` offers
    /// `.glasses` only while this is true.
    public private(set) var isDeviceAvailable = false

    @ObservationIgnored private var deviceSession: DeviceSession?
    /// Since SDK 0.9.0 the stream hangs from a `Camera` that owns the camera
    /// hardware; stopping the camera stops its stream too.
    @ObservationIgnored private var camera: Camera?
    @ObservationIgnored private var frameToken: Any?
    @ObservationIgnored private var devicesTask: Task<Void, Never>?

    /// Watches the session WHILE streaming and reports when it dies on its own
    /// (glasses folded or disconnected, another app claiming the device, link
    /// lost). Otherwise `LiveVideoSourceManager.activeKind` would keep saying
    /// `.glasses` and the overlay compositor would wait for frames that never
    /// come, with the whole overlay frozen. `stop()` cancels it so that our own
    /// shutdown does not trigger the notice.
    @ObservationIgnored private var sessionWatchTask: Task<Void, Never>?
    @ObservationIgnored public var onSessionEnded: (@MainActor () -> Void)?

    /// True right after `flush()` recovers `displayLayer` from `.failed`. The
    /// flush discards the frames later ones depend on, so everything up to the
    /// next keyframe must be dropped. Uncompressed frames all count as
    /// keyframes, so for them the wait ends at once.
    @ObservationIgnored private var isWaitingForKeyframeAfterFailure = false

    /// Second consumer of each frame, for the video compositor, in parallel
    /// with `displayLayer`. See `setFrameOutputHandler(_:)`.
    @ObservationIgnored private var frameOutputHandler: (@MainActor (CMSampleBuffer) -> Void)?

    /// "Latest wins" coalescing in the jump from the SDK to the MainActor. One
    /// MainActor Task per frame would pile up whenever the MainActor is busy,
    /// each holding its CMSampleBuffer, and the video would lag further and
    /// further behind. With `.hvc1` the gate comes AFTER decoding
    /// (`GlassesFrameDecoder`): the decoder has to see every compressed frame
    /// (P/B frames depend on earlier ones), but decoded frames are independent
    /// and can be dropped like `.raw` ones.
    @ObservationIgnored private let frameGate = LatestFrameGate()

    /// Identifier of the last device seen in `devicesStream()`. Used with
    /// `SpecificDeviceSelector` because the SDK's automatic selector can fail
    /// with `dat_error_session_no_eligible_device` where naming the device works.
    @ObservationIgnored private var lastKnownDevice: DeviceIdentifier?

    /// Whether the person turned the glasses on in Settings › Recording, on this device. The one
    /// place that decides whether the Meta toolkit runs: until it is on, nothing touches the
    /// toolkit, so nothing scans Bluetooth or asks for its permission (someone without glasses
    /// never sees that request). Stored per device, not in iCloud: the Bluetooth permission and the
    /// paired glasses belong to one phone, and turning them on here must not prompt on the iPad.
    public private(set) var isEnabled: Bool

    @ObservationIgnored private let defaults: UserDefaults
    @ObservationIgnored private let configureToolkit: () throws -> Void
    /// `Wearables.configure()` runs once per process, and the app has a single `GlassesVideoSource`
    /// (the one `LiveVideoSourceManager` owns), so the flag lives here.
    @ObservationIgnored public private(set) var isToolkitConfigured = false

    /// UserDefaults key of `isEnabled`.
    public static let enabledKey = "glassesEnabled"

    /// `configureToolkit` is the toolkit's set-up; tests pass their own to see when it runs. Until
    /// the switch is first touched, the glasses count as on where Bluetooth is already allowed:
    /// those are phones where they were in use before the switch existed, and nothing changes for
    /// them. Reading the authorization asks nothing and creates no Bluetooth manager.
    public init(defaults: UserDefaults = .standard,
                bluetoothAlreadyAllowed: () -> Bool = { CBManager.authorization == .allowedAlways },
                configureToolkit: @escaping () throws -> Void = { try Wearables.configure() }) {
        self.defaults = defaults
        self.configureToolkit = configureToolkit
        isEnabled = defaults.object(forKey: Self.enabledKey) as? Bool ?? bluetoothAlreadyAllowed()
    }

    /// Turns the glasses on or off on this device. Turning them on sets the toolkit up right away,
    /// so iOS asks for Bluetooth now, next to the switch that explains why, and not in the middle
    /// of a take. Turning them off stops watching for them; the toolkit stays set up until the app
    /// quits, because it cannot be torn down.
    public func setEnabled(_ enabled: Bool) {
        guard enabled != isEnabled else { return }
        isEnabled = enabled
        defaults.set(enabled, forKey: Self.enabledKey)
        if enabled {
            _ = prepareToolkit()
        } else {
            stopObservingAvailability()
        }
    }

    /// Sets the toolkit up the first time it is needed, and only with the glasses on. Every use of
    /// `Wearables.shared` goes through here first, since the toolkit must be configured before any.
    func prepareToolkit() -> Bool {
        guard isEnabled else { return false }
        if isToolkitConfigured { return true }
        do {
            try configureToolkit()
            isToolkitConfigured = true
            Logger.liveVideoSource.info("Meta glasses toolkit configured")
            return true
        } catch {
            Logger.liveVideoSource.error("Failed to configure the Meta glasses toolkit: \(error.localizedDescription, privacy: .public)")
            return false
        }
    }

    /// Meta AI hands control back through the app's URL scheme after registering it or granting a
    /// permission. Ignored with the glasses off: then no registration was ever started.
    public func handleOpenURL(_ url: URL) {
        guard prepareToolkit() else { return }
        Task {
            _ = try? await Wearables.shared.handleUrl(url)
        }
    }

    /// See `LiveVideoSourceManaging.setFrameOutputHandler(_:)`; the manager
    /// forwards the call here. Each frame is restamped to the host clock before
    /// delivery (`retimestampToHostClock`), because the PTS from the glasses SDK
    /// may not share a clock domain with the phone's mic and camera.
    public func setFrameOutputHandler(_ handler: (@MainActor (CMSampleBuffer) -> Void)?) {
        frameOutputHandler = handler
    }

    /// Starts watching for connected glasses, only with the glasses turned on in
    /// Settings (`isEnabled`). Not done in `init()`: `devicesStream()` starts
    /// Bluetooth discovery, with its permission prompt, and this object is
    /// created at app launch, also for people who never use the glasses.
    /// `LiveVideoSourceManager.prepareForTake()` calls it.
    ///
    /// Registers the app with Meta AI BEFORE reading `devicesStream()`, which
    /// reports no device at all until the app is registered, even with the
    /// glasses paired and on.
    public func startObservingAvailability() {
        guard devicesTask == nil, prepareToolkit() else { return }
        Logger.liveVideoSource.info("Empezando a vigilar disponibilidad de gafas")
        devicesTask = Task { [weak self] in
            guard let self else { return }
            do {
                try await self.ensureRegistered()
            } catch {
                Logger.liveVideoSource.error("No se pudo registrar la app con Meta AI: \(error.localizedDescription, privacy: .public)")
                return
            }
            for await devices in Wearables.shared.devicesStream() {
                Logger.liveVideoSource.info("devicesStream emitió \(devices.count) dispositivo(s)")
                self.lastKnownDevice = devices.first
                self.isDeviceAvailable = !devices.isEmpty
                // Publish the glasses' Bluetooth names so that microphone selection can tell
                // their hands-free profile from AirPods or a car (see WearableCameraDevices).
                WearableCameraDevices.register(names: devices.compactMap {
                    Wearables.shared.deviceForIdentifier($0)?.name
                })
            }
        }
    }

    /// Stops watching for glasses. Called when recording mode ends, so the
    /// Bluetooth radio does not keep scanning.
    public func stopObservingAvailability() {
        devicesTask?.cancel()
        devicesTask = nil
        isDeviceAvailable = false
    }

    // MARK: - Start / stop

    /// Starts a device session, asks for the camera permission and adds a video
    /// stream. No-op if there is already one. Returns `true` only if the stream
    /// really started: `LiveVideoSourceManager` uses it to decide whether to mark
    /// `.glasses` as the active source.
    @discardableResult
    public func start() async -> Bool {
        guard camera == nil else { return true }
        isWaitingForKeyframeAfterFailure = false

        // Registration is already done: a known device only appears after
        // `startObservingAvailability()` has registered the app.

        guard let device = lastKnownDevice else {
            Logger.liveVideoSource.error("No hay gafas conocidas todavía para crear una sesión")
            return false
        }

        do {
            let selector = SpecificDeviceSelector(device: device)
            let session = try Wearables.shared.createSession(deviceSelector: selector)
            try session.start()
            deviceSession = session

            guard await waitUntilStarted(session) else {
                Logger.liveVideoSource.error("La sesión de gafas no llegó a .started a tiempo")
                deviceSession = nil
                return false
            }

            // Ask for the permission AFTER starting the session: without a
            // connected session it always fails with
            // dat_error_permission_no_device_with_connection, even if
            // `devicesStream()` already reports the device (that only means
            // Bluetooth presence, not a connection).
            //
            // Check before asking: `requestPermission` always opens Meta AI, even
            // when the permission is already granted for good.
            let currentStatus = try await Wearables.shared.checkPermissionStatus(.camera)
            if currentStatus != .granted {
                let requestedStatus = try await Wearables.shared.requestPermission(.camera)
                guard requestedStatus == .granted else {
                    Logger.liveVideoSource.notice("Permiso de cámara de las gafas denegado")
                    session.stop()
                    deviceSession = nil
                    return false
                }
            }

            // `.raw` arrives decoded but takes far more of the Bluetooth link, so it
            // is held at `.low`: higher resolutions cause dropouts. `.hvc1` is
            // compressed H.265 and can use the resolution from Settings; a lower one
            // means fewer bits per frame and a steadier frame rate. A change in
            // Settings applies the next time the source starts.
            let requestedResolution: StreamingResolution
            switch CloudSettingsService.shared.glassesStreamResolution {
            case "high": requestedResolution = .high
            case "low": requestedResolution = .low
            default: requestedResolution = .medium
            }
            let config = StreamConfiguration(
                videoCodec: FeatureFlags.glassesVideoCodecCompressed ? .hvc1 : .raw,
                resolution: FeatureFlags.glassesVideoCodecCompressed ? requestedResolution : .low,
                frameRate: 24
            )
            guard let newCamera = try session.addCamera(config: config) else {
                Logger.liveVideoSource.error("No se pudo añadir el stream de cámara de las gafas")
                return false
            }
            camera = newCamera
            let newStream = newCamera.stream

            // Gate and decoder captured as locals: the listener runs on the SDK's
            // thread and must not touch MainActor-isolated properties. The decoder
            // lives as long as the listener (released with `frameToken`).
            let gate = frameGate
            gate.setEnabled(true)
            let decoder = FeatureFlags.glassesVideoCodecCompressed ? GlassesFrameDecoder() : nil
            frameToken = newStream.videoFramePublisher.listen { [weak self] (frame: VideoFrame) in
                let incoming = frame.sampleBuffer
                // Decode BEFORE the gate: the decoder needs every compressed frame,
                // while its output is independent pixels. From here on both codecs
                // look the same, and the gate drops frames before any Task is
                // created (see `frameGate`).
                let sampleBuffer: CMSampleBuffer
                if let decoder {
                    guard let decoded = decoder.decode(incoming) else { return }
                    sampleBuffer = decoded
                } else {
                    sampleBuffer = incoming
                }
                guard gate.submit(sampleBuffer) else { return }
                Task { @MainActor [weak self] in
                    while let buffer = gate.takePending() {
                        self?.handleIncomingFrame(buffer)
                        await Task.yield()
                    }
                }
            }
            newStream.start()

            sessionWatchTask?.cancel()
            sessionWatchTask = Task { [weak self] in
                // Since SDK 0.9.0 the stream finishes once the session is
                // `.stopped`, and right away if it already was: the loop
                // ending is the signal, whether or not `.stopped` was seen.
                for await _ in session.stateStream() {
                    guard !Task.isCancelled else { return }
                }
                guard !Task.isCancelled else { return }
                Logger.liveVideoSource.notice("La sesión de gafas terminó por sí sola — avisando para apagar la fuente")
                self?.onSessionEnded?()
            }
            return true
        } catch {
            Logger.liveVideoSource.error("Fallo arrancando la sesión/permiso/stream de las gafas: \(error.localizedDescription)")
            camera?.stop()
            camera = nil
            deviceSession?.stop()
            deviceSession = nil
            return false
        }
    }

    /// Stops the stream and the session, and waits for the SDK to confirm
    /// `.stopped` before releasing the references. Releasing them earlier leaves
    /// the device busy from the SDK's point of view, and the next `createSession`
    /// fails with `dat_error_session_no_eligible_device`.
    public func stop() async {
        // First of all: this shutdown is ours, so the watcher must not take it for
        // the session dying on its own.
        sessionWatchTask?.cancel()
        sessionWatchTask = nil

        let session = deviceSession
        camera?.stop()
        frameToken = nil
        // Releases the pending frame and makes any in-flight submit from the
        // released listener be dropped on the SDK's own thread.
        frameGate.setEnabled(false)
        // Otherwise the last frame would show for a moment the next time the glasses
        // are turned on.
        clearPreview()

        guard let session else {
            camera = nil
            return
        }
        session.stop()
        await waitUntilStopped(session)
        camera = nil
        deviceSession = nil
    }

    // MARK: - Private

    /// Synchronous on purpose: called from an async function the compiler offers the `flush` that waits
    /// until the image is gone, which would hold `stop()` back.
    private func clearPreview() {
        displayLayer.sampleBufferRenderer.flush(removingDisplayedImage: true, completionHandler: nil)
    }

    /// Handles a frame on the MainActor: recovery from `.failed`, drawing on
    /// `displayLayer` and forwarding to the compositor.
    ///
    /// Once `AVSampleBufferDisplayLayer` goes to `.failed` it stops drawing for
    /// good, even if new frames keep coming, until it is flushed. After the
    /// `flush()` the NEXT frame has to be a keyframe (see
    /// `isWaitingForKeyframeAfterFailure`).
    private func handleIncomingFrame(_ sampleBuffer: CMSampleBuffer) {
        if displayLayer.sampleBufferRenderer.status == .failed {
            Logger.liveVideoSource.notice("AVSampleBufferDisplayLayer en estado failed, recuperando con flush()")
            displayLayer.sampleBufferRenderer.flush()
            isWaitingForKeyframeAfterFailure = true
        }
        if isWaitingForKeyframeAfterFailure {
            guard sampleBuffer.isVideoKeyframe else { return }
            isWaitingForKeyframeAfterFailure = false
        }
        displayLayer.sampleBufferRenderer.enqueue(sampleBuffer)

        if let handler = frameOutputHandler,
           let retimed = retimestampToHostClock(sampleBuffer) {
            handler(retimed)
        }
    }

    /// Replaces the buffer's PTS with the current host time, the clock domain
    /// `UnifiedWriter.submitMic` uses for the mic, without re-encoding the data.
    /// The PTS from the glasses SDK is not guaranteed to share a clock domain
    /// with the mic and the camera; using it as is puts lips and audio out of
    /// sync.
    private func retimestampToHostClock(_ sampleBuffer: CMSampleBuffer) -> CMSampleBuffer? {
        var timing = CMSampleTimingInfo(duration: .invalid, presentationTimeStamp: .invalid, decodeTimeStamp: .invalid)
        guard CMSampleBufferGetSampleTimingInfo(sampleBuffer, at: 0, timingInfoOut: &timing) == noErr else {
            return nil
        }
        timing.presentationTimeStamp = CMClockMakeHostTimeFromSystemUnits(mach_absolute_time())
        var retimed: CMSampleBuffer?
        guard CMSampleBufferCreateCopyWithNewTiming(
            allocator: kCFAllocatorDefault,
            sampleBuffer: sampleBuffer,
            sampleTimingEntryCount: 1,
            sampleTimingArray: &timing,
            sampleBufferOut: &retimed
        ) == noErr else {
            return nil
        }
        return retimed
    }

    /// Checks `session.state` before subscribing to `stateStream()`: if the
    /// session is already `.started`, a fresh `for await` would wait for an event
    /// that has passed and will not be repeated.
    private func waitUntilStarted(_ session: DeviceSession) async -> Bool {
        if session.state == .started { return true }
        for await state in session.stateStream() {
            if state == .started { return true }
            if state == .stopped { return false }
        }
        return false
    }

    private func waitUntilStopped(_ session: DeviceSession) async {
        guard session.state != .stopped else { return }
        for await state in session.stateStream() {
            if state == .stopped { return }
        }
    }

    /// Registration happens once, not per take. Waits for the state stream to
    /// confirm `.registered` before going on.
    private func ensureRegistered() async throws {
        do {
            try await Wearables.shared.startRegistration()
        } catch {
            // An app that is already registered gets
            // `dat_error_registration_already_registered`, which is not a failure.
            // Compare against `localizedDescription`: `String(describing:)` does not
            // contain that text.
            guard error.localizedDescription.contains("already_registered") else {
                throw error
            }
        }
        for await state in Wearables.shared.registrationStateStream() {
            switch state {
            case .registered:
                return
            case .unavailable:
                throw NSError(
                    domain: "GlassesVideoSource", code: 1,
                    userInfo: [NSLocalizedDescriptionKey: "Registro con Meta AI no disponible"])
            default:
                continue
            }
        }
    }
}

private extension CMSampleBuffer {
    /// True for a self-contained frame (I-frame/IDR), which does not depend on
    /// earlier ones. By `CMSampleBuffer` convention, a missing
    /// `kCMSampleAttachmentKey_NotSync` attachment (or `false`) means it is a sync
    /// sample, so this is always `true` for uncompressed frames.
    nonisolated var isVideoKeyframe: Bool {
        guard let attachmentsArray = CMSampleBufferGetSampleAttachmentsArray(self, createIfNecessary: false) as? [[CFString: Any]],
              let attachments = attachmentsArray.first else {
            return true
        }
        return (attachments[kCMSampleAttachmentKey_NotSync] as? Bool) != true
    }
}

/// Decodes the glasses' `.hvc1` buffers to pixels (`VTDecompressionSession`,
/// hardware) so that the rest of the pipeline sees the same as with `.raw`: the
/// overlay compositor only consumes pixels, and `CMSampleBufferGetImageBuffer`
/// returns nil for compressed frames.
///
/// No locks on purpose: only the `videoFramePublisher` listener calls it, always
/// from the SDK's delivery thread, and that closure owns it (released with
/// `frameToken`).
private nonisolated final class GlassesFrameDecoder {
    private var session: VTDecompressionSession?
    /// After creating the session, or after a decoding error (e.g. a P-frame
    /// whose references were lost), everything up to the next keyframe must be
    /// dropped.
    private var waitingForKeyframe = true
    private var loggedCreateFailure = false
    private var loggedDecodeFailure = false

    deinit {
        if let session {
            VTDecompressionSessionInvalidate(session)
        }
    }

    /// Returns the decoded frame (same PTS as the compressed one), or `nil` if
    /// this frame gives no output (waiting for a keyframe, decoding error, or the
    /// session could not be created).
    func decode(_ compressed: CMSampleBuffer) -> CMSampleBuffer? {
        guard let format = CMSampleBufferGetFormatDescription(compressed) else { return nil }

        if let session, !VTDecompressionSessionCanAcceptFormatDescription(session, formatDescription: format) {
            VTDecompressionSessionInvalidate(session)
            self.session = nil
        }
        if session == nil {
            createSession(format: format)
            waitingForKeyframe = true
        }
        guard let session else { return nil }

        if waitingForKeyframe {
            guard compressed.isVideoKeyframe else { return nil }
            waitingForKeyframe = false
        }

        var decoded: CMSampleBuffer?
        // Without the asynchronous decompression flag the handler runs before the
        // call returns, so `decoded` is safe without synchronization.
        let status = VTDecompressionSessionDecodeFrame(
            session,
            sampleBuffer: compressed,
            flags: [],
            infoFlagsOut: nil
        ) { status, _, imageBuffer, presentationTime, _ in
            guard status == noErr, let imageBuffer else { return }
            decoded = VideoSampleBuffer.make(imageBuffer: imageBuffer, presentationTime: presentationTime)
        }
        if status != noErr || decoded == nil {
            // A one-off failure (a P-frame without its references) is expected and
            // recovers with the next keyframe, but a SUSTAINED one (e.g. the system
            // denying the decoder) freezes the video, so the first is logged.
            if !loggedDecodeFailure {
                loggedDecodeFailure = true
                Logger.liveVideoSource.warning("Primer fallo decodificando un fotograma de las gafas (status \(status)) — esperando al próximo keyframe")
            }
            waitingForKeyframe = true
            return nil
        }
        return decoded
    }

    private func createSession(format: CMFormatDescription) {
        // No pixel format is forced: the decoder picks its native one (biplanar
        // 4:2:0), which both `CIImage` and `AVSampleBufferDisplayLayer` take as is.
        // IOSurface lets the buffer reach the GPU without a copy.
        let attributes: [CFString: Any] = [
            kCVPixelBufferIOSurfacePropertiesKey: [:]
        ]
        var newSession: VTDecompressionSession?
        let status = VTDecompressionSessionCreate(
            allocator: kCFAllocatorDefault,
            formatDescription: format,
            decoderSpecification: nil,
            imageBufferAttributes: attributes as CFDictionary,
            outputCallback: nil,
            decompressionSessionOut: &newSession
        )
        guard status == noErr, let newSession else {
            if !loggedCreateFailure {
                loggedCreateFailure = true
                Logger.liveVideoSource.error("No se pudo crear la VTDecompressionSession de las gafas (status \(status)) — sin decodificación no habrá vídeo de gafas en el overlay")
            }
            return
        }
        session = newSession
    }
}

#else

/// Builds without the glasses (the App Store one, flag `KOE_GLASSES` off):
/// declaring Meta's accessory protocol gets the app rejected (guideline 2.1)
/// because Meta cannot add third-party apps to its MFi product plan yet. Same
/// API, never finds a device, so the source is never offered.
@MainActor
@Observable
public final class GlassesVideoSource {
    @ObservationIgnored public let displayLayer = AVSampleBufferDisplayLayer()
    public private(set) var isDeviceAvailable = false
    public let isEnabled = false
    @ObservationIgnored public var onSessionEnded: (@MainActor () -> Void)?

    public init() {}
    public func setEnabled(_ enabled: Bool) {}
    public func handleOpenURL(_ url: URL) {}
    public func setFrameOutputHandler(_ handler: (@MainActor (CMSampleBuffer) -> Void)?) {}
    public func startObservingAvailability() {}
    public func stopObservingAvailability() {}
    public func start() async -> Bool { false }
    public func stop() async {}
}

#endif
