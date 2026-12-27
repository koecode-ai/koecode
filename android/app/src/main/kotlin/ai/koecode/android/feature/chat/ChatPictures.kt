// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android.feature.chat

import ai.koecode.android.R
import ai.koecode.android.feature.common.GLASS_SIZE
import ai.koecode.android.feature.files.ImageSource
import ai.koecode.android.feature.files.ImageViewer
import ai.koecode.connection.frameBytes
import ai.koecode.koewire.ChatImageResult
import ai.koecode.koewire.VoiceOptions
import ai.koecode.koewire.PromptImage
import ai.koecode.koewire.SessionSendParams
import ai.koecode.state.SessionRef
import android.content.ClipData
import android.content.ContentResolver
import android.content.Context
import android.graphics.Bitmap
import android.graphics.BitmapFactory
import android.graphics.ImageDecoder
import android.net.Uri
import android.provider.DocumentsContract
import android.provider.MediaStore
import androidx.activity.compose.rememberLauncherForActivityResult
import androidx.activity.result.PickVisualMediaRequest
import androidx.activity.result.contract.ActivityResultContracts
import androidx.compose.foundation.Image
import androidx.compose.foundation.border
import androidx.compose.foundation.gestures.Orientation
import androidx.compose.foundation.gestures.scrollable
import androidx.compose.foundation.clickable
import androidx.compose.foundation.gestures.rememberScrollableState
import androidx.compose.foundation.layout.*
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.outlined.AttachFile
import androidx.compose.material.icons.outlined.Close
import androidx.compose.material3.*
import androidx.compose.runtime.*
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.shadow
import androidx.compose.ui.draw.clipToBounds
import androidx.compose.ui.focus.onFocusChanged
import androidx.compose.ui.layout.layout
import kotlin.math.roundToInt
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.layout.ContentScale
import androidx.compose.ui.layout.onGloballyPositioned
import androidx.compose.ui.layout.positionInRoot
import androidx.compose.ui.unit.IntOffset
import androidx.compose.ui.unit.Constraints
import androidx.compose.ui.unit.round
import androidx.compose.ui.graphics.asImageBitmap
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.unit.dp
import androidx.compose.ui.window.Dialog
import androidx.compose.ui.window.DialogProperties
import java.io.ByteArrayOutputStream
import java.util.UUID
import kotlinx.coroutines.*
import kotlinx.coroutines.sync.Mutex
import kotlinx.coroutines.sync.withLock
import androidx.compose.ui.draw.clip
import androidx.compose.foundation.background
import androidx.compose.foundation.shape.RoundedCornerShape

internal fun Bitmap.jpeg(limit: Int): PromptImage {
    require(limit > 0)
    var current = if (!hasAlpha()) this else Bitmap.createBitmap(width, height, Bitmap.Config.ARGB_8888).also {
        android.graphics.Canvas(it).apply {
            drawColor(android.graphics.Color.WHITE)
            drawBitmap(this@jpeg, 0f, 0f, null)
        }
    }
    while (true) {
        val bytes = ByteArrayOutputStream()
        check(current.compress(Bitmap.CompressFormat.JPEG, 86, bytes))
        if (bytes.size() <= limit) return PromptImage(data = bytes.toByteArray(), mimeType = "image/jpeg")
        require(current.width > 1 || current.height > 1)
        current = Bitmap.createScaledBitmap(current, maxOf(1, current.width * 3 / 4), maxOf(1, current.height * 3 / 4), true)
    }
}

/** The most images a call takes, and their most bytes together. */
internal const val MAX_IMAGES = 16
private const val MAX_IMAGE_BYTES = 768000

/** The image at [uri] as an engine takes it. */
internal fun ContentResolver.promptImage(uri: Uri): PromptImage =
    ImageDecoder.decodeBitmap(ImageDecoder.createSource(this, uri)) { decoder, info, _ ->
        decoder.allocator = ImageDecoder.ALLOCATOR_SOFTWARE
        val size = info.size
        val scale = minOf(1.0, 3200.0 / maxOf(size.width, size.height))
        decoder.setTargetSize(maxOf(1, (size.width * scale).toInt()), maxOf(1, (size.height * scale).toInt()))
    }.jpeg(MAX_IMAGE_BYTES)

/**
 * These images, reduced when they do not fit together in a call of [frameBytes] and [limit] at most; an
 * [IllegalArgumentException] when they cannot.
 */
internal fun List<PromptImage>.fitting(limit: Long, frameBytes: (List<PromptImage>) -> Int): List<PromptImage> {
    val overhead = frameBytes(map { it.copy(data = byteArrayOf()) }) + size * 4
    val budget = minOf(MAX_IMAGE_BYTES.toLong(), limit - overhead).toInt() / size
    require(budget > 0)
    val reduced = map {
        if (it.data.size <= budget) it else BitmapFactory.decodeByteArray(it.data, 0, it.data.size).jpeg(budget)
    }
    require(frameBytes(reduced) <= limit)
    return reduced
}

/** The texts of a clip's items; an image that comes with one is only its preview, unless it is a file ([pastedImages]). */
internal fun ClipData.texts(): List<CharSequence?> = List(itemCount) { getItemAt(it).text }

/** The images a paste of this clip is of: none when it is of text. The chat's field and the terminal's paste. */
internal fun ClipData.pastedImages(context: Context): List<Uri> {
    val images = List(itemCount) { getItemAt(it).uri }.filterNotNull().filter { uri ->
        uri.scheme == "content" && runCatching { context.contentResolver.getType(uri)?.startsWith("image/") }.getOrNull() == true
    }
    // A provider can offer a document together with its name, or a
    // rendered preview of copied text. Only the former outranks text.
    if (!prefersClipboardText(texts())) return images
    return images.filter { uri ->
        DocumentsContract.isDocumentUri(context, uri) || uri.authority == MediaStore.AUTHORITY || isImageFileName(uri.lastPathSegment)
    }
}

class PictureStore(private val actions: ChatActions, private val scope: CoroutineScope) {
    private val cache = PictureCache()
    private val drafts = mutableMapOf<SessionRef, ChatPictures>()
    fun get(ref: SessionRef) = drafts.getOrPut(ref) { ChatPictures(ref, actions, scope, cache) }
    fun existing(ref: SessionRef) = drafts[ref]

    /** Drops the drafts of [engineId]'s sessions, once it is unpaired: pairing it again starts clean. */
    fun forget(engineId: String) { drafts.keys.removeAll { it.engineId == engineId } }
}

/** Main-thread cache shared by the pages. A failed request never occupies a slot. */
class PictureCache(private val capacity: Int = 30 * 1024 * 1024) {
    private val items = LinkedHashMap<Pair<SessionRef, String>, ChatImageResult>(16, .75f, true)
    private var bytes = 0
    private fun size(image: ChatImageResult) = maxOf(256, image.data.size)
    fun get(ref: SessionRef, id: String) = items[ref to id]
    fun put(ref: SessionRef, id: String, image: ChatImageResult) {
        items.put(ref to id, image)?.let { bytes -= size(it) }
        bytes += size(image)
        while (bytes > capacity) bytes -= size(items.remove(items.keys.first())!!)
    }
}

class ChatPictures(private val ref: SessionRef, private val actions: ChatActions, private val scope: CoroutineScope,
                   private val cache: PictureCache = PictureCache()) {
    val editor by lazy { androidx.compose.foundation.text.input.TextFieldState() }
    private val preparation = Mutex()
    private var reserved by mutableIntStateOf(0)
    var dictation by mutableStateOf<String?>(null)
        private set
    private var revision = 0
    fun takeDictation() = dictation.also { dictation = null }

    suspend fun dictate(text: String, voice: VoiceOptions): String? {
        val input = actions.imageInput(ref)
        val sent = when {
            busy -> { error = R.string.chat_image_busy; null }
            input == true -> send(text, voice)
            else -> {
                error = R.string.chat_image_unavailable
                null
            }
        }
        if (sent == null) keepDictation(text)
        return sent
    }

    /** Leaves [text] for the field, after what is in it (the chat takes it with [takeDictation]). */
    fun keepDictation(text: String) {
        revision++
        dictation = listOfNotNull(dictation, text).joinToString(" ")
    }

    var draft by mutableStateOf(listOf<PromptImage>())
        private set
    var error by mutableIntStateOf(0)
        private set
    private var sending by mutableStateOf(false)
    val busy get() = sending || reserved > 0
    private val recovered = mutableSetOf<String>()
    private var retry: ai.koecode.state.chat.ChatEntry.User? = null

    fun reconcile(entries: List<ai.koecode.state.chat.ChatEntry>, text: String, edit: (String) -> Unit) {
        val previous = retry
        if (previous != null && previous !in entries) {
            retry = null
            if (draft === previous.pendingImages && text == previous.text) {
                draft = emptyList()
                edit("")
            }
            return
        }
        if (draft.isNotEmpty() || text.isNotEmpty() || busy) return
        val failed = entries.filterIsInstance<ai.koecode.state.chat.ChatEntry.User>().lastOrNull {
            it.delivery == ai.koecode.state.chat.ChatEntry.Delivery.Failed && (it.pendingImages.isNotEmpty() || it.failureCode == "session_input_in_use") &&
                it.id !in recovered
        } ?: return
        retry = failed
        recovered.add(failed.id)
        draft = failed.pendingImages
        edit(failed.text)
    }

    private val loading = mutableMapOf<String, Deferred<ChatImageResult?>>()

    suspend fun load(id: String): ChatImageResult? {
        cache.get(ref, id)?.let { return it }
        val request = loading.getOrPut(id) {
            scope.async(start = CoroutineStart.LAZY) {
                try {
                    actions.image(ref, id)?.also { cache.put(ref, id, it) }
                } catch (e: CancellationException) {
                    throw e
                } catch (_: Exception) {
                    null
                } finally { loading.remove(id) }
            }
        }
        return request.await()
    }

    fun remove(index: Int) {
        if (!busy) {
            draft = draft.filterIndexed { i, _ -> i != index }
            error = 0
        }
    }

    fun add(resolver: ContentResolver, uris: List<Uri>) {
        prepare(uris.size) {
            withContext(Dispatchers.IO) {
                uris.map(resolver::promptImage)
            }
        }
    }

    internal fun prepare(count: Int, load: suspend () -> List<PromptImage>) {
        if (count == 0) return
        if (draft.size + reserved + count > MAX_IMAGES) { error = R.string.chat_image_limit; return }
        reserved += count
        error = 0
        scope.launch {
            try {
                preparation.withLock {
                    val loaded = load()
                    draft = draft + loaded
                }
            } catch (e: CancellationException) {
                throw e
            } catch (_: Exception) {
                error = R.string.chat_image_refused
            } finally { reserved -= count }
        }
    }

    fun retrying(text: String): Boolean = retry?.let { draft === it.pendingImages && text == it.text } == true

    suspend fun send(text: String, voice: VoiceOptions? = null): String? {
        val started = revision
        if (busy) return null
        val previous = retry
        if (previous != null && retrying(text)) {
            if (!actions.retry(ref, previous.id)) return null
            recovered.remove(previous.id)
            retry = null
            draft = emptyList()
            return previous.id
        }
        sending = true
        return try {
            preparation.withLock {
                val limit = actions.frameLimit(ref)
                val images = withContext(Dispatchers.Default) {
                    val params = SessionSendParams(sessionId = ref.sessionId, messageId = UUID.randomUUID().toString(), text = text, voice = voice)
                    draft.fitting(limit) { params.copy(images = it).frameBytes() }
                }
                if (revision != started) return null
                val input = actions.imageInput(ref)
                if (input != true) {
                    error = R.string.chat_image_unavailable
                    return null
                }
                val id = actions.sendImages(ref, text, images, voice)
                if (id == null) {
                    error = R.string.chat_image_not_delivered
                    null
                } else {
                    draft = emptyList()
                    error = 0
                    id
                }
            }
        } catch (_: IllegalArgumentException) {
            error = R.string.chat_image_too_large
            null
        } finally { sending = false }
    }
}

internal val LocalChatOnline = staticCompositionLocalOf { true }
internal val LocalPictures = staticCompositionLocalOf<ChatPictures?> { null }

@Composable
internal fun AttachButton(pictures: ChatPictures) {
    val resolver = LocalContext.current.contentResolver
    var menu by remember { mutableStateOf(false) }
    val photos = rememberLauncherForActivityResult(ActivityResultContracts.PickMultipleVisualMedia(16)) { pictures.add(resolver, it) }
    val files = rememberLauncherForActivityResult(ActivityResultContracts.OpenMultipleDocuments()) { pictures.add(resolver, it) }
    Box {
        IconButton(onClick = { menu = true }, modifier = Modifier.size(GLASS_SIZE)) {
            Icon(Icons.Outlined.AttachFile, stringResource(R.string.chat_image_attach))
        }
        DropdownMenu(expanded = menu, onDismissRequest = { menu = false }) {
            DropdownMenuItem(text = { Text(stringResource(R.string.chat_image_photos)) }, onClick = {
                menu = false
                photos.launch(PickVisualMediaRequest(ActivityResultContracts.PickVisualMedia.ImageOnly))
            })
            DropdownMenuItem(text = { Text(stringResource(R.string.chat_image_files)) }, onClick = {
                menu = false
                files.launch(arrayOf("image/*"))
            })
        }
    }
}

@Composable
internal fun PictureLayer(
    pictures: ChatPictures,
    input: Boolean?,
    modifier: Modifier = Modifier,
    content: @Composable ColumnScope.(Modifier) -> Unit,
) {
    // Keep the hit targets inside the conversation's bounds even when they cover history.
    var origin by remember { mutableStateOf(IntOffset.Zero) }
    var anchor by remember { mutableStateOf<IntOffset?>(null) }
    Box(modifier.onGloballyPositioned { origin = it.positionInRoot().round() }) {
        Column(Modifier.fillMaxSize()) {
            content(Modifier.onGloballyPositioned { anchor = it.positionInRoot().round() })
        }
        anchor?.let { position ->
            val start = position - origin
            val bounds = with(LocalDensity.current) {
                Modifier.padding(start = start.x.coerceAtLeast(0).toDp())
                    .height(start.y.coerceAtLeast(0).toDp())
            }
            Column(bounds, verticalArrangement = Arrangement.Bottom) {
                PictureNotice(pictures, input)
                if (pictures.draft.isNotEmpty()) PictureStrip(pictures)
            }
        }
    }
}

@Composable
private fun PictureStrip(pictures: ChatPictures) {
    var offset by remember(pictures) { mutableFloatStateOf(0f) }
    var overflow by remember { mutableIntStateOf(0) }
    val scroll = rememberScrollableState { delta ->
        val previous = offset
        offset = (previous + delta).coerceIn(0f, overflow.toFloat())
        offset - previous
    }
    val shape = RoundedCornerShape(10.dp)
    val side = 56.dp
    val gap = 8.dp
    val stride = with(LocalDensity.current) { side.roundToPx() + gap.roundToPx() }
    // Even a disabled horizontalScroll hits the gaps. Only the photos handle pointer input.
    val viewport = if (overflow > 0) Modifier.clipToBounds() else Modifier
    Row(viewport.layout { measurable, constraints ->
        val row = measurable.measure(constraints.copy(maxWidth = Constraints.Infinity))
        val width = minOf(row.width, constraints.maxWidth)
        overflow = row.width - width
        if (offset > overflow) offset = overflow.toFloat()
        layout(width, row.height) { row.placeRelative(-offset.roundToInt(), 0) }
    }.padding(bottom = 16.dp),
        horizontalArrangement = Arrangement.spacedBy(gap)) {
        pictures.draft.forEachIndexed { index, image ->
            Box(Modifier.width(side).height(78.dp)) {
                val focus = Modifier.onFocusChanged {
                    if (it.isFocused) {
                        val fromEnd = pictures.draft.lastIndex - index
                        val last = minOf(overflow, index * stride)
                        val first = (overflow - fromEnd * stride).coerceIn(0, last)
                        offset = offset.coerceIn(first.toFloat(), last.toFloat())
                    }
                }
                Photo(image.data, Modifier.align(Alignment.BottomCenter).size(side).then(focus)
                    .scrollable(scroll, Orientation.Horizontal, enabled = overflow > 0, reverseDirection = true)
                    .shadow(5.dp, shape).border(1.dp, MaterialTheme.colorScheme.outlineVariant, shape),
                    position = index + 1, canRemove = !pictures.busy, onRemove = { pictures.remove(index) })
                IconButton(onClick = { pictures.remove(index) }, enabled = !pictures.busy,
                    modifier = Modifier.align(Alignment.TopEnd).size(48.dp).then(focus)) {
                    Icon(Icons.Outlined.Close, stringResource(R.string.chat_image_remove_at, index + 1),
                        Modifier.offset(x = 11.dp, y = 11.dp).size(18.dp)
                            .background(Color.Black.copy(alpha = 0.7f), androidx.compose.foundation.shape.CircleShape)
                            .padding(2.dp), tint = Color.White)
                }
            }
        }
    }
}

@Composable
private fun PictureNotice(pictures: ChatPictures, input: Boolean?) {
    val notice = when {
        pictures.draft.isNotEmpty() && input != true -> R.string.chat_image_unavailable
        pictures.error == R.string.chat_image_busy && !pictures.busy -> R.string.chat_image_not_delivered
        pictures.error != 0 && pictures.error != R.string.chat_image_unavailable -> pictures.error
        else -> return
    }
    Text(stringResource(notice), style = MaterialTheme.typography.labelSmall, modifier = Modifier.fillMaxWidth().padding(horizontal = 12.dp), textAlign = androidx.compose.ui.text.style.TextAlign.Left)
}

@Composable
internal fun Photo(
    bytes: ByteArray?,
    modifier: Modifier = Modifier,
    id: String? = null,
    position: Int? = null,
    canRemove: Boolean = true,
    onRemove: (() -> Unit)? = null,
) {
    val pictures = LocalPictures.current
    var failed by remember(id, pictures) { mutableStateOf(false) }
    var attempt by remember(id, pictures) { mutableIntStateOf(0) }
    val online = LocalChatOnline.current
    val result by produceState<ChatImageResult?>(null, pictures, id, online, attempt) {
        if (id != null) {
            value = pictures?.load(id)
            failed = value == null
        }
    }
    val data = bytes ?: result?.data
    val expired = result?.expired == true
    Box(modifier.clip(RoundedCornerShape(10.dp)).then(
        if (expired) Modifier.background(MaterialTheme.colorScheme.onSurface.copy(alpha = 0.1f)) else Modifier
    ), contentAlignment = Alignment.Center) {
        if (failed) TextButton(onClick = { attempt++ }) { Text(stringResource(R.string.chat_image_load_failed)) }
        else if (expired) Text(stringResource(R.string.chat_image_expired), style = MaterialTheme.typography.labelSmall)
        else if (data != null) {
            val bitmap by produceState<Bitmap?>(null, data) {
                value = withContext(Dispatchers.Default) {
                    val options = BitmapFactory.Options().apply { inJustDecodeBounds = true }
                    BitmapFactory.decodeByteArray(data, 0, data.size, options)
                    options.inJustDecodeBounds = false
                    options.inSampleSize = 1
                    while (maxOf(options.outWidth, options.outHeight) / options.inSampleSize >= 1152) {
                        options.inSampleSize *= 2
                    }
                    BitmapFactory.decodeByteArray(data, 0, data.size, options)
                }
            }
            var open by remember(data) { mutableStateOf(false) }
            val label = if (position == null) stringResource(R.string.chat_image_open)
                else stringResource(R.string.chat_image_open_at, position)
            bitmap?.let {
                Image(it.asImageBitmap(), label,
                    Modifier.fillMaxSize().clickable(role = androidx.compose.ui.semantics.Role.Button) { open = true },
                    contentScale = if (position == null) ContentScale.Fit else ContentScale.Crop)
            }
            if (open) Dialog(onDismissRequest = { open = false }, properties = DialogProperties(
                usePlatformDefaultWidth = false, decorFitsSystemWindows = false,
            )) {
                Surface(Modifier.fillMaxSize()) {
                    Column(Modifier.safeDrawingPadding(), horizontalAlignment = Alignment.CenterHorizontally) {
                        Row(Modifier.align(Alignment.End), verticalAlignment = Alignment.CenterVertically) {
                            if (onRemove != null) {
                                TextButton(enabled = canRemove, onClick = {
                                    open = false
                                    onRemove()
                                }) { Text(stringResource(R.string.chat_image_remove_from_message)) }
                            }
                            IconButton(onClick = { open = false }) {
                                Icon(Icons.Outlined.Close, stringResource(R.string.close))
                            }
                        }
                        ImageViewer(ImageSource.Bytes(data), data.size.toLong(), null, Modifier.weight(1f), chat = true)
                    }
                }
            }
        }
    }
}
