// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android.feature.files

import ai.koecode.android.R
import ai.koecode.testtags.FilesTestTags
import ai.koecode.ui.EmptyIcon
import android.graphics.SurfaceTexture
import android.media.AudioAttributes
import android.media.MediaPlayer
import android.view.Surface
import android.view.TextureView
import androidx.activity.compose.LocalActivity
import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.aspectRatio
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.widthIn
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.filled.Pause
import androidx.compose.material.icons.filled.PlayArrow
import androidx.compose.material3.FilledIconButton
import androidx.compose.material3.Icon
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Slider
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableLongStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.runtime.withFrameNanos
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.Color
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
import androidx.compose.ui.viewinterop.AndroidView
import androidx.lifecycle.Lifecycle
import androidx.lifecycle.LifecycleEventObserver
import androidx.lifecycle.compose.LocalLifecycleOwner
import java.io.File

/**
 * A video or an audio of the project, from its copy on the device, with the system's player: play or pause, a bar to
 * jump to a position, and the time elapsed and the total. A video is fitted to the screen; an audio shows the file's
 * [name]. It starts paused; it pauses when the app goes to the background, and stops when it leaves the screen. Its
 * position (and whether it was playing) is kept through a configuration change. One the device cannot play says so
 * and offers «Abrir con…».
 */
@Composable
internal fun MediaViewer(
    file: File,
    kind: FilePreview,
    name: String,
    noApp: Boolean,
    onOpenWith: () -> Unit,
    modifier: Modifier = Modifier,
) {
    var position by rememberSaveable(file.path) { mutableLongStateOf(0L) }
    var playing by rememberSaveable(file.path) { mutableStateOf(false) }
    var status by remember(file) { mutableStateOf(MediaStatus.Preparing) }
    var duration by remember(file) { mutableLongStateOf(0L) }
    var videoSize by remember(file) { mutableStateOf(IntSize.Zero) }
    /** Where the bar is being dragged to; null when it is not. */
    var seeking by remember(file) { mutableStateOf<Long?>(null) }
    val playback = remember(file) { Playback() }

    DisposableEffect(playback) {
        val player = playback.player
        player.setAudioAttributes(
            AudioAttributes.Builder()
                .setUsage(AudioAttributes.USAGE_MEDIA)
                .setContentType(if (kind == FilePreview.Video) AudioAttributes.CONTENT_TYPE_MOVIE else AudioAttributes.CONTENT_TYPE_MUSIC)
                .build(),
        )
        player.setOnPreparedListener { prepared ->
            duration = prepared.duration.toLong().coerceAtLeast(0)
            position = position.coerceIn(0, duration)
            // Also draws the frame there, so a paused video is not black.
            prepared.seekTo(position, MediaPlayer.SEEK_CLOSEST)
            status = MediaStatus.Ready
            if (playing) prepared.start()
        }
        player.setOnVideoSizeChangedListener { _, width, height -> videoSize = IntSize(width, height) }
        player.setOnCompletionListener {
            playing = false
            position = duration
        }
        player.setOnErrorListener { _, _, _ ->
            playing = false
            status = MediaStatus.Failed
            true
        }
        try {
            player.setDataSource(file.path)
            player.prepareAsync()
        } catch (e: Exception) {
            // IOException: not a file it can read; IllegalArgumentException, IllegalStateException, SecurityException.
            status = MediaStatus.Failed
        }
        onDispose { playback.release() }
    }

    // In the background it pauses (and stays paused when it comes back), unless the activity is only being recreated.
    val lifecycle = LocalLifecycleOwner.current.lifecycle
    val activity = LocalActivity.current
    DisposableEffect(lifecycle, playback) {
        val observer = LifecycleEventObserver { _, event ->
            if (event == Lifecycle.Event.ON_STOP && playing && activity?.isChangingConfigurations != true) {
                playback.player.pause()
                position = playback.player.currentPosition.toLong()
                playing = false
            }
        }
        lifecycle.addObserver(observer)
        onDispose { lifecycle.removeObserver(observer) }
    }

    // While it plays, the bar and the elapsed time follow it, a frame at a time.
    LaunchedEffect(playback, playing, status) {
        if (status != MediaStatus.Ready || !playing) return@LaunchedEffect
        while (true) {
            withFrameNanos { }
            position = playback.player.currentPosition.toLong()
        }
    }

    fun toggle() {
        val player = playback.player
        if (playing) {
            player.pause()
            position = player.currentPosition.toLong()
            playing = false
        } else {
            // At the end, playing again starts over.
            if (position >= duration) {
                position = 0
                player.seekTo(0, MediaPlayer.SEEK_CLOSEST)
            }
            player.start()
            playing = true
        }
    }

    fun seek(to: Long) {
        position = to
        seeking = null
        playback.player.seekTo(to, MediaPlayer.SEEK_CLOSEST)
    }

    val controls = @Composable { controlsModifier: Modifier ->
        MediaControls(
            playing = playing,
            position = seeking ?: position,
            duration = duration,
            onToggle = ::toggle,
            onSeeking = { seeking = it },
            onSeek = { seeking?.let(::seek) },
            modifier = controlsModifier,
        )
    }

    when (status) {
        MediaStatus.Failed -> CannotShow(stringResource(R.string.files_media_unavailable), noApp, onOpenWith, modifier)
        MediaStatus.Preparing, MediaStatus.Ready -> when (kind) {
            FilePreview.Video -> Column(modifier = modifier.fillMaxSize().testTag(FilesTestTags.VIDEO)) {
                val description = stringResource(R.string.files_video, name)
                Box(
                    modifier = Modifier
                        .weight(1f)
                        .fillMaxWidth()
                        .background(Color.Black)
                        .semantics { contentDescription = description },
                    contentAlignment = Alignment.Center,
                ) {
                    val ratio = if (videoSize.width > 0 && videoSize.height > 0) videoSize.width.toFloat() / videoSize.height else 16f / 9f
                    VideoSurface(playback, Modifier.aspectRatio(ratio))
                }
                controls(Modifier.padding(horizontal = 16.dp, vertical = 12.dp))
            }
            else -> Column(
                modifier = modifier.fillMaxSize().padding(32.dp).testTag(FilesTestTags.AUDIO),
                verticalArrangement = Arrangement.spacedBy(16.dp, Alignment.CenterVertically),
                horizontalAlignment = Alignment.CenterHorizontally,
            ) {
                EmptyIcon(painterResource(R.drawable.ic_graphic_eq))
                Text(
                    text = name,
                    style = MaterialTheme.typography.titleMedium,
                    color = MaterialTheme.colorScheme.onBackground,
                    textAlign = TextAlign.Center,
                    maxLines = 2,
                    overflow = TextOverflow.MiddleEllipsis,
                    modifier = Modifier.widthIn(max = 420.dp),
                )
                controls(Modifier.widthIn(max = 480.dp))
            }
        }
    }
}

/** The bar with the position (draggable), the time elapsed and the total, and play/pause between them. */
@Composable
private fun MediaControls(
    playing: Boolean,
    position: Long,
    duration: Long,
    onToggle: () -> Unit,
    onSeeking: (Long) -> Unit,
    onSeek: () -> Unit,
    modifier: Modifier,
) {
    val elapsed = mediaTime(position)
    val total = mediaTime(duration)
    val label = stringResource(R.string.files_media_position)
    val state = stringResource(R.string.files_media_time, elapsed, total)
    Column(modifier = modifier.fillMaxWidth()) {
        Slider(
            value = position.coerceIn(0, duration).toFloat(),
            onValueChange = { onSeeking(it.toLong()) },
            onValueChangeFinished = onSeek,
            valueRange = 0f..duration.coerceAtLeast(1).toFloat(),
            enabled = duration > 0,
            modifier = Modifier
                .fillMaxWidth()
                .semantics {
                    contentDescription = label
                    stateDescription = state
                }
                .testTag(FilesTestTags.MEDIA_POSITION),
        )
        Row(verticalAlignment = Alignment.CenterVertically) {
            TimeText(elapsed, FilesTestTags.MEDIA_ELAPSED, Modifier.weight(1f), TextAlign.Start)
            val action = stringResource(if (playing) R.string.files_media_pause else R.string.files_media_play)
            FilledIconButton(onClick = onToggle, enabled = duration > 0, modifier = Modifier.testTag(FilesTestTags.MEDIA_PLAY)) {
                Icon(imageVector = if (playing) Icons.Filled.Pause else Icons.Filled.PlayArrow, contentDescription = action)
            }
            TimeText(total, FilesTestTags.MEDIA_DURATION, Modifier.weight(1f), TextAlign.End)
        }
    }
}

@Composable
private fun TimeText(text: String, tag: String, modifier: Modifier, align: TextAlign) {
    Text(
        text = text,
        style = MaterialTheme.typography.labelMedium,
        color = MaterialTheme.colorScheme.onSurfaceVariant,
        textAlign = align,
        modifier = modifier.testTag(tag),
    )
}

/** Where the video is drawn: a view of the system's, whose surface goes to [playback] while it is on screen. */
@Composable
private fun VideoSurface(playback: Playback, modifier: Modifier) {
    AndroidView(
        factory = { context ->
            TextureView(context).apply {
                surfaceTextureListener = object : TextureView.SurfaceTextureListener {
                    private var surface: Surface? = null

                    override fun onSurfaceTextureAvailable(texture: SurfaceTexture, width: Int, height: Int) {
                        surface = Surface(texture).also(playback::show)
                    }

                    override fun onSurfaceTextureDestroyed(texture: SurfaceTexture): Boolean {
                        playback.show(null)
                        surface?.release()
                        surface = null
                        return true
                    }

                    override fun onSurfaceTextureSizeChanged(texture: SurfaceTexture, width: Int, height: Int) = Unit

                    override fun onSurfaceTextureUpdated(texture: SurfaceTexture) = Unit
                }
            }
        },
        modifier = modifier,
    )
}

private enum class MediaStatus { Preparing, Ready, Failed }

/** The system's player of one file. Once released, a surface given to it is ignored. */
private class Playback {
    val player = MediaPlayer()
    private var released = false

    fun show(surface: Surface?) {
        if (!released) player.setSurface(surface)
    }

    fun release() {
        released = true
        player.release()
    }
}
