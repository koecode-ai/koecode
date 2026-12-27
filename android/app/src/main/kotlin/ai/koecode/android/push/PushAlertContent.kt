// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android.push

import ai.koecode.android.text.EngineTextRenderer
import ai.koecode.koewire.Alert
import ai.koecode.koewire.CatalogText

/** The title and body an alert shows. [catalog]: its body written from its code in the phone's language. */
data class PushAlertContent(val title: String, val body: String, val catalog: Boolean)

/**
 * Builds what an engine's alert shows with the iPhone's rules (`PushAlertContentBuilder`, apple/Shared/Texts): the
 * title is the engine's (the session's or the plan's name as it is, or Koe's), the body its `alert_*` code in the
 * phone's language; the test alert has the app's own title. A body that does not fit (no code, an unknown code,
 * arguments that do not match it, a translation that does not format) gives the engine's English text.
 */
internal class PushAlertContentBuilder(
    private val renderer: EngineTextRenderer,
    private val testAlertTitle: String,
) {
    /** Null only when neither the catalog nor the English fallback give a title or a body. */
    fun build(alert: Alert): PushAlertContent? {
        val typed = CatalogText.of(alert.body)
        val rendered = try {
            if (typed is CatalogText.Unknown) null else renderer.render(typed)
        } catch (_: RuntimeException) {
            // A translation that does not format: the coverage test keeps them right, and the English stays.
            null
        }
        val title = if (typed is CatalogText.AlertsTestPush) testAlertTitle else renderer.render(alert.title)
        val body = rendered ?: alert.body.text
        if (title.isEmpty() && body.isEmpty()) return null
        return PushAlertContent(title, body, catalog = rendered != null)
    }
}
