// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import SwiftUI

/// Keep the remote source alive only while viewing its engine.
struct KoeSettingsView: View {
    #if os(macOS)
    @Environment(MacOSServices.self) private var services
    #endif
    var remote: HostConnection?
    @State private var source: KoeAutonomySettings?

    var body: some View {
        Group {
            if remote != nil {
                if let source {
                    KoeAgentSettingsSection(koe: source)
                } else {
                    ProgressView().controlSize(.small)
                }
            } else {
                #if os(macOS)
                KoeAgentSettingsSection(koe: services.koeSettings)
                #elseif DEBUG && os(iOS)
                if ScreenshotDemo.initialSettingsCategory == .agent {
                    KoeAgentSettingsSection(koe: KoeAutonomySettings(engine: nil))
                }
                #endif
            }
        }
        .onAppear {
            if let client = remote?.client { source = KoeAutonomySettings(engine: { client }) }
        }
        .onDisappear {
            source?.engineAgent?.stop()
            source = nil
        }
    }
}
