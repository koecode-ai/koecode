// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.
//
// Watch face complication: one-tap access to the watch app (the voice
// remote). Static content; tapping it opens the app.

import WidgetKit
import SwiftUI

@main
struct KoeWatchWidgets: WidgetBundle {
    var body: some Widget {
        KoeComplication()
    }
}

struct KoeComplication: Widget {
    var body: some WidgetConfiguration {
        StaticConfiguration(kind: "KoeComplication", provider: KoeComplicationProvider()) { _ in
            KoeComplicationView()
                .containerBackground(.clear, for: .widget)
        }
        .configurationDisplayName(L10n.appName)
        .description(L10n.watchComplicationDescription)
        .supportedFamilies([.accessoryCircular, .accessoryCorner])
    }
}

struct KoeComplicationEntry: TimelineEntry {
    let date: Date
}

struct KoeComplicationProvider: TimelineProvider {
    func placeholder(in context: Context) -> KoeComplicationEntry {
        KoeComplicationEntry(date: Date())
    }

    func getSnapshot(in context: Context, completion: @escaping (KoeComplicationEntry) -> Void) {
        completion(KoeComplicationEntry(date: Date()))
    }

    func getTimeline(in context: Context, completion: @escaping (Timeline<KoeComplicationEntry>) -> Void) {
        // Static content: one entry, with no scheduled refresh.
        completion(Timeline(entries: [KoeComplicationEntry(date: Date())], policy: .never))
    }
}

struct KoeComplicationView: View {
    @Environment(\.widgetFamily) private var family
    @Environment(\.widgetRenderingMode) private var renderingMode

    var body: some View {
        switch family {
        case .accessoryCorner:
            // A translucent button background and a label curved along the edge, as the
            // system's own corner complications.
            ZStack {
                AccessoryWidgetBackground()
                glyph(size: 22)
            }
            .widgetLabel {
                Text(L10n.appName)
            }
        default:
            ZStack {
                AccessoryWidgetBackground()
                glyph(size: 28)
            }
        }
    }

    /// Koe, the app's mascot: in colour on a full-colour
    /// face; on a tinted one its silhouette (a template image), painted with
    /// the face's accent. Pixel art, so it scales without smoothing.
    @ViewBuilder
    private func glyph(size: CGFloat) -> some View {
        if renderingMode == .fullColor {
            Image("KoeFox")
                .resizable()
                .interpolation(.none)
                .scaledToFit()
                .frame(width: size, height: size)
        } else {
            Image("KoeFoxGlyph")
                .resizable()
                .interpolation(.none)
                .scaledToFit()
                .frame(width: size, height: size)
                .widgetAccentable()
        }
    }
}
