// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import Foundation
import KoeWire

/// The title and body a push alert shows, and where they came from.
nonisolated struct PushAlertContent: Equatable, Sendable {
    enum Source: Equatable, Sendable {
        /// Written from the alert's code and arguments in the device's language.
        case catalog
        /// The engine's English title and body: the code was unknown or did not fit.
        case english
    }

    var title: String
    var body: String
    var source: Source
}

/// Turns an engine's `PushPayload` into the alert the device shows. The alert is the engine's,
/// the same `Alert` that `alert.upsert` carries over the connection: its title is written as it is
/// (`push_title`: a session's or a plan's name, or Koe's) and its body is an `alert_*` code of the
/// catalog (`protocol/schema/koewire/texts.yaml`) rendered in the device's language, with the agent's
/// words untranslated. The test alert has the app's own title. A body whose code is unknown or
/// whose arguments do not fit gives the engine's English title and body. Android's twin is
/// `PushAlertContentBuilder` in `PushAlertContent.kt`.
///
/// Pure, like the renderer it uses, so the notification service extension runs it too.
nonisolated struct PushAlertContentBuilder: Sendable {
    let renderer: EngineTextRenderer
    let language: String
    let testAlertTitle: String

    init(
        renderer: EngineTextRenderer = EngineTextRenderer(),
        language: String = EngineTextRenderer.defaultLanguage,
        testAlertTitle: String = L10n.pushTestAlertTitle
    ) {
        self.renderer = renderer
        self.language = language
        self.testAlertTitle = testAlertTitle
    }

    /// nil only when neither the catalog nor the English fallback give a title or a body.
    func build(_ payload: PushPayload) -> PushAlertContent? {
        build(payload.alert)
    }

    func build(_ alert: Alert) -> PushAlertContent? {
        if let built = catalog(alert) { return built }
        let title = alert.title.text, body = alert.body.text
        guard !title.isEmpty || !body.isEmpty else { return nil }
        return PushAlertContent(title: title, body: body, source: .english)
    }

    private func catalog(_ alert: Alert) -> PushAlertContent? {
        // The whole code must fit the catalog: an alert whose arguments do not match its code is
        // not trusted for any part.
        guard let body = renderer.renderTemplate(alert.body, language: language) else { return nil }
        let title = alert.reason == .test ? testAlertTitle : renderer.render(alert.title, language: language)
        guard !title.isEmpty || !body.isEmpty else { return nil }
        return PushAlertContent(title: title, body: body, source: .catalog)
    }
}
