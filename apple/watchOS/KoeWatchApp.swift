// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.
//
// Remote control for voice mode: talks to the iPhone over WatchConnectivity.


import SwiftUI

@main
struct KoeWatchApp: App {
    @State private var phone = PhoneLink()
    @Environment(\.scenePhase) private var scenePhase

    var body: some Scene {
        WindowGroup {
            ContentView()
                .environment(phone)
                .task {
                    phone.activate()
                }
                .onChange(of: scenePhase) { _, newPhase in
                    // The snapshot on screen may be old: the iPhone cannot call sendMessage
                    // while this app is suspended.
                    if newPhase == .active {
                        phone.refresh()
                    }
                }
        }
    }
}
