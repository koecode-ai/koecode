// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android.feature.common

/** What a screen shows of something it asks the engine for: a list, a file, an entry, a repository. */
sealed interface Loadable<out T> {
    /** Waiting for its call, or for the engine to connect. */
    data object Loading : Loadable<Nothing>

    /** It did not load: the screen shows an error with «Reintentar». */
    data object Failed : Loadable<Nothing>

    data class Loaded<T>(val value: T) : Loadable<T>

    /** The value when loaded; null while loading or after a failure. */
    val loaded: T? get() = (this as? Loaded)?.value

    companion object {
        /** [value] when there is one; without it, [failed] or still loading. */
        fun <T> of(value: T?, failed: Boolean): Loadable<T> = when {
            value != null -> Loaded(value)
            failed -> Failed
            else -> Loading
        }
    }
}
