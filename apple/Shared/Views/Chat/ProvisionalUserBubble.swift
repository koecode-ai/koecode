// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.
//
// The user's next message while they say it.

import SwiftUI

/// The same bubble holds the meter and then the first words. Outside the chat it floats
/// above the bar with an opaque backing.
struct ProvisionalUserBubble: View {
    /// Over another tab's content rather than in the chat.
    var floating = false

    @Environment(\.accessibilityReduceMotion) private var reduceMotion
    private var transcript = LiveTranscript.shared

    init(floating: Bool = false) {
        self.floating = floating
    }

    var body: some View {
        if transcript.isVisible {
            HStack {
                Spacer(minLength: 60)
                VStack(alignment: .trailing, spacing: 4) {
                    ZStack(alignment: .trailing) {
                        if transcript.showsWave {
                            SpeechMeter(floating: floating)
                        } else {
                            Text(transcript.text)
                        }
                    }
                    .frame(minHeight: 18)
                    .font(.callout)
                    .foregroundStyle(.primary)
                    .multilineTextAlignment(.leading)
                    .padding(.horizontal, 14)
                    .padding(.vertical, 10)
                    .background {
                        let shape = RoundedRectangle(cornerRadius: 18)
                        ZStack {
                            if floating {
                                shape.fill(Self.opaqueBackground)
                            }
                            shape.fill(Color.blue.opacity(0.14))
                            // The border as a filled ring: a stroke leaves stray lines where
                            // AppKit caches the view.
                            shape.subtracting(shape.inset(by: 1)).fill(Color.blue.opacity(0.45))
                        }
                    }
                    .shadow(color: floating ? .black.opacity(0.15) : .clear, radius: 8, y: 2)
                    .animation(reduceMotion ? nil : .easeInOut(duration: 0.18), value: transcript.showsWave)
                    if transcript.isTranscribing {
                        Label(L10n.chatBarTranscribing, systemImage: "waveform")
                            .labelStyle(.titleAndIcon)
                            .font(.caption2)
                            .foregroundStyle(.secondary)
                            .padding(.horizontal, floating ? 8 : 0)
                            .padding(.vertical, floating ? 2 : 0)
                            .background {
                                if floating { Capsule().fill(Self.opaqueBackground) }
                            }
                    }
                }
            }
            .transition(.opacity)
            .accessibilityElement(children: .combine)
        }
    }

    private static var opaqueBackground: Color {
        #if os(macOS)
        Color(nsColor: .textBackgroundColor)
        #else
        Color(uiColor: .systemBackground)
        #endif
    }
}

/// Observe the microphone only while the meter can be seen. The floating overlay
/// lives outside the chat's scroll view.
private struct SpeechMeter: View {
    let floating: Bool
    @Environment(\.accessibilityReduceMotion) private var reduceMotion
    @Environment(\.scenePhase) private var scenePhase
    @State private var visible = false

    var body: some View {
        if floating {
            meter
        } else {
            meter.onScrollVisibilityChange(threshold: 0.01) { visible = $0 }
        }
    }

    private var meter: some View {
        let active = (floating || visible) && scenePhase == .active && !reduceMotion
        return VUMeterView(audioLevel: active ? AudioLevelState.shared.level : 0,
                           isActive: active, color: .blue)
            .accessibilityElement(children: .ignore)
            .accessibilityLabel(L10n.contentOverlayStatusSpeaking)
    }
}

extension View {
    /// What the user says, floating just above this bar where no chat shows it (`shown`: voice
    /// mode is on and the chat is not on screen).
    func floatingLiveTranscript(_ shown: Bool, inset: CGFloat = 12) -> some View {
        overlay(alignment: .top) {
            if shown {
                // A frame of no height at the bar's top edge, the bubble growing up from it.
                ProvisionalUserBubble(floating: true)
                    .padding(.horizontal, inset)
                    .fixedSize(horizontal: false, vertical: true)
                    .frame(height: 0, alignment: .bottom)
                    .offset(y: -8)
            }
        }
    }
}
