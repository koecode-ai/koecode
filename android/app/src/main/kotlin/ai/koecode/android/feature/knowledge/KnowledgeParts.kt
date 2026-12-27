// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android.feature.knowledge

import ai.koecode.android.R
import ai.koecode.koewire.KnowledgeEntry
import ai.koecode.koewire.KnowledgeKind
import ai.koecode.ui.StatusDot
import ai.koecode.ui.theme.KcColors
import android.icu.text.RelativeDateTimeFormatter
import android.icu.text.RelativeDateTimeFormatter.AbsoluteUnit
import android.icu.text.RelativeDateTimeFormatter.Direction
import android.icu.text.RelativeDateTimeFormatter.RelativeUnit
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.material3.Icon
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.remember
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.res.painterResource
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp

/** The iPhone's orange of «Sin revisar». */
internal val UnreviewedColor = KcColors.StatusPending

/** A kind's colour, as the iPhone tints it: procedures blue, notes purple. */
internal fun kindColor(kind: KnowledgeKind): Color = if (kind == KnowledgeKind.Procedure) KcColors.Blue else KcColors.Purple

@Composable
internal fun kindLabel(kind: KnowledgeKind): String =
    stringResource(if (kind == KnowledgeKind.Procedure) R.string.knowledge_kind_procedure else R.string.knowledge_kind_note)

/** A kind's icon in its colour (procedure: a numbered list; note: a note). */
@Composable
internal fun KindIcon(kind: KnowledgeKind, modifier: Modifier = Modifier) {
    Icon(
        painter = painterResource(if (kind == KnowledgeKind.Procedure) R.drawable.ic_procedure else R.drawable.ic_note),
        contentDescription = kindLabel(kind),
        tint = kindColor(kind),
        modifier = modifier.size(20.dp),
    )
}

/** The orange dot of an entry nobody reviewed, read as «Sin revisar». */
@Composable
internal fun UnreviewedDot(modifier: Modifier = Modifier) {
    val label = stringResource(R.string.knowledge_not_reviewed)
    StatusDot(UnreviewedColor, modifier.semantics { contentDescription = label })
}

/** The tags, after a tag icon, in the accent colour. */
@Composable
internal fun TagsLine(tags: List<String>, modifier: Modifier = Modifier) {
    Row(modifier = modifier, verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(4.dp)) {
        Icon(painter = painterResource(R.drawable.ic_tag), contentDescription = null, tint = MaterialTheme.colorScheme.primary, modifier = Modifier.size(12.dp))
        Text(
            text = tags.joinToString(", "),
            style = MaterialTheme.typography.labelSmall,
            color = MaterialTheme.colorScheme.primary,
            maxLines = 1,
            overflow = TextOverflow.Ellipsis,
        )
    }
}

/** The iPhone's short name of whoever changed [entry] last: «Tú», «Koe» or the session. */
@Composable
internal fun writerName(entry: KnowledgeEntry): String = when (val writer = KnowledgeWriter.of(entry)) {
    KnowledgeWriter.User -> stringResource(R.string.knowledge_author_user)
    KnowledgeWriter.Orchestrator -> stringResource(R.string.orchestrator_session_name)
    is KnowledgeWriter.Session -> writer.name
    KnowledgeWriter.Unknown -> entry.authorSession ?: entry.author.rawValue
}

/** When [entry] changed, relative to now («hace 2 horas», «ayer»), never in the future. */
@Composable
internal fun changedWhen(entry: KnowledgeEntry): String {
    val now = remember(entry.updatedAt) { System.currentTimeMillis() }
    return remember(entry.updatedAt, now) { relativeTime(changedAt(entry, now), now) }
}

/**
 * [time] relative to [now] (not after it) in the device's language, as the iPhone's
 * `RelativeDateTimeFormatter` with named dates: «ahora», «hace 5 minutos», «ayer», «hace 3 semanas».
 */
internal fun relativeTime(time: Long, now: Long): String {
    val formatter = RelativeDateTimeFormatter.getInstance()
    val minutes = (now - time) / 60_000
    val hours = minutes / 60
    val days = hours / 24
    return when {
        minutes < 1 -> formatter.format(Direction.PLAIN, AbsoluteUnit.NOW)
        hours < 1 -> formatter.format(minutes.toDouble(), Direction.LAST, RelativeUnit.MINUTES)
        days < 1 -> formatter.format(hours.toDouble(), Direction.LAST, RelativeUnit.HOURS)
        days == 1L -> formatter.format(Direction.LAST, AbsoluteUnit.DAY)
        days < 7 -> formatter.format(days.toDouble(), Direction.LAST, RelativeUnit.DAYS)
        days < 30 -> formatter.format((days / 7).toDouble(), Direction.LAST, RelativeUnit.WEEKS)
        days < 365 -> formatter.format((days / 30).toDouble(), Direction.LAST, RelativeUnit.MONTHS)
        else -> formatter.format((days / 365).toDouble(), Direction.LAST, RelativeUnit.YEARS)
    }
}

/**
 * An entry in the list, as the iPhone's `KnowledgeEntryRow`: its kind, its title with the «Sin revisar»
 * dot, its description on one line, its tags, and who changed it and when.
 */
@Composable
internal fun KnowledgeEntryRow(entry: KnowledgeEntry, modifier: Modifier = Modifier) {
    Row(modifier = modifier, horizontalArrangement = Arrangement.spacedBy(12.dp)) {
        KindIcon(entry.kind)
        Column(modifier = Modifier.weight(1f), verticalArrangement = Arrangement.spacedBy(3.dp)) {
            Row(verticalAlignment = Alignment.CenterVertically) {
                Text(
                    text = entry.title,
                    style = MaterialTheme.typography.bodyLarge,
                    fontWeight = FontWeight.Medium,
                    maxLines = 1,
                    overflow = TextOverflow.Ellipsis,
                    modifier = Modifier.weight(1f, fill = false),
                )
                if (!entry.reviewed) {
                    Spacer(Modifier.width(8.dp))
                    UnreviewedDot()
                }
            }
            if (entry.description.isNotBlank()) {
                Text(
                    text = entry.description,
                    style = MaterialTheme.typography.bodySmall,
                    color = MaterialTheme.colorScheme.onSurfaceVariant,
                    maxLines = 1,
                    overflow = TextOverflow.Ellipsis,
                )
            }
            if (entry.tags.isNotEmpty()) TagsLine(entry.tags)
            Text(
                text = stringResource(R.string.knowledge_byline, writerName(entry), changedWhen(entry)),
                style = MaterialTheme.typography.labelSmall,
                color = MaterialTheme.colorScheme.outline,
                maxLines = 1,
                overflow = TextOverflow.Ellipsis,
            )
        }
    }
}
