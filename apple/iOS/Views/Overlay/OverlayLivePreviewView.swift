// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.
//
// "Overlay" view WITHOUT recording to a file, to iterate on the visual look
// without having to record, export and review a full take each time.
//
// The view runs the REAL `ContentOverlayCompositor` (the same one `SessionVideoRecorder` uses to
// record) fed by real camera/glasses frames — it does not rebuild the look by hand, so it cannot
// drift from the real video.
//
// The compositor delivers a ready `CMSampleBuffer`, enqueued directly in an
// `AVSampleBufferDisplayLayer` (as `GlassesVideoSource.displayLayer` does for the glasses).
// Converting each frame to a `CGImage` for a SwiftUI `Image` would read the GPU back to the CPU
// and lag behind the camera.
//
// It is a third content view, like chat and terminal, embedded in `ContentView.sessionPage` via
// `sessionsShowingOverlay`: a modal would cover the voice and recording controls. The voice
// controls bar is `VoiceOnlyChatBar`, the shared `ChatBar` without its field, as over the terminal.
//
// This view composes nothing: it is one more consumer of the session's compositing service
// (`ContentOverlayCompositor.beginSession`), the same one the recording draws from. It subscribes
// when it appears and unsubscribes when it disappears; takes and source changes do not affect it.

import AVFoundation
import SwiftUI
import os

struct OverlayLivePreviewView: View {
    let sessionId: UUID
    var onClose: () -> Void
    /// `true` only for the debug panel's full-screen use. In `sessionPage` it is embedded, and
    /// ignoring the safe area would fight with the controls bar around it.
    var fillsScreen: Bool = true

    /// This view's subscription to the compositor's frames.
    @State private var consumerToken: UUID?

    /// This view started the service itself, which happens only outside recording mode (the debug
    /// panel). Whoever starts it stops it on closing.
    @State private var startedOwnService = false
    /// The compositor's style, for the button's icon. Synced in `start()`: the compositor may
    /// already have another one.
    @State private var overlayStyle: ContentOverlayStyle = .band

    /// `@State`, not a plain `let`: every evaluation of the parent's body rebuilds this view, and a new
    /// empty layer would replace the one the compositor's consumer feeds, leaving the overlay black.
    @State private var displayLayer: AVSampleBufferDisplayLayer = {
        let layer = AVSampleBufferDisplayLayer()
        layer.videoGravity = .resizeAspect
        return layer
    }()

    var body: some View {
        ZStack {
            Color.black.ignoresSafeArea()

            LayerPreview(hostedLayer: displayLayer)
        }
        // Triple tap on the video: toggles the compositor's performance HUD, a diagnostic tool
        // kept out of the menus on purpose.
        .onTapGesture(count: 3) {
            ContentOverlayCompositor.debugHUDEnabled.toggle()
        }
        .overlay(alignment: .topLeading) {
            // The stream's state is too important to live only in a button's color.
            switch LiveStreamPublisher.shared.state {
            case .publishing:
                liveStatusPill(text: L10n.streamingLive, color: .red)
            case .reconnecting:
                liveStatusPill(text: L10n.streamingReconnecting, color: .orange)
            case .connecting:
                liveStatusPill(text: L10n.streamingConnecting, color: .orange)
            case .failed:
                // The specific reason: "no key", "no network" and "no service" need different fixes.
                if let text = LiveStreamPublisher.shared.failureText {
                    liveStatusPill(text: text, color: .red)
                }
            case .idle:
                EmptyView()
            }
        }
        .overlay(alignment: .topTrailing) {
            // Only for the debug panel's `.fullScreenCover`, which has no other way out. In the
            // session's page the "…" menu switches back to chat or terminal.
            VStack(spacing: 8) {
                if fillsScreen {
                    Button(action: onClose) {
                        Image(systemName: "xmark.circle.fill")
                            .font(.title)
                            .foregroundColor(.white.opacity(0.85))
                    }
                }
                // Changes the overlay's style live. These buttons float over the composed frame and
                // are not part of the video.
                Button {
                    let compositor = ContentOverlayCompositor.instance(for: sessionId)
                    let next: ContentOverlayStyle = overlayStyle == .band ? .immersive : .band
                    compositor?.setStyle(next)
                    overlayStyle = next
                } label: {
                    // The fill stands for the video: the top half with the band, the whole frame in
                    // the immersive style. Same symbol family, so the button keeps its size.
                    Image(systemName: overlayStyle == .band
                          ? "rectangle.portrait.tophalf.inset.filled"
                          : "rectangle.portrait.inset.filled")
                        .font(.body.weight(.semibold))
                        .foregroundStyle(.white)
                        .frame(width: 22, height: 22)
                        .padding(10)
                        .background(.black.opacity(0.6), in: Circle())
                }
                .accessibilityLabel(L10n.overlayStyleToggle)

                // Starts or stops the live stream, independent of recording. Behind
                // FeatureFlags.liveStreamingEnabled.
                if FeatureFlags.liveStreamingEnabled {
                Button {
                    let publisher = LiveStreamPublisher.shared
                    if publisher.isActive {
                        publisher.stop()
                    } else {
                        publisher.start(sessionId: sessionId)
                    }
                } label: {
                    // One symbol for every state: the color tells them apart.
                    Image(systemName: "antenna.radiowaves.left.and.right")
                        .font(.body.weight(.semibold))
                        .foregroundStyle(liveStreamColor)
                        .frame(width: 22, height: 22)
                        .padding(10)
                        .background(.black.opacity(0.6), in: Circle())
                }
                .accessibilityLabel(LiveStreamPublisher.shared.isActive ? L10n.streamingStop : L10n.streamingStart)
                }
            }
            .padding(12)
        }
        .overlay(alignment: .bottom) {
            // Opaque background behind the bar: `VoiceOnlyChatBar`'s `.glassEffect` samples what is
            // behind it in real time, and here that is a live video layer.
            // Only in the session's page: the debug panel's full-screen preview is outside it,
            // with no session's actions for the bar's buttons.
            if !fillsScreen {
                VoiceOnlyChatBar()
                    .environment(\.colorScheme, .dark)
                    .background(Color.black)
            }
        }
        .ignoresSafeArea(fillsScreen ? .all : [])
        .onAppear { start() }
        .onDisappear { stop() }
    }

    /// Health of the link, for whoever streams: green is sound, orange is transient, red is a
    /// problem. The "on air" red is the LIVE pill's.
    private var liveStreamColor: Color {
        switch LiveStreamPublisher.shared.state {
        case .publishing: .green
        case .connecting, .reconnecting: .orange
        case .failed: .red
        case .idle: .white
        }
    }

    private func liveStatusPill(text: String, color: Color) -> some View {
        HStack(spacing: 6) {
            Circle()
                .fill(color)
                .frame(width: 8, height: 8)
            Text(text)
                .font(.caption.weight(.semibold))
                .foregroundStyle(.white)
        }
        .padding(.horizontal, 10)
        .padding(.vertical, 6)
        .background(.black.opacity(0.6), in: Capsule())
        .padding(12)
        .accessibilityLabel(text)
    }

    private func start() {
        guard consumerToken == nil else { return }
        if ContentOverlayCompositor.instance(for: sessionId) == nil {
            // Outside recording mode (the debug panel) nobody has started the service; in the
            // normal flow `prepareOverlay` does it when the mode starts.
            ContentOverlayCompositor.beginSession(sessionId)
            startedOwnService = true
        }
        guard let comp = ContentOverlayCompositor.instance(for: sessionId) else { return }
        overlayStyle = comp.style
        consumerToken = comp.addFrameConsumer { [displayLayer] sampleBuffer in
            Self.enqueue(sampleBuffer, into: displayLayer)
        }
    }

    private func stop() {
        if let token = consumerToken {
            ContentOverlayCompositor.instance(for: sessionId)?.removeFrameConsumer(token)
            consumerToken = nil
        }
        if startedOwnService {
            // If recording mode started after this view began the service, its `beginSession`
            // did nothing because the instance existed, and now the service is the mode's:
            // ending it here would leave a take in progress with frozen video.
            if AppStateOverlayHook.appState?.isRecordingModeActive != true {
                ContentOverlayCompositor.endSession(sessionId)
            }
            startedOwnService = false
        }
        displayLayer.sampleBufferRenderer.flush(removingDisplayedImage: true, completionHandler: nil)
    }

    /// The video is uncompressed, with no dependency between frames (unlike the glasses' `.hvc1`, see
    /// `GlassesVideoSource`), so `flush()` is enough to leave a `.failed` state, without waiting for a
    /// keyframe. A layer that is not ready for more data gets no frames: pushing them makes it worse.
    private static func enqueue(_ sampleBuffer: CMSampleBuffer, into displayLayer: AVSampleBufferDisplayLayer) {
        if displayLayer.sampleBufferRenderer.status == .failed {
            Logger.contentOverlay.error("AVSampleBufferDisplayLayer en failed, recuperando con flush(): \(String(describing: displayLayer.sampleBufferRenderer.error))")
            displayLayer.sampleBufferRenderer.flush()
        }
        guard displayLayer.sampleBufferRenderer.isReadyForMoreMediaData else {
            Logger.contentOverlay.notice("Fotograma descartado: la capa no está lista para más datos todavía")
            return
        }
        // Show it on arrival: the frame's PTS (its capture time) is already past after compositing,
        // and without this attachment the layer schedules it against the clock and may drop it as late.
        //
        // On a shallow copy, which shares the pixels: the take's writer and the stream's publisher get
        // the same buffer, in no defined order, and would see the attachment on the original.
        var displayBuffer: CMSampleBuffer?
        CMSampleBufferCreateCopy(allocator: kCFAllocatorDefault, sampleBuffer: sampleBuffer, sampleBufferOut: &displayBuffer)
        let buffer = displayBuffer ?? sampleBuffer
        if displayBuffer != nil,
           let attachments = CMSampleBufferGetSampleAttachmentsArray(buffer, createIfNecessary: true) as? [CFMutableDictionary],
           let first = attachments.first {
            CFDictionarySetValue(
                first,
                Unmanaged.passUnretained(kCMSampleAttachmentKey_DisplayImmediately).toOpaque(),
                Unmanaged.passUnretained(kCFBooleanTrue).toOpaque()
            )
        }
        displayLayer.sampleBufferRenderer.enqueue(buffer)
    }
}
