// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import Foundation
import KoeWire

/// The only place where an engine `Text` becomes a string a person reads (KoeWire README
/// «Texts»): rendered in the app's language by `EngineTextRenderer`, or the engine's English `text`
/// when the app does not know the code.
nonisolated enum EngineText {
    static func display(_ text: TextType) -> String {
        EngineTextRenderer().render(text)
    }

    /// `display` in `language`, or in the app's when it is nil (the tests name one).
    static func display(_ text: TextType, language: String?) -> String {
        EngineTextRenderer().render(text, language: language ?? EngineTextRenderer.defaultLanguage)
    }
}
