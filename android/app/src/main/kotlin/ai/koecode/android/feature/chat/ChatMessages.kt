// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android.feature.chat

import androidx.compose.ui.text.TextStyle
import androidx.compose.ui.unit.Dp
import androidx.compose.foundation.lazy.LazyColumn
import org.intellij.markdown.ast.ASTNode
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.widthIn
import androidx.compose.ui.text.SpanStyle
import androidx.compose.ui.text.buildAnnotatedString
import androidx.compose.ui.text.font.FontFamily
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.text.withStyle
import com.mikepenz.markdown.compose.LocalMarkdownComponents
import com.mikepenz.markdown.compose.LocalMarkdownDimens
import com.mikepenz.markdown.compose.MarkdownElement
import com.mikepenz.markdown.compose.components.markdownComponents
import com.mikepenz.markdown.compose.elements.MarkdownTable
import com.mikepenz.markdown.compose.elements.MarkdownTableBasicText
import com.mikepenz.markdown.m3.elements.MarkdownCheckBox
import com.mikepenz.markdown.m3.markdownColor
import org.intellij.markdown.MarkdownElementTypes
import org.intellij.markdown.MarkdownTokenTypes
import org.intellij.markdown.flavours.gfm.GFMTokenTypes
import ai.koecode.android.R
import ai.koecode.android.text.engineTextRenderer
import ai.koecode.android.feature.terminal.TerminalForeground
import ai.koecode.android.feature.voice.Spoken
import ai.koecode.android.feature.voice.VoiceWave
import ai.koecode.koewire.ChatPeerKind
import ai.koecode.state.chat.ChatEntry
import ai.koecode.testtags.ChatTestTags
import ai.koecode.ui.KoeFox
import ai.koecode.ui.monospaced
import ai.koecode.ui.theme.SystemColor
import androidx.compose.foundation.BorderStroke
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.text.selection.SelectionContainer
import androidx.compose.foundation.verticalScroll
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.filled.ArrowUpward
import androidx.compose.ui.draw.rotate
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.runtime.mutableStateOf
import androidx.compose.material.icons.filled.Person
import androidx.compose.material.icons.outlined.VerifiedUser
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material3.Icon
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.ui.layout.onSizeChanged
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.alpha
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.compositeOver
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.platform.LocalResources
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.res.painterResource
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.semantics.LiveRegionMode
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.liveRegion
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.semantics.stateDescription
import androidx.compose.ui.unit.dp
import com.mikepenz.markdown.m3.Markdown
import com.mikepenz.markdown.m3.markdownTypography
import com.mikepenz.markdown.model.markdownAnnotator
import com.mikepenz.markdown.model.markdownAnnotatorConfig
import kotlinx.coroutines.flow.StateFlow

// The chat's messages: the user's, the agent's and those between sessions.

/**
 * A prompt of the user: the blue bubble on the right, without its time or a tick. Under it a mark shows only when there
 * is something to say ([ThreadDeliveryMark]): «En cola» while it waits for the connection, «No enviado» with «Reintentar»,
 * which sends the same message again, and «Cancelado» for one the agent never saw, whose bubble is grey. TalkBack still
 * reads where it is ([DeliveryMark]).
 */
@Composable
internal fun UserMessage(entry: ChatEntry.User, online: Boolean, onRetry: (String) -> Unit, modifier: Modifier) {
    val mark = ThreadDeliveryMark.of(entry.delivery, online)
    val discarded = mark == ThreadDeliveryMark.Cancelled
    val state = stringResource(DeliveryMark.of(entry.delivery, online).description)
    MessageRow(
        outgoing = true,
        color = if (discarded) SystemColor.Gray.current.copy(alpha = 0.15f) else SystemColor.Blue.current,
        contentColor = if (discarded) MaterialTheme.colorScheme.onSurface else Color.White,
        modifier = modifier.semantics { stateDescription = state },
        hasBody = entry.text.isNotEmpty(),
        above = {
            entry.images.forEach { Photo(null, Modifier.size(144.dp, 104.dp), it.id) }
            if (entry.images.isEmpty()) entry.pendingImages.forEach { Photo(it.data, Modifier.size(144.dp, 104.dp)) }
        },
        footer = {
            if (mark != null) {
                Row(
                    horizontalArrangement = Arrangement.spacedBy(4.dp),
                    verticalAlignment = Alignment.CenterVertically,
                    modifier = Modifier.semantics(mergeDescendants = true) { liveRegion = LiveRegionMode.Polite },
                ) {
                    Text(
                        text = if (entry.failureCode == "session_input_in_use") {
                            engineTextRenderer().render(ai.koecode.koewire.CatalogText.SessionInputInUse)
                        } else stringResource(if (discarded && (entry.images.isNotEmpty() || entry.failureCode != null || entry.text.isEmpty()))
                            R.string.chat_image_not_delivered
                        else when (entry.failureCode) {
                            "session_image_channel_unsupported" -> R.string.chat_image_channel_unsupported
                            "session_image_refused" -> R.string.chat_image_refused
                            "session_image_not_saved" -> R.string.chat_image_not_saved
                            else -> mark.text
                        }),
                        style = MaterialTheme.typography.labelSmall,
                        color = if (mark.failure) MaterialTheme.colorScheme.error else MaterialTheme.colorScheme.onSurfaceVariant,
                        modifier = Modifier.testTag(ChatTestTags.delivery(entry.id)),
                    )
                    mark.retry?.let { retry ->
                        TextButton(onClick = { onRetry(entry.id) }, modifier = Modifier.testTag(ChatTestTags.retry(entry.id))) {
                            Text(text = stringResource(retry))
                        }
                    }
                }
            }
        },
    ) {
        Column {
            if (entry.text.isNotEmpty()) SelectionContainer {
                Text(text = remember(entry.text) { promptText(entry.text) }, style = MaterialTheme.typography.bodyLarge)
            }
        }
    }
}

/**
 * What the user is saying in voice mode, as their next message: their bubble
 * in a pale tint of its blue with a thin border, and «Hablando…» («Transcribiendo…» once it ended) where the time
 * goes, under it at its trailing edge. It grows with the partial text; without it (Parakeet), the live waveform,
 * frozen and dimmed with a spinner while it is decoded. Sent, the prompt takes its place; dropped (noise, a voice
 * command, a cancel), it fades. [floating] over a screen without a chat (the agent's terminal), the bubble has a
 * background of its own and the label the terminal's text colour.
 */
@Composable
internal fun SpokenMessage(spoken: Spoken, level: StateFlow<Float>, floating: Boolean, modifier: Modifier = Modifier) {
    val blue = SystemColor.Blue.current
    val tint = blue.copy(alpha = 0.14f)
    MessageRow(
        outgoing = true,
        color = if (floating) tint.compositeOver(MaterialTheme.colorScheme.surface) else tint,
        contentColor = MaterialTheme.colorScheme.onSurface,
        border = BorderStroke(1.dp, blue.copy(alpha = 0.45f)),
        modifier = modifier,
        footer = {
            SpeakingLabel(
                spoken.transcribing,
                // Floating, under it is the terminal, dark in either theme.
                color = if (floating) TerminalForeground.copy(alpha = 0.7f) else MaterialTheme.colorScheme.onSurfaceVariant,
            )
        },
    ) {
        Column(verticalArrangement = Arrangement.spacedBy(6.dp)) {
            spoken.text?.let { text ->
                val style = MaterialTheme.typography.bodyLarge
                if (floating) {
                    // Over the terminal, at most a few lines, showing the newest words: the rest scrolls above.
                    val maxHeight = with(LocalDensity.current) { (style.lineHeight * FLOATING_LINES).toDp() }
                    Text(
                        text = text,
                        style = style,
                        modifier = Modifier.heightIn(max = maxHeight).verticalScroll(rememberScrollState(), reverseScrolling = true),
                    )
                } else {
                    Text(text = text, style = style)
                }
            }
            if (spoken.wave) {
                Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                    VoiceWave(
                        level = level,
                        frozen = spoken.decoding,
                        color = blue,
                        modifier = Modifier.alpha(if (spoken.decoding) 0.4f else 1f),
                    )
                    if (spoken.decoding) CircularProgressIndicator(modifier = Modifier.size(14.dp), strokeWidth = 2.dp, color = blue)
                }
            }
        }
    }
}

/** The most lines of what the user says shown floating over a screen without a chat. */
private const val FLOATING_LINES = 3

/**
 * Where the time of a sent message goes: «Hablando…», then «Transcribiendo…» while the recognizer finishes, upright,
 * after a small waveform glyph.
 */
@Composable
private fun SpeakingLabel(transcribing: Boolean, color: Color) {
    Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(3.dp)) {
        Icon(painter = painterResource(R.drawable.ic_graphic_eq), contentDescription = null, tint = color, modifier = Modifier.size(11.dp))
        Text(
            text = stringResource(if (transcribing) R.string.chat_bar_transcribing else R.string.content_overlay_status_speaking),
            style = MaterialTheme.typography.labelSmall,
            color = color,
        )
    }
}

/**
 * A message in its bubble (the iPhone's: radius 18, the text 14/10 inside), on the right when [outgoing] with
 * room on the other side, and [footer] below it (its time).
 */
@Composable
private fun MessageRow(
    outgoing: Boolean,
    color: Color,
    contentColor: Color,
    modifier: Modifier,
    footer: @Composable () -> Unit,
    border: BorderStroke? = null,
    above: @Composable () -> Unit = {},
    hasBody: Boolean = true,
    content: @Composable () -> Unit,
) {
    Column(
        modifier = modifier.fillMaxWidth().padding(start = if (outgoing) BUBBLE_GAP else 0.dp, end = if (outgoing) 0.dp else BUBBLE_GAP),
        horizontalAlignment = if (outgoing) Alignment.End else Alignment.Start,
        verticalArrangement = Arrangement.spacedBy(4.dp),
    ) {
        above()
        if (hasBody) Surface(color = color, contentColor = contentColor, shape = RoundedCornerShape(18.dp), border = border) {
            Box(modifier = Modifier.padding(horizontal = 14.dp, vertical = 10.dp)) { content() }
        }
        footer()
    }
}

/** The room a bubble leaves on its other side, as on the iPhone. */
private val BUBBLE_GAP = 60.dp

// Keep other markup literal in the user's bubble.
private val codeSpan = Regex("(?<!`)(`+)([^`\\n]+)\\1(?!`)")

internal fun promptText(text: String) = buildAnnotatedString {
    var offset = 0
    codeSpan.findAll(text).forEach { match ->
        append(text, offset, match.range.first)
        withStyle(SpanStyle(fontFamily = FontFamily.Monospace, background = Color.Black.copy(alpha = 0.2f))) {
            append(match.groupValues[2])
        }
        offset = match.range.last + 1
    }
    append(text, offset, text.length)
}

internal fun columnAlignments(separator: String) =
    separator.trim().removePrefix("|").removeSuffix("|").split('|').map {
        val cell = it.trim()
        when {
            !cell.endsWith(':') -> TextAlign.Left
            cell.startsWith(':') -> TextAlign.Center
            else -> TextAlign.Right
        }
    }

private val headings = with(MarkdownElementTypes) {
    setOf(ATX_1, ATX_2, ATX_3, ATX_4, ATX_5, ATX_6, SETEXT_1, SETEXT_2)
}

private val agentComponents = markdownComponents(
    checkbox = { MarkdownCheckBox(it.content, it.node, it.typography.text) },
    table = { model ->
        val alignments = remember(model.node, model.content) {
            val separator = model.node.children.firstOrNull { it.type == GFMTokenTypes.TABLE_SEPARATOR }
            columnAlignments(separator?.let { model.content.substring(it.startOffset, it.endOffset) }.orEmpty())
        }
        MarkdownTable(
            model.content, model.node, model.typography.table,
            headerBlock = { _, row, width, style ->
                TableCells(model.content, row, width, style.copy(fontWeight = FontWeight.Bold), alignments)
            },
            rowBlock = { _, row, width, style -> TableCells(model.content, row, width, style, alignments) },
        )
    },
)

@Composable
private fun TableCells(
    content: String,
    row: ASTNode,
    width: Dp,
    style: TextStyle,
    alignments: List<TextAlign>,
) {
    val padding = LocalMarkdownDimens.current.tableCellPadding
    Row(Modifier.widthIn(min = width), verticalAlignment = Alignment.CenterVertically) {
        row.children.filter { it.type == GFMTokenTypes.CELL }.forEachIndexed { index, cell ->
            val align = alignments.getOrNull(index) ?: TextAlign.Left
            val position = when (align) {
                TextAlign.Right -> Alignment.CenterEnd
                TextAlign.Center -> Alignment.Center
                else -> Alignment.CenterStart
            }
            Box(Modifier.padding(padding).weight(1f), contentAlignment = position) {
                if (cell.children.any { it.type == MarkdownElementTypes.IMAGE }) {
                    MarkdownElement(cell, LocalMarkdownComponents.current, content, includeSpacer = false)
                } else {
                    MarkdownTableBasicText(content, cell, style.copy(textAlign = align))
                }
            }
        }
    }
}

/** Text of the agent, without a bubble: its markdown rendered in bodyLarge, the thread's prose. */
@Composable
internal fun AssistantMessage(entry: ChatEntry.Assistant, modifier: Modifier) {
    // A zero-height loading row would invalidate a saved offset inside a long reply.
    // Keep its last measured height until the new Markdown tree is ready.
    var height by rememberSaveable(entry.id) { mutableIntStateOf(0) }
    AgentMarkdown(
        entry.text,
        modifier.fillMaxWidth().padding(vertical = 2.dp).onSizeChanged { height = it.height },
        loading = { layout -> Spacer(layout.height(with(LocalDensity.current) { height.toDp() })) },
    )
}

/**
 * The agent writes one item per line without a blank line between them, as a terminal shows it: a
 * single line break is kept, not joined into one paragraph as plain markdown would.
 */
private fun agentAnnotator(background: Color) =
    markdownAnnotator(config = markdownAnnotatorConfig(eolAsNewLine = true)) { content, node ->
        // The default renderer inserts a literal space on either side of every code span.
        if (node.type != MarkdownElementTypes.CODE_SPAN || node.children.size < 2) {
            false
        } else {
            withStyle(SpanStyle(fontFamily = FontFamily.Monospace, background = background)) {
                append(content, node.children.first().endOffset, node.children.last().startOffset)
            }
            true
        }
    }

/**
 * Text of the agent, with its markdown rendered (mikepenz's renderer): code blocks in monospace that
 * scroll sideways, lists, links (opened by `LocalUriHandler`: in a chat, a `localhost` one in the session's
 * preview), quotes and tables. Headings stay chat-sized; single line breaks are kept ([agentAnnotator]).
 */
@Composable
internal fun AgentMarkdown(
    text: String,
    modifier: Modifier = Modifier,
    lazyDocument: Boolean = false,
    noticePreview: Boolean = false,
    loading: @Composable (Modifier) -> Unit = {},
) {
    val type = MaterialTheme.typography
    val colors = markdownColor()
    Markdown(
        content = text,
        annotator = remember(colors.codeBackground) { agentAnnotator(colors.codeBackground) },
        colors = colors,
        components = agentComponents,
        loading = loading,
        success = { state, components, layout ->
            // Count visible blocks, not the parser's blank-line tokens.
            if (noticePreview) {
                Text(
                    remember(state.node, state.content) { noticePreviewText(state.node, state.content) },
                    modifier = layout, style = type.bodyLarge, color = colors.text,
                    maxLines = 4, overflow = TextOverflow.Ellipsis,
                )
            } else if (lazyDocument) {
                val nodes = remember(state.node) { state.node.children.filter { it.type != MarkdownTokenTypes.EOL } }
                LazyColumn(layout) {
                    items(nodes.size) { index ->
                        val node = nodes[index]
                        if (index > 0) Spacer(Modifier.height(if (node.type in headings) 18.dp else 10.dp))
                        MarkdownElement(node, components, state.content, includeSpacer = false)
                    }
                }
            } else Column(layout) {
                var previous = false
                state.node.children.forEach { node ->
                    if (node.type != MarkdownTokenTypes.EOL) {
                        if (previous) Spacer(Modifier.height(if (node.type in headings) 18.dp else 10.dp))
                        MarkdownElement(node, components, state.content, includeSpacer = false)
                        previous = true
                    }
                }
            }
        },
        typography = markdownTypography(
            h1 = type.titleLarge,
            h2 = type.titleMedium,
            h3 = type.titleSmall,
            h4 = type.titleSmall,
            h5 = type.titleSmall,
            h6 = type.titleSmall,
            text = type.bodyLarge,
            paragraph = type.bodyLarge,
            ordered = type.bodyLarge,
            bullet = type.bodyLarge,
            list = type.bodyLarge,
            code = type.bodySmall.monospaced,
        ),
        modifier = modifier,
    )
}

/** A message between sessions: who sent it, or who it went to. */
@Composable
internal fun PeerMessage(entry: ChatEntry.Peer, modifier: Modifier) {
    val peer = entry.peer
    val resources = LocalResources.current
    if (peer.peerKind == ChatPeerKind.Subagent && !peer.outgoing) {
        SubagentReportItem(entry.id, peer.text, modifier)
        return
    }
    if (peer.peerKind == ChatPeerKind.App) {
        AppNotice(entry.id, entry.peer, modifier)
        return
    }
    val name = chatPeerName(peer)
    Column(
        modifier = modifier.fillMaxWidth().padding(start = if (peer.outgoing) 48.dp else 0.dp, end = if (peer.outgoing) 0.dp else 48.dp),
        horizontalAlignment = if (peer.outgoing) Alignment.End else Alignment.Start,
    ) {
        Surface(color = MaterialTheme.colorScheme.secondaryContainer, shape = RoundedCornerShape(16.dp)) {
            Column(modifier = Modifier.padding(horizontal = 12.dp, vertical = 8.dp).semantics(mergeDescendants = true) {}) {
                Row(verticalAlignment = Alignment.CenterVertically) {
                    // The name goes alone («Una tarea en segundo plano», a session's name): the direction is
                    // said by the side of the bubble and the icon's description.
                    // Koe's messages wear its 🦊, live and after the engine restarts (the kind comes with the entry).
                    val direction = stringResource(if (peer.outgoing) R.string.chat_peer_to else R.string.chat_peer_from)
                    if (peer.peerKind == ChatPeerKind.Koe) {
                        KoeFox(modifier = Modifier.testTag(ChatTestTags.PEER_KOE).semantics { contentDescription = direction }, size = 16.dp)
                    } else {
                        Icon(Icons.Filled.Person, contentDescription = direction, modifier = Modifier.size(14.dp))
                    }
                    Text(
                        text = name,
                        style = MaterialTheme.typography.labelMedium,
                        modifier = Modifier.padding(start = 4.dp),
                    )
                }
                Text(text = peer.text, style = MaterialTheme.typography.bodyLarge)
            }
        }
    }
}


@Composable
internal fun AppNotice(id: String, peer: ai.koecode.koewire.ChatPeer, modifier: Modifier) {
    val colors = MaterialTheme.colorScheme
    val type = MaterialTheme.typography
    var expanded by rememberSaveable(id) { mutableStateOf(false) }
    val foldable = remember(peer.text) { canFoldNotice(peer.text) }
    Surface(
        modifier = modifier,
        color = colors.surfaceContainerLow,
        border = BorderStroke(1.dp, colors.outlineVariant),
        shape = MaterialTheme.shapes.large,
    ) {
        Column(Modifier.padding(horizontal = 12.dp, vertical = 8.dp)) {
            Row(verticalAlignment = Alignment.CenterVertically) {
                Icon(
                    Icons.Filled.ArrowUpward, contentDescription = null, tint = colors.tertiary,
                    modifier = Modifier.size(16.dp).rotate(if (peer.outgoing) 45f else 225f),
                )
                Text(
                    stringResource(if (peer.outgoing) R.string.peer_message_to else R.string.peer_message_from, chatPeerName(peer)),
                    modifier = Modifier.padding(start = 4.dp), color = colors.tertiary, style = type.labelMedium,
                )
            }
            AgentMarkdown(peer.text, Modifier.padding(top = 4.dp), noticePreview = foldable && !expanded)
            if (foldable) {
                TextButton(onClick = { expanded = !expanded }) {
                    Text(stringResource(if (expanded) R.string.peer_message_show_less else R.string.peer_message_show_more))
                }
            }
        }
    }
}

internal fun canFoldNotice(text: String): Boolean {
    if (text.asSequence().filter { it == '\n' }.take(4).count() == 4) return true
    if (text.length <= 280) return false
    return grapheme.findAll(text).take(281).count() > 280
}

private val grapheme = Regex("""\X""")

// A single paragraph lets Text truncate at a line boundary. Keep the source's list markers
// and blank lines, using the existing parse tree for emphasis rather than matching delimiters.
private fun noticePreviewText(root: ASTNode, text: String) = buildAnnotatedString {
    var offset = 0
    fun visit(node: ASTNode) {
        val width = when (node.type) {
            MarkdownElementTypes.STRONG -> 2
            MarkdownElementTypes.EMPH -> 1
            else -> {
                node.children.forEach(::visit)
                return
            }
        }
        append(text, offset, node.startOffset)
        val style = if (width == 2) SpanStyle(fontWeight = FontWeight.Bold)
            else SpanStyle(fontStyle = androidx.compose.ui.text.font.FontStyle.Italic)
        withStyle(style) { append(text, node.startOffset + width, node.endOffset - width) }
        offset = node.endOffset
    }
    visit(root)
    append(text, offset, text.length)
}
