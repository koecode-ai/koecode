// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android.feature.files

import ai.koecode.android.R
import ai.koecode.testtags.FilesTestTags
import ai.koecode.ui.EmptyIcon
import ai.koecode.ui.EmptyState
import ai.koecode.ui.LoadingState
import android.text.format.Formatter
import androidx.compose.animation.core.animate
import androidx.compose.animation.core.tween
import androidx.compose.foundation.Image
import androidx.compose.foundation.gestures.detectTapGestures
import androidx.compose.foundation.gestures.detectTransformGestures
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.produceState
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.saveable.listSaver
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clipToBounds
import androidx.compose.ui.graphics.ImageBitmap
import androidx.compose.ui.graphics.asImageBitmap
import androidx.compose.ui.graphics.graphicsLayer
import androidx.compose.ui.input.pointer.pointerInput
import androidx.compose.ui.layout.ContentScale
import androidx.compose.ui.layout.onSizeChanged
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.res.painterResource
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.semantics.stateDescription
import androidx.compose.ui.unit.IntSize
import androidx.compose.ui.unit.dp
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.Job
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext
import java.io.File

/** Where the viewer's image is: the bytes `files.read` gave whole, or a downloaded copy (decoded from the file). */
internal sealed interface ImageSource {
    class Bytes(val data: ByteArray) : ImageSource

    class Copy(val file: File) : ImageSource
}

/** What decoding an image gave. */
private sealed interface Decoded {
    data object Decoding : Decoded

    class Done(val image: FittedImage, val bitmap: ImageBitmap = image.bitmap.asImageBitmap()) : Decoded

    data object Failed : Decoded
}

/**
 * The viewer's only image viewer, for an image `files.read` gave whole and for a downloaded one: fitted to the screen
 * (capped at original size in Files, enlarged in chat), with «W × H px · size» below. Two fingers zoom it up to [ImageZoom.MAX]×,
 * one finger drags it while zoomed, and a double tap goes from fitted to zoomed and back. One that does not decode
 * says so, with «Abrir con…» when [onOpenWith] is given ([noApp]: no app on this device opens it).
 */
@Composable
internal fun ImageViewer(
    source: ImageSource,
    bytes: Long,
    onOpenWith: (() -> Unit)?,
    modifier: Modifier = Modifier,
    noApp: Boolean = false,
    chat: Boolean = false,
) {
    // Keyed on the bytes or the file, not on the source made anew at each recomposition.
    val key: Any = when (source) {
        is ImageSource.Bytes -> source.data
        is ImageSource.Copy -> source.file
    }
    val decoded by produceState<Decoded>(Decoded.Decoding, key) {
        value = withContext(Dispatchers.IO) {
            val image = when (source) {
                is ImageSource.Bytes -> decodeFitted(source.data)
                is ImageSource.Copy -> decodeFitted(source.file)
            }
            image?.let(Decoded::Done) ?: Decoded.Failed
        }
    }
    when (val state = decoded) {
        Decoded.Decoding -> LoadingState(stringResource(R.string.loading), modifier)
        Decoded.Failed -> if (onOpenWith != null) {
            CannotShow(stringResource(R.string.files_image_unavailable), noApp, onOpenWith, modifier)
        } else {
            EmptyState(
                message = stringResource(R.string.files_image_unavailable),
                image = { EmptyIcon(painterResource(R.drawable.ic_image)) },
                modifier = modifier.testTag(FilesTestTags.PLACEHOLDER),
            )
        }
        is Decoded.Done -> Column(modifier.fillMaxSize(), horizontalAlignment = Alignment.CenterHorizontally) {
            val (width, height) = state.image.width to state.image.height
            ZoomableImage(state, Modifier.weight(1f).fillMaxWidth(), chat)
            Text(
                text = stringResource(
                    R.string.dot_joined,
                    stringResource(R.string.files_image_size, width, height),
                    Formatter.formatShortFileSize(LocalContext.current, bytes),
                ),
                style = MaterialTheme.typography.bodySmall,
                color = MaterialTheme.colorScheme.onSurfaceVariant,
                modifier = Modifier.padding(12.dp).testTag(FilesTestTags.IMAGE_INFO),
            )
        }
    }
}

/** The decoded image fitted in the space it has (less a margin), zoomed and moved by the gestures. */
@Composable
private fun ZoomableImage(state: Decoded.Done, modifier: Modifier, chat: Boolean) {
    val density = LocalDensity.current
    var view by remember { mutableStateOf(IntSize.Zero) }
    var zoom by rememberSaveable(stateSaver = ZoomSaver) { mutableStateOf(ImageZoom()) }
    val scope = rememberCoroutineScope()
    var animation by remember { mutableStateOf<Job?>(null) }
    val margin = if (chat) 0f else with(density) { IMAGE_MARGIN.toPx() }
    val image = ImageZoom.Size(state.image.width.toFloat(), state.image.height.toFloat()).fittedIn(
        ImageZoom.Size((view.width - margin * 2).coerceAtLeast(1f), (view.height - margin * 2).coerceAtLeast(1f)),
        if (chat) Float.POSITIVE_INFINITY else density.density,
    )
    val space = ImageZoom.Size(view.width.toFloat(), view.height.toFloat())
    // A rotation or a new size keeps the zoom, inside the new space.
    LaunchedEffect(image, space) { if (view != IntSize.Zero) zoom = zoom.within(image, space) }
    val zoomDescription = stringResource(R.string.files_image_zoom, (zoom.scale * 100).toInt())
    Box(
        modifier = modifier
            .clipToBounds()
            .onSizeChanged { view = it }
            .pointerInput(image, space) {
                detectTransformGestures { centroid, pan, factor, _ ->
                    animation?.cancel()
                    zoom = zoom.gesture(centroid.x, centroid.y, pan.x, pan.y, factor, image, space)
                }
            }
            .pointerInput(image, space) {
                detectTapGestures(onDoubleTap = { tap ->
                    val from = zoom
                    val to = from.doubleTap(tap.x, tap.y, image, space)
                    animation?.cancel()
                    animation = scope.launch {
                        animate(0f, 1f, animationSpec = tween(DOUBLE_TAP_MILLIS)) { fraction, _ -> zoom = from.lerp(to, fraction) }
                    }
                })
            },
        contentAlignment = Alignment.Center,
    ) {
        if (view != IntSize.Zero) {
            Image(
                bitmap = state.bitmap,
                contentDescription = null,
                contentScale = ContentScale.FillBounds,
                modifier = Modifier
                    .size(with(density) { image.width.toDp() }, with(density) { image.height.toDp() })
                    .graphicsLayer {
                        scaleX = zoom.scale
                        scaleY = zoom.scale
                        translationX = zoom.x
                        translationY = zoom.y
                    }
                    .semantics { stateDescription = zoomDescription }
                    .testTag(FilesTestTags.IMAGE),
            )
        }
    }
}

/** A zoom across a rotation: its scale and how far it was moved. */
private val ZoomSaver = listSaver<ImageZoom, Float>(
    save = { listOf(it.scale, it.x, it.y) },
    restore = { ImageZoom(it[0], it[1], it[2]) },
)

private val IMAGE_MARGIN = 16.dp
private const val DOUBLE_TAP_MILLIS = 250
