// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android.text

import ai.koecode.koewire.Text
import android.content.Context
import android.content.res.Resources
import androidx.compose.runtime.Composable
import androidx.compose.ui.platform.LocalResources
import java.time.ZoneId

/*
 * The one place where a text of the engine (KoeWire `Text`: a code of protocol/schema/koewire/texts.yaml, its arguments by
 * name and an English fallback) becomes what a person reads or hears, in the app's language. Every
 * screen, notification and voice line that shows a text of the engine goes through here; none reads
 * `Text.text` itself. The templates, English and Spanish, are the engine_text_<code> strings (EngineTextTemplates.kt)
 * of the one table the build generates from assets/texts (values/ and values-es/engine_texts.xml); the resolution is
 * EngineTextRenderer, which falls back to `Text.text`.
 */

/** [text] in the app's language: its translation, or its English fallback for a code the app does not know. */
fun Context.engineText(text: Text): String = resources.engineText(text)

/** [text] in the language of these resources (voice speaks in its own: `VoicePhrases`). */
fun Resources.engineText(text: Text): String = engineTextRenderer().render(text)

/** The resolution in the language of these resources. */
internal fun Resources.engineTextRenderer() = EngineTextRenderer(configuration.locales[0], ZoneId.systemDefault(), this::getString)

/** The resolution in the screen's language, again when the language changes. */
@Composable
internal fun engineTextRenderer(): EngineTextRenderer = LocalResources.current.engineTextRenderer()
