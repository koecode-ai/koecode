// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import SwiftUI

/// A prompt belongs inside the field, even when a Mac Form places labels in a separate column.
struct FormTextField: View {
    let prompt: String
    @Binding var text: String
    var axis: Axis = .horizontal

    var body: some View {
        #if os(macOS)
        TextField(prompt, text: $text, prompt: Text(prompt), axis: axis)
            .labelsHidden()
            .textFieldStyle(.roundedBorder)
            .accessibilityLabel(prompt)
        #else
        TextField(prompt, text: $text, axis: axis)
        #endif
    }
}
