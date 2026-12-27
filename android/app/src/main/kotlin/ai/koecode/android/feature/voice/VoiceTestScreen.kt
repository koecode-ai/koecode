// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android.feature.voice

import ai.koecode.android.R
import ai.koecode.android.feature.onboarding.WelcomeBar
import ai.koecode.android.settings.OnboardingStep
import ai.koecode.android.common.openAppSettings
import ai.koecode.android.feature.BackTopBar
import ai.koecode.testtags.VoiceTestTestTags
import ai.koecode.ui.theme.KcColors
import ai.koecode.ui.theme.KcScaffold
import ai.koecode.voice.recognition.RecognizerChoice
import android.Manifest
import androidx.activity.compose.rememberLauncherForActivityResult
import androidx.activity.result.contract.ActivityResultContracts
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.verticalScroll
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.filled.CheckCircle
import androidx.compose.material.icons.filled.Refresh
import androidx.compose.material.icons.filled.Warning
import androidx.compose.material3.Button
import androidx.compose.material3.LinearProgressIndicator
import androidx.compose.material3.Icon
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedButton
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.res.painterResource
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.text.font.FontStyle
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.unit.dp
import androidx.lifecycle.compose.LifecycleResumeEffect
import androidx.lifecycle.compose.collectAsStateWithLifecycle

/**
 * The voice test (iPhone: `VoiceTestView`). In the onboarding ([onboarding] not null) it has no
 * back arrow but «Saltar» and «Siguiente», which both go on (with whether the test was done); from Settings › Conversation, the back arrow.
 */
@Composable
fun VoiceTestScreen(viewModel: VoiceTestViewModel, onBack: () -> Unit, onboarding: ((done: Boolean) -> Unit)? = null) {
    val phase by viewModel.phase.collectAsStateWithLifecycle()
    val micRequest = rememberLauncherForActivityResult(ActivityResultContracts.RequestPermission(), viewModel::micAnswered)

    LaunchedEffect(viewModel) { viewModel.start() }
    LaunchedEffect(phase) {
        if (phase == VoiceTestPhase.NeedsMic) micRequest.launch(Manifest.permission.RECORD_AUDIO)
    }
    // Back from the system's language pack dialog, or from its settings with the microphone allowed.
    LifecycleResumeEffect(viewModel) {
        when (viewModel.phase.value) {
            is VoiceTestPhase.NeedsRecognizer -> viewModel.recheck()
            VoiceTestPhase.MicDenied -> viewModel.resumeAfterSettings()
            else -> Unit
        }
        onPauseOrDispose {}
    }

    VoiceTestContent(viewModel, phase, onBack, onboarding)
}

@Composable
internal fun VoiceTestContent(viewModel: VoiceTestViewModel, phase: VoiceTestPhase, onBack: () -> Unit, onboarding: ((Boolean) -> Unit)?) {
    val context = LocalContext.current
    KcScaffold(
        topBar = { if (onboarding == null) BackTopBar(title = stringResource(R.string.voice_test_title), onBack = onBack) },
        bottomBar = {
            if (onboarding != null) {
                WelcomeBar(OnboardingStep.VoiceTest, onBack) {
                    if (phase is VoiceTestPhase.Completed) {
                        Button(onClick = { onboarding(viewModel.completed) }) { Text(stringResource(R.string.next)) }
                    } else {
                        TextButton(onClick = { onboarding(false) }, modifier = Modifier.testTag(VoiceTestTestTags.SKIP)) {
                            Text(stringResource(R.string.skip))
                        }
                    }
                }
            }
        },
    ) { padding ->
        Column(
            modifier = Modifier
                .padding(padding)
                .fillMaxSize()
                .verticalScroll(rememberScrollState())
                .padding(32.dp),
            horizontalAlignment = Alignment.CenterHorizontally,
            verticalArrangement = Arrangement.spacedBy(16.dp, Alignment.CenterVertically),
        ) {
            val preparing = phase == VoiceTestPhase.Loading || phase == VoiceTestPhase.NeedsMic
            PhaseIcon(phase)
            Text(text = stringResource(if (preparing) R.string.welcome_voice_preparing else R.string.voice_test_title), style = MaterialTheme.typography.headlineMedium, textAlign = TextAlign.Center)
            when (val current = phase) {
                VoiceTestPhase.Loading, VoiceTestPhase.NeedsMic -> {
                    Subtitle(stringResource(R.string.welcome_voice_permission))
                    LinearProgressIndicator(Modifier.fillMaxWidth())
                }
                VoiceTestPhase.MicDenied -> {
                    Subtitle(stringResource(R.string.microphone_permission_denied))
                    OutlinedButton(onClick = { context.openAppSettings() }) {
                        Text(text = stringResource(R.string.open_settings))
                    }
                    TextButton(onClick = viewModel::start) { Text(stringResource(R.string.retry)) }
                }
                is VoiceTestPhase.NeedsRecognizer -> NeedsRecognizer(viewModel, current)
                VoiceTestPhase.Ready -> {
                    Subtitle(stringResource(R.string.voice_test_ready))
                    Button(onClick = viewModel::startTest, modifier = Modifier.fillMaxWidth()) {
                        Icon(painter = painterResource(R.drawable.ic_mic), contentDescription = null)
                        Spacer(modifier = Modifier.width(8.dp))
                        Text(text = stringResource(R.string.start_test))
                    }
                }
                is VoiceTestPhase.Listening -> {
                    Subtitle(stringResource(R.string.listening))
                    VoiceMeter(level = viewModel.level, active = true, color = KcColors.Blue, barWidth = 8.dp, spacing = 6.dp, height = 40.dp)
                    if (current.partial.isNotBlank()) Heard(current.partial)
                    Text(
                        text = stringResource(R.string.will_detect_automatically),
                        style = MaterialTheme.typography.bodySmall,
                        color = MaterialTheme.colorScheme.onSurfaceVariant,
                    )
                }
                is VoiceTestPhase.Speaking -> {
                    Subtitle(stringResource(R.string.playing_response))
                    Heard(current.heard)
                }
                is VoiceTestPhase.Completed -> {
                    Subtitle(stringResource(R.string.voice_test_success))
                    Heard(current.heard)
                    OutlinedButton(onClick = viewModel::retry) {
                        Icon(imageVector = Icons.Filled.Refresh, contentDescription = null)
                        Spacer(modifier = Modifier.width(8.dp))
                        Text(text = stringResource(R.string.retry_test))
                    }
                }
                is VoiceTestPhase.Failed -> {
                    Subtitle(stringResource(current.failure.text), error = true)
                    Button(onClick = viewModel::retry) {
                        Icon(imageVector = Icons.Filled.Refresh, contentDescription = null)
                        Spacer(modifier = Modifier.width(8.dp))
                        Text(text = stringResource(R.string.retry))
                    }
                }
            }
        }
    }
}


private val VoiceTestFailure.text: Int
    get() = when (this) {
        VoiceTestFailure.ModelLoad -> R.string.model_load_error
        VoiceTestFailure.MicInUse -> R.string.mic_in_use_by_other_app
        VoiceTestFailure.Microphone -> R.string.voice_init_failed
        VoiceTestFailure.CouldNotTranscribe -> R.string.could_not_transcribe
    }

@Composable
private fun PhaseIcon(phase: VoiceTestPhase) {
    val modifier = Modifier.size(64.dp)
    when (phase) {
        is VoiceTestPhase.Completed -> Icon(Icons.Filled.CheckCircle, contentDescription = null, tint = KcColors.StatusOnline, modifier = modifier)
        is VoiceTestPhase.Failed, is VoiceTestPhase.NeedsRecognizer ->
            Icon(Icons.Filled.Warning, contentDescription = null, tint = KcColors.StatusError, modifier = modifier)
        is VoiceTestPhase.Speaking -> Icon(painterResource(R.drawable.ic_volume_up), contentDescription = null, tint = KcColors.StatusOnline, modifier = modifier)
        is VoiceTestPhase.Listening -> Icon(painterResource(R.drawable.ic_graphic_eq), contentDescription = null, tint = KcColors.Blue, modifier = modifier)
        else -> Icon(painterResource(R.drawable.ic_mic), contentDescription = null, tint = KcColors.Blue, modifier = modifier)
    }
}

@Composable
private fun Subtitle(text: String, error: Boolean = false) {
    Text(
        text = text,
        style = MaterialTheme.typography.titleMedium,
        color = if (error) MaterialTheme.colorScheme.error else MaterialTheme.colorScheme.onSurfaceVariant,
        textAlign = TextAlign.Center,
    )
}

/** What the test heard, in quotes (the iPhone's card). */
@Composable
private fun Heard(text: String) {
    Text(
        text = stringResource(R.string.voice_test_heard, text),
        style = MaterialTheme.typography.bodyLarge,
        fontStyle = FontStyle.Italic,
        textAlign = TextAlign.Center,
    )
}


/** No recognizer for the language: the system's language pack or Parakeet, as in Settings › Conversation. */
@Composable
private fun NeedsRecognizer(viewModel: VoiceTestViewModel, phase: VoiceTestPhase.NeedsRecognizer) {
    val parakeet by viewModel.parakeet.collectAsStateWithLifecycle()
    val locale = viewModel.locale
    Subtitle(stringResource(R.string.voice_test_needs_recognizer, locale.languageName()))
    LanguagePackRow(
        availability = phase.availability[RecognizerChoice.System],
        locale = locale,
        onDownload = viewModel::downloadLanguagePack,
    )
    ParakeetModelRow(
        state = parakeet,
        sizeBytes = viewModel.parakeetSizeBytes,
        availability = phase.availability[RecognizerChoice.Parakeet],
        locale = locale,
        onDownload = viewModel::downloadParakeet,
        onCancel = viewModel::cancelParakeet,
        // Nothing to delete here: the test only offers what is missing.
        onDelete = {},
    )
}
