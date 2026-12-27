// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import SwiftUI

/// The agent's view while the engine has not said whether the session just opened shows its chat or
/// its terminal (`ObservedSession.isDecidingView`): the panel's background, and the loading indicator
/// once it takes long enough to be noticed, which a nearby engine never does.
struct AgentViewOpeningView: View {
    private static let indicatorDelay: Duration = .milliseconds(400)

    @State private var showsIndicator = false

    var body: some View {
        ZStack {
            #if os(macOS)
            Color(nsColor: .textBackgroundColor)
            #else
            Color.clear
            #endif
            if showsIndicator {
                ProgressView()
                    .controlSize(.small)
            }
        }
        .frame(maxWidth: .infinity, maxHeight: .infinity)
        .task {
            guard (try? await Task.sleep(for: Self.indicatorDelay)) != nil else { return }
            showsIndicator = true
        }
    }
}
