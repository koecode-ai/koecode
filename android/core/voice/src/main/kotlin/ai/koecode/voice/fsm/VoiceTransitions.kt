// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.voice.fsm

import ai.koecode.voice.fsm.VoiceEffect.CancelAgentOperation
import ai.koecode.voice.fsm.VoiceEffect.ConfigureVadForPermission
import ai.koecode.voice.fsm.VoiceEffect.ConfigureVadNormal
import ai.koecode.voice.fsm.VoiceEffect.InitializeServices
import ai.koecode.voice.fsm.VoiceEffect.KeepDictation
import ai.koecode.voice.fsm.VoiceEffect.MarkProcessingStarted
import ai.koecode.voice.fsm.VoiceEffect.PauseAllServices
import ai.koecode.voice.fsm.VoiceEffect.PauseVad
import ai.koecode.voice.fsm.VoiceEffect.PlayReadyTone
import ai.koecode.voice.fsm.VoiceEffect.PlaySentTone
import ai.koecode.voice.fsm.VoiceEffect.PlayToolTone
import ai.koecode.voice.fsm.VoiceEffect.ProcessPermissionTranscription
import ai.koecode.voice.fsm.VoiceEffect.ResumeVad
import ai.koecode.voice.fsm.VoiceEffect.SendPermissionResponse
import ai.koecode.voice.fsm.VoiceEffect.SendToAgent
import ai.koecode.voice.fsm.VoiceEffect.ShowError
import ai.koecode.voice.fsm.VoiceEffect.SpeakCompactingMessage
import ai.koecode.voice.fsm.VoiceEffect.SpeakPermissionPrompt
import ai.koecode.voice.fsm.VoiceEffect.SpeakResponse
import ai.koecode.voice.fsm.VoiceEffect.StartProcessingFeedback
import ai.koecode.voice.fsm.VoiceEffect.StartVad
import ai.koecode.voice.fsm.VoiceEffect.StopAllServices
import ai.koecode.voice.fsm.VoiceEffect.StopProcessingFeedback
import ai.koecode.voice.fsm.VoiceEffect.StopTts
import ai.koecode.voice.fsm.VoiceEffect.TranscribeAudio
import ai.koecode.voice.fsm.VoiceState.AwaitingPermission
import ai.koecode.voice.fsm.VoiceState.Capturing
import ai.koecode.voice.fsm.VoiceState.Inactive
import ai.koecode.voice.fsm.VoiceState.Initializing
import ai.koecode.voice.fsm.VoiceState.ListeningReady
import ai.koecode.voice.fsm.VoiceState.Speaking
import ai.koecode.voice.fsm.VoiceState.Transcribing
import ai.koecode.voice.fsm.VoiceState.WaitingForAgent

/** A context change of a transition. */
typealias VoiceContextUpdate = (VoiceContext) -> VoiceContext

/**
 * The outcome of a transition (Swift's `TransitionResult`): the new state, the effects to run in order and
 * the context change, if any. Equal by state and effects, as Swift's `==`: the context change is a
 * function and does not take part.
 */
class VoiceTransition(
    val newState: VoiceState,
    val effects: List<VoiceEffect> = emptyList(),
    val contextUpdate: VoiceContextUpdate? = null,
) {
    override fun equals(other: Any?): Boolean =
        other is VoiceTransition && newState == other.newState && effects == other.effects

    override fun hashCode(): Int = 31 * newState.hashCode() + effects.hashCode()

    override fun toString(): String = "VoiceTransition($newState, ${effects.map { it.shortName }})"
}

/**
 * The transition table of the voice state machine, translated case by case from Swift's
 * `VoiceTransitionTable` (apple/Shared/FSM): the cases keep Swift's order, which matters because the first
 * one that matches wins, and each one asks for the same effects in the same order. Swift's state blocks
 * are one function each ([baseTransition] tries the held replies, the state's, then the global ones).
 *
 * Pure: it reads no clock, thread or global state. What Swift reads from the active session and from
 * `AppState` (the mutes) comes in [VoiceSessionSnapshot].
 *
 * An answer is bound to the prompt the user heard: the permission, by its request id, or the part of the question.
 * What they said before hearing a prompt never answers it nor is lost: a dictation is kept ([KeepDictation]).
 *
 * Swift's `TransitionResult.stay` (an `.inactive` that the controller reads as "keep the state") and the
 * controller's rule that reads it are not ported: the table never uses them. A move to [Inactive] is always
 * real.
 */
object VoiceTransitions {

    /**
     * The transition for [event] in [state], or null when the event is ignored there (Swift's `nil`).
     * For [VoiceEvent.UserToggledMute], [VoiceSessionSnapshot.isMicMuted] is already the new value.
     */
    fun transition(
        state: VoiceState,
        event: VoiceEvent,
        context: VoiceContext,
        session: VoiceSessionSnapshot,
    ): VoiceTransition? {
        if (event == VoiceEvent.PermissionCleared) {
            // Keep any utterance in flight and never send a second answer.
            val clear: (VoiceContext) -> VoiceContext = {
                it.withPermission(isWaiting = false, tool = null).withProcessing(session.isProcessing)
            }
            return when {
                state != Speaking && state != AwaitingPermission -> goTo(state, ConfigureVadNormal) { clear(it) }
                session.isProcessing -> goTo(WaitingForAgent, StopTts, ConfigureVadNormal, PauseVad, StartProcessingFeedback) { clear(it) }
                else -> goTo(ListeningReady, StopTts, ConfigureVadNormal, PlayReadyTone) { clear(it) }
            }
        }
        if (event is VoiceEvent.NextQuestionPart) return Case(state, event, context, session).nextQuestionPart(event.requestId)
        val base = baseTransition(state, event, context, session)
        // Only final failures reach this event. Hold one notice through capture and playback.
        if (event == VoiceEvent.PromptNotSent && state != Inactive && !context.isSuspended &&
            !session.isSpeakerMuted && !session.isAudioInterrupted
        ) {
            return chaining(base ?: goTo(state)) { it.copy(hasUnsentNotice = true) }
        }
        val moved = base ?: return null
        // Whatever takes voice out of a prompt before its end leaves it unheard.
        val result = if (context.permissionPrompt == PermissionPrompt.Reading && moved.newState != Speaking) {
            chaining(moved) { if (it.permissionPrompt == PermissionPrompt.Reading) it.withPermissionPrompt(PermissionPrompt.Unheard) else it }
        } else {
            moved
        }

        // Held replies belong to the session and the voice run they were held in: leaving either drops
        // them (the chat keeps them).
        return when (event) {
            VoiceEvent.SessionEnded, VoiceEvent.SessionSuspended, VoiceEvent.UserDeactivatedVoice ->
                chaining(result) { it.withHeldStateReset().copy(hasUnsentNotice = false) }
            VoiceEvent.AudioInterrupted, is VoiceEvent.UserToggledSpeakerMute ->
                chaining(result) { it.copy(hasUnsentNotice = false) }
            // The user has to answer it, so the turn is no longer in the background; its reply so far is
            // superseded by the prompt.
            is VoiceEvent.AgentRequestedPermission -> chaining(result) { it.withBackgroundTurnDropped() }
            // A background turn only lives while the user keeps the floor or hears held replies. Carried
            // into a wait, its stale reply got queued later and the next user turn was taken for background.
            else ->
                if (result.newState == WaitingForAgent || result.newState == AwaitingPermission) {
                    chaining(result) { it.withBackgroundTurnDropped() }
                } else {
                    result
                }
        }
    }

    private fun chaining(result: VoiceTransition, extra: VoiceContextUpdate): VoiceTransition {
        val update = result.contextUpdate
        return VoiceTransition(result.newState, result.effects) { extra(update?.invoke(it) ?: it) }
    }

    /** Shorthand for the table's cases. */
    private fun goTo(newState: VoiceState, vararg effects: VoiceEffect, update: VoiceContextUpdate? = null) =
        VoiceTransition(newState, effects.toList(), update)

    /** What a case reads: the event in its state, the context, and the session with the mutes. */
    private class Case(
        val state: VoiceState,
        val event: VoiceEvent,
        val context: VoiceContext,
        val session: VoiceSessionSnapshot,
    ) {
        val isMicMuted: Boolean get() = session.isMicMuted
        val isSpeakerMuted: Boolean get() = session.isSpeakerMuted
    }

    /** A case that matched: its transition, or null when it ignores the event (no later case is tried). */
    @JvmInline
    private value class Matched(val transition: VoiceTransition?)

    /**
     * Swift's cases in Swift's order: the held replies, then the cases of [state] (each state's block of
     * Swift's table, in its order), then the ones for any state.
     */
    private fun baseTransition(
        state: VoiceState,
        event: VoiceEvent,
        context: VoiceContext,
        session: VoiceSessionSnapshot,
    ): VoiceTransition? {
        val case = Case(state, event, context, session)
        val matched = case.heldReplies() ?: case.ofState() ?: return case.anyState()
        return matched.transition
    }

    private fun Case.ofState(): Matched? = when (state) {
        Inactive -> inactive()
        Initializing -> initializing()
        ListeningReady -> listeningReady()
        Capturing -> capturing()
        Transcribing -> transcribing()
        WaitingForAgent -> waitingForAgent()
        Speaking -> speaking()
        AwaitingPermission -> awaitingPermission()
        VoiceState.Error -> null
    }

    /** The held replies, while the user has the floor: checked before each state's own cases. */
    private fun Case.heldReplies(): Matched? {
        val transition = when {
            event == VoiceEvent.BackgroundTurnStarted && state.userHasFloor && !context.isSuspended ->
                // A suspended controller holds nothing: its user is in another session, and on return the
                // adapter's auto-read reads the last unheard reply once. Holding as well read it twice.
                goTo(state) { it.withBackgroundTurnStarted() }

            (state == ListeningReady && event == VoiceEvent.AgentProcessingStarted && context.isBackgroundTurn) ||
                (state == Transcribing && event == VoiceEvent.AgentProcessingStarted) ->
                // A background turn never takes the mic; while transcribing, the user's own message is
                // about to go out.
                goTo(state) { it.withProcessing(true) }

            event is VoiceEvent.AgentResponseReceived && state.userHasFloor -> {
                val text = event.text
                when {
                    context.isSuspended -> goTo(state) { it.withAgentResponse(text) }
                    // Only the final reply of a background turn is read; any other reply waits until the
                    // user is quiet.
                    context.isBackgroundTurn -> goTo(state) { it.withBackgroundTurnResponse(text) }
                    else -> goTo(state) { it.withAgentResponse(text).withHeldResponse(text) }
                }
            }

            event == VoiceEvent.AgentProcessingFinished && state.userHasFloor ->
                goTo(state) {
                    val finished = it.withProcessing(false)
                    if (finished.isBackgroundTurn) finished.withBackgroundTurnEnded() else finished
                }

            state == ListeningReady && event == VoiceEvent.HeldResponsesFlushDue -> when {
                !context.hasUnsentNotice && context.heldResponses.isEmpty() -> null
                isSpeakerMuted -> goTo(ListeningReady) { it.withoutHeldResponses() }
                // ttsStartedSpeaking takes the machine to speaking; the TTS queues the replies and reads
                // them in order.
                else -> VoiceTransition(
                    ListeningReady,
                    listOfNotNull(PauseVad, VoiceEffect.SpeakUnsentNotice.takeIf { context.hasUnsentNotice }) +
                        context.heldResponses.map { SpeakResponse(it) },
                ) { it.withoutHeldResponses() }
            }

            state == ListeningReady && event is VoiceEvent.TtsFailed ->
                // The held replies' speak failed before sounding: give the mic back.
                goTo(ListeningReady, ResumeVad)

            (state == Capturing || state == Transcribing) && event == VoiceEvent.UserPromptSubmitted ->
                // A prompt that is not this dictation (one typed elsewhere, or the ack of an earlier voice
                // message the CLI took from its queue): the capture goes on.
                goTo(state) { it.withProcessing(true) }

            (state == Capturing || state == Transcribing) && event is VoiceEvent.ToolStarted -> null

            state == ListeningReady && event is VoiceEvent.ToolStarted && context.isBackgroundTurn -> null

            state == ListeningReady && event == VoiceEvent.AgentCompactingStarted && context.isBackgroundTurn ->
                goTo(ListeningReady)

            state == ListeningReady && event == VoiceEvent.AgentCompactingFinished && context.isBackgroundTurn ->
                goTo(ListeningReady)

            state == Speaking && event is VoiceEvent.AgentResponseReceived && context.isBackgroundTurn -> {
                // Reading held replies while another background turn runs.
                val text = event.text
                goTo(Speaking) { it.withBackgroundTurnResponse(text) }
            }

            state == Speaking && event == VoiceEvent.AgentProcessingFinished && context.isBackgroundTurn ->
                goTo(Speaking) { it.withProcessing(false).withBackgroundTurnEnded() }
            else -> return null
        }
        return Matched(transition)
    }

    /** Voice off. */
    private fun Case.inactive(): Matched? {
        val transition = when {
            // A suspend while initializing went inactive suspended: turning voice on starts afresh.
            event == VoiceEvent.UserActivatedVoice ->
                goTo(Initializing, InitializeServices) { it.withSuspended(false) }

            // Session ready but voice off: nothing to update, the session is read directly.
            event == VoiceEvent.SessionReady -> goTo(Inactive)

            // Mute toggles are ignored while voice is off (their buttons are not reachable).
            event == VoiceEvent.UserToggledMute || event is VoiceEvent.UserToggledSpeakerMute -> null
            else -> return null
        }
        return Matched(transition)
    }

    /** Loading the services and playing the ready tone. */
    private fun Case.initializing(): Matched? {
        val transition = when {
            // Stay and play the tone; the VAD starts when it ends (readyToneCompleted).
            event == VoiceEvent.ServicesReady -> goTo(Initializing, PlayReadyTone)

            // The tone ended: catch up with the session, the VAD started (deaf until the machine opens it).
            event == VoiceEvent.ReadyToneCompleted ->
                catchUpWithSession(
                    lead = listOf(StartVad),
                    processing = listOf(StartVad, PauseVad, StartProcessingFeedback),
                    idle = goTo(ListeningReady, StartVad, ResumeVad),
                )

            event is VoiceEvent.InitializationFailed -> {
                val error = event.error
                goTo(VoiceState.Error, ShowError(error))
            }

            event == VoiceEvent.UserDeactivatedVoice -> goTo(Inactive, StopAllServices)

            // The mute is already in the snapshot. No effects while initializing (the VAD is not active yet).
            event == VoiceEvent.UserToggledMute -> goTo(Initializing)

            // Suspended while initializing: go inactive so the (async) ready tone does not move the state on.
            // The adapter records whether voice was on before the suspend, so handing voice over still works.
            event == VoiceEvent.SessionSuspended -> goTo(Inactive) { it.withSuspended(true) }

            event == VoiceEvent.SessionResumed -> goTo(Initializing) { it.withSuspended(false) }
            else -> return null
        }
        return Matched(transition)
    }

    /** Listening, the VAD open. */
    private fun Case.listeningReady(): Matched? {
        val transition = when {
            // For when listeningReady is reached with a tone pending.
            event == VoiceEvent.ReadyToneCompleted -> goTo(ListeningReady, StartVad, ResumeVad)

            event == VoiceEvent.SpeechStarted -> goTo(Capturing) { it.withUtterance(isAnswer = false) }

            // The snapshot already has the new mute.
            event == VoiceEvent.UserToggledMute ->
                if (isMicMuted) goTo(ListeningReady, PauseVad) else goTo(ListeningReady, ResumeVad)

            event == VoiceEvent.UserDeactivatedVoice -> goTo(Inactive, StopAllServices)

            // The agent started: pause the VAD and start watching the silence.
            event == VoiceEvent.AgentProcessingStarted ->
                goTo(WaitingForAgent, PauseVad, MarkProcessingStarted, StartProcessingFeedback) { it.withNewTurn() }

            // TTS started without going through waitingForAgent (the auto-read when coming back to a session
            // with an unheard reply). Without it the mic stayed open capturing the TTS itself and the UI
            // offered no skip.
            event == VoiceEvent.TtsStartedSpeaking -> goTo(Speaking, PauseVad)

            event is VoiceEvent.AgentRequestedPermission ->
                permissionRequested(event, lead = listOf(PauseVad), unspoken = listOf(ConfigureVadForPermission))

            event == VoiceEvent.AgentCompactingStarted ->
                VoiceTransition(
                    WaitingForAgent,
                    listOfNotNull(PauseVad, if (isSpeakerMuted) null else SpeakCompactingMessage),
                )

            // The session ended (a clear): voice stays on for the new session, which may come at once.
            event == VoiceEvent.SessionEnded ->
                goTo(ListeningReady) { it.withProcessing(false).withAgentResponse(null) }

            event == VoiceEvent.SessionSuspended ->
                goTo(ListeningReady, PauseVad) { it.withSuspended(true) }

            // Resumed: catch up with the session.
            event == VoiceEvent.SessionResumed ->
                catchUpWithSession(
                    processing = listOf(PauseVad, StartProcessingFeedback),
                    idle = goTo(ListeningReady, PlayReadyTone, ResumeVad) { it.withSuspended(false) },
                    extra = { it.withSuspended(false) },
                )
            else -> return null
        }
        return Matched(transition)
    }

    /** An utterance under way. */
    private fun Case.capturing(): Matched? {
        val transition = when {
            event is VoiceEvent.SpeechEnded -> goTo(Transcribing, PauseVad, TranscribeAudio(event.audio))

            // The speech was dropped (too short, or our own audio started under it): no speechEnded will
            // come. Listen again, silently, with the VAD still open; a permission prompt the dictation held
            // back is read now, one already read is listened for again.
            event == VoiceEvent.SpeechDiscarded -> when {
                !context.isWaitingPermission -> goTo(ListeningReady)
                context.permissionPrompt == PermissionPrompt.Heard -> goTo(AwaitingPermission)
                else -> askHeldPermission()
            }

            // Muted while capturing: drop the capture and pause the VAD; a permission it held back is read.
            event == VoiceEvent.UserToggledMute -> utteranceDropped()

            event == VoiceEvent.UserDeactivatedVoice -> goTo(Inactive, StopAllServices)

            // Cancel the capture; the VAD resumes when the tone ends. A pending permission is denied if it was heard.
            event == VoiceEvent.UserCancelled -> cancelledWhileTalking()

            // A permission asked mid-utterance: keep it without cutting the capture. When it ends
            // (speechEnded → transcribing → transcriptionCompleted) the prompt is read: the text is no answer to
            // something the user had not heard, and stays in the text field. Dropping the permission would leave
            // the agent waiting forever.
            event is VoiceEvent.AgentRequestedPermission ->
                permissionHeldDuringDictation(event.tool)

            // Suspended while capturing: the audio is lost when the VAD pauses; back to listeningReady.
            event == VoiceEvent.SessionSuspended ->
                goTo(ListeningReady, PauseVad) { it.withSuspended(true) }

            // A clear mid-dictation: the CLI session dies and is reborn with another id. Without this the
            // capture kept pointing at the dead session and the transcription landed on the new one's
            // start. Same as the suspension: drop it and listen again.
            event == VoiceEvent.SessionEnded -> goTo(ListeningReady, PauseVad)

            // The agent started (a prompt typed in the terminal) while the user dictates. Explicit decision:
            // the capture goes on, and the CLI queues the prompt this transcription produces.
            event == VoiceEvent.AgentProcessingStarted -> goTo(Capturing) { it.withProcessing(true) }

            // A TTS started outside the machine while the user speaks (the auto-read timer firing just as the
            // user starts). The user has the floor: silence it and keep the capture; the text stays in the
            // chat. Letting it play would also feed it to the VAD.
            event == VoiceEvent.TtsStartedSpeaking -> goTo(Capturing, StopTts)
            else -> return null
        }
        return Matched(transition)
    }

    /** Its transcription under way. */
    private fun Case.transcribing(): Matched? {
        val transition = when {
            // Escape during a (maybe stuck) transcription: same as while capturing.
            event == VoiceEvent.UserCancelled -> cancelledWhileTalking()

            // A permission asked while transcribing: keep it without stopping. On transcriptionCompleted the
            // prompt is read, as while capturing.
            event is VoiceEvent.AgentRequestedPermission ->
                permissionHeldDuringDictation(event.tool)

            // The answer to a prompt that is gone (another device answered it) answers nothing and is no message
            // either.
            (event is VoiceEvent.TranscriptionCompleted || event is VoiceEvent.TranscriptionFailed) &&
                context.isAnsweringPrompt && !context.isWaitingPermission ->
                if (session.isProcessing) goTo(WaitingForAgent, StartProcessingFeedback) else goTo(ListeningReady, PlayReadyTone)

            (event is VoiceEvent.TranscriptionCompleted || event is VoiceEvent.TranscriptionFailed) &&
                context.mutedDuringTranscription && context.isAnsweringPrompt ->
                utteranceDropped(if (isMicMuted) emptyList() else listOf(ResumeVad))

            event is VoiceEvent.TranscriptionCompleted -> {
                val text = event.text
                if (context.isWaitingPermission && context.permissionPrompt != PermissionPrompt.Heard) {
                    // Said before the prompt was heard, so it is no answer to it. A dictation is kept; the
                    // answer to a prompt that this one replaced has nothing left to say.
                    askHeldPermission(if (context.isAnsweringPrompt) emptyList() else listOf(KeepDictation(text)))
                } else if (context.isWaitingPermission) {
                    // Waiting for a permission answer: take it as one.
                    goTo(AwaitingPermission, ProcessPermissionTranscription(text))
                } else if (context.mutedDuringTranscription || session.hasPendingRequest) {
                    // A request voice does not ask, as one Koe has, waits all the same.
                    goTo(ListeningReady, KeepDictation(text), PlayReadyTone)
                } else {
                    // Send it to the agent. The new message supersedes the held replies: read after its answer
                    // they were stale (the chat keeps them).
                    goTo(WaitingForAgent, PlaySentTone, SendToAgent(text), StartProcessingFeedback) {
                        it.withNewTurn().withHeldStateReset()
                    }
                }
            }

            event is VoiceEvent.TranscriptionFailed -> {
                val error = event.error
                if (context.isWaitingPermission && context.permissionPrompt != PermissionPrompt.Heard) {
                    askHeldPermission()
                } else if (context.isWaitingPermission) {
                    // A pending permission: same path as an unintelligible answer.
                    goTo(AwaitingPermission, ProcessPermissionTranscription(""))
                } else {
                    // Listen again; the VAD resumes when the tone ends (readyToneCompleted).
                    goTo(ListeningReady, PlayReadyTone, ShowError(error))
                }
            }

            event == VoiceEvent.UserDeactivatedVoice -> goTo(Inactive, StopAllServices)

            // The VAD is already paused. Unmuting cannot authorize sending this utterance.
            event == VoiceEvent.UserToggledMute -> goTo(Transcribing) { it.copy(mutedDuringTranscription = true) }

            // Self-loop: the transcription goes on and is used on return.
            event == VoiceEvent.SessionSuspended -> goTo(Transcribing) { it.withSuspended(true) }

            event == VoiceEvent.SessionResumed -> goTo(Transcribing) { it.withSuspended(false) }
            else -> return null
        }
        return Matched(transition)
    }

    /** The agent working on what was sent. */
    private fun Case.waitingForAgent(): Matched? {
        val transition = when {
            event is VoiceEvent.AgentResponseReceived -> {
                val text = event.text
                when {
                    // Speaker muted and the agent done: back to listening.
                    isSpeakerMuted && !context.isAgentProcessing ->
                        goTo(ListeningReady, StopProcessingFeedback, ConfigureVadNormal, PlayReadyTone) {
                            it.withAgentResponse(text).withProcessing(false)
                        }
                    // Speaker muted and the agent still working: keep waiting.
                    isSpeakerMuted -> goTo(WaitingForAgent) { it.withAgentResponse(text) }
                    // Ask to speak, but stay until the TTS actually sounds.
                    else -> goTo(WaitingForAgent, SpeakResponse(text)) {
                        it.withAgentResponse(text).withAwaitingTtsStart(true)
                    }
                }
            }

            // The TTS actually started: stop the processing feedback.
            event == VoiceEvent.TtsStartedSpeaking ->
                goTo(Speaking, StopProcessingFeedback) { it.withAwaitingTtsStart(false) }

            event == VoiceEvent.AgentProcessingFinished -> when {
                // procEnd came before agent.response (HTTP vs file I/O timing): keep waiting for the reply.
                context.lastAgentResponse == null -> goTo(WaitingForAgent, StopProcessingFeedback) { it.withProcessing(false) }
                // A speakResponse was asked for and its ttsStartedSpeaking has not come (synthesis under way
                // or the event queued). The tone here sounded as the message landed in the chat, with the
                // agent still to speak. The TTS cycle (started → finished, or ttsFailed) closes the turn.
                context.isAwaitingTtsStart -> goTo(WaitingForAgent, StopProcessingFeedback) { it.withProcessing(false) }
                // The reply is in: listen; the VAD resumes when the tone ends.
                else -> goTo(ListeningReady, StopProcessingFeedback, PlayReadyTone) { it.withProcessing(false) }
            }

            // The prompt waited on will never reach the agent (refused, or given up by the outbox): no turn
            // and no reply come for it, so the user has the floor again. A reply already being voiced closes
            // the turn through the TTS cycle.
            event == VoiceEvent.PromptNotSent ->
                if (context.isAwaitingTtsStart) {
                    null
                } else {
                    goTo(ListeningReady, StopProcessingFeedback, ConfigureVadNormal, PlayReadyTone) { it.withProcessing(false) }
                }

            event is VoiceEvent.AgentRequestedPermission ->
                permissionRequested(
                    event,
                    lead = listOf(StopProcessingFeedback),
                    unspoken = listOf(StopProcessingFeedback, ConfigureVadForPermission, ResumeVad),
                )

            event == VoiceEvent.AgentCompactingStarted ->
                VoiceTransition(
                    WaitingForAgent,
                    if (isSpeakerMuted) emptyList() else listOf(SpeakCompactingMessage),
                )

            event == VoiceEvent.AgentCompactingFinished ->
                goTo(WaitingForAgent)

            event == VoiceEvent.UserDeactivatedVoice ->
                goTo(Inactive, StopProcessingFeedback, StopAllServices)

            // The VAD resumes when the tone ends (readyToneCompleted).
            event == VoiceEvent.UserCancelled ->
                goTo(ListeningReady, StopProcessingFeedback, CancelAgentOperation, PlayReadyTone) { it.withProcessing(false) }

            // The snapshot already has the new mute; the agent goes on.
            event == VoiceEvent.UserToggledMute -> goTo(WaitingForAgent)

            // The session ended while waiting (a "continue with clear" in plan mode): listeningReady, not
            // inactive, so voice stays on for the new session, which may come at once.
            event == VoiceEvent.SessionEnded ->
                goTo(ListeningReady, StopProcessingFeedback, ConfigureVadNormal, PlayReadyTone) {
                    it.withProcessing(false).withAgentResponse(null)
                }

            // Self-loop: pause the feedback but keep the state for the return.
            event == VoiceEvent.SessionSuspended ->
                goTo(WaitingForAgent, StopProcessingFeedback, PauseVad) { it.withSuspended(true) }

            // Catch up with the session: still working, keep waiting; done, listen.
            event == VoiceEvent.SessionResumed ->
                catchUpWithSession(
                    lead = listOf(StopProcessingFeedback),
                    processing = listOf(StartProcessingFeedback),
                    idle = goTo(ListeningReady, StopProcessingFeedback, ConfigureVadNormal, PlayReadyTone) {
                        it.withSuspended(false).withProcessing(false)
                    },
                    extra = { it.withSuspended(false) },
                )

            // speakResponse failed before sounding: ttsStartedSpeaking will never come. If the agent is done,
            // listen again.
            event is VoiceEvent.TtsFailed ->
                if (context.isAgentProcessing) {
                    goTo(WaitingForAgent) { it.withAwaitingTtsStart(false) }
                } else {
                    goTo(ListeningReady, StopProcessingFeedback, PlayReadyTone) { it.withAwaitingTtsStart(false) }
                }
            else -> return null
        }
        return Matched(transition)
    }

    /** The TTS reading a reply or a permission prompt (or the ready tone after it). */
    private fun Case.speaking(): Matched? {
        val transition = when {
            event == VoiceEvent.TtsFinishedSpeaking -> speakingFinished(context, session)

            event == VoiceEvent.TtsCut || event is VoiceEvent.TtsFailed -> speechCut()

            // A new chunk started sounding while already speaking (a multi-message reply queued during the
            // ready tone). Re-anchor the gating: pauseVAD is idempotent and makes sure a resumeVAD slipped in
            // by an unexpected path does not leave the mic open with the TTS sounding.
            event == VoiceEvent.TtsStartedSpeaking -> goTo(Speaking, PauseVad)

            // The ready tone ended: now open the VAD and go where we belong.
            event == VoiceEvent.ReadyToneCompleted ->
                if (context.isWaitingPermission) {
                    goTo(AwaitingPermission, ConfigureVadForPermission, ResumeVad)
                } else {
                    goTo(ListeningReady, ConfigureVadNormal, ResumeVad)
                }

            event == VoiceEvent.UserSkippedTts -> when {
                // What was cut was a reply: the permission has yet to be read.
                context.isWaitingPermission && context.permissionPrompt == PermissionPrompt.Unheard -> askHeldPermission(listOf(StopTts))
                // A pending permission: awaitingPermission.
                context.isWaitingPermission -> backToPendingPermission(context)
                // The agent still working: wait for more replies.
                session.isProcessing && !context.isBackgroundTurn ->
                    goTo(WaitingForAgent, StopTts, PauseVad, StartProcessingFeedback)
                // The VAD resumes when the tone ends (readyToneCompleted).
                else -> goTo(ListeningReady, StopTts, PlayReadyTone)
            }

            event == VoiceEvent.UserDeactivatedVoice -> goTo(Inactive, StopTts, StopAllServices)

            // The snapshot already has the new mute; the TTS goes on.
            event == VoiceEvent.UserToggledMute -> goTo(Speaking)

            event is VoiceEvent.AgentRequestedPermission ->
                if (context.isWaitingPermission) {
                    // A permission already pending: ignore (the dispatcher queued it).
                    goTo(Speaking)
                } else {
                    // Do not cut the TTS: keep the permission; ttsFinishedSpeaking deals with it.
                    val tool = event.tool
                    val requestId = session.pendingPermissionRequestId
                    val toolUseId = session.pendingPermissionToolUseId
                    goTo(Speaking) { it.withPermission(isWaiting = true, tool = tool, requestId = requestId, toolUseId = toolUseId) }
                }

            // Answered from the UI while the prompt is read: cut the TTS and send the answer.
            event is VoiceEvent.UserRespondedPermission -> permissionAnswered(event.granted, event.requestId) {
                SendPermissionResponse(event.granted, event.always, event.requestId)
            }

            event is VoiceEvent.PermissionAnswerSent -> permissionAnswered(event.granted, event.requestId)

            // The agent finished while the TTS still speaks.
            event == VoiceEvent.AgentProcessingFinished -> goTo(Speaking) { it.withProcessing(false) }

            // A new reply while speaking: queue it in the TTS (or, speaker muted, just remember it).
            event is VoiceEvent.AgentResponseReceived -> {
                val text = event.text
                if (isSpeakerMuted) {
                    goTo(Speaking) { it.withAgentResponse(text) }
                } else {
                    goTo(Speaking, SpeakResponse(text)) { it.withAgentResponse(text) }
                }
            }

            // The session ended while speaking (a "continue with clear" in plan mode): stop the TTS, drop the
            // permission and listen (not inactive, so voice stays on for the new session).
            event == VoiceEvent.SessionEnded ->
                goTo(ListeningReady, StopTts, ConfigureVadNormal, PlayReadyTone) {
                    it.withPermission(isWaiting = false, tool = null).withProcessing(false).withAgentResponse(null)
                }

            // Suspended while speaking: stop the TTS and move on (no point speaking with the TTS stopped).
            event == VoiceEvent.SessionSuspended -> {
                val target = when {
                    context.isWaitingPermission -> AwaitingPermission
                    context.isAgentProcessing -> WaitingForAgent
                    else -> ListeningReady
                }
                goTo(target, StopTts, PauseVad) { it.withSuspended(true) }
            }

            // Should not happen (sessionSuspended takes the machine out of speaking); just in case, listen.
            event == VoiceEvent.SessionResumed ->
                goTo(ListeningReady, PlayReadyTone) { it.withSuspended(false) }

            event is VoiceEvent.ToolFinished ->
                if (context.isWaitingPermission && finishedToolIsPending(event, context)) {
                    permissionAnsweredFromTerminal()
                } else {
                    // A parallel tool, or no permission pending: ignore.
                    goTo(state)
                }
            else -> return null
        }
        return Matched(transition)
    }

    /** A permission prompt read, its answer awaited. */
    private fun Case.awaitingPermission(): Matched? {
        val transition = when {
            event is VoiceEvent.UserRespondedPermission -> permissionAnswered(event.granted, event.requestId) {
                SendPermissionResponse(event.granted, event.always, event.requestId)
            }

            event is VoiceEvent.PermissionAnswerSent -> permissionAnswered(event.granted, event.requestId)

            // The user started speaking the answer: stop the TTS if it was repeating the question.
            event == VoiceEvent.SpeechStarted ->
                goTo(Capturing, StopTts) { it.withUtterance(isAnswer = it.permissionPrompt == PermissionPrompt.Heard) }

            event == VoiceEvent.UserDeactivatedVoice -> goTo(Inactive, StopTts, StopAllServices)

            // Cancelling denies the permission; the VAD resumes when the tone ends.
            event == VoiceEvent.UserCancelled ->
                goTo(ListeningReady, StopTts, ConfigureVadNormal, SendPermissionResponse(granted = false, always = false, context.pendingPermissionRequestId), PlayReadyTone) {
                    it.withPermission(isWaiting = false, tool = null)
                }

            // A repeat blocked by a call is due when audio returns.
            // No audio started, so there is no echo to wait out.
            event is VoiceEvent.TtsFailed ->
                if (session.isAudioInterrupted) askHeldPermission() else goTo(AwaitingPermission, ResumeVad)

            // The prompt was read: play the tone; the VAD opens when it ends, so it does not take the TTS's
            // echo for the user.
            event == VoiceEvent.TtsFinishedSpeaking || event == VoiceEvent.TtsCut -> goTo(AwaitingPermission, PlayReadyTone)

            // The tone ended: now listen for the answer.
            event == VoiceEvent.ReadyToneCompleted -> goTo(AwaitingPermission, ResumeVad)

            // The TTS started (the next AskUserQuestion question, a repeated prompt): speaking pauses the VAD
            // against the echo; its ttsFinishedSpeaking comes back here through the ready tone.
            event == VoiceEvent.TtsStartedSpeaking -> goTo(Speaking, PauseVad)

            // The agent started on something else (answered in the terminal), or a prompt was sent from the
            // terminal (answered by keyboard).
            (event == VoiceEvent.AgentProcessingStarted || event == VoiceEvent.UserPromptSubmitted) ->
                goTo(WaitingForAgent, StopTts, ConfigureVadNormal, PauseVad, StartProcessingFeedback) {
                    it.withPermission(isWaiting = false, tool = null).withNewTurn()
                }

            // Denied from the terminal (escape): the agent stopped.
            event == VoiceEvent.AgentProcessingFinished ->
                goTo(ListeningReady, StopTts, ConfigureVadNormal, PlayReadyTone) { it.withPermission(isWaiting = false, tool = null) }

            event is VoiceEvent.ToolFinished ->
                if (finishedToolIsPending(event, context)) {
                    permissionAnsweredFromTerminal()
                } else {
                    // A parallel tool: self-loop.
                    goTo(AwaitingPermission)
                }

            // The snapshot already has the new mute: pause the VAD (the permission stays pending) or resume
            // it to hear the answer.
            event == VoiceEvent.UserToggledMute ->
                if (isMicMuted) goTo(AwaitingPermission, PauseVad) else goTo(AwaitingPermission, ResumeVad)

            // The session ended while waiting for the answer (a "continue with clear" in plan mode): drop the
            // permission and listen (not inactive); the new session may come at once with sessionReady.
            event == VoiceEvent.SessionEnded ->
                goTo(ListeningReady, StopTts, StopProcessingFeedback, ConfigureVadNormal, PlayReadyTone) {
                    it.withPermission(isWaiting = false, tool = null).withProcessing(false).withAgentResponse(null)
                }

            // Self-loop: pause the services but keep the state and the permission.
            event == VoiceEvent.SessionSuspended ->
                goTo(AwaitingPermission, StopTts, PauseVad) { it.withSuspended(true) }

            // Resumed: the prompt is read, also one that came or was cut short while the user was away, so their
            // first answer counts.
            event == VoiceEvent.SessionResumed ->
                Case(state, event, context.withSuspended(false), session).askHeldPermission().let { asked ->
                    chaining(asked) { it.withSuspended(false) }
                }
            else -> return null
        }
        return Matched(transition)
    }

    /** The cases for any state (Swift's global ones), after the state's own. */
    @Suppress("CyclomaticComplexMethod")
    private fun Case.anyState(): VoiceTransition? =
        when {
            // ============================================================
            // AUDIO INTERRUPTION (any active state)
            // ============================================================

            // Another app took the mic, or the capture died silently. A capture in progress is lost.
            state == ListeningReady && event == VoiceEvent.AudioInterrupted -> goTo(ListeningReady, PauseVad)

            state == Capturing && event == VoiceEvent.AudioInterrupted -> utteranceDropped()

            // A prompt cut halfway was not heard: it is read whole once the audio is back.
            state == Speaking && context.permissionPrompt == PermissionPrompt.Reading && session.isAudioInterrupted && event == VoiceEvent.AudioInterrupted ->
                askHeldPermission(listOf(StopTts))

            // Self-loop: the VAD is already paused or does not apply.
            state in INTERRUPTIBLE_IN_PLACE && event == VoiceEvent.AudioInterrupted ->
                goTo(state)

            // The mic is back. Restarting the audio destroyed an utterance in progress: no point waiting in
            // capturing for a speechEnded that will not come; listen afresh, for the answer if a permission is
            // pending.
            state == Capturing && context.isWaitingPermission && event == VoiceEvent.AudioRecovered ->
                utteranceDropped(listOf(ResumeVad))

            (state == ListeningReady || state == Capturing) && event == VoiceEvent.AudioRecovered ->
                goTo(ListeningReady, PlayReadyTone, ResumeVad)

            // A pending permission: read if the user has not heard it, else resume the VAD to hear the answer.
            state == AwaitingPermission && event == VoiceEvent.AudioRecovered ->
                if (context.permissionPrompt == PermissionPrompt.Heard) goTo(AwaitingPermission, ResumeVad) else askHeldPermission()

            // Self-loop: the VAD resumes when the machine needs it.
            state in RECOVERABLE_IN_PLACE && event == VoiceEvent.AudioRecovered ->
                goTo(state)

            // Recovery failed for good (retries exhausted, or the mic held by another app): error, so the UI
            // shows it and the user can retry. Staying "listening" would leave a dead mic.
            event is VoiceEvent.AudioRecoveryFailed ->
                if (state == Inactive || state == VoiceState.Error) {
                    null
                } else {
                    val reason = event.reason
                    goTo(VoiceState.Error, StopProcessingFeedback, PauseAllServices, ShowError(reason))
                }

            // ============================================================
            // MIC MUTE (global toggle, like the speaker mute)
            // ============================================================
            // The mute lives in the snapshot, not in the context. The states with an active VAD are dealt
            // with above (listeningReady, capturing, awaitingPermission); the rest self-loop with no effects.

            event == VoiceEvent.UserToggledMute -> goTo(state)

            // ============================================================
            // ERROR
            // ============================================================

            // Retry straight from the error (one tap on the voice button initializes the services again).
            state == VoiceState.Error && event == VoiceEvent.UserActivatedVoice ->
                goTo(Initializing, InitializeServices)

            // An audio error only paused the services (models kept for a retry): turning voice off frees them.
            state == VoiceState.Error && event == VoiceEvent.UserDeactivatedVoice ->
                goTo(Inactive, StopAllServices)

            // ============================================================
            // SPEAKER MUTE (any active state)
            // ============================================================

            // Muting the speaker while the TTS speaks: stop it and move on. The mute is already in the
            // snapshot; here only the effects and the transition.
            state == Speaking && event is VoiceEvent.UserToggledSpeakerMute && event.muted -> when {
                context.isWaitingPermission -> backToPendingPermission(context)
                context.isAgentProcessing && !context.isBackgroundTurn ->
                    goTo(WaitingForAgent, StopTts, ConfigureVadNormal, PauseVad)
                else -> goTo(ListeningReady, StopTts, ConfigureVadNormal, PlayReadyTone)
            }

            // Anywhere else the speaker mute changes nothing: the snapshot has it and nobody else reacts.
            event is VoiceEvent.UserToggledSpeakerMute -> goTo(state)

            // ============================================================
            // TOOL STARTED (global, for the tool tone)
            // ============================================================

            // No tones while voice is off.
            state == Inactive && event is VoiceEvent.ToolStarted -> null

            // A tool started while waiting (or while speaking an intermediate reply): forget the last reply so
            // procEnd knows a final one may still come after the tool.
            (state == WaitingForAgent || state == Speaking) && event is VoiceEvent.ToolStarted ->
                goTo(state, PlayToolTone) { it.withAgentResponse(null) }

            event is VoiceEvent.ToolStarted -> goTo(state, PlayToolTone)

            // ============================================================
            // USER PROMPT SUBMITTED (global, except inactive)
            // ============================================================

            // Ignored while voice is off, so sending text from the desktop does not turn voice back on.
            state == Inactive && event == VoiceEvent.UserPromptSubmitted -> null

            // A prompt was sent: pause the VAD and stop the TTS if speaking. Like a sent dictation, it
            // supersedes the held replies.
            event == VoiceEvent.UserPromptSubmitted -> {
                val sent = listOf(PauseVad, StartProcessingFeedback)
                VoiceTransition(WaitingForAgent, if (state == Speaking) listOf(StopTts) + sent else sent) {
                    it.withNewTurn().withHeldStateReset()
                }
            }

            // Not handled in this state: ignore.
            else -> null
        }

    /** States [VoiceEvent.AudioInterrupted] leaves as they are. */
    private val INTERRUPTIBLE_IN_PLACE = setOf(Initializing, Transcribing, WaitingForAgent, Speaking, AwaitingPermission)

    /** States [VoiceEvent.AudioRecovered] leaves as they are. */
    private val RECOVERABLE_IN_PLACE = setOf(Initializing, Transcribing, WaitingForAgent, Speaking)

    /** The tool of the session's pending permission, when it has one (Swift's `isWaitingPermission, let tool`). */
    private val VoiceSessionSnapshot.pendingTool: String?
        get() = if (isWaitingPermission) pendingPermissionTool else null

    /**
     * Reads the prompt of the permission for [tool] after [lead]; its end leads to awaitingPermission. While a call or
     * another app has the audio it waits there, unheard, until [VoiceEvent.AudioRecovered].
     */
    private fun speakPermissionPrompt(
        session: VoiceSessionSnapshot,
        tool: String,
        requestId: String?,
        toolUseId: String?,
        allowAlways: Boolean,
        lead: List<VoiceEffect> = emptyList(),
        extra: VoiceContextUpdate = { it },
    ): VoiceTransition {
        fun asked(prompt: PermissionPrompt): VoiceContextUpdate = {
            extra(it).withPermission(isWaiting = true, tool = tool, requestId = requestId, toolUseId = toolUseId, prompt = prompt)
        }
        if (session.isAudioInterrupted) {
            return VoiceTransition(AwaitingPermission, lead + ConfigureVadForPermission, asked(PermissionPrompt.Unheard))
        }
        return VoiceTransition(
            Speaking,
            lead + listOf(ConfigureVadForPermission, SpeakPermissionPrompt(tool, allowAlways)),
            asked(PermissionPrompt.Reading),
        )
    }

    /**
     * Catching up with the session after the machine was away from it (the ready tone, a suspend): its
     * pending permission is read after [lead]; with the agent working, [processing] and wait for it;
     * otherwise [idle]. [extra] is the caller's own context change, applied first.
     */
    private fun Case.catchUpWithSession(
        lead: List<VoiceEffect> = emptyList(),
        processing: List<VoiceEffect>,
        idle: VoiceTransition,
        extra: VoiceContextUpdate = { it },
    ): VoiceTransition {
        val tool = session.pendingTool
        return when {
            tool != null ->
                speakPermissionPrompt(session, tool, session.pendingPermissionRequestId, session.pendingPermissionToolUseId, session.pendingPermissionAllowAlways, lead, extra)
            // The user does not get the floor while the agent works.
            session.isProcessing -> VoiceTransition(WaitingForAgent, processing) { extra(it).withProcessing(true) }
            else -> idle
        }
    }

    /**
     * `listeningReady`/`waitingForAgent` + `agentRequestedPermission`: its prompt is read after [lead]; with
     * the speaker muted or the session suspended there is nothing to say, so [unspoken] and straight to
     * awaitingPermission. A permission already pending ignores it (the dispatcher queued it).
     */
    private fun Case.permissionRequested(
        event: VoiceEvent.AgentRequestedPermission,
        lead: List<VoiceEffect>,
        unspoken: List<VoiceEffect>,
    ): VoiceTransition {
        val requestId = session.pendingPermissionRequestId
        val toolUseId = session.pendingPermissionToolUseId
        return when {
            context.isWaitingPermission -> goTo(state)
            isSpeakerMuted || context.isSuspended -> {
                val prompt = if (context.isSuspended) PermissionPrompt.Unheard else PermissionPrompt.Heard
                VoiceTransition(AwaitingPermission, unspoken) {
                    it.withPermission(isWaiting = true, tool = event.tool, requestId = requestId, toolUseId = toolUseId, prompt = prompt)
                }
            }
            else -> speakPermissionPrompt(session, event.tool, requestId, toolUseId, event.allowAlways, lead)
        }
    }

    /**
     * A permission pending that the user has not heard yet, once they are not talking: its prompt is read, or, with the
     * speaker muted or the session suspended, its answer is listened for. [first] goes before;
     * the pause drops what is left of the utterance.
     */
    private fun Case.askHeldPermission(first: List<VoiceEffect> = emptyList()): VoiceTransition {
        val requestId = context.pendingPermissionRequestId
        val toolUseId = context.pendingPermissionToolUseId
        val tool = context.pendingPermissionTool.orEmpty()
        if (isSpeakerMuted || context.isSuspended) {
            val prompt = if (context.isSuspended) PermissionPrompt.Unheard else PermissionPrompt.Heard
            return VoiceTransition(AwaitingPermission, first + listOf(PauseVad, ConfigureVadForPermission, ResumeVad)) {
                it.withPermission(isWaiting = true, tool = tool, requestId = requestId, toolUseId = toolUseId, prompt = prompt)
            }
        }
        return speakPermissionPrompt(session, tool, requestId, toolUseId, session.pendingPermissionAllowAlways, lead = first + PauseVad)
    }

    /**
     * The utterance is lost with no cancel of the user's (the mic muted or taken): a permission they have not heard is
     * read, and one they were answering is still waited for, after [answering].
     */
    private fun Case.utteranceDropped(answering: List<VoiceEffect> = emptyList()): VoiceTransition = when {
        !context.isWaitingPermission -> goTo(ListeningReady, PauseVad)
        context.permissionPrompt == PermissionPrompt.Heard -> VoiceTransition(AwaitingPermission, listOf(PauseVad) + answering)
        else -> askHeldPermission()
    }

    /**
     * The pending question [requestId] asks its next part, not heard yet. What the user is saying began for the part
     * before, so it answers nothing: the new one is read once they finish. One still waiting for a reply to be read
     * goes on waiting: its turn reads the part there is then.
     */
    private fun Case.nextQuestionPart(requestId: String): VoiceTransition? = when {
        !context.isWaitingPermission || context.pendingPermissionRequestId != requestId -> null
        state == Capturing || state == Transcribing -> goTo(state) { it.withPermissionPrompt(PermissionPrompt.Unheard) }
        state == Speaking && context.permissionPrompt == PermissionPrompt.Unheard -> goTo(state)
        state == Speaking || state == AwaitingPermission -> askHeldPermission(listOf(StopTts))
        else -> null
    }

    /** The user silenced Koe with a permission pending: its tone, then the answer is listened for. */
    private fun backToPendingPermission(context: VoiceContext): VoiceTransition =
        goTo(AwaitingPermission, StopTts, ConfigureVadForPermission, PlayReadyTone) {
            it.withPermission(
                isWaiting = true,
                tool = context.pendingPermissionTool,
                requestId = context.pendingPermissionRequestId,
                toolUseId = context.pendingPermissionToolUseId,
                prompt = PermissionPrompt.Heard,
            )
        }

    /**
     * `speaking` + a speech that did not sound whole. A prompt was not heard then: what the user says next answers
     * nothing and has it read again, and so does the audio coming back. Not read again at once: a voice that keeps
     * failing would never give the mic back. Any other speech ends all the same.
     */
    private fun Case.speechCut(): VoiceTransition = when {
        context.permissionPrompt != PermissionPrompt.Reading || isSpeakerMuted -> speakingFinished(context, session)
        session.isAudioInterrupted -> askHeldPermission()
        else -> goTo(AwaitingPermission, PlayReadyTone)
    }

    /** `speaking` + `ttsFinishedSpeaking` (also reached by `ttsCut` and `ttsFailed`, but for a prompt: [speechCut]). */
    private fun speakingFinished(context: VoiceContext, session: VoiceSessionSnapshot): VoiceTransition {
        val tool = context.pendingPermissionTool
        if (context.isWaitingPermission && tool != null) {
            val requestId = context.pendingPermissionRequestId
            val toolUseId = context.pendingPermissionToolUseId
            return when {
                // Speaker muted: straight to awaitingPermission with the VAD on.
                session.isSpeakerMuted -> goTo(AwaitingPermission, ConfigureVadForPermission, ResumeVad) {
                    it.withPermission(isWaiting = true, tool = tool, requestId = requestId, toolUseId = toolUseId, prompt = PermissionPrompt.Heard)
                }
                // The prompt was not read yet: read it and stay speaking.
                context.permissionPrompt == PermissionPrompt.Unheard -> speakPermissionPrompt(session, tool, requestId, toolUseId, session.pendingPermissionAllowAlways)
                // The prompt was read: play the tone and stay speaking.
                else -> goTo(Speaking, PlayReadyTone) { it.withPermissionPrompt(PermissionPrompt.Heard) }
            }
        }
        // The agent still working: wait for more replies (except in a background turn: that one is not
        // waited for, the user is listened to).
        return if (session.isProcessing && !context.isBackgroundTurn) {
            goTo(WaitingForAgent, PauseVad, StartProcessingFeedback)
        } else {
            // Stay speaking while the ready tone sounds; the VAD opens when it ends (readyToneCompleted).
            goTo(Speaking, PlayReadyTone)
        }
    }

    /**
     * `capturing`/`transcribing` + `userCancelled`: back to listening, denying a pending permission the user was
     * answering. One they have not heard is no part of what they cancel: only the utterance goes, and the prompt is
     * read. The pause drops the utterance also when the ready tone is silenced and does not make the VAD deaf.
     */
    private fun Case.cancelledWhileTalking(): VoiceTransition =
        if (context.isWaitingPermission && context.permissionPrompt != PermissionPrompt.Heard) {
            askHeldPermission()
        } else if (context.isWaitingPermission) {
            goTo(ListeningReady, PauseVad, PlayReadyTone, ConfigureVadNormal, SendPermissionResponse(granted = false, always = false, context.pendingPermissionRequestId)) {
                it.withPermission(isWaiting = false, tool = null)
            }
        } else {
            goTo(ListeningReady, PauseVad, PlayReadyTone)
        }

    /** `capturing`/`transcribing` + `agentRequestedPermission`: keep the permission and the dictation going. */
    private fun Case.permissionHeldDuringDictation(tool: String): VoiceTransition {
        if (context.isWaitingPermission) return goTo(state)
        val requestId = session.pendingPermissionRequestId
        val toolUseId = session.pendingPermissionToolUseId
        return goTo(state) { it.withPermission(isWaiting = true, tool = tool, requestId = requestId, toolUseId = toolUseId) }
    }

    /**
     * `speaking`/`awaitingPermission` + an answer to the permission [requestId], which [send] sends if it did not go
     * yet. Ignored when it is no longer the one pending: another one may have replaced it since the user heard it.
     */
    private fun Case.permissionAnswered(granted: Boolean, requestId: String?, send: () -> VoiceEffect? = { null }): VoiceTransition? =
        when {
            !context.isWaitingPermission || requestId != context.pendingPermissionRequestId -> null
            // Granted: the agent is about to work.
            granted -> VoiceTransition(
                WaitingForAgent,
                listOfNotNull(StopTts, PlaySentTone, ConfigureVadNormal, PauseVad, send(), StartProcessingFeedback),
            ) { it.withPermission(isWaiting = false, tool = null).withProcessing(true) }
            // Denied: straight to listening. Not waitingForAgent: its userCancelled would send a second Escape.
            else -> VoiceTransition(
                ListeningReady,
                listOfNotNull(StopTts, PlaySentTone, ConfigureVadNormal, send(), PlayReadyTone),
            ) { it.withPermission(isWaiting = false, tool = null) }
        }

    /** The tool that asked for the permission finished: the permission was granted from the terminal. */
    private fun permissionAnsweredFromTerminal(): VoiceTransition =
        goTo(WaitingForAgent, StopTts, ConfigureVadNormal, PauseVad, StartProcessingFeedback) {
            it.withPermission(isWaiting = false, tool = null).withProcessing(true)
        }

    /**
     * Whether [event] is the end of the tool whose permission is pending: by tool use id when both have
     * one, else by tool name when the permission has no id (providers without tool use ids).
     */
    private fun finishedToolIsPending(event: VoiceEvent.ToolFinished, context: VoiceContext): Boolean {
        val pendingId = context.pendingPermissionToolUseId
        val finishedId = event.toolUseId
        return when {
            pendingId != null && finishedId != null -> pendingId == finishedId
            pendingId == null -> event.tool == context.pendingPermissionTool
            else -> false
        }
    }
}
