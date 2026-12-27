// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.
//
// Combines the camera or glasses frame (`LiveVideoSourceManaging.setFrameOutputHandler`) with the
// hand-rendered terminal band into a single final frame, already at the output aspect and resolution.
//
// The terminal is never captured from its view: `ImageRenderer` cannot draw SwiftTerm's
// graphics-accelerated UIKit view, and `drawHierarchy(in:afterScreenUpdates:)` 24-30 times per second
// hangs the app. `TerminalGridSource` uses SwiftTerm's parser without its view, and
// `TerminalGridRasterizer` draws the resolved character grid.

import AVFAudio
import CoreImage
import CoreMedia
import CoreVideo
import Observation
import QuartzCore
import SwiftUI
import UIKit
import os

/// Composition style of the overlay: same pieces (camera, terminal grid, header),
/// different placement. It can change LIVE, during a take or stream, from the Overlay
/// view's floating button, which is not in the composed frame.
enum ContentOverlayStyle: String {
    /// Camera in its own region above an opaque band (terminal and header).
    case band
    /// Camera over the whole 9:16 canvas; terminal and header float on a dark scrim that
    /// keeps the text readable over video.
    case immersive
}

@MainActor
final class ContentOverlayCompositor {
    // MARK: - One long-lived service per session

    /// ONE live instance per session while recording mode lasts, from `prepareOverlay` to
    /// `endOverlay`. The preview, the take's writer and the live stream are only consumers
    /// that come and go (`addFrameConsumer`/`removeFrameConsumer`), so nothing has to be
    /// handed over between compositors.
    private static var liveInstances: [UUID: ContentOverlayCompositor] = [:]

    static func instance(for sessionId: UUID) -> ContentOverlayCompositor? {
        liveInstances[sessionId]
    }

    static func beginSession(_ sessionId: UUID) {
        guard liveInstances[sessionId] == nil else { return }
        guard let host = TerminalOverlaySourceHook.host else {
            // With no Mac connected there is no terminal to compose. Recording mode works
            // without the overlay; log it, or the Overlay button would seem to do nothing.
            Logger.contentOverlay.notice("beginSession sin conexión con el Mac — overlay no disponible para esta sesión")
            return
        }
        // Only one session is in recording mode at a time: close any other still alive
        // before two instances compete for the video source.
        endAllSessions()
        let gridSource = TerminalGridSource(
            sessionId: sessionId, slot: .agent,
            terminals: host.terminals
        )
        // The resolution is fixed when the service starts; a change in Settings applies the
        // next time.
        let width = Double(CloudSettingsService.shared.contentOverlayVideoWidth)
        let compositor = ContentOverlayCompositor(
            outputSize: CGSize(width: width, height: width * 16 / 9),
            sessionId: sessionId,
            terminalGridSource: gridSource
        )
        compositor.style = ContentOverlayStyle(rawValue: CloudSettingsService.shared.contentOverlayStyle) ?? .band
        compositor.startDriving()
        liveInstances[sessionId] = compositor
    }

    static func endSession(_ sessionId: UUID) {
        guard let instance = liveInstances.removeValue(forKey: sessionId) else { return }
        // The RTMP stream cannot outlive its compositor: it would stay connected with no
        // new frames.
        LiveStreamPublisher.shared.stop()
        instance.stopDriving()
        instance.terminalGridSource.unsubscribe()
    }

    static func endAllSessions() {
        for sessionId in Array(liveInstances.keys) {
            endSession(sessionId)
        }
    }

    /// Consumers of the composed frame, which all receive the same one without composing it
    /// again.
    private var frameConsumers: [UUID: (CMSampleBuffer) -> Void] = [:]

    @discardableResult
    func addFrameConsumer(_ handler: @escaping (CMSampleBuffer) -> Void) -> UUID {
        let token = UUID()
        frameConsumers[token] = handler
        return token
    }

    func removeFrameConsumer(_ token: UUID) {
        frameConsumers[token] = nil
    }

    /// The take's writer must use exactly this size.
    let outputSize: CGSize
    private let ciContext = CIContext()

    /// Current composition style. It only affects placement in `deliver` and
    /// `croppedCameraImage`, and the background of the band's pieces.
    private(set) var style: ContentOverlayStyle = .band

    func setStyle(_ newStyle: ContentOverlayStyle) {
        guard newStyle != style else { return }
        style = newStyle
        // The frozen copy was cropped for the previous style; if the source is stalled, the
        // placeholder shows until the next live frame.
        frozenBackground = nil
        // The header and the grid have their background (black or transparent) baked in, so
        // both must be rasterized again. The old grid is composed until then, for a couple of
        // frames at most.
        headerImageCache.removeAll()
        cachedGridVersion = -1
        lastGridRenderTime = 0
        CloudSettingsService.shared.contentOverlayStyle = newStyle.rawValue
    }

    /// CPU context for when the app is in the background: iOS denies GPU work there
    /// (kIOGPUCommandBufferCallbackErrorBackgroundExecutionNotPermitted), and the video of a
    /// take would freeze with the screen off while the glasses and the audio go on. Lazy, so
    /// it costs nothing if never used.
    private lazy var softwareContext = CIContext(options: [.useSoftwareRenderer: true])

    /// Kept up to date by the UIApplication notifications (see init). In the background
    /// `deliver` uses the software context and is limited to `backgroundMaxFPS`, because the
    /// CPU composes more slowly than the GPU.
    private var isAppInBackground = false
    private var lastBackgroundDeliverTime: CFTimeInterval = 0
    private let backgroundMaxFPS: Double = 15
    private var lifecycleObservers: [NSObjectProtocol] = []

    private let pixelBufferPool: CVPixelBufferPool?
    private let sessionId: UUID
    let terminalGridSource: TerminalGridSource

    /// The band's two pieces, rasterized and cached SEPARATELY because they change at
    /// different rates: the grid only when data arrives (`version`, at most every 150 ms, as
    /// Claude Code's spinner writes constantly), the header only by variant (audio step ×
    /// status, at most 39, ~20 MB at 1080p). Rasterizing is the expensive part of the
    /// pipeline: with a single cache, the VU meter would invalidate the whole band on every
    /// frame with audio and the video would stutter.
    ///
    /// The `CIImage` is cached, not its `CGImage`: Core Image caches textures by `CIImage`
    /// identity, so wrapping the same `CGImage` again would upload the bitmap to the GPU on
    /// every frame.
    private var cachedGridImage: CIImage?
    private var cachedGridVersion = -1
    private var lastGridRenderTime: CFTimeInterval = 0

    private struct HeaderVariant: Hashable {
        let audioBucket: Int
        let status: OverlayHeaderStatus
    }
    private var headerImageCache: [HeaderVariant: CIImage] = [:]
    private var currentHeaderVariant = HeaderVariant(audioBucket: 0, status: .listening)

    /// The overlay's layout is designed at a fixed width
    /// (`TerminalGridOverlayLayoutView.designSize`) and scaled here to the output's.
    private var overlayScale: CGFloat {
        outputSize.width / TerminalGridOverlayLayoutView.designSize.width
    }

    /// `beginSession` creates `terminalGridSource` together with this instance, and both live
    /// and end together.
    init(
        outputSize: CGSize = CGSize(width: 1080, height: 1920),
        sessionId: UUID,
        terminalGridSource: TerminalGridSource
    ) {
        self.outputSize = outputSize
        self.sessionId = sessionId
        pixelBufferPool = Self.makePixelBufferPool(size: outputSize)
        self.terminalGridSource = terminalGridSource
        // Voice mode's background audio keeps the app alive, so these notifications choose the
        // composition context. scenePhase is SwiftUI API and this service lives outside the view
        // tree.
        lifecycleObservers = [
            NotificationCenter.default.addObserver(
                forName: UIApplication.didEnterBackgroundNotification, object: nil, queue: .main
            ) { [weak self] _ in
                MainActor.assumeIsolated { self?.isAppInBackground = true }
            },
            NotificationCenter.default.addObserver(
                forName: UIApplication.willEnterForegroundNotification, object: nil, queue: .main
            ) { [weak self] _ in
                MainActor.assumeIsolated { self?.isAppInBackground = false }
            },
        ]
    }

    deinit {
        for observer in lifecycleObservers {
            NotificationCenter.default.removeObserver(observer)
        }
    }

    /// Refreshes the terminal grid, the status and the audio level. Called on every tick, but
    /// it usually rasterizes nothing (see the caches). Each rasterization uses a new renderer:
    /// one kept alive while its `.content` changes degrades over time.
    func updateOverlayContent(audioLevel: Float) {
        // Speaking goes before thinking: even if the agent is still working, what the viewer
        // hears is the voice.
        let status: OverlayHeaderStatus
        if AppStateOverlayHook.appState?.voiceFSMState == .speaking {
            status = .speaking
        } else if AppStateOverlayHook.appState?.sessions[sessionId]?.isProcessing == true {
            status = .thinking
        } else {
            status = .listening
        }
        let audioBucket = Int((max(0, min(1, audioLevel)) * 12).rounded())
        currentHeaderVariant = HeaderVariant(audioBucket: audioBucket, status: status)
        if headerImageCache[currentHeaderVariant] == nil {
            let renderer = ImageRenderer(content: OverlayHeaderView(
                audioLevel: Float(audioBucket) / 12, status: status,
                opaqueBackground: style == .band
            ))
            renderer.scale = overlayScale
            if let cgImage = renderer.cgImage {
                headerImageCache[currentHeaderVariant] = CIImage(cgImage: cgImage)
            }
        }

        let gridVersion = terminalGridSource.version
        let now = CACurrentMediaTime()
        guard gridVersion != cachedGridVersion, !isGridRasterInFlight, now - lastGridRenderTime >= 0.15 else { return }
        // Rasterizing runs OUTSIDE the MainActor (TerminalGridRasterizer has its own queue): it
        // can take hundreds of ms and would stall the video. The snapshot is cheap and MUST be
        // taken on the MainActor, because SwiftTerm's Terminal is not thread-safe. If data
        // arrives meanwhile, a later tick sees the new version and starts again.
        isGridRasterInFlight = true
        let snapshot = terminalGridSource.snapshot()
        gridRasterizer.render(
            grid: snapshot, cols: terminalGridSource.cols, rows: terminalGridSource.rows, scale: overlayScale,
            opaqueBackground: style == .band
        ) { [weak self] cgImage, elapsedMs in
            DispatchQueue.main.async {
                MainActor.assumeIsolated {
                    guard let self else { return }
                    self.isGridRasterInFlight = false
                    guard let cgImage else { return }
                    self.cachedGridImage = CIImage(cgImage: cgImage)
                    self.cachedGridVersion = gridVersion
                    self.lastGridRenderTime = CACurrentMediaTime()
                    if Self.debugHUDEnabled {
                        self.hudRasterCount += 1
                        self.hudRasterMaxMs = max(self.hudRasterMaxMs, elapsedMs)
                    }
                }
            }
        }
    }

    private let gridRasterizer = TerminalGridRasterizer()
    private var isGridRasterInFlight = false

    // MARK: - Driving (master clock)

    /// The compositor is ALWAYS driven by its own clock at the output frame rate, not by the
    /// source's frames. The source only leaves its latest frame (`latestSourceFrame`); each
    /// tick composes with it, with the frozen copy or with the placeholder. A source that dies
    /// therefore never freezes the band, and the output has the constant rate RTMP needs. The
    /// cost: the camera is resampled (a frame may repeat or be skipped) and the PTS is the
    /// tick's, not the capture's, off by a tick at most.
    private var isDriving = false
    private var masterClockTimer: Timer?

    // MARK: - Debug HUD

    /// Turned on from the debug panel: draws the pipeline's live metrics on the frame (output
    /// and source fps, audio route and, in Debug builds, rasterizations, tick cost and worst
    /// gap), to see IN the video which one drops when it stutters. Off by default because it
    /// also ends up in recorded takes.
    static var debugHUDEnabled = false

    private var hudWindowStart: CFTimeInterval = 0
    private var hudLastTickStart: CFTimeInterval = 0
    private var hudTickCount = 0
    private var hudSourceFrameCount = 0
    private var hudRasterCount = 0
    private var hudRasterMaxMs: Double = 0
    private var hudTickMaxMs: Double = 0
    private var hudMaxTickGapMs: Double = 0
    private var hudPoolExhaustedCount = 0
    private var cachedHUDImage: CIImage?

    /// Rasterizes the HUD at most once per second and starts a new metrics window.
    private func refreshHUDIfDue(now: CFTimeInterval) {
        if hudWindowStart == 0 {
            hudWindowStart = now
            return
        }
        let elapsed = now - hudWindowStart
        guard elapsed >= 1.0 else { return }
        // Output and camera fps and the audio route show in every build: the glasses' video
        // shares the Bluetooth link with whatever audio device is in use, and the session's
        // sample rate gives away HFP mode (16/24 kHz). The raster, tick and gap metrics are
        // Debug-only.
        var rows: [OverlayDebugHUDView.Row] = [
            .init(icon: "record.circle", text: String(format: "out %.0f fps", Double(hudTickCount) / elapsed)),
            .init(icon: "camera.fill", text: String(format: "cam %.0f fps", Double(hudSourceFrameCount) / elapsed)),
        ]
        let session = AVAudioSession.sharedInstance()
        let route = session.currentRoute
        // Diagnostic text of the HUD, not product UI: left out of L10n on purpose.
        rows.append(.init(icon: "mic.fill", text: route.inputs.first?.portName ?? "sin entrada"))
        rows.append(.init(
            icon: "speaker.wave.2.fill",
            text: String(format: "%@ · %.1f kHz", route.outputs.first?.portName ?? "sin salida", session.sampleRate / 1000)
        ))
        // Metrics of the live stream, only while there is one.
        let streamLine = LiveStreamPublisher.shared.hudLine
        if !streamLine.isEmpty {
            rows.append(.init(icon: "dot.radiowaves.left.and.right", text: streamLine))
        }
        #if DEBUG
        rows.append(.init(icon: "paintbrush.fill", text: String(format: "raster %.1f/s · max %.0f ms", Double(hudRasterCount) / elapsed, hudRasterMaxMs)))
        rows.append(.init(icon: "timer", text: String(format: "tick max %.0f ms · gap max %.0f ms", hudTickMaxMs, hudMaxTickGapMs)))
        if hudPoolExhaustedCount > 0 {
            rows.append(.init(icon: "exclamationmark.triangle.fill", text: "pool lleno ×\(hudPoolExhaustedCount)"))
        }
        #endif
        let renderer = ImageRenderer(content: OverlayDebugHUDView(rows: rows))
        renderer.scale = overlayScale
        if let cgImage = renderer.cgImage {
            cachedHUDImage = CIImage(cgImage: cgImage)
        }
        hudWindowStart = now
        hudTickCount = 0
        hudSourceFrameCount = 0
        hudRasterCount = 0
        hudRasterMaxMs = 0
        hudTickMaxMs = 0
        hudMaxTickGapMs = 0
        hudPoolExhaustedCount = 0
    }

    /// Latest frame from the active source (only its pixels) and when it arrived.
    private var latestSourceFrame: CVPixelBuffer?
    private var latestSourceFrameTime: CFTimeInterval = 0
    private let sourceStaleThreshold: CFTimeInterval = 1.5
    private var loggedUndecodableFrame = false

    /// Copy of the last frame, already cropped, in the compositor's OWN buffer. It is drawn
    /// while the source is selected but delivers nothing, as in the glasses' bad Bluetooth
    /// spells, which can last several seconds. The placeholder says there is no camera, so it is
    /// only for when NO source is selected. A copy, because the live frame belongs to the
    /// capture's finite pool and holding it could stall the camera.
    private var frozenBackground: CIImage?

    func startDriving() {
        isDriving = true
        // Installed ONCE for the whole recording mode: sources come and go, and the clock
        // decides on each tick what to compose.
        LiveVideoSourceHook.manager?.setFrameOutputHandler { [weak self] sampleBuffer in
            guard let self else { return }
            guard let pixelBuffer = CMSampleBufferGetImageBuffer(sampleBuffer) else {
                // No image buffer means a frame that is still compressed. It should not happen (the
                // glasses' decoder delivers pixels), so log it instead of dropping it silently.
                if !self.loggedUndecodableFrame {
                    self.loggedUndecodableFrame = true
                    Logger.contentOverlay.error("Fotograma de fuente sin image buffer (¿códec comprimido?) — descartado")
                }
                return
            }
            self.latestSourceFrame = pixelBuffer
            self.latestSourceFrameTime = CACurrentMediaTime()
            if Self.debugHUDEnabled { self.hudSourceFrameCount += 1 }
        }
        startMasterClock(fps: CloudSettingsService.shared.contentOverlayFrameRate)
    }

    /// Clearing the global handler is safe because only one compositor is alive at a time (see
    /// `beginSession`).
    func stopDriving() {
        isDriving = false
        stopMasterClock()
        latestSourceFrame = nil
        frozenBackground = nil
        LiveVideoSourceHook.manager?.setFrameOutputHandler(nil)
    }

    private func startMasterClock(fps: Int) {
        stopMasterClock()
        let timer = Timer(timeInterval: 1.0 / Double(max(1, fps)), repeats: true) { [weak self] timer in
            guard let self else {
                timer.invalidate()
                return
            }
            // The timer fires on the main run loop, so the isolation is the same; the compiler
            // cannot see it through Timer's API.
            MainActor.assumeIsolated { self.tick() }
        }
        // `.common` mode: in the default one the timer does not fire during a scroll, and the
        // take would freeze.
        RunLoop.main.add(timer, forMode: .common)
        masterClockTimer = timer
    }

    private func stopMasterClock() {
        masterClockTimer?.invalidate()
        masterClockTimer = nil
    }

    private func tick() {
        guard isDriving else { return }
        // With no consumers, compose nothing: the service lives as long as recording mode and
        // must not spend battery for nobody.
        guard !frameConsumers.isEmpty else { return }

        let hudEnabled = Self.debugHUDEnabled
        let tickStart = CACurrentMediaTime()
        if hudEnabled {
            if hudLastTickStart > 0 {
                hudMaxTickGapMs = max(hudMaxTickGapMs, (tickStart - hudLastTickStart) * 1000)
            }
            hudLastTickStart = tickStart
        } else if cachedHUDImage != nil {
            cachedHUDImage = nil
            hudWindowStart = 0
            hudLastTickStart = 0
        }
        defer {
            if hudEnabled {
                hudTickCount += 1
                hudTickMaxMs = max(hudTickMaxMs, (CACurrentMediaTime() - tickStart) * 1000)
                refreshHUDIfDue(now: tickStart)
            }
        }

        // Stale frame: keep a copy (see `frozenBackground`) and release the original, which
        // belongs to the camera's finite pool.
        if let frame = latestSourceFrame, CACurrentMediaTime() - latestSourceFrameTime > sourceStaleThreshold {
            frozenBackground = makeFrozenBackground(from: frame)
            latestSourceFrame = nil
            Logger.contentOverlay.notice("Fuente sin fotogramas frescos — imagen congelada mientras vuelve")
        }
        // The source was turned off or its session ended: drop the frozen image and show the
        // placeholder.
        if frozenBackground != nil, LiveVideoSourceHook.manager?.activeKind == nil {
            frozenBackground = nil
        }

        updateOverlayContent(audioLevel: AudioLevelState.shared.level)
        let background: CIImage
        if let frame = latestSourceFrame {
            frozenBackground = nil
            background = croppedCameraImage(from: frame)
        } else if let frozen = frozenBackground {
            background = frozen
        } else if let placeholder = placeholderBackground() {
            background = placeholder
        } else {
            return
        }
        // The PTS is the tick's instant on the host clock, the same domain as the mic
        // (`mach_absolute_time`).
        deliver(background: background, presentationTime: CMClockGetTime(CMClockGetHostTimeClock()))
    }

    /// Renders the cropped frame to a new buffer of the compositor's pool (see
    /// `frozenBackground`). Once per stall, not per tick.
    private func makeFrozenBackground(from frame: CVPixelBuffer) -> CIImage? {
        guard let pool = pixelBufferPool else { return nil }
        var buffer: CVPixelBuffer?
        CVPixelBufferPoolCreatePixelBuffer(nil, pool, &buffer)
        guard let buffer else { return nil }
        let context = isAppInBackground ? softwareContext : ciContext
        context.render(croppedCameraImage(from: frame), to: buffer)
        return CIImage(cvPixelBuffer: buffer)
    }

    /// Opaque base of the whole canvas.
    private lazy var blackCanvas = CIImage(color: CIColor.black)
        .cropped(to: CGRect(origin: .zero, size: outputSize))

    private var cachedPlaceholderImage: CIImage?

    /// Static content, rasterized only once.
    private func placeholderBackground() -> CIImage? {
        if let cachedPlaceholderImage { return cachedPlaceholderImage }
        let renderer = ImageRenderer(content: ContentOverlayCameraPlaceholderView())
        renderer.scale = overlayScale
        guard let image = renderer.cgImage else { return nil }
        let ciImage = CIImage(cgImage: image)
        cachedPlaceholderImage = ciImage
        return ciImage
    }

    // MARK: - Private

    /// Composes the overlay's band (grid at the bottom, header above) over the background,
    /// renders it to the output buffer and delivers it.
    private func deliver(background: CIImage, presentationTime: CMTime) {
        guard let pool = pixelBufferPool else { return }

        // In the background the CPU composes more slowly and nobody watches the screen: limit the
        // rate before doing any work.
        if isAppInBackground {
            let now = CACurrentMediaTime()
            guard now - lastBackgroundDeliverTime >= 1.0 / backgroundMaxFPS else { return }
            lastBackgroundDeliverTime = now
        }

        // Core Image's origin is at the bottom left: the grid sits at the bottom edge and the
        // header right above it. The black canvas fills any rounding gap between the camera's
        // region and the band.
        var composited = background.composited(over: blackCanvas)
        if style == .immersive {
            // The band floats over video: a dark scrim keeps its text readable.
            composited = bandScrim.composited(over: composited)
        }
        // The grid may not be rasterized yet, or ever if that fails: deliver without it rather
        // than lose the frame. The header is placed over the grid's DESIGN height so it does not
        // jump when the grid appears.
        if let gridImage = cachedGridImage {
            let positionedGrid = gridImage.transformed(by: CGAffineTransform(
                translationX: (outputSize.width - gridImage.extent.width) / 2,
                y: 0
            ))
            composited = positionedGrid.composited(over: composited)
        }
        if let headerImage = headerImageCache[currentHeaderVariant] {
            composited = headerImage.transformed(by: CGAffineTransform(
                translationX: (outputSize.width - headerImage.extent.width) / 2,
                y: TerminalGridOverlayLayoutView.designSize.height * overlayScale
            )).composited(over: composited)
        }
        if let hudImage = cachedHUDImage {
            // Bottom left, right ABOVE the band, clear of the stream's status pill at the top.
            composited = hudImage.transformed(by: CGAffineTransform(
                translationX: 24,
                y: bandPixelHeight + 24
            )).composited(over: composited)
        }

        // With an allocation ceiling: if a consumer holds buffers (encoder on a stalled network,
        // slow writer), an unbounded pool would grow until iOS kills the app, at ~8.3 MB per
        // 1080×1920 BGRA buffer. At the ceiling THIS frame is dropped.
        var outputBuffer: CVPixelBuffer?
        let auxAttributes = [kCVPixelBufferPoolAllocationThresholdKey: Self.maxPoolBuffers] as CFDictionary
        let status = CVPixelBufferPoolCreatePixelBufferWithAuxAttributes(nil, pool, auxAttributes, &outputBuffer)
        if status == kCVReturnWouldExceedAllocationThreshold {
            if Self.debugHUDEnabled { hudPoolExhaustedCount += 1 }
            return
        }
        guard let outputBuffer else { return }
        // GPU in the foreground, CPU in the background (see `softwareContext`).
        let context = isAppInBackground ? softwareContext : ciContext
        context.render(composited, to: outputBuffer)

        guard let outputSampleBuffer = VideoSampleBuffer.make(imageBuffer: outputBuffer, presentationTime: presentationTime) else { return }
        for consumer in frameConsumers.values {
            consumer(outputSampleBuffer)
        }
    }

    /// Height of the band (header and grid) in output pixels.
    private var bandPixelHeight: CGFloat {
        (OverlayHeaderView.designSize.height + TerminalGridOverlayLayoutView.designSize.height) * overlayScale
    }

    /// Scrim for the immersive style, over the band's area.
    private lazy var bandScrim = CIImage(color: CIColor(red: 0, green: 0, blue: 0, alpha: 0.45))
        .cropped(to: CGRect(x: 0, y: 0, width: outputSize.width, height: bandPixelHeight))

    /// Height of the visible camera region in output pixels: what is left ABOVE the band, or the
    /// whole canvas in the immersive style.
    private var cameraRegionHeight: CGFloat {
        switch style {
        case .band: outputSize.height - bandPixelHeight
        case .immersive: outputSize.height
        }
    }

    /// Camera fitted to the VISIBLE region, aspect fill cropped at the center. Fitting it to the
    /// whole canvas would hide the lower part of the frame behind the band and leave only the top
    /// of the glasses' field of view.
    private func croppedCameraImage(from cameraPixelBuffer: CVPixelBuffer) -> CIImage {
        let cameraImage = CIImage(cvPixelBuffer: cameraPixelBuffer)
        let cameraExtent = cameraImage.extent
        let regionHeight = cameraRegionHeight
        let scale = max(outputSize.width / cameraExtent.width, regionHeight / cameraExtent.height)
        let scaledCamera = cameraImage.transformed(by: CGAffineTransform(scaleX: scale, y: scale))
        let scaledExtent = scaledCamera.extent

        // `cropped(to:)` only limits the extent and does not move the origin, so the crop has to
        // be translated to the region, at the top of the canvas.
        let cropRect = CGRect(
            x: scaledExtent.midX - outputSize.width / 2,
            y: scaledExtent.midY - regionHeight / 2,
            width: outputSize.width,
            height: regionHeight
        )
        return scaledCamera
            .cropped(to: cropRect)
            .transformed(by: CGAffineTransform(
                translationX: -cropRect.origin.x,
                y: -cropRect.origin.y + (outputSize.height - regionHeight)
            ))
    }

    /// Ceiling of live buffers in the output pool. With all THREE consumers (stream, preview and
    /// take) the buffers held legitimately add up: 5 of HaishinKit's input, up to 3 appends in
    /// flight from the publisher, plus the preview layer's and the writer's. 16 (~133 MB at
    /// 1080×1920) covers that; a lower ceiling would drop frames all the time.
    private static let maxPoolBuffers = 16

    private static func makePixelBufferPool(size: CGSize) -> CVPixelBufferPool? {
        let attributes: [CFString: Any] = [
            kCVPixelBufferPixelFormatTypeKey: kCVPixelFormatType_32BGRA,
            kCVPixelBufferWidthKey: Int(size.width),
            kCVPixelBufferHeightKey: Int(size.height),
            kCVPixelBufferIOSurfacePropertiesKey: [:]
        ]
        var pool: CVPixelBufferPool?
        CVPixelBufferPoolCreate(nil, nil, attributes as CFDictionary, &pool)
        return pool
    }
}

/// View of the debug HUD (see `debugHUDEnabled`): one row per metric, with its icon.
/// Diagnostic text and not product UI, so it does not go through L10n.
private struct OverlayDebugHUDView: View {
    struct Row {
        let icon: String
        let text: String
    }

    let rows: [Row]

    var body: some View {
        VStack(alignment: .leading, spacing: 5) {
            ForEach(Array(rows.enumerated()), id: \.offset) { _, row in
                HStack(spacing: 8) {
                    Image(systemName: row.icon)
                        .font(.system(size: 20, weight: .semibold))
                        .frame(width: 28, alignment: .center)
                    Text(row.text)
                        .font(.system(size: 26, weight: .semibold, design: .monospaced))
                }
            }
        }
        .foregroundStyle(Color.green)
        .padding(10)
        .background(Color.black.opacity(0.55), in: RoundedRectangle(cornerRadius: 8))
    }
}
