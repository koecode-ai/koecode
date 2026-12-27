// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android.feature.mcp

import ai.koecode.android.R
import ai.koecode.android.common.problem
import ai.koecode.android.common.problemText
import ai.koecode.koewire.McpServer
import ai.koecode.koewire.McpTransport
import ai.koecode.state.ActionResult
import ai.koecode.ui.ConfirmationDialog
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.*
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.foundation.verticalScroll
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.automirrored.filled.KeyboardArrowRight
import androidx.compose.material.icons.filled.*
import androidx.compose.material3.*
import androidx.compose.runtime.*
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.LocalResources
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.text.font.FontFamily
import androidx.compose.ui.text.input.KeyboardType
import androidx.compose.ui.text.input.PasswordVisualTransformation
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.compose.ui.window.Dialog
import kotlinx.coroutines.delay
import kotlinx.coroutines.launch

/** Pasted text and credentials live only in this dialog, never in saved instance state. */
@Composable
internal fun McpEditor(page: McpPage, existing: McpServer?, dismiss: () -> Unit) {
    var pasted by remember { mutableStateOf("") }
    var choices by remember { mutableStateOf(emptyList<McpServer>()) }
    var added by remember { mutableStateOf(emptySet<String>()) }
    var selected by remember { mutableStateOf(existing) }
    var failure by remember { mutableStateOf<String?>(null) }
    var parsing by remember { mutableStateOf(false) }
    val scope = rememberCoroutineScope()
    val resources = LocalResources.current
    val working = page.working || parsing
    val close = {
        if (!working) {
            if (choices.size > 1 && selected != null) selected = null else dismiss()
        }
    }
    Dialog(onDismissRequest = close) {
        Surface(shape = MaterialTheme.shapes.extraLarge, tonalElevation = 6.dp) {
            val server = selected
            if (server != null) {
                EditorForm(page, server, existing != null, close) {
                    if (choices.size > 1) {
                        added = added + server.name
                        selected = null
                    } else dismiss()
                }
            } else {
                Column(Modifier.fillMaxWidth().padding(20.dp).verticalScroll(rememberScrollState()), verticalArrangement = Arrangement.spacedBy(12.dp)) {
                    Text(stringResource(R.string.mcp_import_title), style = MaterialTheme.typography.titleLarge)
                    if (choices.isEmpty()) {
                        Detail(stringResource(R.string.mcp_import_text))
                        OutlinedTextField(
                            value = pasted, onValueChange = { pasted = it; failure = null },
                            modifier = Modifier.fillMaxWidth().testTag("mcp-paste"), minLines = 4, maxLines = 8,
                            keyboardOptions = KeyboardOptions(autoCorrectEnabled = false), enabled = !working,
                            placeholder = { Text(stringResource(R.string.mcp_import_example), fontFamily = FontFamily.Monospace) },
                        )
                        failure?.let { Text(it, color = MaterialTheme.colorScheme.error) }
                    } else {
                        Detail(stringResource(R.string.mcp_import_choose))
                        for (row in choices) {
                            val saved = row.name in added
                            Row(Modifier.fillMaxWidth().clickable(enabled = !saved) { selected = row }.testTag("mcp-choice-" + row.name)
                                .padding(vertical = 8.dp), verticalAlignment = Alignment.CenterVertically) {
                                Column(Modifier.weight(1f)) {
                                    Text(row.name)
                                    Address(row)
                                }
                                if (saved) Detail(stringResource(R.string.mcp_import_added), Modifier.testTag("mcp-added"))
                                else Icon(Icons.AutoMirrored.Filled.KeyboardArrowRight, null)
                            }
                        }
                    }
                    Row(Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.End) {
                        TextButton(onClick = close, enabled = !working) {
                            Text(stringResource(if (added.isEmpty()) R.string.cancel else R.string.done))
                        }
                        if (choices.isEmpty()) TextButton(
                            enabled = !working && pasted.isNotBlank(), modifier = Modifier.testTag("mcp-next"),
                            onClick = {
                                parsing = true
                                scope.launch {
                                    val reply = page.parse(pasted.trim())
                                    parsing = false
                                    if (reply is ActionResult.Done && reply.value.servers.isNotEmpty()) {
                                        choices = reply.value.servers
                                        selected = choices.singleOrNull()
                                        pasted = ""
                                    } else failure = reply.problem?.let { resources.problemText(it) } ?: resources.getString(R.string.mcp_one_command)
                                }
                            },
                        ) { Text(stringResource(R.string.mcp_import_next)) }
                    }
                }
            }
        }
    }
}

@Composable
private fun EditorForm(page: McpPage, server: McpServer, editing: Boolean, close: () -> Unit, finished: () -> Unit) {
    var draft by remember { mutableStateOf(McpDraft(server, editing)) }
    var line by remember { mutableStateOf(server.definition.line()) }
    var checked by remember { mutableStateOf<String?>(line) }
    var error by remember { mutableStateOf<String?>(null) }
    var removing by remember { mutableStateOf(false) }
    val scope = rememberCoroutineScope()
    val resources = LocalResources.current
    val available = !page.working
    val stdio = draft.endpoint.type == McpTransport.Stdio
    val duplicate = page.data?.servers.orEmpty().any { it.name == draft.name.trim() && (!editing || it.name != server.name) }
    LaunchedEffect(line) {
        val input = line
        if (input == checked || input.isBlank()) return@LaunchedEffect
        delay(300)
        val reply = page.parse(input.trim())
        if (input != line) return@LaunchedEffect
        val parsed = (reply as? ActionResult.Done)?.value?.servers?.singleOrNull()?.definition
        if (parsed == null || !parsed.env.isNullOrEmpty() || !parsed.headers.isNullOrEmpty() || !parsed.extra.isNullOrEmpty()) {
            error = reply.problem?.let { resources.problemText(it) } ?: resources.getString(R.string.mcp_one_command)
        } else {
            draft = draft.change(parsed)
            checked = input
            error = null
        }
    }

    Column(Modifier.fillMaxWidth().padding(20.dp), verticalArrangement = Arrangement.spacedBy(12.dp)) {
        Text(server.name.ifBlank { stringResource(R.string.mcp_import_title) }, style = MaterialTheme.typography.titleLarge,
            maxLines = 1, overflow = TextOverflow.MiddleEllipsis)
        Column(Modifier.weight(1f, fill = false).verticalScroll(rememberScrollState()), verticalArrangement = Arrangement.spacedBy(10.dp)) {
            if (!editing) Detail(stringResource(R.string.mcp_import_review))
            OutlinedTextField(value = draft.name, singleLine = true, enabled = available,
                onValueChange = { draft = draft.copy(name = it) }, modifier = Modifier.fillMaxWidth(),
                label = { Text(stringResource(R.string.mcp_field_name)) })
            if (duplicate) Text(stringResource(R.string.mcp_error_name_taken, draft.name.trim()), color = MaterialTheme.colorScheme.error)
            OutlinedTextField(value = line, enabled = available, minLines = 2, maxLines = 6,
                onValueChange = { line = it; checked = null; error = null },
                textStyle = MaterialTheme.typography.bodyMedium.copy(fontFamily = FontFamily.Monospace),
                keyboardOptions = KeyboardOptions(autoCorrectEnabled = false),
                modifier = Modifier.fillMaxWidth().testTag("mcp-line"),
                label = { Text(stringResource(if (stdio) R.string.mcp_field_command else R.string.mcp_address)) })
            if (draft.replace) Warning(R.string.mcp_change_keys)
            Text(stringResource(if (stdio) R.string.mcp_field_env else R.string.mcp_field_headers),
                style = MaterialTheme.typography.titleSmall)
            draft.keys.forEachIndexed { index, item ->
                Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(6.dp)) {
                    fun update(value: McpKey) {
                        draft = draft.copy(keys = draft.keys.toMutableList().apply { set(index, value) })
                    }
                    Column(Modifier.weight(1f), verticalArrangement = Arrangement.spacedBy(6.dp)) {
                        OutlinedTextField(value = item.key, onValueChange = { update(item.copy(key = it)) },
                            singleLine = true, enabled = available, modifier = Modifier.fillMaxWidth(),
                            label = { Text(stringResource(R.string.mcp_field_key)) })
                        OutlinedTextField(value = item.value.takeUnless { it == MASK }.orEmpty(),
                            onValueChange = { update(item.copy(value = it)) }, singleLine = true, enabled = available,
                            keyboardOptions = KeyboardOptions(keyboardType = KeyboardType.Password, autoCorrectEnabled = false),
                            visualTransformation = PasswordVisualTransformation(), modifier = Modifier.fillMaxWidth(),
                            placeholder = { if (item.value == MASK) Text(MASK) },
                            label = if (item.value == MASK) null else ({ Text(stringResource(R.string.mcp_field_value)) }))
                    }
                    IconButton(enabled = available, onClick = {
                        draft = draft.copy(keys = draft.keys.toMutableList().apply { removeAt(index) })
                    }) { Icon(Icons.Filled.RemoveCircleOutline, stringResource(R.string.mcp_remove_row)) }
                }
            }
            TextButton(enabled = available, onClick = { draft = draft.copy(keys = draft.keys + McpKey("", "")) }) {
                Icon(Icons.Filled.Add, null)
                Text(stringResource(if (stdio) R.string.mcp_add_variable else R.string.mcp_add_header))
            }
            error?.let { Text(it, color = MaterialTheme.colorScheme.error) }
            if (editing) {
                HorizontalDivider()
                TextButton(enabled = available, onClick = { removing = true }, modifier = Modifier.testTag("mcp-remove")) {
                    Text(stringResource(R.string.mcp_remove), color = MaterialTheme.colorScheme.error)
                }
            }
        }
        Row(Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.End) {
            TextButton(onClick = close, enabled = available) { Text(stringResource(R.string.cancel)) }
            TextButton(
                enabled = available && draft.name.isNotBlank() && !duplicate && !draft.replace && checked == line && line.isNotBlank(),
                modifier = Modifier.testTag("mcp-save"),
                onClick = {
                    scope.launch {
                        val problem = page.save(draft)
                        if (problem == null) finished() else error = resources.problemText(problem)
                    }
                },
            ) { Text(stringResource(if (editing) R.string.save else R.string.mcp_import_add)) }
        }
    }
    if (removing) ConfirmationDialog(
        title = stringResource(R.string.mcp_global_remove, server.name), message = stringResource(R.string.mcp_global_remove_detail),
        confirm = stringResource(R.string.mcp_remove), dismiss = stringResource(R.string.cancel),
        onDismiss = { removing = false }, onConfirm = {
            removing = false
            scope.launch {
                val problem = page.remove(server.name)
                if (problem == null) finished() else error = resources.problemText(problem)
            }
        },
    )
}
