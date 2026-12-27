// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.
//
// Floating box with the live video of the active source (cameras or glasses). It is drawn on top
// of the interface so that screen recording (ReplayKit) includes it without extra muxing.

import AVFoundation
import SwiftUI
import UIKit

/// Bubble with the live video, shown while the manager has an active source; the caller decides
/// when to show it.
///
/// It is sized against the screen (`UIScreen.ofApp`), not its container: on the iPhone that is
/// nearly the whole screen (`ContentView.sessionPage`), but on the iPad only the session's bar
/// (`iPadContentView`). See `LiveVideoSourceBubbleSize.size(forScreen:)`.
struct LiveVideoSourceBubble: View {
    let manager: LiveVideoSourceManager

    var body: some View {
        if manager.activeKind != nil {
            sizedPreview
                .clipShape(RoundedRectangle(cornerRadius: 14, style: .continuous))
                .overlay(
                    RoundedRectangle(cornerRadius: 14, style: .continuous)
                        .stroke(Color.white.opacity(0.3), lineWidth: 1)
                )
                .shadow(radius: 6)
                .padding(.top, 8)
                .padding(manager.bubbleSize == .large || manager.bubbleSize == .full ? .horizontal : .trailing, 12)
                .transition(.opacity)
                .onTapGesture {
                    // A tap on the video cycles its size; the controls bar has enough icons already.
                    withAnimation(.easeInOut(duration: 0.2)) {
                        manager.bubbleSize = manager.bubbleSize.next
                    }
                }
        }
    }

    @ViewBuilder
    private var sizedPreview: some View {
        let size = manager.bubbleSize.size(forScreen: UIScreen.ofApp?.bounds ?? .zero)
        let layer: CALayer = manager.activeKind == .glasses ? manager.glasses.displayLayer : manager.previewLayer
        LayerPreview(hostedLayer: layer)
            .frame(width: size.width, height: size.height)
            .background(Color.black)
    }
}
