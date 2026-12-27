// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.
//
// LiveVideoSourceManaging implementation for iOS/iPadOS: the device's own back/front camera, drawn
// with AVCaptureVideoPreviewLayer in the PiP box (LiveVideoSourcePiPView).


// AVCaptureSession is not marked Sendable: this file hands its session to `sessionQueue`, where Apple asks for
// its blocking calls, and nothing else configures it once `init` is done.
@preconcurrency import AVFoundation
import Foundation
import os
import SwiftUI
import UIKit

extension UIScreen {
    /// The screen the app's window is on.
    static var ofApp: UIScreen? {
        let scenes = UIApplication.shared.connectedScenes.compactMap { $0 as? UIWindowScene }
        return (scenes.first { $0.activationState == .foregroundActive } ?? scenes.first)?.screen
    }
}

/// Preset sizes of the PiP box (see `LiveVideoSourceBubble`). `large` and `full`
/// read as a split screen, a strip across the top almost as wide as the screen,
/// but they are the same overlay: no size changes the chat layout.
public enum LiveVideoSourceBubbleSize: CaseIterable {
    case small
    case medium
    case large
    /// Almost the full height of the chat, for when the live source is the main
    /// content. Leaves a margin at the bottom so as not to cover the voice and
    /// recording controls.
    case full

    public var next: LiveVideoSourceBubbleSize {
        switch self {
        case .small: return .medium
        case .medium: return .large
        case .large: return .full
        case .full: return .small
        }
    }

    /// `.large` and `.full` sit at the top, full width; the rest in the top
    /// trailing corner.
    public var alignment: Alignment {
        self == .large || self == .full ? .top : .topTrailing
    }

    /// Size in points, computed from the screen and not from the immediate
    /// container: the box is shown both from an almost full-screen view (iPhone)
    /// and from a thin bar (the iPad voice bar), where a size relative to the
    /// container would make no sense.
    public func size(forScreen screenBounds: CGRect) -> CGSize {
        switch self {
        case .small: return CGSize(width: 96, height: 170)
        case .medium: return CGSize(width: 150, height: 266)
        case .large: return CGSize(width: screenBounds.width - 24, height: screenBounds.height * 0.42)
        case .full:
            // Fixed margin: the voice controls below have a fixed height, so a
            // percentage of the screen would cover them. It also has to include the
            // home indicator's inset.
            let barHeight: CGFloat = 68
            let clearance = barHeight + Self.bottomSafeAreaInset + 16
            return CGSize(width: screenBounds.width - 24, height: max(200, screenBounds.height - clearance))
        }
    }

    /// Inset of the home indicator, 0 on iPhones with a physical button.
    private static var bottomSafeAreaInset: CGFloat {
        UIApplication.shared.connectedScenes
            .compactMap { $0 as? UIWindowScene }
            .flatMap { $0.windows }
            .first { $0.isKeyWindow }?
            .safeAreaInsets.bottom ?? 0
    }
}

@MainActor
@Observable
public final class LiveVideoSourceManager: LiveVideoSourceManaging {

    // MARK: - State

    public private(set) var activeKind: LiveVideoSourceKind?

    /// Current size of the PiP box. It lives here, not in each view, because both
    /// the iPhone session page and the iPad session bar can show the bubble and
    /// must agree on the size.
    public var bubbleSize: LiveVideoSourceBubbleSize = .small

    public var availableKinds: [LiveVideoSourceKind] {
        var kinds: [LiveVideoSourceKind] = [.rearCamera, .frontCamera]
        if glasses.isDeviceAvailable {
            kinds.append(.glasses)
        }
        return kinds
    }

    /// Source for the Ray-Ban Meta glasses (Meta Wearables DAT).
    /// `LiveVideoSourcePiPView` reads `manager.glasses.displayLayer` directly when
    /// `activeKind == .glasses`.
    public let glasses = GlassesVideoSource()

    /// Preview layer shown by `LiveVideoSourcePiPView`. One instance for the
    /// manager's whole life: changing source reconfigures the input of the session
    /// that feeds it.
    @ObservationIgnored
    public let previewLayer: AVCaptureVideoPreviewLayer

    @ObservationIgnored
    private let session = AVCaptureSession()

    /// `startRunning()`, `stopRunning()` and `beginConfiguration()` block, so they
    /// must not run on the main thread.
    @ObservationIgnored
    private let sessionQueue = DispatchQueue(label: DiagnosticNames.queueLabel("live-video-source.session"))

    /// Second output of the session, for the video compositor, in parallel with
    /// `previewLayer`.
    @ObservationIgnored
    private let videoDataOutput = AVCaptureVideoDataOutput()

    @ObservationIgnored
    private let frameOutputQueue = DispatchQueue(label: DiagnosticNames.queueLabel("live-video-source.frame-output"))

    @ObservationIgnored
    private var frameOutputHandler: (@MainActor (CMSampleBuffer) -> Void)?

    /// Drops frames for the compositor; see `enqueueFrame`.
    @ObservationIgnored
    private let frameGate = LatestFrameGate()

    @ObservationIgnored
    private lazy var frameOutputDelegate = CameraFrameOutputDelegate { [weak self] sampleBuffer in
        self?.enqueueFrame(sampleBuffer)
    }

    public init() {
        previewLayer = AVCaptureVideoPreviewLayer(session: session)
        previewLayer.videoGravity = .resizeAspectFill

        // The glasses session died on its own (folded, disconnected, claimed by
        // another app). Reflect it in `activeKind`: the overlay compositor observes
        // it and switches to the placeholder instead of freezing on the last frame.
        glasses.onSessionEnded = { [weak self] in
            guard let self, self.activeKind == .glasses else { return }
            Logger.liveVideoSource.notice("Gafas desconectadas a mitad de uso — fuente apagada")
            self.activeKind = nil
            // Releases the source's references in the background, best effort.
            Task { await self.glasses.stop() }
        }

        session.beginConfiguration()
        videoDataOutput.alwaysDiscardsLateVideoFrames = true
        videoDataOutput.setSampleBufferDelegate(frameOutputDelegate, queue: frameOutputQueue)
        if session.canAddOutput(videoDataOutput) {
            session.addOutput(videoDataOutput)
        } else {
            Logger.liveVideoSource.error("La sesión no admite el AVCaptureVideoDataOutput del compositor")
        }
        session.commitConfiguration()
    }

    // MARK: - LiveVideoSourceManaging (frame output)

    public func setFrameOutputHandler(_ handler: (@MainActor (CMSampleBuffer) -> Void)?) {
        frameGate.setEnabled(handler != nil)
        guard let handler else {
            frameOutputHandler = nil
            glasses.setFrameOutputHandler(nil)
            return
        }
        frameOutputHandler = handler
        // The glasses go through the same gate as the camera (see `enqueueFrame`).
        glasses.setFrameOutputHandler { [weak self] sampleBuffer in
            self?.enqueueFrame(sampleBuffer)
        }
    }

    /// Common entry point for frames (camera from `frameOutputQueue`, glasses from
    /// the MainActor). Frames must be dropped HERE, before any `Task` is created. A
    /// flag checked inside a MainActor Task drops nothing: the compositor's work is
    /// synchronous, so no other Task ever sees the flag set, and the queued Tasks,
    /// each holding a `CMSampleBuffer` from the camera's finite pool, pile up as
    /// soon as the MainActor is busy. With the "latest pending" slot there is at
    /// most one draining Task in flight and one frame waiting.
    private nonisolated func enqueueFrame(_ sampleBuffer: CMSampleBuffer) {
        guard frameGate.submit(sampleBuffer) else { return }
        Task { @MainActor [weak self] in
            while let buffer = self?.frameGate.takePending() {
                self?.frameOutputHandler?(buffer)
                // Yield between frames so the UI can interleave its work when frames
                // keep arriving.
                await Task.yield()
            }
        }
    }

    // MARK: - LiveVideoSourceManaging

    public func select(_ kind: LiveVideoSourceKind?) {
        guard kind != activeKind else { return }
        guard let kind else {
            stopSource()
            return
        }

        // Camera to camera reconfigures the same AVCaptureSession in place. To or
        // from the glasses, the current source has to stop first, and the SDK has to
        // confirm `.stopped` before anything else starts (see
        // `GlassesVideoSource.stop()`).
        if activeKind == .glasses || kind == .glasses {
            Task { [weak self] in
                guard let self else { return }
                if self.activeKind == .glasses {
                    await self.glasses.stop()
                } else if self.activeKind != nil {
                    // Camera to glasses: stop the AVCaptureSession too, or the camera would
                    // keep delivering frames to the compositor alongside the glasses, use
                    // battery and keep the camera indicator on.
                    self.stopCameraSession()
                }
                await self.activateAsync(kind)
            }
            return
        }

        activate(kind)
    }

    /// Variant of `activate` that can wait for the glasses SDK. Used only from
    /// `select` when switching to or from the glasses, once the previous source has
    /// stopped.
    private func activateAsync(_ kind: LiveVideoSourceKind) async {
        if kind == .glasses {
            let started = await glasses.start()
            if started {
                activeKind = .glasses
            } else {
                // No source is running now. If activeKind kept pointing to the old
                // one, a later select() of it would return early as "already active"
                // and never restart its hardware, leaving the box frozen.
                Logger.liveVideoSource.notice("Cambio a gafas fallido, fuente apagada")
                activeKind = nil
            }
            return
        }

        switch AVCaptureDevice.authorizationStatus(for: .video) {
        case .authorized:
            activate(kind)
        case .notDetermined:
            let granted = await withCheckedContinuation { continuation in
                AVCaptureDevice.requestAccess(for: .video) { continuation.resume(returning: $0) }
            }
            guard granted else {
                Logger.liveVideoSource.notice("Permiso de cámara denegado")
                return
            }
            activate(kind)
        default:
            Logger.liveVideoSource.notice("Cámara no autorizada (denegada o restringida)")
        }
    }

    /// The glasses switch of Settings › Recording. Turning them off while they are the live
    /// source stops that source first, so the bubble does not keep a stream nobody wants.
    public func setGlassesEnabled(_ enabled: Bool) {
        if !enabled && activeKind == .glasses {
            stopSource()
        }
        glasses.setEnabled(enabled)
    }

    public func prepareForTake() {
        glasses.startObservingAvailability()
    }

    /// Turns off the active source without touching the watch for glasses. See
    /// `LiveVideoSourceManaging.stopSource()`.
    public func stopSource() {
        guard activeKind != nil else { return }
        stopCurrentSource()
        activeKind = nil
    }

    public func stopForTake() {
        glasses.stopObservingAvailability()
        stopSource()
    }

    /// Cycles off → each available source → off. The glasses only take part while
    /// connected (see `availableKinds`).
    public func cycleToNextSource() {
        let kinds = availableKinds
        guard !kinds.isEmpty else {
            select(nil)
            return
        }
        guard let current = activeKind, let currentIndex = kinds.firstIndex(of: current) else {
            select(kinds.first)
            return
        }
        let nextIndex = kinds.index(after: currentIndex)
        select(nextIndex < kinds.endIndex ? kinds[nextIndex] : nil)
    }

    private func stopCurrentSource() {
        guard let current = activeKind else { return }
        if current == .glasses {
            // No need to wait for `.stopped` here, unlike `select`, which starts
            // another source right after.
            Task { await glasses.stop() }
        } else {
            stopCameraSession()
        }
    }

    private func stopCameraSession() {
        let session = self.session
        sessionQueue.async {
            if session.isRunning {
                session.stopRunning()
            }
        }
    }

    // MARK: - Private

    private func activate(_ kind: LiveVideoSourceKind) {
        let position: AVCaptureDevice.Position = kind == .rearCamera ? .back : .front
        // Read on the MainActor, which CloudSettingsService requires, before
        // entering sessionQueue.
        let fps = CloudSettingsService.shared.contentOverlayFrameRate
        let session = self.session
        let videoDataOutput = self.videoDataOutput
        sessionQueue.async {
            guard let device = AVCaptureDevice.default(.builtInWideAngleCamera, for: .video, position: position),
                  let input = try? AVCaptureDeviceInput(device: device) else {
                Logger.liveVideoSource.error("No se pudo abrir la cámara para \(kind.rawValue, privacy: .public)")
                return
            }

            // The configured frame rate applies to the plain preview too, not only to
            // the overlay: one setting, and any of its values is smooth enough.
            if device.activeFormat.videoSupportedFrameRateRanges.contains(where: {
                $0.minFrameRate <= Double(fps) && Double(fps) <= $0.maxFrameRate
            }) {
                do {
                    try device.lockForConfiguration()
                    let duration = CMTime(value: 1, timescale: Int32(fps))
                    device.activeVideoMinFrameDuration = duration
                    device.activeVideoMaxFrameDuration = duration
                    device.unlockForConfiguration()
                } catch {
                    Logger.liveVideoSource.error("No se pudo fijar el frame rate de la cámara: \(error.localizedDescription)")
                }
            }

            session.beginConfiguration()
            for existingInput in session.inputs {
                session.removeInput(existingInput)
            }
            guard session.canAddInput(input) else {
                session.commitConfiguration()
                Logger.liveVideoSource.error("La sesión no admite el input de \(kind.rawValue, privacy: .public)")
                return
            }
            session.addInput(input)
            session.sessionPreset = .high

            // `previewLayer` rotates on its own; `videoDataOutput` does not: its
            // buffers come out as the sensor delivers them (usually landscape) unless
            // the connection is configured. Changing the input creates a NEW
            // connection, so this is needed on every `activate`. Recording is
            // portrait only (9:16).
            if let connection = videoDataOutput.connection(with: .video) {
                if connection.isVideoRotationAngleSupported(90) {
                    connection.videoRotationAngle = 90
                }
                if connection.isVideoMirroringSupported {
                    connection.isVideoMirrored = (position == .front)
                }
            }

            session.commitConfiguration()
            if !session.isRunning {
                session.startRunning()
            }

            DispatchQueue.main.async {
                self.activeKind = kind
            }
        }
    }
}

/// Thread-safe slot for the latest pending frame, with a draining flag. `submit`
/// stores the frame (the latest wins) and returns `true` only if the caller must
/// schedule a new drain; `takePending` hands over the pending frame or, if there
/// is none, ends the drain. Both hold the same lock, so no frame can arrive
/// between "the drain decides to end" and "the flag is cleared" and be left
/// without a Task to consume it.
///
/// `GlassesVideoSource` uses its own instance for its jump to the MainActor.
nonisolated final class LatestFrameGate: @unchecked Sendable {
    private let lock = NSLock()
    private var pending: CMSampleBuffer?
    private var isDraining = false
    private var isEnabled = false

    /// With no consumer, `submit` drops frames on the capture queue itself:
    /// `videoDataOutput` stays connected outside the overlay mode too, and a
    /// MainActor Task per frame would be wasted.
    func setEnabled(_ enabled: Bool) {
        lock.lock()
        defer { lock.unlock() }
        isEnabled = enabled
        if !enabled {
            pending = nil
        }
    }

    func submit(_ buffer: CMSampleBuffer) -> Bool {
        lock.lock()
        defer { lock.unlock() }
        guard isEnabled else { return false }
        pending = buffer
        guard !isDraining else { return false }
        isDraining = true
        return true
    }

    func takePending() -> CMSampleBuffer? {
        lock.lock()
        defer { lock.unlock() }
        guard let buffer = pending else {
            isDraining = false
            return nil
        }
        pending = nil
        return buffer
    }
}

/// Bridge to `AVCaptureVideoDataOutputSampleBufferDelegate`, which requires an
/// `NSObject`. AVFoundation already stamps these frames with the host clock, so
/// unlike the glasses' they need no restamping (see
/// `GlassesVideoSource.retimestampToHostClock`).
private final class CameraFrameOutputDelegate: NSObject, AVCaptureVideoDataOutputSampleBufferDelegate {
    private let onFrame: (CMSampleBuffer) -> Void

    init(onFrame: @escaping (CMSampleBuffer) -> Void) {
        self.onFrame = onFrame
    }

    func captureOutput(_ output: AVCaptureOutput, didOutput sampleBuffer: CMSampleBuffer, from connection: AVCaptureConnection) {
        onFrame(sampleBuffer)
    }
}
