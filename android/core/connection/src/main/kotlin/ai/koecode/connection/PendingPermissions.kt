// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.connection

import ai.koecode.koewire.PendingPermission
import ai.koecode.koewire.QuestionItem
import ai.koecode.koewire.QuestionRoute

/** Claude Code's tool for asking the user (`AskUserQuestion`): its prompt is answered with an option, never allowed. */
const val ASK_USER_QUESTION_TOOL = "AskUserQuestion"

/**
 * [this] prompt is a question to answer, not a permission to allow or deny: it carries its question, or
 * it is an `AskUserQuestion` whose question has not arrived yet (a host may name the tool before it sends
 * the question). Allow/Deny must never be offered for it.
 */
val PendingPermission.isQuestion: Boolean
    get() = question != null || tool == ASK_USER_QUESTION_TOOL

/**
 * [this] prompt is a question the engine routed to Koe first (`route: koe`): Koe is looking at it, the user is not
 * notified and it is not among the sessions that need the user, but it can still be answered. A question with no route
 * (an engine that does not route) or one this app does not know is the user's, as is every permission.
 */
val PendingPermission.isWithKoe: Boolean
    get() = isQuestion && route == QuestionRoute.Koe

/** Koe's note on [this] prompt (`koe_note`), its recommendation shown with the card and the notification; null when blank. */
val PendingPermission.shownKoeNote: String?
    get() = koeNote?.takeIf { it.isNotBlank() }

/** «Permitir siempre» is offered for [this] prompt, on its card and by voice: the engine offers it (`allow_always`). */
val PendingPermission.offersAllowAlways: Boolean
    get() = allowAlways

/**
 * The question being answered of [this] prompt: the one at `current_index`, or the first one when the
 * index is out of range. Null while the question has not arrived, or when it has no questions.
 */
val PendingPermission.currentQuestion: QuestionItem?
    get() = question?.let { it.questions.getOrNull(it.currentIndex.toInt()) ?: it.questions.firstOrNull() }
