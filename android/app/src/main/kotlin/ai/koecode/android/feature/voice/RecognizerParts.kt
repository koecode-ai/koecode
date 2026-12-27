// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android.feature.voice

import ai.koecode.android.R
import ai.koecode.android.feature.common.SettingsRow
import ai.koecode.android.feature.common.settingsWarningColor
import ai.koecode.android.voice.ModelError
import ai.koecode.android.voice.ModelState
import ai.koecode.ui.ConfirmationDialog
import ai.koecode.voice.recognition.RecognizerAvailability
import ai.koecode.voice.recognition.RecognizerChoice
import ai.koecode.voice.recognition.RecognizerResolution
import android.text.format.Formatter
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.width
import androidx.compose.material3.LinearProgressIndicator
import androidx.compose.material3.ListItemColors
import androidx.compose.material3.ListItemDefaults
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedButton
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.unit.dp
import java.util.Locale

/** The recognizer's name, as the settings list it. */
@Composable
fun recognizerName(choice: RecognizerChoice): String = when (choice) {
    RecognizerChoice.System -> stringResource(R.string.system)
    RecognizerChoice.Parakeet -> stringResource(R.string.voice_recognizer_parakeet)
}

/** A language as the settings name it: «español (España)», in the interface's language. */
fun Locale.languageName(): String = getDisplayName(Locale.getDefault()).replaceFirstChar { it.titlecase(Locale.getDefault()) }

/**
 * The system's language pack for [locale]: installed, missing (with the button that opens the system's
 * download dialog), or not available here. [availability] null: still checking.
 */
@Composable
fun LanguagePackRow(
    availability: RecognizerAvailability?,
    locale: Locale,
    onDownload: () -> Unit,
    colors: ListItemColors = ListItemDefaults.colors(),
) {
    SettingsRow(
        colors = colors,
        headlineContent = { Text(text = stringResource(R.string.voice_recognizer_language_pack, locale.languageName())) },
        supportingContent = {
            Column {
                Text(
                    text = when (availability) {
                        null -> stringResource(R.string.voice_recognizer_checking)
                        RecognizerAvailability.Ready -> stringResource(R.string.voice_recognizer_pack_installed)
                        RecognizerAvailability.NeedsLanguagePack -> stringResource(R.string.agent_state_not_installed)
                        else -> stringResource(R.string.voice_recognizer_unsupported, locale.languageName())
                    },
                )
                if (availability == RecognizerAvailability.NeedsLanguagePack) {
                    OutlinedButton(onClick = onDownload, modifier = Modifier.padding(top = 4.dp)) {
                        Text(text = stringResource(R.string.voice_recognizer_download_pack))
                    }
                }
            }
        },
    )
}

/**
 * Parakeet's model: its size and a download, the download's progress with «Cancelar», and «Borrar» once
 * installed (asked first). [availability] Unsupported: Parakeet does not know the language, said instead.
 * The download does not use mobile data unless the user chooses so: [onDownload] with `allowMetered`, from the
 * button shown when it stopped for that ([ModelError.MeteredNetwork]).
 */
@Composable
fun ParakeetModelRow(
    state: ModelState,
    sizeBytes: Long,
    availability: RecognizerAvailability?,
    locale: Locale,
    onDownload: (allowMetered: Boolean) -> Unit,
    onCancel: () -> Unit,
    onDelete: () -> Unit,
    colors: ListItemColors = ListItemDefaults.colors(),
) {
    val context = LocalContext.current
    val size = Formatter.formatShortFileSize(context, sizeBytes)
    var confirmDelete by rememberSaveable { mutableStateOf(false) }
    SettingsRow(
        colors = colors,
        headlineContent = { Text(text = stringResource(R.string.parakeet_model)) },
        supportingContent = {
            Column(modifier = Modifier.fillMaxWidth()) {
                when (state) {
                    is ModelState.Absent -> {
                        Text(text = stringResource(R.string.parakeet_not_downloaded))
                        DownloadButton(size) { onDownload(false) }
                    }
                    is ModelState.Downloading -> {
                        Text(
                            text = stringResource(
                                R.string.voice_settings_model_downloading,
                                Formatter.formatShortFileSize(context, state.bytes),
                                Formatter.formatShortFileSize(context, state.totalBytes),
                            ),
                        )
                        Row(verticalAlignment = Alignment.CenterVertically) {
                            LinearProgressIndicator(progress = { state.fraction }, modifier = Modifier.weight(1f))
                            Spacer(modifier = Modifier.width(8.dp))
                            TextButton(onClick = onCancel) {
                                Text(text = stringResource(R.string.cancel))
                            }
                        }
                    }
                    ModelState.Installing -> {
                        Text(text = stringResource(R.string.voice_settings_model_installing))
                        LinearProgressIndicator(modifier = Modifier.fillMaxWidth().padding(top = 4.dp))
                    }
                    is ModelState.Installed -> {
                        Text(text = stringResource(R.string.voice_settings_model_installed, size))
                        if (state.isLocalOverride) {
                            // Not ours to delete: the copy pushed with adb.
                            Text(text = stringResource(R.string.parakeet_debug_copy))
                        } else {
                            TextButton(onClick = { confirmDelete = true }) {
                                Text(text = stringResource(R.string.parakeet_delete), color = MaterialTheme.colorScheme.error)
                            }
                        }
                    }
                    is ModelState.Failed -> {
                        Text(
                            text = stringResource(
                                when (state.error) {
                                    ModelError.Network -> R.string.parakeet_failed_network
                                    ModelError.Checksum -> R.string.parakeet_failed_checksum
                                    ModelError.Storage -> R.string.parakeet_failed_storage
                                    ModelError.MeteredNetwork -> R.string.parakeet_failed_metered
                                    ModelError.Unexpected -> R.string.parakeet_failed_unexpected
                                },
                            ),
                            color = MaterialTheme.colorScheme.error,
                        )
                        OutlinedButton(onClick = { onDownload(false) }) { Text(stringResource(R.string.retry)) }
                        if (state.error == ModelError.MeteredNetwork) {
                            TextButton(onClick = { onDownload(true) }) {
                                Text(text = stringResource(R.string.parakeet_download_metered))
                            }
                        }
                    }
                }
                if (availability is RecognizerAvailability.Unsupported) {
                    Text(text = stringResource(R.string.voice_recognizer_unsupported, locale.languageName()))
                }
            }
        },
    )
    if (confirmDelete) {
        ConfirmationDialog(
            title = stringResource(R.string.parakeet_delete_title),
            message = stringResource(R.string.parakeet_delete_message, size),
            confirm = stringResource(R.string.delete),
            dismiss = stringResource(R.string.cancel),
            onConfirm = {
                confirmDelete = false
                onDelete()
            },
            onDismiss = { confirmDelete = false },
        )
    }
}

@Composable
private fun DownloadButton(size: String, onDownload: () -> Unit) {
    OutlinedButton(onClick = onDownload, modifier = Modifier.padding(top = 4.dp)) {
        Text(text = stringResource(R.string.parakeet_download, size))
    }
}

/**
 * The note when voice would not use the recognizer chosen (the other one instead), or none can run. Nothing
 * when the chosen one is ready or it is still being checked.
 */
@Composable
fun RecognizerFallbackNote(
    resolution: RecognizerResolution?,
    chosen: RecognizerChoice,
    locale: Locale,
    modifier: Modifier = Modifier,
) {
    val text = when (resolution) {
        is RecognizerResolution.Use ->
            if (resolution.isFallback) stringResource(R.string.voice_recognizer_fallback, recognizerName(chosen), recognizerName(resolution.recognizer)) else null
        is RecognizerResolution.NoRecognizer -> {
            val unsupported = resolution.availability.values.all { it is RecognizerAvailability.Unsupported }
            stringResource(if (unsupported) R.string.voice_recognizer_unsupported else R.string.voice_test_needs_recognizer, locale.languageName())
        }
        null -> null
    } ?: return
    Text(
        text = text,
        color = if (resolution is RecognizerResolution.NoRecognizer) MaterialTheme.colorScheme.error else settingsWarningColor(),
        style = MaterialTheme.typography.bodyMedium,
        modifier = modifier,
    )
}
