// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import KoeWire
import SwiftUI

extension View {
    /// The alert for `MacSessionActions.actionFailure`.
    func sessionActionFailureAlert(_ openPanels: MacOpenPanels) -> some View {
        modifier(SessionActionFailureAlert(openPanels: openPanels))
    }
}

private struct SessionActionFailureAlert: ViewModifier {
    @Bindable var openPanels: MacOpenPanels

    func body(content: Content) -> some View {
        content.alert(openPanels.actions.actionFailure?.title ?? "",
                      isPresented: Binding(get: { openPanels.actions.actionFailure != nil },
                                           set: { if !$0 { openPanels.actions.actionFailure = nil } }),
                      presenting: openPanels.actions.actionFailure) { _ in
        } message: { failure in
            Text(failure.message)
        }
    }
}
