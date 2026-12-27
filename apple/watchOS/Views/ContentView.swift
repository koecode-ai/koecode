// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import SwiftUI

struct ContentView: View {
    @Environment(PhoneLink.self) private var phone

    var body: some View {
        if phone.state == nil {
            noDataView
        } else {
            // No NavigationStack: watchOS' toolbar cannot align items with the time inside a
            // .verticalPage TabView, so the session's chip is part of ControlsView.
            TabView {
                ControlsView()
                SessionsView()
            }
            .tabViewStyle(.verticalPage)
        }
    }

    /// No snapshot from the iPhone yet.
    private var noDataView: some View {
        VStack(spacing: 8) {
            Image(systemName: "iphone.gen3.slash")
                .font(.title2)
                .foregroundStyle(.secondary)
            Text(L10n.watchOpenIphone)
                .font(.footnote)
                .multilineTextAlignment(.center)
                .foregroundStyle(.secondary)
        }
        .padding()
    }
}
