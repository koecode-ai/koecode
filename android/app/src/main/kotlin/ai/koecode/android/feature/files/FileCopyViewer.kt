// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android.feature.files

import ai.koecode.android.R
import ai.koecode.android.feature.common.ReadFile
import ai.koecode.testtags.FilesTestTags
import ai.koecode.ui.EmptyIcon
import ai.koecode.ui.EmptyState
import ai.koecode.ui.LoadingState
import android.graphics.Bitmap
import android.graphics.pdf.PdfRenderer
import android.os.ParcelFileDescriptor
import android.text.format.Formatter
import androidx.compose.foundation.Image
import androidx.compose.foundation.background
import androidx.compose.foundation.gestures.awaitEachGesture
import androidx.compose.foundation.gestures.awaitFirstDown
import androidx.compose.foundation.gestures.calculateCentroid
import androidx.compose.foundation.gestures.calculateZoom
import androidx.compose.foundation.horizontalScroll
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.BoxWithConstraints
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.aspectRatio
import androidx.compose.foundation.layout.fillMaxHeight
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.itemsIndexed
import androidx.compose.foundation.lazy.rememberLazyListState
import androidx.compose.foundation.rememberScrollState
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.filled.Warning
import androidx.compose.material3.Button
import androidx.compose.material3.LinearProgressIndicator
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedButton
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableFloatStateOf
import androidx.compose.runtime.produceState
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.runtime.withFrameNanos
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clipToBounds
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.ImageBitmap
import androidx.compose.ui.graphics.asImageBitmap
import androidx.compose.ui.graphics.painter.Painter
import androidx.compose.ui.graphics.vector.rememberVectorPainter
import androidx.compose.ui.input.pointer.PointerEventPass
import androidx.compose.ui.input.pointer.pointerInput
import androidx.compose.ui.layout.ContentScale
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.res.painterResource
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.semantics.stateDescription
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.IntSize
import androidx.compose.ui.unit.dp
import kotlinx.coroutines.CoroutineDispatcher
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.ExperimentalCoroutinesApi
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext
import java.io.Closeable
import java.io.File

/**
 * A file of the project shown from its copy on the device ([preview]): its download, with progress and «Cancelar»;
 * why it failed, with «Reintentar»; and, once ready, the file inside the app or «Abrir con…». [file] is what
 * `files.read` said (binary or too large), the message of a type that goes to another app.
 */
@Composable
internal fun FileCopyViewer(
    name: String,
    file: ReadFile,
    preview: FileCopy,
    onCancel: () -> Unit,
    onRetry: () -> Unit,
    onOpenWith: () -> Unit,
    modifier: Modifier = Modifier,
) {
    when (val state = preview.state) {
        is CopyState.Downloading -> Downloading(name, preview.kind, state, onCancel, modifier)
        is CopyState.Failed -> EmptyState(
            message = stringResource(state.error.message),
            image = { EmptyIcon(rememberVectorPainter(Icons.Filled.Warning)) },
            action = { RetryButton(onRetry) },
            modifier = modifier.testTag(FilesTestTags.DOWNLOAD_ERROR),
        )
        CopyState.NotDownloaded -> if (preview.kind.inside) {
            EmptyState(
                message = stringResource(R.string.files_download_cancelled, fileSize(preview.bytes)),
                image = { EmptyIcon(preview.kind.icon()) },
                action = { RetryButton(onRetry) },
                modifier = modifier.testTag(FilesTestTags.DOWNLOAD),
            )
        } else {
            OpenWithOffer(file, preview, onOpenWith, modifier)
        }
        is CopyState.Ready -> when (preview.kind) {
            FilePreview.Pdf -> PdfViewer(state.file, preview.noApp, onOpenWith, modifier)
            FilePreview.Image -> ImageViewer(ImageSource.Copy(state.file), state.size, onOpenWith, modifier, preview.noApp)
            FilePreview.OpenWith -> OpenWithOffer(file, preview, onOpenWith, modifier)
            FilePreview.Video, FilePreview.Audio -> MediaViewer(state.file, preview.kind, name, preview.noApp, onOpenWith, modifier)
        }
    }
}

/** The download in flight: the file's name, a bar with «X of Y» and «Cancelar». */
@Composable
private fun Downloading(name: String, kind: FilePreview, state: CopyState.Downloading, onCancel: () -> Unit, modifier: Modifier) {
    val progress = stringResource(R.string.files_preview_progress, fileSize(state.received), fileSize(state.total))
    val label = stringResource(R.string.files_preview_downloading, name)
    Column(
        modifier = modifier.fillMaxSize().padding(32.dp).testTag(FilesTestTags.DOWNLOAD),
        verticalArrangement = Arrangement.spacedBy(16.dp, Alignment.CenterVertically),
        horizontalAlignment = Alignment.CenterHorizontally,
    ) {
        EmptyIcon(kind.icon())
        Text(
            text = name,
            style = MaterialTheme.typography.titleMedium,
            color = MaterialTheme.colorScheme.onBackground,
            textAlign = TextAlign.Center,
            maxLines = 2,
            overflow = TextOverflow.MiddleEllipsis,
            modifier = Modifier.widthIn(max = 420.dp),
        )
        LinearProgressIndicator(
            progress = { state.fraction },
            modifier = Modifier
                .width(240.dp)
                .semantics {
                    contentDescription = label
                    stateDescription = progress
                }
                .testTag(FilesTestTags.DOWNLOAD_PROGRESS),
        )
        Text(
            text = progress,
            style = MaterialTheme.typography.bodyMedium,
            color = MaterialTheme.colorScheme.onSurfaceVariant,
        )
        OutlinedButton(onClick = onCancel, modifier = Modifier.testTag(FilesTestTags.DOWNLOAD_CANCEL)) {
            Text(text = stringResource(R.string.cancel))
        }
    }
}

@Composable
private fun RetryButton(onRetry: () -> Unit) {
    Button(onClick = onRetry, modifier = Modifier.testTag(FilesTestTags.DOWNLOAD_RETRY)) { Text(text = stringResource(R.string.retry)) }
}

/**
 * A type the app does not show: as before (icon, message and size), and «Abrir con…»; after it, when no app on this
 * device opens the type, that too.
 */
@Composable
private fun OpenWithOffer(file: ReadFile, preview: FileCopy, onOpenWith: () -> Unit, modifier: Modifier) {
    val message = when (file) {
        is ReadFile.TooLarge -> stringResource(R.string.files_too_large, fileSize(preview.bytes))
        else -> stringResource(R.string.files_binary_file, fileSize(preview.bytes))
    }
    EmptyState(
        message = withNoApp(message, preview.noApp),
        image = { EmptyIcon(preview.kind.icon()) },
        action = { OpenWithButton(onOpenWith) },
        modifier = modifier.testTag(FilesTestTags.PLACEHOLDER),
    )
}

/** A file the viewer chose to show inside and cannot: [message], and «Abrir con…» ([noApp]: it found no app). */
@Composable
internal fun CannotShow(message: String, noApp: Boolean, onOpenWith: () -> Unit, modifier: Modifier) {
    EmptyState(
        message = withNoApp(message, noApp),
        image = { EmptyIcon(rememberVectorPainter(Icons.Filled.Warning)) },
        action = { OpenWithButton(onOpenWith) },
        modifier = modifier.testTag(FilesTestTags.CANNOT_SHOW),
    )
}

/** [message], and below it that no app on this device opens the file's type when [noApp]. */
@Composable
private fun withNoApp(message: String, noApp: Boolean): String =
    if (noApp) message + "\n\n" + stringResource(R.string.files_open_with_none) else message

@Composable
private fun OpenWithButton(onOpenWith: () -> Unit) {
    Button(onClick = onOpenWith, modifier = Modifier.testTag(FilesTestTags.OPEN_WITH)) { Text(text = stringResource(R.string.files_open_with)) }
}

/** What each failure says. */
private val DownloadError.message: Int
    get() = when (this) {
        DownloadError.Changed -> R.string.files_download_changed
        DownloadError.Disconnected -> R.string.error_connection_lost
        DownloadError.NoSpace -> R.string.files_download_no_space
        DownloadError.Unreadable -> R.string.files_unreadable
        DownloadError.Failed -> R.string.files_preview_download_failed
    }

@Composable
private fun FilePreview.icon(): Painter = painterResource(
    when (this) {
        FilePreview.Image -> R.drawable.ic_image
        FilePreview.Audio -> R.drawable.ic_graphic_eq
        else -> R.drawable.ic_file
    },
)

/** [bytes] as the system writes a file's size («1,2 MB»). */
@Composable
private fun fileSize(bytes: Long): String = Formatter.formatShortFileSize(LocalContext.current, bytes)

/** Opening a PDF: in progress, its pages, or it cannot be shown (protected, damaged, empty, not a PDF). */
private sealed interface PdfOpen {
    data object Opening : PdfOpen

    class Done(val pages: PdfPages) : PdfOpen

    data object Failed : PdfOpen
}

/**
 * A PDF with the system's renderer: its pages in a vertical list, fitted to the width and drawn as they come into
 * view (never all at once), with pinch to zoom up to [MAX_ZOOM]× the fitted width. A zoomed page is drawn again at
 * the zoom's resolution, so its text stays sharp. One it cannot open says so and offers «Abrir con…».
 */
@Composable
private fun PdfViewer(file: File, noApp: Boolean, onOpenWith: () -> Unit, modifier: Modifier) {
    val opened by produceState<PdfOpen>(PdfOpen.Opening, file) {
        val pages = withContext(Dispatchers.IO) { PdfPages.open(file) }
        value = pages?.let(PdfOpen::Done) ?: PdfOpen.Failed
        awaitDispose { pages?.close() }
    }
    when (val state = opened) {
        PdfOpen.Opening -> LoadingState(stringResource(R.string.loading), modifier)
        PdfOpen.Failed -> CannotShow(stringResource(R.string.files_pdf_unavailable), noApp, onOpenWith, modifier)
        is PdfOpen.Done -> PdfPagesView(state.pages, modifier)
    }
}

@Composable
private fun PdfPagesView(pages: PdfPages, modifier: Modifier) {
    BoxWithConstraints(
        modifier = modifier
            .fillMaxSize()
            .background(MaterialTheme.colorScheme.surfaceContainer)
            .clipToBounds()
            .testTag(FilesTestTags.PDF),
    ) {
        val density = LocalDensity.current
        val fitted = maxWidth - PAGE_MARGIN * 2
        val fittedPx = with(density) { fitted.roundToPx() }
        var zoom by rememberSaveable { mutableFloatStateOf(1f) }
        val list = rememberLazyListState()
        val sideways = rememberScrollState()
        val scope = rememberCoroutineScope()
        val renderWidth = (fittedPx * renderScale(zoom)).toInt().coerceAtLeast(1)

        /** Zooms by [factor] around [centroid] (in the viewer), keeping what is under the fingers there. */
        fun zoomBy(factor: Float, centroid: Offset) {
            val old = zoom
            val new = (old * factor).coerceIn(1f, MAX_ZOOM)
            if (new == old) return
            val ratio = new / old
            zoom = new
            val first = list.layoutInfo.visibleItemsInfo.firstOrNull()
            val targetX = ((sideways.value + centroid.x) * ratio - centroid.x).toInt()
            scope.launch {
                if (first != null) {
                    val offset = ((centroid.y - first.offset) * ratio - centroid.y).toInt().coerceAtLeast(0)
                    list.scrollToItem(first.index, offset)
                }
                // The width changes on the next layout; the sideways scroll can only reach it then.
                withFrameNanos { }
                sideways.scrollTo(targetX.coerceIn(0, sideways.maxValue))
            }
        }

        Box(
            modifier = Modifier
                .fillMaxSize()
                .pointerInput(Unit) { pinch(::zoomBy) }
                .horizontalScroll(sideways),
        ) {
            LazyColumn(
                state = list,
                modifier = Modifier.width(fitted * zoom + PAGE_MARGIN * 2).fillMaxHeight(),
                contentPadding = PaddingValues(PAGE_MARGIN),
                verticalArrangement = Arrangement.spacedBy(PAGE_MARGIN),
            ) {
                itemsIndexed(pages.sizes, key = { index, _ -> index }) { index, size ->
                    PdfPage(pages, index, size, renderWidth, Modifier.width(fitted * zoom))
                }
            }
        }
    }
}

/** One page: white until it is drawn, then drawn at [renderWidth] pixels wide (the last drawing stays meanwhile). */
@Composable
private fun PdfPage(pages: PdfPages, index: Int, size: IntSize, renderWidth: Int, modifier: Modifier) {
    val bitmap by produceState<ImageBitmap?>(null, index, renderWidth) {
        pages.render(index, renderWidth)?.let { value = it.asImageBitmap() }
    }
    val description = stringResource(R.string.welcome_page_indicator, index + 1, pages.sizes.size)
    Box(
        modifier = modifier
            .aspectRatio(size.width.toFloat() / size.height)
            .background(Color.White)
            .semantics { contentDescription = description }
            .testTag(FilesTestTags.pdfPage(index)),
    ) {
        bitmap?.let { Image(bitmap = it, contentDescription = null, contentScale = ContentScale.FillBounds, modifier = Modifier.fillMaxSize()) }
    }
}

/**
 * Two fingers zoom ([onZoom] with the factor and the centroid); one finger is left to the scrolls. Seen before the
 * scrolls inside, so a pinch does not scroll them.
 */
private suspend fun androidx.compose.ui.input.pointer.PointerInputScope.pinch(onZoom: (Float, Offset) -> Unit) = awaitEachGesture {
    awaitFirstDown(requireUnconsumed = false, pass = PointerEventPass.Initial)
    do {
        val event = awaitPointerEvent(PointerEventPass.Initial)
        if (event.changes.count { it.pressed } >= 2) {
            val factor = event.calculateZoom()
            if (factor != 1f) onZoom(factor, event.calculateCentroid(useCurrent = true))
            event.changes.forEach { it.consume() }
        }
    } while (event.changes.any { it.pressed })
}

/** The resolution a page is drawn at for [zoom]: the next step up, so a pinch redraws a few times, not at every move. */
private fun renderScale(zoom: Float): Float = RENDER_STEPS.firstOrNull { it >= zoom } ?: RENDER_STEPS.last()

private val RENDER_STEPS = listOf(1f, 1.5f, 2f, 3f, 4f)
private val PAGE_MARGIN = 8.dp

/** How far a PDF zooms, over its fitted width. */
private const val MAX_ZOOM = 4f

/**
 * An open PDF: its pages' [sizes] (in points) and each page drawn on demand. The system's renderer draws one page at
 * a time, so every drawing goes through one thread and [close] waits for the one in progress.
 */
private class PdfPages(private val descriptor: ParcelFileDescriptor, private val renderer: PdfRenderer) : Closeable {
    val sizes: List<IntSize> = (0 until renderer.pageCount).map { index ->
        val page = renderer.openPage(index)
        try {
            IntSize(page.width.coerceAtLeast(1), page.height.coerceAtLeast(1))
        } finally {
            page.close()
        }
    }

    private var closed = false

    /** Page [index] drawn [width] pixels wide (less when that would pass [MAX_PAGE_PIXELS]); null once closed. */
    suspend fun render(index: Int, width: Int): Bitmap? = withContext(thread) {
        synchronized(this@PdfPages) {
            if (closed) return@withContext null
            val page = renderer.openPage(index)
            try {
                var (w, h) = width to (width.toLong() * page.height / page.width).toInt().coerceAtLeast(1)
                val pixels = w.toLong() * h
                if (pixels > MAX_PAGE_PIXELS) {
                    val shrink = kotlin.math.sqrt(MAX_PAGE_PIXELS.toDouble() / pixels)
                    w = (w * shrink).toInt().coerceAtLeast(1)
                    h = (h * shrink).toInt().coerceAtLeast(1)
                }
                Bitmap.createBitmap(w, h, Bitmap.Config.ARGB_8888).apply {
                    eraseColor(android.graphics.Color.WHITE)
                    page.render(this, null, null, PdfRenderer.Page.RENDER_MODE_FOR_DISPLAY)
                }
            } finally {
                page.close()
            }
        }
    }

    override fun close() = synchronized(this) {
        if (closed) return
        closed = true
        renderer.close()
        descriptor.close()
    }

    companion object {
        @OptIn(ExperimentalCoroutinesApi::class)
        private val thread: CoroutineDispatcher = Dispatchers.IO.limitedParallelism(1)

        /** 16 megapixels: a page at 3× a phone's width, 64 MB at most while it is on screen. */
        private const val MAX_PAGE_PIXELS = 16_000_000L

        /** [file] opened; null when it is not a PDF the system can show (protected, damaged) or has no pages. */
        fun open(file: File): PdfPages? {
            val descriptor = runCatching { ParcelFileDescriptor.open(file, ParcelFileDescriptor.MODE_READ_ONLY) }.getOrNull() ?: return null
            var renderer: PdfRenderer? = null
            val pages = try {
                PdfPages(descriptor, PdfRenderer(descriptor).also { renderer = it })
            } catch (e: Exception) {
                // IOException: damaged or not a PDF; SecurityException: protected with a password.
                runCatching { renderer?.close() }
                runCatching { descriptor.close() }
                return null
            }
            if (pages.sizes.isEmpty()) {
                pages.close()
                return null
            }
            return pages
        }
    }
}
