// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android.text

import ai.koecode.koewire.KoeValue
import ai.koecode.koewire.Text

/*
 * Engine texts for the tests, written by hand: a code, its arguments by name and the English fallback the test
 * needs (also one that does not fit the catalog, which testing/fake-engine's catalogText refuses).
 */

/** A [Text] of [code] with [args] by name and [fallback] as its English. */
internal fun text(code: String, vararg args: Pair<String, KoeValue>, fallback: String) =
    Text(code = code, args = mapOf(*args).ifEmpty { null }, text = fallback)

/** A `string` argument. */
internal fun str(value: String): KoeValue = KoeValue.Str(value)

/** An `int`, `duration_ms` or `time_ms` argument. */
internal fun int(value: Long): KoeValue = KoeValue.Int(value)
