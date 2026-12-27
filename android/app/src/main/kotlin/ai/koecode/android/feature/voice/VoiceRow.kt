// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android.feature.voice

import ai.koecode.android.R
import ai.koecode.android.common.hasMicPermission
import ai.koecode.android.common.openAppSettings
import ai.koecode.android.feature.common.BarCapsule
import ai.koecode.android.feature.common.BAR_ICON_SIZE
import ai.koecode.android.feature.common.GLASS_SIZE
import ai.koecode.android.feature.common.problemText
import ai.koecode.android.voice.VoiceError
import ai.koecode.android.voice.VoiceUiState
import ai.koecode.state.SessionRef
import ai.koecode.testtags.ChatTestTags
import ai.koecode.testtags.VoiceBarTestTags
import ai.koecode.ui.theme.KcColors
import ai.koecode.voice.fsm.VoiceState
import android.Manifest
import androidx.activity.compose.rememberLauncherForActivityResult
import androidx.activity.result.contract.ActivityResultContracts
import androidx.compose.animation.AnimatedVisibility
import androidx.compose.animation.core.animateFloatAsState
import androidx.compose.animation.core.tween
import androidx.compose.foundation.Canvas
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateListOf
import androidx.compose.runtime.remember
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.geometry.CornerRadius
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.geometry.Size
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.res.painterResource
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import androidx.lifecycle.Lifecycle
import androidx.lifecycle.compose.LifecycleResumeEffect
import androidx.lifecycle.compose.LocalLifecycleOwner
import androidx.lifecycle.compose.collectAsStateWithLifecycle
import androidx.lifecycle.repeatOnLifecycle
import kotlin.random.Random
import kotlinx.coroutines.delay
import kotlinx.coroutines.flow.StateFlow

/**
 * Voice's side of the chat bar ([ai.koecode.android.feature.chat.ChatBar]), which starts voice with what this
 * returns: [voice]'s wave for a session, asking first for the microphone permission ([VoiceViewModel.wave]). The
 * first time it explains why before Android asks; back from the system settings with the permission given, the
 * note that it was denied goes.
 */
@Composable
internal fun rememberVoiceStart(voice: VoiceViewModel): (SessionRef) -> Unit {
    val explaining by voice.explaining.collectAsStateWithLifecycle()
    val context = LocalContext.current
    val launcher = rememberLauncherForActivityResult(ActivityResultContracts.RequestPermission()) { granted ->
        voice.micAnswered(granted)
    }
    LifecycleResumeEffect(voice) {
        if (context.hasMicPermission()) voice.micGranted()
        onPauseOrDispose {}
    }
    if (explaining) {
        MicExplanation(
            onContinue = {
                voice.explained(proceed = true)
                launcher.launch(Manifest.permission.RECORD_AUDIO)
            },
            onNotNow = { voice.explained(proceed = false) },
        )
    }
    return { ref -> if (voice.wave(ref, context.hasMicPermission()) == MicStep.Request) launcher.launch(Manifest.permission.RECORD_AUDIO) }
}

/**
 * What voice says above the bar: the microphone permission denied, with a button to the system settings; the
 * error; the mic hearing only silence. What the user says is not here: it is their provisional message in the chat
 * ([ai.koecode.android.feature.chat.SpokenMessage]).
 */
@Composable
internal fun VoiceNotes(voice: VoiceViewModel, ui: VoiceUiState, ref: SessionRef) {
    val denied by voice.micDenied.collectAsStateWithLifecycle()
    val context = LocalContext.current
    val error = MaterialTheme.colorScheme.error
    val noteModifier = Modifier.fillMaxWidth().padding(horizontal = 16.dp, vertical = 2.dp)
    if (denied && !ui.showsControls) {
        Row(modifier = noteModifier, verticalAlignment = Alignment.CenterVertically) {
            Text(
                text = stringResource(R.string.microphone_permission_denied),
                style = MaterialTheme.typography.labelMedium,
                color = error,
                modifier = Modifier.weight(1f),
            )
            TextButton(onClick = { context.openAppSettings() }) {
                Text(text = stringResource(R.string.open_settings))
            }
        }
    }
    val problem = ui.error
    if (problem != null) {
        Row(modifier = noteModifier.testTag(VoiceBarTestTags.ERROR), verticalAlignment = Alignment.CenterVertically) {
            Text(
                text = when (problem) {
                    is VoiceError.Message -> problem.text
                    is VoiceError.Action -> problemText(problem.problem)
                },
                style = MaterialTheme.typography.labelMedium,
                color = error,
                modifier = Modifier.weight(1f),
            )
            IconButton(onClick = voice::dismissError) {
                Icon(painter = painterResource(R.drawable.ic_cancel), contentDescription = stringResource(R.string.close), modifier = Modifier.size(18.dp))
            }
        }
    } else if (ui.showsControls && ui.hearingSilence && !ui.micMuted && ui.session == ref) {
        // The red mic without its slash, explained without a tap (no tooltips on touch), as on the iPhone.
        Text(
            text = stringResource(R.string.voice_hearing_silence),
            style = MaterialTheme.typography.labelMedium,
            color = error,
            modifier = noteModifier,
        )
    }
}

/**
 * Voice's controls at the bar's left, as the voice bar had them: one glass pill with the mic (red when muted, and a
 * «?» when it hears only silence), the speaker, ■ while the turn can be stopped ([canCancel], through [onStop]) and
 * «Saltar» while a reply is read, all glyphs alone. No status text: «Finalizar»'s colour and meter say it.
 */
@Composable
internal fun VoicePill(voice: VoiceViewModel, ui: VoiceUiState, canCancel: Boolean, onStop: () -> Unit) {
    val error = MaterialTheme.colorScheme.error
    val plain = MaterialTheme.colorScheme.onSurface
    BarCapsule(modifier = Modifier.height(GLASS_SIZE)) {
        Row(modifier = Modifier.padding(horizontal = CAPSULE_PADDING), verticalAlignment = Alignment.CenterVertically) {
            // Red: «I can't hear you». Slashed, the user muted it; a «?», the source is silent (a muted car, a closed lid).
            val silent = ui.hearingSilence && !ui.micMuted
            IconButton(onClick = voice::toggleMic) {
                Box {
                    Icon(
                        painter = painterResource(if (ui.micMuted) R.drawable.ic_mic_off else R.drawable.ic_mic),
                        contentDescription = stringResource(if (ui.micMuted) R.string.voice_unmute_microphone else R.string.mute_microphone),
                        tint = if (ui.micMuted || silent) error else plain,
                        modifier = Modifier.size(BAR_ICON_SIZE),
                    )
                    if (silent) {
                        Icon(
                            painter = painterResource(R.drawable.ic_help),
                            contentDescription = null,
                            tint = error,
                            modifier = Modifier.size(10.dp).align(Alignment.TopEnd),
                        )
                    }
                }
            }
            IconButton(onClick = voice::toggleSpeaker) {
                Icon(
                    painter = painterResource(if (ui.speakerMuted) R.drawable.ic_volume_off else R.drawable.ic_volume_up),
                    contentDescription = stringResource(if (ui.speakerMuted) R.string.speaker_off else R.string.speaker),
                    tint = if (ui.speakerMuted) error else plain,
                    modifier = Modifier.size(BAR_ICON_SIZE),
                )
            }
            AnimatedVisibility(visible = canCancel) {
                IconButton(onClick = onStop, modifier = Modifier.testTag(ChatTestTags.STOP)) {
                    Icon(painter = painterResource(R.drawable.ic_stop), contentDescription = stringResource(R.string.stop), tint = plain, modifier = Modifier.size(BAR_ICON_SIZE))
                }
            }
            AnimatedVisibility(visible = ui.state == VoiceState.Speaking) {
                IconButton(onClick = voice::skip) {
                    Icon(painter = painterResource(R.drawable.ic_fast_forward), contentDescription = stringResource(R.string.skip), tint = plain, modifier = Modifier.size(BAR_ICON_SIZE))
                }
            }
        }
    }
}

/**
 * «Finalizar» at the bar's right, whole, as the voice bar had it: glass tinted with the voice state's colour at 20 %,
 * its meter and word in that colour.
 */
@Composable
internal fun VoiceFinish(voice: VoiceViewModel, ui: VoiceUiState) {
    val finishLabel = stringResource(R.string.finish_voice_mode)
    val tone = toneColor(ui.tone)
    BarCapsule(
        onClick = voice::finish,
        tint = if (ui.tone == VoiceTone.Off) null else tone.copy(alpha = 0.2f),
        modifier = Modifier.height(GLASS_SIZE).testTag(VoiceBarTestTags.FINISH).semantics { contentDescription = finishLabel },
    ) {
        Row(
            modifier = Modifier.padding(horizontal = 16.dp),
            horizontalArrangement = Arrangement.spacedBy(LABEL_GAP),
            verticalAlignment = Alignment.CenterVertically,
        ) {
            VoiceMeter(level = voice.level, active = ui.canSpeak, color = tone)
            Text(text = stringResource(R.string.finish), color = tone, fontWeight = FontWeight.SemiBold, maxLines = 1, softWrap = false)
        }
    }
}

/** The pill's padding around the mic and the speaker. */
private val CAPSULE_PADDING = 6.dp

/** The gap between «Finalizar»'s meter and its word. */
private val LABEL_GAP = 8.dp

@Composable
private fun toneColor(tone: VoiceTone): Color = when (tone) {
    VoiceTone.Off -> MaterialTheme.colorScheme.onSurfaceVariant
    VoiceTone.Ready -> KcColors.Blue
    VoiceTone.Hearing -> KcColors.StatusOnline
    VoiceTone.Busy -> KcColors.StatusPending
}

private const val METER_BARS = 4

/**
 * The level meter (the iPhone's `VUMeterView`): four bars that dance with the mic's level while the user can
 * speak. It reads [level] itself, so only it is drawn again as the level changes. The voice test draws it
 * bigger.
 */
@Composable
internal fun VoiceMeter(
    level: StateFlow<Float>,
    active: Boolean,
    color: Color,
    barWidth: Dp = 4.dp,
    spacing: Dp = 3.dp,
    height: Dp = 18.dp,
) {
    val value by level.collectAsStateWithLifecycle()
    val heights = remember { mutableStateListOf(*Array(METER_BARS) { 0f }) }
    LaunchedEffect(value, active) {
        val base = value.coerceIn(0f, 1f)
        for (i in 0 until METER_BARS) {
            // Each bar moves on its own, a share of the level.
            heights[i] = if (active && base > 0.05f) base * Random.nextDouble(if (i == 0 || i == METER_BARS - 1) 0.4 else 0.5, 1.0).toFloat() else 0f
        }
    }
    val animated = List(METER_BARS) { i -> animateFloatAsState(targetValue = heights[i], animationSpec = tween(100), label = "meter$i") }
    Canvas(
        modifier = Modifier
            .width(barWidth * METER_BARS + spacing * (METER_BARS - 1))
            .height(height),
    ) {
        val w = barWidth.toPx()
        val gap = spacing.toPx()
        val min = 5.dp.toPx()
        for (i in 0 until METER_BARS) {
            val h = min + animated[i].value * (size.height - min)
            drawRoundRect(
                color = color,
                topLeft = Offset(i * (w + gap), (size.height - h) / 2),
                size = Size(w, h),
                cornerRadius = CornerRadius(w / 2, w / 2),
            )
        }
    }
}

private const val WAVE_BARS = 32
private const val WAVE_STEP_MS = 70L

/**
 * The live waveform of what the user says, for a recognizer without partial text (Parakeet): one bar per moment of
 * the mic's level, the newest on the right. [frozen] (the utterance ended and is being decoded), it stops where it
 * was; the caller dims it.
 */
@Composable
internal fun VoiceWave(level: StateFlow<Float>, frozen: Boolean, color: Color, modifier: Modifier = Modifier) {
    val samples = remember { mutableStateListOf<Float>() }
    val lifecycle = LocalLifecycleOwner.current.lifecycle
    LaunchedEffect(frozen, lifecycle) {
        // Only while the screen is on and the app in front: with the screen off nothing is drawn.
        lifecycle.repeatOnLifecycle(Lifecycle.State.RESUMED) {
            while (!frozen) {
                samples.add(level.value.coerceIn(0f, 1f))
                if (samples.size > WAVE_BARS) samples.removeAt(0)
                delay(WAVE_STEP_MS)
            }
        }
    }
    Canvas(modifier = modifier.width(WAVE_WIDTH).height(22.dp)) {
        val step = size.width / WAVE_BARS
        val bar = step * 0.55f
        val min = 3.dp.toPx()
        samples.forEachIndexed { index, value ->
            val h = min + value * (size.height - min)
            // Right-aligned: an utterance that just began has its few bars at the end, by the newest.
            val x = size.width - (samples.size - index) * step + (step - bar) / 2
            drawRoundRect(color = color, topLeft = Offset(x, (size.height - h) / 2), size = Size(bar, h), cornerRadius = CornerRadius(bar / 2, bar / 2))
        }
    }
}

private val WAVE_WIDTH = 160.dp

/** The explanation shown before Android asks for the microphone, the first time. */
@Composable
private fun MicExplanation(onContinue: () -> Unit, onNotNow: () -> Unit) {
    AlertDialog(
        onDismissRequest = onNotNow,
        title = { Text(text = stringResource(R.string.microphone_permission)) },
        text = { Text(text = stringResource(R.string.voice_mic_prompt_text)) },
        confirmButton = {
            TextButton(onClick = onContinue) {
                Text(text = stringResource(R.string.voice_mic_prompt_continue))
            }
        },
        dismissButton = {
            TextButton(onClick = onNotNow) {
                Text(text = stringResource(R.string.not_now))
            }
        },
    )
}
