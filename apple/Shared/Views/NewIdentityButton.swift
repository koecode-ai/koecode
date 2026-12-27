// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import SwiftUI

/// Beside `EnginePairingError.identityLost`: makes this device another identity, once the user agrees to link its
/// engines again.
struct NewIdentityButton: View {
    let create: () -> Void
    @State private var isAsking = false

    var body: some View {
        Button(L10n.pairingNewIdentity) { isAsking = true }
            .alert(L10n.pairingNewIdentity, isPresented: $isAsking) {
                Button(L10n.pairingNewIdentity, role: .destructive, action: create)
                Button(L10n.cancel, role: .cancel) {}
            } message: {
                Text(L10n.pairingNewIdentityMessage)
            }
    }
}
