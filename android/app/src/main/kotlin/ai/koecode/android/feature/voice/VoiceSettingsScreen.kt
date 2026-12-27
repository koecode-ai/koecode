// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android.feature.voice

import ai.koecode.android.feature.common.settingsFrame
import ai.koecode.android.feature.common.settingsScroll

import ai.koecode.android.R
import ai.koecode.android.feature.BackTopBar
import ai.koecode.android.feature.common.DropdownRow
import ai.koecode.android.feature.common.MenuChoice
import ai.koecode.android.feature.common.PickerDialog
import ai.koecode.android.feature.common.SettingsGroup
import ai.koecode.android.feature.common.SettingsRow
import ai.koecode.android.feature.common.SwitchRow
import ai.koecode.android.feature.common.ValueRow
import ai.koecode.android.feature.common.settingsRowColors
import ai.koecode.ui.theme.KcScaffold
import ai.koecode.voice.audio.VadConfig
import ai.koecode.voice.recognition.RecognizerChoice
import ai.koecode.voice.speech.SpeechSettings
import ai.koecode.voice.speech.TtsVoice
import ai.koecode.voice.tone.ToneVolume
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.filled.GraphicEq
import androidx.compose.material.icons.filled.Mic
import androidx.compose.material.icons.filled.Notifications
import androidx.compose.material.icons.filled.PlayArrow
import androidx.compose.material.icons.automirrored.filled.VolumeUp
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedButton
import androidx.compose.material3.Slider
import androidx.compose.material3.SliderDefaults
import androidx.compose.ui.graphics.Color
import androidx.compose.material3.SnackbarHost
import androidx.compose.material3.SnackbarHostState
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.alpha
import androidx.compose.ui.platform.LocalConfiguration
import androidx.compose.ui.platform.LocalResources
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.res.painterResource
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.unit.dp
import androidx.lifecycle.compose.LifecycleResumeEffect
import androidx.lifecycle.compose.collectAsStateWithLifecycle
import kotlin.math.roundToInt

/**
 * Settings › Conversation (iPhone: `SharedConversationSettingsView`, plus stopping when the
 * headphones come off and, Android only, the recognizer). Every change applies to voice at once.
 */
@Composable
fun VoiceSettingsScreen(viewModel: VoiceSettingsViewModel, onVoiceTest: () -> Unit, onHelp: () -> Unit, onBack: () -> Unit) {
    val state by viewModel.state.collectAsStateWithLifecycle()
    // Back from the system's language pack dialog (or from anywhere): the recognizers are asked again.
    LifecycleResumeEffect(viewModel) {
        viewModel.refresh()
        onPauseOrDispose {}
    }
    var picking by rememberSaveable { mutableStateOf<Picker?>(null) }

    val notices = remember { SnackbarHostState() }
    val resources = LocalResources.current
    LaunchedEffect(viewModel, resources) {
        viewModel.failures.collect { notices.showSnackbar(resources.getString(it)) }
    }
    KcScaffold(
        snackbarHost = { SnackbarHost(notices) },
        topBar = { BackTopBar(title = stringResource(R.string.settings_conversation), onBack = onBack, onHelp = onHelp) },
    ) { padding ->
        Column(
            modifier = Modifier
                .settingsFrame(padding).settingsScroll(),
        ) {
            SettingsGroup(stringResource(R.string.voice_mode), Icons.Filled.GraphicEq) {
                ValueRow(
                    title = stringResource(R.string.language_header),
                    detail = stringResource(R.string.conversation_language_hint),
                    value = state.locale.languageName(),
                    enabled = state.allVoices != null,
                    onClick = { picking = Picker.Language },
                )
                SwitchRow(
                    title = stringResource(R.string.conversation_transfer),
                    description = stringResource(R.string.conversation_transfer_hint),
                    checked = state.preferences.handoff,
                    onChanged = viewModel::setHandoff,
                    modifier = Modifier.testTag(VoiceSettingsTestTags.HANDOFF),
                )
                SwitchRow(
                    title = stringResource(R.string.conversation_headphones),
                    description = stringResource(R.string.conversation_headphones_hint),
                    checked = state.preferences.stopOnHeadphonesLost,
                    onChanged = viewModel::setStopOnHeadphonesLost,
                    modifier = Modifier.testTag(VoiceSettingsTestTags.STOP_ON_HEADPHONES_LOST),
                )
                SwitchRow(
                    title = stringResource(R.string.conversation_launch),
                    description = stringResource(R.string.conversation_launch_hint),
                    checked = state.preferences.autoActivate,
                    onChanged = viewModel::setAutoActivate,
                    modifier = Modifier.testTag(VoiceSettingsTestTags.AUTO_ACTIVATE),
                )
            }
            SettingsGroup(stringResource(R.string.conversation_input), Icons.Filled.Mic) {
                val chosen = state.preferences.recognizer
                DropdownRow(
                    title = stringResource(R.string.voice_settings_recognizer),
                    choices = RecognizerChoice.entries.map { choice ->
                        MenuChoice(recognizerOption(choice), selected = choice == chosen) { viewModel.setRecognizer(choice) }
                    },
                )
                when (chosen) {
                    RecognizerChoice.System -> LanguagePackRow(
                        colors = settingsRowColors(),
                        availability = state.availability?.get(chosen),
                        locale = state.locale,
                        onDownload = viewModel::downloadLanguagePack,
                    )
                    RecognizerChoice.Parakeet -> ParakeetModelRow(
                        colors = settingsRowColors(),
                        state = state.parakeet,
                        sizeBytes = viewModel.parakeetSizeBytes,
                        availability = state.availability?.get(chosen),
                        locale = state.locale,
                        onDownload = viewModel::downloadParakeet,
                        onCancel = viewModel::cancelParakeet,
                        onDelete = viewModel::deleteParakeet,
                    )
                }
                RecognizerFallbackNote(state.resolution, chosen, state.locale, Modifier.padding(horizontal = 16.dp, vertical = 4.dp))
                val enabled = state.canRecognize
                Column(Modifier.alpha(if (enabled) 1f else 0.6f)) {
                    SliderRow(
                        title = stringResource(R.string.conversation_silence),
                        description = stringResource(R.string.conversation_silence_hint),
                        value = state.preferences.silenceSec.toFloat(),
                        valueText = { stringResource(R.string.voice_silence_value, oneDecimal(it)) },
                        range = VadConfig.USER_SILENCE_MIN_SEC.toFloat()..VadConfig.USER_SILENCE_MAX_SEC.toFloat(),
                        enabled = enabled,
                        step = 0.1f,
                        onChanged = { viewModel.setSilence(it.toDouble()) },
                    )
                    SwitchRow(
                        title = stringResource(R.string.conversation_transcript),
                        description = stringResource(R.string.conversation_transcript_hint),
                        enabled = enabled,
                        checked = state.preferences.showLiveTranscript,
                        onChanged = viewModel::setShowLiveTranscript,
                        modifier = Modifier.testTag(VoiceSettingsTestTags.SHOW_LIVE_TRANSCRIPT),
                    )
                    SettingsRow(
                        headlineContent = { Text(stringResource(R.string.conversation_check)) },
                        supportingContent = { Text(stringResource(R.string.conversation_check_hint)) },
                        trailingContent = {
                            OutlinedButton(onClick = onVoiceTest, enabled = enabled) { Text(stringResource(R.string.conversation_try)) }
                        },
                    )
                }
            }
            SettingsGroup(stringResource(R.string.conversation_reply), Icons.AutoMirrored.Filled.VolumeUp) {
                if (state.allVoices == null) {
                    SettingsRow(
                        headlineContent = { Text(text = stringResource(R.string.loading_voices)) },
                        leadingContent = { CircularProgressIndicator(modifier = Modifier.size(20.dp), strokeWidth = 2.dp) },
                    )
                } else {
                    VoiceRow(
                        title = stringResource(R.string.voice),
                        selected = state.voice?.let { voiceName(it, state.voiceLetters) } ?: stringResource(R.string.voice_default),
                        speaking = state.speaking,
                        preview = R.string.test_voice,
                        onPick = { picking = Picker.Voice },
                        onPlay = viewModel::testVoice,
                    )
                    VoiceRow(
                        title = stringResource(R.string.koe_voice),
                        selected = state.koeVoice?.let { voiceName(it, state.voiceLetters) } ?: stringResource(R.string.conversation_same),
                        description = stringResource(R.string.conversation_koe_hint),
                        speaking = state.koeSpeaking,
                        preview = R.string.test_koe_voice,
                        onPick = { picking = Picker.KoeVoice },
                        onPlay = viewModel::testKoeVoice,
                        modifier = Modifier.testTag(VoiceSettingsTestTags.KOE_VOICE),
                        playModifier = Modifier.testTag(VoiceSettingsTestTags.TEST_KOE_VOICE),
                    )
                }
                SliderRow(
                    title = stringResource(R.string.speed),
                    value = state.preferences.speed,
                    valueText = { stringResource(R.string.voice_settings_speed_value, oneDecimal(it)) },
                    range = SpeechSettings.MIN_SPEED..SpeechSettings.MAX_SPEED,
                    step = 0.1f,
                    onChanged = viewModel::setSpeed,
                )
                SwitchRow(
                    title = stringResource(R.string.conversation_read),
                    description = stringResource(R.string.conversation_read_hint),
                    checked = state.preferences.readOnEnter,
                    onChanged = viewModel::setReadOnEnter,
                    modifier = Modifier.testTag(VoiceSettingsTestTags.READ_ON_ENTER),
                )
            }
            SettingsGroup(stringResource(R.string.conversation_sounds), Icons.Filled.Notifications) {
                SwitchRow(
                    title = stringResource(R.string.conversation_tones),
                    description = stringResource(R.string.conversation_tones_hint),
                    checked = state.preferences.tones.enabled,
                    onChanged = viewModel::setTonesEnabled,
                )
                if (state.preferences.tones.enabled) {
                    for ((kind, title) in VOLUMES) {
                        SliderRow(
                            title = stringResource(title),
                            value = state.preferences.tones.volume(kind),
                            valueText = { stringResource(R.string.voice_volume_value, (it * 100).roundToInt()) },
                            range = 0f..1f,
                            step = 0.05f,
                            onChanged = { viewModel.setVolume(kind, it) },
                        )
                    }
                }

                SwitchRow(
                    title = stringResource(R.string.conversation_notify),
                    description = stringResource(R.string.conversation_notify_hint),
                    checked = state.preferences.sessionDoneTone,
                    onChanged = viewModel::setSessionDoneTone,
                    modifier = Modifier.testTag(VoiceSettingsTestTags.SESSION_DONE_TONE),
                )
            }
        }
    }

    when (picking) {
        Picker.Language -> PickerDialog(
            title = stringResource(R.string.language_header),
            options = state.languages,
            selected = state.locale,
            label = { it.languageName() },
            onSelect = viewModel::setLanguage,
            onDismiss = { picking = null },
        )
        Picker.Voice -> PickerDialog(
            title = stringResource(R.string.voice),
            options = listOf<TtsVoice?>(null) + state.voices,
            selected = state.voice,
            label = { it?.let { voiceName(it, state.voiceLetters) } ?: stringResource(R.string.voice_default) },
            detail = { it?.let { voiceDetail(it) } ?: stringResource(if (state.defaultIsLocal) R.string.voice_offline else R.string.voice_needs_internet) },
            onSelect = viewModel::setVoice,
            onDismiss = { picking = null },
        )
        Picker.KoeVoice -> PickerDialog(
            title = stringResource(R.string.koe_voice),
            options = listOf<TtsVoice?>(null) + state.voices,
            selected = state.koeVoice,
            label = { it?.let { voiceName(it, state.voiceLetters) } ?: stringResource(R.string.conversation_same) },
            detail = { it?.let { voiceDetail(it) } },
            onSelect = viewModel::setKoeVoice,
            onDismiss = { picking = null },
        )
        null -> Unit
    }
}

private enum class Picker { Language, Voice, KoeVoice }

/** The tags of Settings › Conversation, for the UI tests. */
object VoiceSettingsTestTags {
    const val KOE_VOICE = "voiceSettings.koeVoice"
    const val TEST_KOE_VOICE = "voiceSettings.testKoeVoice"
    const val AUTO_ACTIVATE = "voiceSettings.autoActivate"
    const val HANDOFF = "voiceSettings.handoff"
    const val STOP_ON_HEADPHONES_LOST = "voiceSettings.stopOnHeadphonesLost"
    const val READ_ON_ENTER = "voiceSettings.readOnEnter"
    const val SESSION_DONE_TONE = "voiceSettings.sessionDoneTone"
    const val SHOW_LIVE_TRANSCRIPT = "voiceSettings.showLiveTranscript"
}

@Composable
private fun VoiceRow(
    title: String,
    selected: String,
    speaking: Boolean,
    preview: Int,
    onPick: () -> Unit,
    onPlay: () -> Unit,
    description: String? = null,
    modifier: Modifier = Modifier,
    playModifier: Modifier = Modifier,
) {
    ValueRow(
        title = title,
        detail = description,
        value = selected,
        modifier = modifier,
        onClick = onPick,
        action = {
            IconButton(onClick = onPlay, modifier = playModifier) {
                if (speaking) {
                    Icon(painterResource(R.drawable.ic_stop), contentDescription = stringResource(R.string.stop))
                } else {
                    Icon(Icons.Filled.PlayArrow, contentDescription = stringResource(preview))
                }
            }
        },
    )
}

private val VOLUMES = listOf(
    ToneVolume.Feedback to R.string.conversation_speech_volume,
    ToneVolume.Tool to R.string.conversation_tool_volume,
    ToneVolume.Processing to R.string.conversation_work_volume,
)

/**
 * A slider in [step]s with its value beside the title. The value moves with the finger and is stored when
 * the finger lifts, so dragging does not write each step.
 */
@Composable
private fun SliderRow(
    title: String,
    value: Float,
    valueText: @Composable (Float) -> String,
    range: ClosedFloatingPointRange<Float>,
    step: Float,
    onChanged: (Float) -> Unit,
    enabled: Boolean = true,
    description: String? = null,
) {
    var dragging by remember(enabled) { mutableStateOf<Float?>(null) }
    val shown = dragging ?: value
    Column(modifier = Modifier.padding(horizontal = 16.dp, vertical = 4.dp)) {
        Row(verticalAlignment = Alignment.CenterVertically) {
            Text(text = title, style = MaterialTheme.typography.bodyLarge, modifier = Modifier.weight(1f))
            Text(text = valueText(shown), style = MaterialTheme.typography.bodyLarge, color = MaterialTheme.colorScheme.onSurfaceVariant)
        }
        Slider(
            value = shown,
            enabled = enabled,
            onValueChange = { dragging = it },
            onValueChangeFinished = {
                dragging?.let(onChanged)
                dragging = null
            },
            valueRange = range,
            colors = SliderDefaults.colors(
                activeTickColor = Color.Transparent,
                inactiveTickColor = Color.Transparent,
                disabledActiveTickColor = Color.Transparent,
                disabledInactiveTickColor = Color.Transparent,
            ),
            steps = ((range.endInclusive - range.start) / step).roundToInt() - 1,
        )
        if (description != null) {
            Text(text = description, style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.onSurfaceVariant)
        }
    }
}

/**
 * A slider's amount with one decimal in the interface's language («1.5» in English, «1,5» in Spanish): the catalog's
 * texts receive amounts already formatted (voice_speed_value, voice_silence_value).
 */
@Composable
private fun oneDecimal(value: Float): String = String.format(LocalConfiguration.current.locales[0], "%.1f", value)

@Composable
private fun recognizerOption(choice: RecognizerChoice): String = stringResource(
    when (choice) {
        RecognizerChoice.System -> R.string.voice_recognizer_system
        RecognizerChoice.Parakeet -> R.string.voice_recognizer_parakeet
    },
)
