// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android.feature.common

import androidx.compose.foundation.background
import androidx.compose.material3.surfaceColorAtElevation
import androidx.compose.material3.LocalContentColor
import ai.koecode.android.R
import ai.koecode.android.common.ActionProblem
import ai.koecode.android.common.EngineRefusal
import ai.koecode.android.common.problemText
import ai.koecode.android.common.shown
import ai.koecode.android.text.engineTextRenderer
import ai.koecode.android.web.WebLinks
import ai.koecode.android.web.LinkDestination
import ai.koecode.android.web.linkDestination
import ai.koecode.state.SessionRef
import ai.koecode.ui.EmptyState
import ai.koecode.ui.theme.LocalDarkTheme
import android.text.format.DateUtils
import android.text.format.DateFormat
import androidx.compose.foundation.gestures.awaitEachGesture
import androidx.compose.foundation.gestures.awaitFirstDown
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.material3.Button
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.SnackbarHostState
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.remember
import androidx.compose.runtime.staticCompositionLocalOf
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.Shape
import androidx.compose.ui.input.pointer.PointerEventPass
import androidx.compose.ui.input.pointer.pointerInput
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.platform.LocalUriHandler
import androidx.compose.ui.platform.UriHandler
import androidx.compose.ui.platform.LocalFocusManager
import androidx.compose.ui.platform.LocalResources
import androidx.compose.ui.platform.LocalSoftwareKeyboardController
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.unit.dp

/** The screen's snackbar, showing what went wrong with [viewModel]'s actions. */
@Composable
fun rememberProblemSnackbar(viewModel: ActionViewModel): SnackbarHostState {
    val snackbar = remember { SnackbarHostState() }
    val resources = LocalResources.current
    LaunchedEffect(viewModel) {
        viewModel.problems.collect { problem -> snackbar.showSnackbar(resources.problemText(problem)) }
    }
    return snackbar
}

/**
 * Something did not load: [message] and a button ([retryLabel], «Reintentar» by default) that asks again.
 */
@Composable
fun FailedState(
    message: String,
    onRetry: () -> Unit,
    modifier: Modifier = Modifier,
    retryLabel: String = stringResource(R.string.retry),
) {
    EmptyState(
        message = message,
        modifier = modifier,
        action = { Button(onClick = onRetry) { Text(text = retryLabel) } },
    )
}

/**
 * The surface of the bottom bars' field, pill and touch circles: white in light; in dark, white at 8% over the bar's background. Never the accent colour.
 */
internal val barSurface: Color
    @Composable get() = if (LocalDarkTheme.current) Color.White.copy(alpha = 0.08f) else Color.White

/** Their border, 1 px: black at 12% in light, white at 12% in dark; also the voice row's separator. */
internal val barBorder: Color
    @Composable get() = if (LocalDarkTheme.current) Color.White.copy(alpha = 0.12f) else Color.Black.copy(alpha = 0.12f)

/**
 * A part of the bottom bars of the chat and the agent's terminal, as the bars before the single chat bar drew it:
 * glass over the app's background ([ai.koecode.ui.theme.appBackground] and its glow show around it), the theme's
 * surface lifted by its tonal elevation, no border; [tint] colours it (the voice state's colour at 20 % for
 * «Finalizar»). Round at its ends by default (a circle when it is as wide as high), [shape] otherwise; with [onClick]
 * the whole of it is the button.
 */
@Composable
internal fun BarCapsule(
    modifier: Modifier = Modifier,
    shape: Shape = CircleShape,
    tint: Color? = null,
    onClick: (() -> Unit)? = null,
    content: @Composable () -> Unit,
) {
    val color = tint ?: MaterialTheme.colorScheme.surface
    if (onClick == null) {
        val fill = if (tint == null) MaterialTheme.colorScheme.surfaceColorAtElevation(GLASS_ELEVATION) else color
        CompositionLocalProvider(LocalContentColor provides MaterialTheme.colorScheme.onSurface) {
            Box(modifier = modifier.background(fill, shape), propagateMinConstraints = true) { content() }
        }
    } else {
        Surface(
            onClick = onClick,
            shape = shape,
            color = color,
            contentColor = MaterialTheme.colorScheme.onSurface,
            tonalElevation = GLASS_ELEVATION,
            modifier = modifier,
            content = content,
        )
    }
}

/** The glass's lift over the background, as before the single chat bar. */
private val GLASS_ELEVATION = 4.dp

/** A touch circle of those bars (stop, skip), [GLASS_SIZE] across, on the field's surface. */
@Composable
internal fun BarCircleButton(onClick: () -> Unit, modifier: Modifier = Modifier, content: @Composable () -> Unit) {
    BarCapsule(modifier = modifier.size(GLASS_SIZE), onClick = onClick) {
        Box(contentAlignment = Alignment.Center) { content() }
    }
}

/** Shared control size and minimum field height in chat, terminal and voice mode. */
internal val GLASS_SIZE = 48.dp
internal val BottomBarPadding = PaddingValues(horizontal = 12.dp, vertical = 6.dp)

/** The glyphs of those bars' buttons: smaller than Material's 24, as on the other platforms. */
internal val BAR_ICON_SIZE = 20.dp

/** The gap between a bottom bar's field and its buttons, and between the buttons. */
internal val BottomBarSpacing = 10.dp

/** [millis] as the phone writes dates and times ([DateUtils] `FORMAT_*` [flags]), in its 12/24 h. */
@Composable
internal fun formatMillis(millis: Long, flags: Int): String {
    val context = LocalContext.current
    val clock = when {
        flags and DateUtils.FORMAT_SHOW_TIME == 0 -> 0
        DateFormat.is24HourFormat(context) -> DateUtils.FORMAT_24HOUR
        else -> DateUtils.FORMAT_12HOUR
    }
    return DateUtils.formatDateTime(context, millis, flags or clock)
}

/** Hides the keyboard: the focused field lets go and the keyboard goes. */
@Composable
fun rememberHideKeyboard(): () -> Unit {
    val keyboard = LocalSoftwareKeyboardController.current
    val focus = LocalFocusManager.current
    return remember(keyboard, focus) {
        {
            focus.clearFocus()
            keyboard?.hide()
        }
    }
}

/**
 * The keyboard goes ([hide]) as in the chat apps of reference: with a tap on
 * this area that nothing inside answers (a link, a button, a bubble that opens), or with a drag that carries the
 * finger clearly past its bottom edge, into the bar and the keyboard. A scroll that stays inside keeps it (one reads
 * back while writing), and so does a long press; a tap that stops a scroll in flight is not a tap.
 */
fun Modifier.hidesKeyboard(hide: () -> Unit): Modifier = pointerInput(hide) {
    awaitEachGesture {
        val down = awaitFirstDown(requireUnconsumed = false, pass = PointerEventPass.Final)
        val longPressAt = down.uptimeMillis + viewConfiguration.longPressTimeoutMillis
        // A down already taken is no tap: it stopped a scroll in flight, or the pages settling.
        var tap = !down.isConsumed
        var dragged = false
        var longPressed = false
        while (true) {
            val event = awaitPointerEvent(PointerEventPass.Final)
            val change = event.changes.firstOrNull { it.id == down.id } ?: break
            if (event.changes.count { it.pressed } > 1 || change.isConsumed) tap = false
            if (!dragged && change.uptimeMillis >= longPressAt) longPressed = true
            if ((change.position - down.position).getDistance() > viewConfiguration.touchSlop) dragged = true
            // A drag (not a long press moving its selection) that goes clearly past the bottom edge, into the bar.
            if (dragged && !longPressed && change.position.y > size.height + viewConfiguration.touchSlop) {
                hide()
                break
            }
            if (!change.pressed) {
                if (tap && !dragged && !longPressed) hide()
                break
            }
        }
    }
}

/** [problemText] in the screen's language. */
@Composable
fun problemText(problem: ActionProblem): String = LocalResources.current.problemText(problem)

/** [refusal] [shown] in the app's language, again when the language changes. */
@Composable
fun engineRefusalText(refusal: EngineRefusal): String = refusal.shown(engineTextRenderer())

/** Where an engine's links open ([WebLinks]): the app's, given by MainActivity to every screen. */
val LocalWebLinks = staticCompositionLocalOf<WebLinks?> { null }

/**
 * Opens an engine's link where [linkDestination] said, as the engine's `browser.open_url` does: a `localhost` one in
 * the app's preview, anything else in the system browser (one nothing can open is ignored). Without [LocalWebLinks]
 * (a screen composed alone, in a test) nothing opens.
 */
@Composable
fun rememberLinks(): (LinkDestination) -> Unit {
    val links = LocalWebLinks.current
    return remember<(LinkDestination) -> Unit>(links) {
        { destination -> links?.open(destination) }
    }
}

/**
 * Opens the links of session [ref]'s text (its chat's markdown) where [linkDestination] says: a `localhost` one in the
 * session's preview, anything else in the system browser. Without [LocalWebLinks], the system's [UriHandler].
 */
@Composable
fun rememberSessionUriHandler(ref: SessionRef): UriHandler {
    val links = LocalWebLinks.current
    val system = LocalUriHandler.current
    return remember(links, system, ref) {
        object : UriHandler {
            override fun openUri(uri: String) {
                if (links != null) links.open(linkDestination(uri, ref.engineId, ref)) else system.openUri(uri)
            }
        }
    }
}
