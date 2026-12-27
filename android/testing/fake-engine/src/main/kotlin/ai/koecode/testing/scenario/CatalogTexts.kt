// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.testing.scenario

import ai.koecode.koewire.CatalogText
import ai.koecode.koewire.KoeValue
import ai.koecode.koewire.Text

/**
 * A [Text] of the engine's catalog (protocol/schema/koewire/texts.yaml), as the real engine sends it: [code], its
 * arguments by name, and the English rendering of the catalog's template as the fallback. An argument
 * is a String (`string`), an Int or Long (`int`, `duration_ms`, `time_ms`), a [Text] (`text`) or a list
 * of them (`text_list`). A code outside the catalog fails: the fake engine sends only real codes.
 */
fun catalogText(code: String, vararg args: Pair<String, Any>): Text {
    val template = requireNotNull(CatalogText.englishTemplates[code]) { "$code is not in the KoeWire text catalog" }
    val values = args.associate { (name, value) -> name to valueOf(value) }
    val english = args.fold(template) { text, (name, value) -> text.replace("{$name}", englishOf(value)) }
    return Text(code = code, args = values.ifEmpty { null }, text = english)
}

private fun valueOf(value: Any): KoeValue = when (value) {
    is String -> KoeValue.Str(value)
    is Int -> KoeValue.Int(value.toLong())
    is Long -> KoeValue.Int(value)
    is Text -> value.toValue()
    is List<*> -> KoeValue.Arr(value.map { valueOf(requireNotNull(it)) })
    else -> error("A text argument cannot be a ${value::class.simpleName}")
}

private fun englishOf(value: Any): String = when (value) {
    is Text -> value.text
    is List<*> -> value.joinToString(", ") { englishOf(requireNotNull(it)) }
    else -> value.toString()
}
