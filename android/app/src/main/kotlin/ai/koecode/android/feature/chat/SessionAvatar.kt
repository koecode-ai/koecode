// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android.feature.chat

import ai.koecode.android.feature.common.AttemptArc
import ai.koecode.android.feature.common.NoticeAnchor
import ai.koecode.android.feature.common.explain
import ai.koecode.android.feature.common.label
import ai.koecode.android.feature.sessions.*
import ai.koecode.testtags.ChatTestTags
import ai.koecode.ui.KoeFox
import ai.koecode.ui.theme.SystemColor
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.runtime.Composable
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.unit.dp

@Composable
internal fun SessionAvatar(
    page: ChatPageModel,
    retry: (String) -> Unit,
    pair: (String) -> Unit,
    details: (String) -> Unit,
) {
    val notice = page.notice?.explain(page.ref.engineId, page.engineName)
    val tone = page.tone.withConnection(page.notice)
    val avatar: @Composable (Modifier) -> Unit = { trigger ->
        Box(Modifier.testTag("sessionAvatar").size(48.dp).then(trigger), contentAlignment = Alignment.Center) {
            val ring = Modifier.size(38.dp).testTag("sessionRing")
            if (tone == StatusTone.Attempt) AttemptArc(ring)
            else Box(ring.border(2.dp, tone.color(), CircleShape))
            Box(Modifier.size(31.dp).clip(CircleShape), contentAlignment = Alignment.Center) {
                if (page.isKoe) {
                    Box(Modifier.size(31.dp).background(SystemColor.Indigo.current), contentAlignment = Alignment.Center) {
                        KoeFox(modifier = Modifier.testTag(ChatTestTags.KOE_FOX), size = 25.dp)
                    }
                } else {
                    ProjectBadgeIcon(page.badge ?: ProjectBadge(page.name, "blue", "folder.fill", null), 31.dp)
                }
            }
        }
    }
    when {
        notice == null -> avatar(Modifier)
        notice.disconnected -> {
            val label = notice.label()
            avatar(Modifier.semantics { contentDescription = label })
        }
        else -> NoticeAnchor(notice, retry, pair, details, avatar)
    }
}
