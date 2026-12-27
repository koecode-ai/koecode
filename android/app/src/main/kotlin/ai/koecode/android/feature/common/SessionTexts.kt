// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android.feature.common

import ai.koecode.android.R
import ai.koecode.koewire.SessionBlockReason
import ai.koecode.state.SessionBlock
import ai.koecode.state.SessionPhase
import androidx.annotation.StringRes
import androidx.compose.runtime.Composable
import androidx.compose.ui.res.stringResource
import android.text.format.DateUtils

/** What a session is doing, in words (the list and the chat); [background]: a turn the engine opened, not the user's. */
@StringRes
fun phaseText(phase: SessionPhase, background: Boolean): Int = when (phase) {
    SessionPhase.Stopped -> R.string.inactive
    SessionPhase.Starting -> R.string.starting
    SessionPhase.Idle -> R.string.ready
    SessionPhase.Working -> if (background) R.string.working_in_background else R.string.processing
    SessionPhase.Compacting -> R.string.compacting_context
    SessionPhase.WaitingForBackground -> R.string.waiting_for_background_work
    SessionPhase.NeedsPermission -> R.string.attention_permission
    SessionPhase.HasQuestion -> R.string.attention_question
    SessionPhase.Blocked -> R.string.session_blocked
    SessionPhase.SeemsWaiting -> R.string.waiting_dialog_on_screen
    SessionPhase.AwaitingReply -> R.string.attention_replied
    SessionPhase.Unknown -> R.string.ready
}

/**
 * Where something comes from, as the iPhone names it: the project and the session, only the session when it is named
 * like its project (whatever the case), or whichever of them there is. Joined with « · »: «project · session».
 */
fun originNames(project: String?, session: String?): List<String> =
    if (project != null && session != null && session.equals(project, ignoreCase = true)) listOf(session) else listOfNotNull(project, session)

/** Why a session is blocked, in the app's language; null for no reason or one this app does not know. */
@StringRes
fun blockReasonText(reason: SessionBlockReason?): Int? = when (reason) {
    SessionBlockReason.StartupDialog -> R.string.block_reason_startup_dialog
    SessionBlockReason.AgentDialog -> R.string.block_reason_agent_dialog
    SessionBlockReason.UsageLimit -> R.string.block_reason_usage_limit
    SessionBlockReason.Credentials -> R.string.block_reason_credentials
    SessionBlockReason.Network -> R.string.block_reason_network
    SessionBlockReason.Service -> R.string.block_reason_service
    SessionBlockReason.AgentExited -> R.string.block_reason_agent_exited
    SessionBlockReason.MessageNotDelivered -> R.string.block_reason_message_not_delivered
    SessionBlockReason.AutoModeDenied -> R.string.block_reason_auto_mode_denied
    SessionBlockReason.PlanNeedsAttention -> R.string.block_reason_plan_needs_attention
    else -> null
}

/**
 * «Bloqueada», «Bloqueada: límite de uso», and with `retry_at` «… · disponible de nuevo: 14:30» (the list, the chat,
 * «Lo que te espera»), as on the iPhone.
 */
@Composable
fun blockText(reason: SessionBlockReason?, retryAt: Long?, now: Long = System.currentTimeMillis()): String {
    val head = blockReasonText(reason)?.let { stringResource(R.string.session_blocked_with_reason, stringResource(it)) }
        ?: stringResource(R.string.session_blocked)
    return retryAt?.takeIf { it > now }?.let {
        stringResource(R.string.session_blocked_retry, head, formatMillis(it, DateUtils.FORMAT_SHOW_TIME))
    } ?: head
}

/** [blockText] of [block]. */
@Composable
fun blockText(block: SessionBlock): String = blockText(block.reason, block.retryAt)

/** What a session is doing, in words: [phaseText], or its block with its reason when it is blocked. */
@Composable
fun sessionStatusText(phase: SessionPhase, block: SessionBlock?, background: Boolean): String =
    if (phase == SessionPhase.Blocked && block != null) blockText(block) else stringResource(phaseText(phase, background))
