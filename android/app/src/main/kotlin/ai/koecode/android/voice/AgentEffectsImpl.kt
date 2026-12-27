// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android.voice

import ai.koecode.android.common.ActionProblem
import ai.koecode.android.common.problem
import ai.koecode.connection.isQuestion
import ai.koecode.connection.offersAllowAlways
import ai.koecode.connection.log
import ai.koecode.koewire.PendingPermission
import ai.koecode.koewire.QuestionItem
import ai.koecode.koewire.VoiceOptions
import ai.koecode.state.ActionResult
import ai.koecode.state.ClientState
import ai.koecode.state.PermissionDecision
import ai.koecode.state.SessionRef
import ai.koecode.android.voice.session.VoiceSessionReader
import ai.koecode.voice.adapter.AgentEffects
import ai.koecode.voice.answer.PermissionReply
import ai.koecode.voice.answer.QuestionReply
import ai.koecode.voice.answer.SpokenAnswers
import ai.koecode.voice.fsm.VoiceController
import ai.koecode.voice.fsm.VoiceEvent
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.launch
import java.util.concurrent.Executor

/**
 * The agent half of voice (Swift's `VoiceServicesAdapter`, its agent effects, and the callbacks
 * `VoiceServicesContainer` wired to the session): what a session's voice machine asks of its session goes
 * to [agent], the [ai.koecode.state.ClientDispatcher].
 *
 * - **Sending.** The dictated phrase goes with `voice {language}`, the voice's language.
 * - **Permissions and questions.** An answer goes only to the prompt the user heard, by its `request_id`, and only
 *   while the session still waits on it; one already answered is never answered again (the chat card tapped with
 *   voice on, or the last part of a question). A spoken answer
 *   is read as `processPermissionTranscription`: «yes», «no», «always», or an option of a question by its
 *   number or label ([SpokenAnswers]). It answers the part of the question that was read, whatever part the
 *   engine is at; the machine then asks the next one ([VoiceEvent.NextQuestionPart]).
 * - **Failures** go to [report], for the chat bar's notes. A prompt whose answer the engine did not take is asked
 *   again while the session still waits on it ([answerNotTaken]), whoever gave the answer.
 *
 * Voice thread, like the controllers: an event for a machine is posted ([voice]), never sent from inside
 * its effect.
 *
 * @param refOf the session of each machine (null once it is gone).
 * @param language the voice's language as BCP 47 (`es-ES`), for `voice` and the answer words.
 * @param speak reads a text aloud outside the machine's effects (`VoiceAudioAdapter.speak`).
 */
class AgentEffectsImpl(
    private val agent: VoiceAgent,
    private val state: () -> ClientState,
    private val refOf: (VoiceController) -> SessionRef?,
    private val phrases: SpokenPhrases,
    private val language: () -> String,
    private val speak: (String) -> Unit,
    private val report: (VoiceError) -> Unit,
    private val scope: CoroutineScope,
    private val voice: Executor,
    private val logger: VoiceLogger = VoiceLogger.NONE,
) : AgentEffects {

    /** The prompt of each session already answered from here, by its identity: never answered twice. */
    private val answered = HashMap<SessionRef, String>()

    /** Part [index] of the question [requestId]. */
    private data class Part(val requestId: String, val index: Long)

    /** The part each session's question asks. It can be ahead of the session's own: the engine tells an answer later. */
    private val parts = HashMap<SessionRef, Part>()

    override fun sendToAgent(controller: VoiceController, text: String) {
        val ref = refOf(controller) ?: return
        val options = VoiceOptions(language())
        scope.launch(start = kotlinx.coroutines.CoroutineStart.UNDISPATCHED) {
            val id = agent.dictate(ref, text, options)
            if (id == null) {
                post { controller.send(VoiceEvent.PromptNotSent) }
                if (!agent.hasDraftNotice(ref)) report(VoiceError.Action(ActionProblem.Unavailable))
            } else logger.log("voice_sent", "session_id" to ref.sessionId, "message_id" to id)
        }
    }

    override fun keepDictation(controller: VoiceController, text: String) {
        val ref = refOf(controller) ?: return
        scope.launch { agent.keepDictation(ref, text) }
        logger.log("voice_dictation_kept", "session_id" to ref.sessionId)
    }

    override fun sendPermissionResponse(controller: VoiceController, granted: Boolean, always: Boolean, requestId: String?) {
        val ref = refOf(controller) ?: return
        val pending = pendingFor(ref, requestId)
        if (pending == null || answered[ref] == pending.requestId) {
            // Answered meanwhile (here, in the chat, on another device): nothing to send.
            logger.log("voice_permission_skipped", "session_id" to ref.sessionId, "granted" to granted)
            return
        }
        val decision = when {
            !granted -> PermissionDecision.Deny
            // A question's options are chosen with question.answer; «allow» does not answer it.
            pending.isQuestion -> return
            always && pending.offersAllowAlways -> PermissionDecision.AllowAlways
            else -> PermissionDecision.Allow
        }
        answered[ref] = pending.requestId
        perform(refused = { answerNotTaken(ref, controller, pending.requestId, part = null) }) {
            agent.answerPermission(ref, pending.requestId, decision)
        }
    }

    override fun processPermissionTranscription(controller: VoiceController, text: String) {
        val ref = refOf(controller) ?: return
        // The machine may hear of another prompt before the answer posted here reaches it.
        val asked = controller.context.value.pendingPermissionRequestId
        val pending = pendingFor(ref, asked)
        val index = pending?.let { partOf(ref, it) }
        val part = pending?.let { partAsked(ref, it) }
        if (pending != null && index != null && part != null) {
            if (answered[ref] == pending.requestId) {
                // Its last part was answered on the card while the user spoke.
                post { controller.send(VoiceEvent.PermissionAnswerSent(granted = true, pending.requestId)) }
                return
            }
            val labels = part.options.map { it.label }
            when (val reply = SpokenAnswers.interpretQuestion(text, labels, language(), anyAnswered = index > 0)) {
                is QuestionReply.Option -> {
                    partAnswered(controller, ref, pending, index)
                    perform(refused = { answerNotTaken(ref, controller, pending.requestId, index) }) {
                        agent.answerQuestion(ref, pending.requestId, index, reply.index.toLong())
                    }
                }
                QuestionReply.Cancel -> post { controller.send(VoiceEvent.UserRespondedPermission(granted = false, always = false, asked)) }
                QuestionReply.NotUnderstood -> speak(phrases.question(part.question, labels))
            }
            return
        }
        val allowAlways = pending?.offersAllowAlways ?: true
        when (val reply = SpokenAnswers.interpretPermission(text, language(), allowAlways)) {
            is PermissionReply.Granted -> post { controller.send(VoiceEvent.UserRespondedPermission(granted = true, always = reply.always, asked)) }
            PermissionReply.Denied -> post { controller.send(VoiceEvent.UserRespondedPermission(granted = false, always = false, asked)) }
            PermissionReply.NotUnderstood ->
                if (controller.context.value.pendingPermissionTool != null) speak(phrases.permissionNotUnderstood(allowAlways))
        }
    }

    /**
     * The chat's card already sent the answer to [ref]'s prompt [requestId]: nothing the user says answers it again.
     */
    fun permissionAnsweredByTouch(ref: SessionRef, requestId: String) {
        answered[ref] = requestId
    }

    /**
     * Part [index] of the question [requestId] was answered by touch (the chat's card; the answer is already sent). If
     * it is the one [controller] asks: as when spoken, the next part is read or, the last one, the machine moves on. What the user is
     * saying meanwhile was for that part, so it answers no other.
     */
    fun questionAnsweredByTouch(controller: VoiceController, requestId: String, index: Long) {
        val ref = refOf(controller) ?: return
        if (controller.context.value.pendingPermissionRequestId != requestId) return
        val pending = pendingFor(ref, requestId) ?: return
        if (pending.isQuestion) partAnswered(controller, ref, pending, index)
    }

    /**
     * The engine did not take the answer to [ref]'s prompt [requestId] ([part] of it, for a question's), spoken or
     * tapped: the prompt is as not answered, and if the session still waits on it, [controller], its machine, which had
     * moved on, asks it again. A machine that still holds it (the tap never moved it) goes on as it was.
     */
    fun answerNotTaken(ref: SessionRef, controller: VoiceController?, requestId: String, part: Long?) {
        if (answered[ref] == requestId) answered -= ref
        val pending = pendingFor(ref, requestId) ?: return
        // Back to the part not taken, unless the engine is past it.
        val index = maxOf(part ?: 0, pending.question?.currentIndex ?: 0)
        val wentOn = part != null && parts[ref]?.let { it.requestId == requestId && it.index > index } == true
        if (wentOn) parts[ref] = Part(requestId, index)
        when {
            controller == null -> Unit
            !controller.context.value.isWaitingPermission ->
                VoiceSessionReader.request(state().session(ref))?.let(controller::send)
            wentOn -> controller.send(VoiceEvent.NextQuestionPart(requestId))
        }
    }

    /**
     * [controller]'s session changed: if its question is at a later part than the one voice asks (answered on another
     * device), voice asks that one.
     */
    fun followQuestion(controller: VoiceController) {
        val ref = refOf(controller) ?: return
        val pending = state().session(ref)?.pendingPermission
        val index = pending?.question?.currentIndex
        if (index == null) {
            parts -= ref
            return
        }
        val at = Part(pending.requestId, index)
        val known = parts[ref]?.takeIf { it.requestId == at.requestId }
        if (known != null && known.index >= at.index) return
        parts[ref] = at
        if (known != null) controller.send(VoiceEvent.NextQuestionPart(at.requestId))
    }

    /** The part [pending], the question of [ref], asks: null when it is no question. */
    private fun partOf(ref: SessionRef, pending: PendingPermission): Long? {
        val at = pending.question?.currentIndex ?: return null
        return maxOf(at, parts[ref]?.takeIf { it.requestId == pending.requestId }?.index ?: at)
    }

    /** What the part of [partOf] asks. */
    private fun partAsked(ref: SessionRef, pending: PendingPermission): QuestionItem? =
        pending.question?.questions?.let { it.getOrNull(partOf(ref, pending)?.toInt() ?: 0) ?: it.firstOrNull() }

    /** Part [index] of [ref]'s question was answered: the next part is asked, or the question is done. */
    private fun partAnswered(controller: VoiceController, ref: SessionRef, pending: PendingPermission, index: Long) {
        // An earlier part, tapped again before its card moved on.
        if (index < (partOf(ref, pending) ?: return)) return
        val next = index + 1
        if (next < pending.question?.questions.orEmpty().size) {
            parts[ref] = Part(pending.requestId, next)
            post { controller.send(VoiceEvent.NextQuestionPart(pending.requestId)) }
        } else {
            // The last part: the question is answered, the machine moves on.
            answered[ref] = pending.requestId
            post { controller.send(VoiceEvent.PermissionAnswerSent(granted = true, pending.requestId)) }
        }
    }

    /**
     * Forgets the prompts answered from here that their session no longer waits on ([state], a new state of
     * the sessions): the same prompt asked again later (a host that starts over, a reconnection that lost
     * the answer) is answered anew instead of being taken for the one already answered.
     */
    fun forgetGone(state: ClientState) {
        answered.entries.removeAll { (ref, identity) -> state.session(ref)?.pendingPermission?.requestId != identity }
    }

    override fun cancelAgentOperation(controller: VoiceController) {
        val ref = refOf(controller) ?: return
        perform { agent.cancel(ref) }
    }

    override fun showError(controller: VoiceController, message: String) = report(VoiceError.Message(message))

    override fun permissionPrompt(controller: VoiceController, tool: String, allowAlways: Boolean): String {
        val current = refOf(controller)?.let { ref -> state().session(ref)?.pendingPermission?.let { partAsked(ref, it) } }
        return if (current != null) {
            phrases.question(current.question, current.options.map { it.label })
        } else {
            phrases.permissionPrompt(tool, allowAlways)
        }
    }

    override fun compactingMessage(controller: VoiceController): String = phrases.compacting()

    /**
     * The prompt [ref] waits on, if it is still [requestId]. Another prompt (the first one answered elsewhere and a
     * new one come) is not answered with what the user said to the first.
     */
    private fun pendingFor(ref: SessionRef, requestId: String?): PendingPermission? =
        state().session(ref)?.pendingPermission?.takeIf { it.requestId == requestId }

    /** Runs [call] off the voice thread; what went wrong is reported, and [refused] runs on the voice thread. */
    private fun perform(refused: () -> Unit = {}, call: suspend () -> ActionResult<Unit>) {
        scope.launch {
            val problem = call().problem ?: return@launch
            report(VoiceError.Action(problem))
            post(refused)
        }
    }

    private fun post(block: () -> Unit) = voice.execute(block)
}
