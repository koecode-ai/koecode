// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android.feature.chat

import ai.koecode.android.R
import ai.koecode.android.feature.common.BAR_ICON_SIZE
import ai.koecode.android.feature.common.BarCapsule
import ai.koecode.android.feature.common.BarCircleButton
import ai.koecode.android.feature.common.BottomBarPadding
import ai.koecode.android.feature.common.BottomBarSpacing
import ai.koecode.android.feature.common.GLASS_SIZE
import ai.koecode.android.feature.voice.Spoken
import ai.koecode.android.feature.voice.VoiceFinish
import ai.koecode.android.feature.voice.VoiceNotes
import ai.koecode.android.feature.voice.VoicePill
import ai.koecode.android.feature.voice.VoiceViewModel
import ai.koecode.android.feature.voice.rememberVoiceStart
import ai.koecode.android.feature.voice.showsControls
import ai.koecode.android.feature.voice.spoken
import ai.koecode.state.SessionRef
import ai.koecode.testtags.ChatTestTags
import ai.koecode.testtags.VoiceBarTestTags
import android.view.KeyCharacterMap
import android.view.KeyEvent as NativeKeyEvent
import androidx.compose.animation.AnimatedVisibility
import androidx.compose.animation.fadeIn
import androidx.compose.animation.fadeOut
import androidx.compose.animation.scaleIn
import androidx.compose.animation.scaleOut
import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.ColumnScope
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.content.contentReceiver
import androidx.compose.foundation.content.consume
import androidx.compose.foundation.text.BasicTextField
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.filled.ArrowUpward
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.Icon
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.SolidColor
import androidx.compose.ui.input.key.Key
import androidx.compose.ui.input.key.KeyEventType
import androidx.compose.ui.input.key.isAltPressed
import androidx.compose.ui.input.key.isCtrlPressed
import androidx.compose.ui.input.key.isMetaPressed
import androidx.compose.ui.input.key.isShiftPressed
import androidx.compose.ui.input.key.key
import androidx.compose.ui.input.key.onPreviewKeyEvent
import androidx.compose.ui.input.key.type
import androidx.compose.ui.layout.onSizeChanged
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.res.painterResource
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.role
import androidx.compose.ui.semantics.semantics
import androidx.compose.foundation.text.input.*
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.snapshotFlow
import androidx.compose.runtime.rememberUpdatedState
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.lifecycle.compose.collectAsStateWithLifecycle
import kotlinx.coroutines.flow.StateFlow

/**
 * The chat's text, for the bar that holds the field ([ChatBar]): the session's draft, kept by the page, and
 * what sending it needs.
 */
internal class ChatBarField(
    val text: String,
    val onText: (String) -> Unit,
    /** Whether the engine is connected: while it is away the prompts queue in the outbox. */
    val online: Boolean,
    val onSend: () -> Unit,
    val pictures: ChatPictures? = null,
    val acceptsImages: Boolean = false,
    val imageSendEnabled: Boolean = true,
    val pictureAnchor: Modifier = Modifier,
)

/**
 * The bar at the foot of a session, one component for the chat and the agent's
 * terminal:
 *
 * - **With [field]** (the chat): the field in the middle and the wave on the right; once the field holds sendable
 *   text, send takes the wave's place, as in WhatsApp, and the wave comes back when it empties. Without voice, send
 *   holds that place always.
 * - **Without it** (the terminal): the wave alone at the end.
 * - **In voice mode**, on both: no field. Voice's pill on the left ([VoicePill]: mic, speaker, ■, «Saltar»), nothing
 *   in the middle, «Finalizar» whole on the right ([VoiceFinish]); the draft waits, hidden, and comes back when voice
 *   ends. Where there is no chat, what the user says floats over the content ([FloatingSpoken]).
 * - **During a turn** that can be stopped ([canCancel]): ■ at the left, in either form; in voice mode, in the pill.
 * - **The engine away**: said inside the field, its glyph and its hint; nothing is added above the bar.
 *
 * Above it, voice's notes, and [above]: the place kept for a line about the session's prompts, right over the bar.
 *
 * @param onStop stops the turn from the field's row (`session.cancel`); voice's row stops it through voice mode.
 */
@Composable
internal fun ChatBar(
    ref: SessionRef,
    voice: VoiceViewModel?,
    canCancel: Boolean,
    onStop: () -> Unit,
    modifier: Modifier = Modifier,
    field: ChatBarField? = null,
    above: @Composable ColumnScope.() -> Unit = {},
) {
    val ui = voice?.ui?.collectAsStateWithLifecycle()?.value
    val start = voice?.let { rememberVoiceStart(it) }
    Column(modifier = modifier.fillMaxWidth()) {
        if (voice != null && ui != null) VoiceNotes(voice, ui, ref)
        above()
        // One row the whole width, as the voice bar before it. Out of voice: ■ during a turn, the field (in the chat),
        // the wave. In voice mode no field: the pill (mic, speaker, ■, «Saltar») on the left, nothing in the middle,
        // «Finalizar» whole on the right. No status text.
        val voiceOn = voice != null && ui != null && ui.showsControls
        // A larger font or a multiline draft can make the field taller than the buttons.
        // Keep its space while voice hides it, so the content above stays put.
        val density = LocalDensity.current
        var fieldHeight by remember(ref, field != null, density) { mutableStateOf(GLASS_SIZE) }
        Row(
            modifier = Modifier.fillMaxWidth().padding(BottomBarPadding)
                .heightIn(min = if (voiceOn) fieldHeight else GLASS_SIZE),
            horizontalArrangement = Arrangement.spacedBy(BottomBarSpacing),
            verticalAlignment = if (voiceOn) Alignment.CenterVertically else Alignment.Bottom,
        ) {
            if (voiceOn) {
                VoicePill(voice!!, ui!!, canCancel = canCancel, onStop = voice::cancel)
                Box(modifier = Modifier.weight(1f))
                VoiceFinish(voice, ui)
            } else {
                AnimatedVisibility(visible = canCancel, enter = fadeIn() + scaleIn(), exit = fadeOut() + scaleOut()) {
                    StopButton(onStop)
                }
                if (field != null) {
                    if (field.acceptsImages) field.pictures?.let { AttachButton(it) }
                    BarField(field, modifier = Modifier.weight(1f).onSizeChanged {
                        fieldHeight = with(density) { it.height.toDp() }
                    })
                } else {
                    Box(modifier = Modifier.weight(1f))
                }
                val hasWave = voice != null && ui != null && start != null
                val sendable = field != null && (ChatBarRules.sendable(field.text) != null || !field.pictures?.draft.isNullOrEmpty())
                if (field != null && (sendable || !hasWave)) {
                    SendButton(onClick = field.onSend, enabled = field.imageSendEnabled && sendable)
                } else if (hasWave) {
                    WaveButton(initializing = ui!!.isInitializing, onClick = { start!!(ref) })
                }
            }
        }
    }
}

/** The wave that starts voice, a glass circle as before the single bar; a spinner while voice starts. */
@Composable
private fun WaveButton(initializing: Boolean, onClick: () -> Unit) {
    val label = stringResource(R.string.activate_voice_mode)
    BarCapsule(
        onClick = onClick,
        modifier = Modifier.size(GLASS_SIZE).testTag(VoiceBarTestTags.WAVE).semantics {
            contentDescription = label
            role = Role.Button
        },
    ) {
        Box(contentAlignment = Alignment.Center) {
            if (initializing) {
                CircularProgressIndicator(modifier = Modifier.size(20.dp), strokeWidth = 2.dp)
            } else {
                Icon(painter = painterResource(R.drawable.ic_graphic_eq), contentDescription = null, modifier = Modifier.size(BAR_ICON_SIZE))
            }
        }
    }
}

/**
 * What the user is saying where there is no chat (the agent's terminal), floating over its content, right-aligned
 * like a message of theirs; the caller places it above everything at the screen's foot. It fades in, and out when
 * it is sent or dropped, keeping its last words while it goes.
 */
@Composable
internal fun FloatingSpoken(spoken: Spoken?, level: StateFlow<Float>, modifier: Modifier = Modifier) {
    var last by remember { mutableStateOf(spoken) }
    if (spoken != null && spoken != last) last = spoken
    AnimatedVisibility(visible = spoken != null, enter = fadeIn(), exit = fadeOut(), modifier = modifier) {
        last?.let { SpokenMessage(it, level, floating = true) }
    }
}

/**
 * What the user is saying in [ref]'s session now, for the chat's provisional message and [FloatingSpoken]: voice's
 * state and «Show the transcript while I speak», as [spoken] decides.
 */
@Composable
internal fun VoiceViewModel.spokenIn(ref: SessionRef): Spoken? {
    val ui by ui.collectAsStateWithLifecycle()
    val shown by showLiveTranscript.collectAsStateWithLifecycle()
    return ui.spoken(ref, shown)
}

/** ■, which stops the turn: neutral, as every client draws it (red is for a muted mic and for recording). */
@Composable
internal fun StopButton(onClick: () -> Unit) {
    BarCircleButton(onClick = onClick, modifier = Modifier.testTag(ChatTestTags.STOP)) {
        Icon(painter = painterResource(R.drawable.ic_stop), contentDescription = stringResource(R.string.stop), modifier = Modifier.size(BAR_ICON_SIZE))
    }
}

/**
 * The bar's field, on the bar's surface with its border (never the accent: the caret says where typing goes), as
 * high as the buttons; it grows to [ChatBarRules.MAX_VISIBLE_LINES] and then scrolls (rounded by a fixed radius then,
 * so the lines are not cut at the corners). The hint shows while it is empty. With the engine away it says so: an
 * offline glyph at its leading end, whose spoken name is the whole sentence, and «Sin conexión: se envía al volver»
 * for its hint; it stays editable, and what is sent waits in the outbox.
 *
 * A hardware keyboard's Return sends ([ChatBarRules.sendsOnReturn]); the on-screen keyboard's breaks the line and
 * the button sends. The value is held with its composition, so a Return that confirms an input method's
 * composition never sends.
 */
@Composable
@OptIn(androidx.compose.foundation.ExperimentalFoundationApi::class)
private fun BarField(field: ChatBarField, modifier: Modifier) {
    val context = androidx.compose.ui.platform.LocalContext.current
    val resolver = context.contentResolver
    val receiver = if (!field.acceptsImages || field.pictures == null) Modifier else Modifier.contentReceiver { content ->
        val clip = content.clipEntry.clipData
        val images = clip.pastedImages(context)
        if (prefersClipboardText(clip.texts())) {
            if (images.isEmpty()) return@contentReceiver content.consume { it.text.isNullOrEmpty() }
            field.pictures.add(resolver, images)
            return@contentReceiver null
        }
        field.pictures.add(resolver, images)
        content.consume { it.uri in images }
    }
    val color = MaterialTheme.colorScheme.onSurface
    val style = MaterialTheme.typography.bodyLarge
    val value = field.pictures?.editor ?: rememberTextFieldState(field.text)
    if (field.pictures == null) {
        val current by rememberUpdatedState(field)
        LaunchedEffect(field.text) {
            if (value.text.toString() != field.text) value.setTextAndPlaceCursorAtEnd(field.text)
        }
        LaunchedEffect(value) {
            snapshotFlow { value.text.toString() }.collect { if (it != current.text) current.onText(it) }
        }
    }
    val offline = !field.online
    BarCapsule(modifier = modifier.heightIn(min = GLASS_SIZE), shape = RoundedCornerShape(GLASS_SIZE / 2)) {
        BasicTextField(
            state = value,
            lineLimits = TextFieldLineLimits.MultiLine(maxHeightInLines = ChatBarRules.MAX_VISIBLE_LINES),
            textStyle = style.copy(color = color),
            cursorBrush = SolidColor(MaterialTheme.colorScheme.primary),
            modifier = Modifier
                .fillMaxWidth()
                .then(receiver)
                .testTag(ChatTestTags.INPUT)
                .onPreviewKeyEvent { event ->
                    if (event.key != Key.Enter && event.key != Key.NumPadEnter) return@onPreviewKeyEvent false
                    val native = event.nativeKeyEvent
                    val sends = ChatBarRules.sendsOnReturn(
                        shift = event.isShiftPressed,
                        alt = event.isAltPressed,
                        ctrl = event.isCtrlPressed,
                        meta = event.isMetaPressed,
                        composing = value.composition != null,
                        onScreen = native.deviceId == KeyCharacterMap.VIRTUAL_KEYBOARD ||
                            native.flags and NativeKeyEvent.FLAG_SOFT_KEYBOARD != 0,
                    )
                    if (!sends) return@onPreviewKeyEvent false
                    // The key's press sends; its release, also taken, would otherwise break the line.
                    if (event.type == KeyEventType.KeyDown && (ChatBarRules.sendable(field.text) != null || !field.pictures?.draft.isNullOrEmpty()) && field.imageSendEnabled) field.onSend()
                    true
                },
            decorator = { inner ->
                Row(
                    modifier = Modifier.padding(start = if (offline) 12.dp else 16.dp, end = 16.dp, top = 8.dp, bottom = 8.dp),
                    horizontalArrangement = Arrangement.spacedBy(8.dp),
                    verticalAlignment = Alignment.CenterVertically,
                ) {
                    if (offline) {
                        val sentence = stringResource(R.string.chat_composer_offline)
                        Icon(
                            // The other platforms' `bolt.horizontal.circle`: a horizontal bolt in a thin circle.
                            painter = painterResource(R.drawable.ic_offline_bolt),
                            contentDescription = sentence,
                            tint = MaterialTheme.colorScheme.onSurfaceVariant,
                            modifier = Modifier.size(20.dp).padding(top = 2.dp).testTag(ChatTestTags.OFFLINE),
                        )
                    }
                    Box(modifier = Modifier.weight(1f).then(field.pictureAnchor)) {
                        if (value.text.isEmpty()) {
                            Text(
                                text = stringResource(if (offline) R.string.chat_bar_offline_hint else R.string.chat_message_hint),
                                style = style,
                                color = MaterialTheme.colorScheme.onSurfaceVariant,
                                maxLines = 1,
                                overflow = TextOverflow.Ellipsis,
                                // Clear of the caret, which sits at the start of the empty field.
                                modifier = Modifier.padding(start = HINT_INSET),
                            )
                        }
                        inner()
                    }
                }
            },
        )
    }
}

@Composable
private fun SendButton(onClick: () -> Unit, enabled: Boolean) {
    val label = stringResource(R.string.chat_send)
    val accent = MaterialTheme.colorScheme.primary
    Box(
        contentAlignment = Alignment.Center,
        modifier = Modifier
            .size(GLASS_SIZE)
            .clip(CircleShape)
            .background(if (enabled) accent else accent.copy(alpha = 0.38f))
            .testTag(ChatTestTags.SEND)
            .clickable(enabled = enabled, role = Role.Button, onClick = onClick)
            .semantics { contentDescription = label },
    ) {
        Icon(Icons.Filled.ArrowUpward, contentDescription = null, tint = MaterialTheme.colorScheme.onPrimary, modifier = Modifier.size(BAR_ICON_SIZE))
    }
}

/** How far the hint starts from the caret's place, so the caret never sits on its first letter. */
private val HINT_INSET = 4.dp

/** When the bar's field sends and what it sends: the rules of every client. */
internal object ChatBarRules {
    /** The most lines the field grows to; past them it scrolls. */
    const val MAX_VISIBLE_LINES = 6

    /** What sending [text] sends: it trimmed; null when only spaces and line breaks are left (nothing to send). */
    fun sendable(text: String): String? = text.trim().takeIf { it.isNotEmpty() }

    /**
     * Whether a Return sends: a hardware keyboard's, alone, and never while an input method composes (that Return
     * confirms the composition). With Shift or Alt it breaks the line; with Ctrl or Meta it does not send either,
     * so a stray chord never sends half a message. The on-screen keyboard's Return ([onScreen]) breaks the line.
     */
    fun sendsOnReturn(shift: Boolean, alt: Boolean, ctrl: Boolean, meta: Boolean, composing: Boolean, onScreen: Boolean): Boolean =
        !onScreen && !composing && !shift && !alt && !ctrl && !meta
}

internal fun prefersClipboardText(items: List<CharSequence?>) = items.any { !it.isNullOrEmpty() }

private val imageSuffixes = setOf("png", "jpg", "jpeg", "webp", "heic", "heif", "gif", "bmp", "avif")
internal fun isImageFileName(name: String?) = name?.substringAfterLast('.', "")?.lowercase() in imageSuffixes
