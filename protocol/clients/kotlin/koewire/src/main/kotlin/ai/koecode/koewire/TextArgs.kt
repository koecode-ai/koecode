// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: MIT

package ai.koecode.koewire

/*
 * Helpers for [Text] (defs/Text.json): its args are a free map on the wire,
 * so these read an argument as one of the kinds texts.yaml declares, and turn
 * texts into the value they take as the argument of another.
 *
 * Reading never fails on a code the client does not know or an argument of an
 * unexpected kind: the text is kept as it came, and [Text.text] is the English
 * fallback to show.
 */

/** The texts as a `text_list` argument value. */
fun List<Text>.toListValue(): KoeValue = KoeValue.Arr(map { it.toValue() })

/** The argument [name] as a string. */
fun Text.argString(name: String): String? = args?.get(name)?.asString

/** The argument [name] as an integer (`int`, `duration_ms`, `time_ms`). */
fun Text.argInt(name: String): Long? = (args?.get(name) as? KoeValue.Int)?.value

/** The argument [name] as a nested text. */
fun Text.argText(name: String): Text? = args?.get(name)?.let(::textOrNull)

/** The argument [name] as a list of texts, in order. */
fun Text.argTextList(name: String): List<Text>? {
    val items = args?.get(name)?.asList ?: return null
    return items.map { textOrNull(it) ?: return null }
}

private fun textOrNull(v: KoeValue): Text? =
    if (v is KoeValue.Obj) runCatching { Text.fromValue(v) }.getOrNull() else null
