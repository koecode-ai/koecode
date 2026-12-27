// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.connection

import ai.koecode.koewire.KoeValue
import ai.koecode.koewire.KoeValueConvertible
import ai.koecode.koewire.Text

/**
 * The fields of a KoeWire object (params, a result, a session…) as a call or a frame carries them; empty
 * for a value that is not an object.
 */
fun KoeValueConvertible.toFields(): Map<String, KoeValue> = toValue().asMap ?: emptyMap()

/** This value as a KoeWire [Text] (an engine text param); null when it is not one. */
val KoeValue.asText: Text?
    get() = (this as? KoeValue.Obj)?.let { runCatching { Text.fromValue(it) }.getOrNull() }
