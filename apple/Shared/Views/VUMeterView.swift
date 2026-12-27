// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.
//
// Audio level meter, shared by iOS and macOS. Canvas draws the bars directly, without a view for
// each one.

import SwiftUI

/// Audio level as four bars.
public struct VUMeterView: View {
    public let audioLevel: Float
    public let isActive: Bool
    public let size: Size
    public let color: Color

    private let barCount = 4

    private var barWidth: CGFloat {
        size == .compact ? 3 : 4
    }
    private var barSpacing: CGFloat {
        size == .compact ? 2 : 3
    }
    private var minHeight: CGFloat {
        size == .compact ? 4 : 5
    }
    private var maxHeight: CGFloat {
        size == .compact ? 22 : 18
    }

    // Height of each bar, 0 to 1.
    @State private var levelHistory: [CGFloat] = [0, 0, 0, 0]

    public init(audioLevel: Float, isActive: Bool, size: Size = .regular, color: Color = .white) {
        self.audioLevel = audioLevel
        self.isActive = isActive
        self.size = size
        self.color = color
    }

    public enum Size {
        case compact  // Narrower bars
        case regular
    }

    public var body: some View {
        Canvas { context, canvasSize in
            let totalWidth = CGFloat(barCount) * barWidth + CGFloat(barCount - 1) * barSpacing
            let startX = (canvasSize.width - totalWidth) / 2

            for i in 0..<barCount {
                let level = levelHistory[i]
                let barHeight = minHeight + level * (maxHeight - minHeight)

                let y = (canvasSize.height - barHeight) / 2
                let x = startX + CGFloat(i) * (barWidth + barSpacing)

                let rect = CGRect(x: x, y: y, width: barWidth, height: barHeight)
                let path = Path(roundedRect: rect, cornerRadius: barWidth / 2)

                context.fill(path, with: .color(color))
            }
        }
        .frame(width: CGFloat(barCount) * barWidth + CGFloat(barCount - 1) * barSpacing, height: maxHeight)
        .onChange(of: audioLevel) { _, newLevel in
            if isActive {
                pushLevel(newLevel)
            }
        }
        .onChange(of: isActive) { _, active in
            if !active {
                resetLevels()
            }
        }
    }

    private func pushLevel(_ level: Float) {
        let base = CGFloat(min(1.0, level))

        if base > 0.05 {
            // Each bar takes its own random share of the level, so they dance with the audio.
            levelHistory[0] = min(1.0, base * CGFloat.random(in: 0.4...1.0))
            levelHistory[1] = min(1.0, base * CGFloat.random(in: 0.5...1.0))
            levelHistory[2] = min(1.0, base * CGFloat.random(in: 0.5...1.0))
            levelHistory[3] = min(1.0, base * CGFloat.random(in: 0.4...1.0))
        } else {
            levelHistory = [0, 0, 0, 0]
        }
    }

    private func resetLevels() {
        withAnimation(.easeOut(duration: 0.2)) {
            levelHistory = [0, 0, 0, 0]
        }
    }
}

#Preview {
    VStack(spacing: 20) {
        Text("VU Meter - Canvas (Alto Rendimiento)")
            .font(.headline)

        // Active
        VUMeterView(audioLevel: 0.5, isActive: true)
            .padding(12)
            .background(Color.green)
            .cornerRadius(12)

        // Inactive
        VUMeterView(audioLevel: 0.0, isActive: false)
            .padding(12)
            .background(Color.gray)
            .cornerRadius(12)

        // Compact
        VUMeterView(audioLevel: 0.6, isActive: true, size: .compact)
            .padding(8)
            .background(Color.blue)
            .cornerRadius(8)
    }
    .padding()
}
