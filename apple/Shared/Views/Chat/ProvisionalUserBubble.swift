// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.
//
// The user's next message while they say it.

import SwiftUI

/// What the user is saying in voice mode, written where it will stay: their bubble in a pale
/// tint of its colour with a thin border, and «Transcribiendo…» where the time goes while the
/// recognizer finishes it. While the user speaks nothing goes there: the waves of the bar's
/// «Finalizar» already say it. It grows with the recognizer's text; once sent, the
/// chat's own bubble takes its place in the same update. In the chat it is the last row; where
/// there is no chat it floats above the bar (`floating`), with a background of its own over the
/// content. Nothing shows while no word is recognized.
struct ProvisionalUserBubble: View {
    /// Over another tab's content rather than in the chat.
    var floating = false

    private var transcript = LiveTranscript.shared

    init(floating: Bool = false) {
        self.floating = floating
    }

    var body: some View {
        if !transcript.text.isEmpty {
            HStack {
                Spacer(minLength: 60)
                VStack(alignment: .trailing, spacing: 4) {
                    Text(transcript.text)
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
