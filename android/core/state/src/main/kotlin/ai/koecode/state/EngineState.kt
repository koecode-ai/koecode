// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.state

import ai.koecode.connection.patched
import ai.koecode.koewire.AgentSettings
import ai.koecode.koewire.AgentsChanged
import ai.koecode.koewire.AgentsSettingsChanged
import ai.koecode.koewire.AgentsSubscriptionUsageChanged
import ai.koecode.koewire.AgentsSubscriptionWarning
import ai.koecode.koewire.Capability
import ai.koecode.koewire.CatalogAgent
import ai.koecode.koewire.ChatHistoryResult
import ai.koecode.koewire.ChatItem
import ai.koecode.koewire.ChatUpsert
import ai.koecode.koewire.AlertRemoved
import ai.koecode.koewire.AlertUpsert
import ai.koecode.koewire.AlertSettingsChanged
import ai.koecode.koewire.DecisionPaused
import ai.koecode.koewire.DecisionRemoved
import ai.koecode.koewire.DecisionUpsert
import ai.koecode.koewire.EnginePowerChanged
import ai.koecode.koewire.Frame
import ai.koecode.koewire.KnowledgeListResult
import ai.koecode.koewire.KnowledgeRemoved
import ai.koecode.koewire.KnowledgeUpsert
import ai.koecode.koewire.PlanListResult
import ai.koecode.koewire.PlanRemoved
import ai.koecode.koewire.PlanUpsert
import ai.koecode.koewire.ProcessListResult
import ai.koecode.koewire.ProcessRemoved
import ai.koecode.koewire.ProcessUpsert
import ai.koecode.koewire.Project
import ai.koecode.koewire.ProjectListResult
import ai.koecode.koewire.ProjectRemoved
import ai.koecode.koewire.ProjectUpsert
import ai.koecode.koewire.QueueEntry
import ai.koecode.koewire.Session
import ai.koecode.koewire.SessionListResult
import ai.koecode.koewire.SessionPatch
import ai.koecode.koewire.SessionQueueChanged
import ai.koecode.koewire.SessionRemoved
import ai.koecode.koewire.SessionUpsert
import ai.koecode.koewire.TaskListResult
import ai.koecode.koewire.WaitingChanged
import ai.koecode.koewire.TaskRemoved
import ai.koecode.koewire.TaskReordered
import ai.koecode.koewire.TaskUpsert
import ai.koecode.state.agents.AgentCatalogRef
import ai.koecode.state.agents.AgentSettingsRef
import ai.koecode.state.agents.StartingAgents
import ai.koecode.state.agents.StartingAgentsRef
import ai.koecode.state.agents.SubscriptionMeter
import ai.koecode.state.agents.SubscriptionUsageRef
import ai.koecode.state.chat.ChatEntry
import ai.koecode.state.chat.HistoryDirection
import ai.koecode.state.chat.SessionChat
import ai.koecode.state.knowledge.KnowledgeList
import ai.koecode.state.knowledge.KnowledgeScopeRef
import ai.koecode.state.alerts.AlertListRef
import ai.koecode.state.alerts.AlertSettingsRef
import ai.koecode.state.alerts.AlertState
import ai.koecode.state.alerts.WaitingListRef
import ai.koecode.state.koe.DecisionInbox
import ai.koecode.state.koe.DecisionInboxRef
import ai.koecode.state.koe.KoeAgentRef
import ai.koecode.state.koe.KoeState
import ai.koecode.state.plans.EnginePowerRef
import ai.koecode.state.plans.PlanList
import ai.koecode.state.plans.PlanScopeRef
import ai.koecode.state.processes.ProcessList
import ai.koecode.state.processes.ProcessScopeRef
import ai.koecode.state.tasks.FinishedWish
import ai.koecode.state.tasks.TaskList
import ai.koecode.state.tasks.TaskScopeRef

/**
 * What the app knows about one engine: its projects, its sessions as KoeWire
 * `Session`s, the chats loaded so far, the task, knowledge, process and plan lists loaded so far,
 * Koe's mode, agent and inbox ([koe]), and the host's capabilities. Immutable: every change is a new
 * value, made by the pure reducers below, `(EngineState, KoeWire event) → EngineState`.
 */
data class EngineState(
    val engineId: String,
    /** By id, in the order the host gave them. */
    val projects: Map<String, Project> = emptyMap(),
    /** By id, in the order the host gave them. */
    val sessions: Map<String, Session> = emptyMap(),
    /** The chats this device holds, by session id; a session's chat is loaded when it opens. */
    val chats: Map<String, SessionChat> = emptyMap(),
    /** What the host announced it does of what an engine may or may not do (`welcome.capabilities`). */
    val capabilities: Set<Capability> = emptySet(),
    /** The `seq` of the last `session.list`: session events at or below it are already in it. Null before any. */
    val sessionsSeq: Long? = null,
    /** The `seq` of the last `project.list`: project events at or below it are already in it. Null before any. */
    val projectsSeq: Long? = null,
    /**
     * The sessions must be loaded again with `session.list`: a `session.patch` skipped a `rev`, or named
     * a session this state does not know. Cleared by the next [withSessionList].
     */
    val needsSessionList: Boolean = false,
    /**
     * The sessions were loaded on the current connection: false from the moment the host is not connected
     * until the next [withSessionList]. Until then [sessions] are the ones from before the drop, and what
     * acts on a session's prompt must not trust them.
     */
    val sessionsCurrent: Boolean = false,
    /** The connections opened so far: what a screen asked for one connection only (a watch) it asks again on the next. */
    val connections: Int = 0,
    /** The task lists a screen loaded, by scope; their events keep them current. */
    val taskLists: Map<TaskScopeRef, TaskList> = emptyMap(),
    /** The knowledge lists a screen loaded, by scope; their events keep them current. */
    val knowledgeLists: Map<KnowledgeScopeRef, KnowledgeList> = emptyMap(),
    /** The process lists a screen loaded, by project; their events keep them current. */
    val processLists: Map<ProcessScopeRef, ProcessList> = emptyMap(),
    /** The plan lists loaded (the session list's plan cards), by project; their events keep them current. */
    val planLists: Map<PlanScopeRef, PlanList> = emptyMap(),
    /** The engine's computer runs on battery, once the view of a launched plan asked ([EnginePowerRef]); null before. */
    val onBattery: Boolean? = null,
    /**
     * The agent catalogue (`agents.list`), in the engine's order, once «Nueva sesión» loaded it; null before. Each
     * `agents.changed` replaces it whole.
     */
    val agentCatalog: List<CatalogAgent>? = null,
    /**
     * The agent settings (`agents.settings`), once «Nueva sesión» or Settings › Agentes loaded them, or on
     * connecting ([STANDING_LISTS]); null before. Each
     * `agents.settings_changed` replaces them whole.
     */
    val agentSettings: AgentSettings? = null,
    /** The agent a new session starts on ([StartingAgents]), once «Nueva sesión» loaded it; null before. */
    val startingAgents: StartingAgents? = null,
    /**
     * The use of the agents' subscriptions and their last warnings ([SubscriptionMeter]), held from the
     * first connection on ([STANDING_LISTS]); null before the first load or event.
     */
    val subscription: SubscriptionMeter? = null,
    /** Koe's agent and inbox, as far as loaded ([KoeState]). */
    val koe: KoeState = KoeState(),
    /** The engine's alerts in force, «What's waiting for you» and the four switches, as far as loaded ([AlertState]). */
    val alerts: AlertState = AlertState(),
    /**
     * The waiting messages of each session whose queue a chat read (`session.queue`, [SessionQueueRef]), in delivery
     * order, kept by `session.queue_changed`.
     */
    val queues: Map<String, List<QueueEntry>> = emptyMap(),
    /**
     * This device as the engine names it where a terminal is open (`welcome.terminal_device`), from the session that
     * opened last; null before the first one.
     */
    val terminalDevice: String? = null,
    /**
     * The user's Chat/Terminal button of each session's agent on this device, by session id (true: the terminal),
     * until the engine says the same ([agentTerminalIsHere]) or the connection changes ([withTerminalDevice]). Read it
     * with [showsAgentTerminal].
     */
    val agentTerminalChoices: Map<String, Boolean> = emptyMap(),
    /**
     * The sessions the user just opened on this device, while the engine has not said whether it shows them in their
     * terminal (`session.open_view`). Read it with [isDecidingAgentView].
     */
    val openingViews: Set<String> = emptySet(),
) {
    /** The first `session.list` arrived. */
    val sessionsLoaded: Boolean get() = sessionsSeq != null

    /** Every list a screen loaded, of any kind: loaded again with the sessions. */
    val heldLists: List<HeldList<*, *>>
        get() = taskLists.keys.toList() + knowledgeLists.keys + processLists.keys + planLists.keys +
            queues.keys.map(::SessionQueueRef) +
            listOfNotNull(
                EnginePowerRef.takeIf { onBattery != null },
                AgentCatalogRef.takeIf { agentCatalog != null },
                AgentSettingsRef.takeIf { agentSettings != null },
                StartingAgentsRef.takeIf { startingAgents != null },
                DecisionInboxRef.takeIf { koe.inbox != null },
                AlertListRef.takeIf { alerts.inForce != null },
                WaitingListRef.takeIf { alerts.waiting != null },
                AlertSettingsRef.takeIf { alerts.settings != null },
                KoeAgentRef.takeIf { koe.agent != null },
            )

    /**
     * The held lists an event left to be read again: the plans for `plan.list` to count again ([PlanList.stale]),
     * Koe's agent after its session changed agent, the agent a session starts on after what decides it changed.
     */
    val staleLists: List<HeldList<*, *>>
        get() = planLists.filterValues { it.stale }.keys.toList() + listOfNotNull(
            KoeAgentRef.takeIf { koe.agent?.stale == true },
            StartingAgentsRef.takeIf { startingAgents?.stale == true },
        )

    /** The chat of [sessionId] held so far (empty and not loaded when none). */
    fun chat(sessionId: String): SessionChat = chats[sessionId] ?: SessionChat()

    /** [sessionId] on this engine, as the rest of the app names it. */
    fun ref(sessionId: String): SessionRef = SessionRef(engineId, sessionId)

    // --- Events --------------------------------------------------------------------------------------

    /**
     * [frame] applied: `session.upsert` / `.patch` / `.removed`, `project.upsert` / `.removed`,
     * `chat.upsert`, `session.queue_changed` (of a queue held), `task.upsert` / `.removed` / `.reordered`, `knowledge.upsert` / `.removed`,
     * `process.upsert` / `.removed`, `plan.upsert` / `.removed`, `engine.power_changed`, `agents.changed` and `agents.settings_changed`,
     * `agents.subscription_usage_changed` and `.subscription_warning`, `decision.upsert` / `.removed` / `.paused`, `alert.upsert` / `.removed`, `waiting.changed` and `alert.settings_changed`. Any other frame, an unknown one, or one that
     * failed to decode changes nothing.
     */
    fun reduce(frame: Frame): EngineState {
        if (frame.decodeError != null) return this
        val seq = frame.seq
        return when (val message = frame.message) {
            is SessionUpsert -> if (sessionEventIsOld(seq)) this else upsertSession(message.session).followingKoeAgent(this)
            is SessionPatch -> if (sessionEventIsOld(seq)) this else patchSession(message).followingKoeAgent(this)
            is SessionRemoved -> if (sessionEventIsOld(seq)) this else removeSession(message.sessionId)
            is ProjectUpsert -> if (projectEventIsOld(seq)) this else upsertProject(message.project).followingProjectAgent(this, message.project)
            is ProjectRemoved -> if (projectEventIsOld(seq)) this else copy(projects = projects - message.projectId)
            is ChatUpsert -> ChatEntry.from(message.item)?.let(::upsertChat) ?: this
            // The whole queue again; one of a session whose queue no chat read is not kept (read whole when one opens).
            is SessionQueueChanged -> if (message.sessionId in queues) withQueue(message.sessionId, message.entries) else this
            is TaskUpsert -> withHeldTasks(TaskScopeRef(message.scope, message.scopeId), seq) { it.upsert(message.task, message.finished) }
            is TaskRemoved -> withHeldTasks(TaskScopeRef(message.scope, message.scopeId), seq) { it.remove(message.taskIds, message.finished) }
            is TaskReordered -> withHeldTasks(TaskScopeRef(message.scope, message.scopeId), seq) { it.reorder(message.taskIds) }
            is KnowledgeUpsert -> withHeldKnowledge(KnowledgeScopeRef.of(message.scope, message.projectId), seq) { it.upsert(message.entry) }
            is KnowledgeRemoved -> withHeldKnowledge(KnowledgeScopeRef.of(message.scope, message.projectId), seq) { it.remove(message.entryId) }
            is ProcessUpsert -> withHeldProcesses(ProcessScopeRef(message.process.projectId)) { it.upsert(message.process) }
            is ProcessRemoved -> withHeldProcesses(ProcessScopeRef(message.projectId)) { it.remove(message.processId) }
            is PlanUpsert -> withHeldPlans(PlanScopeRef(message.projectId), seq) { it.upsert(message) }
            is PlanRemoved -> withHeldPlans(PlanScopeRef(message.projectId), seq) { it.remove(message.planId) }
            is EnginePowerChanged -> if (onBattery == null) this else copy(onBattery = message.onBattery)
            is AgentsChanged -> withAgentCatalog(message.agents).withStartingAgentsStale()
            is AgentsSettingsChanged -> withAgentSettings(message.settings).withStartingAgentsStale()
            is AgentsSubscriptionUsageChanged -> withSubscription { it.changed(message.usage) }
            is AgentsSubscriptionWarning -> withSubscription { it.warned(message.warning) }
            is DecisionPaused -> withKoeInbox(seq) { it.copy(paused = message.koePaused) }
            is AlertUpsert -> withAlerts { it.upsert(message.alert) }
            is AlertRemoved -> withAlerts { it.remove(message.alertId) }
            is WaitingChanged -> withAlerts { it.copy(waiting = message.alerts) }
            is AlertSettingsChanged -> withAlerts { it.copy(settings = message.settings) }
            is DecisionUpsert -> withKoeInbox(seq) { it.upsert(message.decision) }
            is DecisionRemoved -> withKoeInbox(seq) { it.remove(message.decisionId) }
            else -> this
        }
    }

    /** [alerts] changed by [change]. */
    fun withAlerts(change: (AlertState) -> AlertState): EngineState = copy(alerts = change(alerts))

    /** [koe] changed by [change]. */
    fun withKoe(change: (KoeState) -> KoeState): EngineState = copy(koe = change(koe))

    /** Koe's inbox changed by [change], when it is held and the event ([seq]) is newer than it. */
    private fun withKoeInbox(seq: Long?, change: (DecisionInbox) -> DecisionInbox): EngineState {
        val inbox = koe.inbox ?: return this
        if (seq != null && seq <= inbox.seq) return this
        return withKoe { it.copy(inbox = change(inbox).copy(seq = seq ?: inbox.seq)) }
    }

    /**
     * This state, with Koe's agent marked to be read again ([KoeAgentChoice.stale]) when Koe's session changed its
     * agent since [before]: the engine tells a new agent of Koe only through its session.
     */
    private fun followingKoeAgent(before: EngineState): EngineState {
        val choice = koe.agent ?: return this
        if (choice.stale) return this
        val was = before.sessions.values.firstOrNull { it.isKoe }
        val now = sessions.values.firstOrNull { it.isKoe } ?: return this
        if (was != null && was.provider == now.provider && was.agent == now.agent) return this
        return withKoe { it.copy(agent = choice.copy(stale = true)) }
    }

    private fun sessionEventIsOld(seq: Long?): Boolean = seq != null && sessionsSeq != null && seq <= sessionsSeq

    private fun projectEventIsOld(seq: Long?): Boolean = seq != null && projectsSeq != null && seq <= projectsSeq

    /** `session.upsert`: the whole session, kept when its `rev` is higher than the copy held. */
    private fun upsertSession(session: Session): EngineState {
        val current = sessions[session.id]
        if (current != null && session.rev <= current.rev) return this
        return withSessions(sessions + (session.id to session))
    }

    /**
     * `session.patch`: applied only when its `rev` is the next one after the copy held. An older or equal
     * one was already applied; a later one means a patch was missed, and an unknown session means the
     * list is behind: both ask for `session.list` ([needsSessionList]) and leave the session as it is.
     */
    private fun patchSession(patch: SessionPatch): EngineState {
        val current = sessions[patch.sessionId] ?: return copy(needsSessionList = true)
        return when {
            patch.rev <= current.rev -> this
            patch.rev == current.rev + 1 ->
                withSessions(sessions + (current.id to current.patched(patch.rev, patch.changes, patch.unset)))
            else -> copy(needsSessionList = true)
        }
    }

    private fun removeSession(sessionId: String): EngineState =
        withSessions(sessions - sessionId).copy(chats = chats - sessionId, queues = queues - sessionId)

    /** [next] as the sessions held; a Chat/Terminal choice the engine now agrees with is over ([settled]). */
    private fun withSessions(next: Map<String, Session>): EngineState = copy(sessions = next).settled()

    private fun upsertProject(project: Project): EngineState {
        val current = projects[project.id]
        if (current != null && project.rev <= current.rev) return this
        return copy(projects = projects + (project.id to project))
    }

    /** A task event applied to [scope]'s list, when it is held and the event is newer than it ([withHeldChange]). */
    private fun withHeldTasks(scope: TaskScopeRef, seq: Long?, change: (TaskList) -> TaskList): EngineState =
        taskLists.withHeldChange(scope, seq, change)?.let { copy(taskLists = it) } ?: this

    /** A knowledge event applied to [scope]'s list, when it is held and the event is newer than it ([withHeldChange]). */
    private fun withHeldKnowledge(scope: KnowledgeScopeRef, seq: Long?, change: (KnowledgeList) -> KnowledgeList): EngineState =
        knowledgeLists.withHeldChange(scope, seq, change)?.let { copy(knowledgeLists = it) } ?: this

    /** A process event applied to [scope]'s list, when it is held (a list without `seq`: [withHeldChange]). */
    private fun withHeldProcesses(scope: ProcessScopeRef, change: (ProcessList) -> ProcessList): EngineState =
        processLists.withHeldChange(scope, change)?.let { copy(processLists = it) } ?: this

    /** A plan event applied to [scope]'s list, when it is held and the event is newer than it ([withHeldChange]). */
    private fun withHeldPlans(scope: PlanScopeRef, seq: Long?, change: (PlanList) -> PlanList): EngineState =
        planLists.withHeldChange(scope, seq, change)?.let { copy(planLists = it) } ?: this

    private fun upsertChat(entry: ChatEntry): EngineState =
        copy(chats = chats + (entry.sessionId to chat(entry.sessionId).upsert(entry)))

    // --- Results of the loading calls ----------------------------------------------------------------

    /**
     * The result of `session.list`: the sessions as of [asOfSeq], replacing the ones held. The chats of
     * sessions that are gone are dropped.
     */
    fun withSessionList(result: SessionListResult, asOfSeq: Long): EngineState {
        val loaded = result.sessions.associateByTo(LinkedHashMap()) { it.id }
        return withSessions(loaded).copy(
            chats = chats.filterKeys { it in loaded },
            sessionsSeq = asOfSeq,
            needsSessionList = false,
            sessionsCurrent = true,
        )
    }

    /** The result of `project.list`: the projects as of [asOfSeq]. */
    fun withProjectList(result: ProjectListResult, asOfSeq: Long): EngineState =
        copy(projects = result.projects.associateByTo(LinkedHashMap()) { it.id }, projectsSeq = asOfSeq)

    /** The result of `task.list` for [scope]: its tasks as of [asOfSeq], with the [wish] the list had unless another is given. */
    fun withTaskList(
        scope: TaskScopeRef,
        result: TaskListResult,
        asOfSeq: Long,
        wish: FinishedWish = taskLists[scope]?.wish ?: FinishedWish(),
    ): EngineState = copy(taskLists = taskLists + (scope to TaskList.of(result, asOfSeq, wish)))

    /** Another page of [scope]'s list. */
    fun withTaskPage(scope: TaskScopeRef, page: TaskListResult): EngineState =
        taskLists.withHeldChange(scope) { it.add(page) }?.let { copy(taskLists = it) } ?: this

    /** The result of `knowledge.list` for [scope]: its entries as of [asOfSeq]. */
    fun withKnowledgeList(scope: KnowledgeScopeRef, result: KnowledgeListResult, asOfSeq: Long): EngineState =
        copy(knowledgeLists = knowledgeLists + (scope to KnowledgeList.of(result, asOfSeq)))

    /** The result of `process.list` for [scope]: its processes as the engine has them now. */
    fun withProcessList(scope: ProcessScopeRef, result: ProcessListResult): EngineState =
        copy(processLists = processLists + (scope to ProcessList.of(scope, result)))

    /** The result of `plan.list` for [scope]: its plans as of [asOfSeq]. */
    fun withPlanList(scope: PlanScopeRef, result: PlanListResult, asOfSeq: Long): EngineState =
        copy(planLists = planLists + (scope to PlanList.of(scope, result, asOfSeq)))

    /** The agent catalogue, from `agents.list` or `agents.changed` (both carry the whole list). */
    fun withAgentCatalog(agents: List<CatalogAgent>): EngineState = copy(agentCatalog = agents)

    /** The agent settings, from `agents.settings` or `agents.settings_changed` (both carry them whole). */
    fun withAgentSettings(settings: AgentSettings): EngineState = copy(agentSettings = settings)

    /**
     * The subscription meter changed by [change]; one not held yet starts empty, so that an event before the first load
     * (a warning) is not lost: the load replaces the windows and keeps the warnings.
     */
    fun withSubscription(change: (SubscriptionMeter) -> SubscriptionMeter): EngineState =
        copy(subscription = change(subscription ?: SubscriptionMeter()))

    /** The agent a new session starts on, if held, marked to be read again. */
    private fun withStartingAgentsStale(): EngineState = copy(startingAgents = startingAgents?.copy(stale = true))

    /** [withStartingAgentsStale] when [project]'s own agent is not the one [before] had for it. */
    private fun followingProjectAgent(before: EngineState, project: Project): EngineState =
        if (before.projects[project.id]?.agent == project.agent) this else withStartingAgentsStale()

    /** [list] is being loaded again: no longer [staleLists], whatever the load's outcome (the next event marks it again). */
    fun withReloading(list: HeldList<*, *>): EngineState {
        if (list == KoeAgentRef) return koe.agent?.let { choice -> withKoe { it.copy(agent = choice.copy(stale = false)) } } ?: this
        if (list == StartingAgentsRef) return copy(startingAgents = startingAgents?.copy(stale = false))
        if (list !is PlanScopeRef) return this
        val plans = planLists[list] ?: return this
        return copy(planLists = planLists + (list to plans.copy(stale = false)))
    }

    /** [sessionId]'s waiting messages, in delivery order (`session.queue`, `session.queue_changed`). */
    fun withQueue(sessionId: String, entries: List<QueueEntry>): EngineState = copy(queues = queues + (sessionId to entries))

    /** A page of `chat.history` for [sessionId], asked [direction]. */
    fun withHistory(sessionId: String, direction: HistoryDirection, page: ChatHistoryResult): EngineState =
        copy(chats = chats + (sessionId to chat(sessionId).withPage(direction, page)))

    /** An item of a chat held here, whole (`chat.item`). */
    fun withWholeItem(item: ChatItem): EngineState {
        val chat = chats[item.sessionId] ?: return this
        val entry = ChatEntry.from(item) ?: return this
        return copy(chats = chats + (item.sessionId to chat.withWhole(entry)))
    }

    // --- Local changes (the dispatcher's) ------------------------------------------------------------

    /** A prompt written on this device, shown at once and kept while it travels ([ChatEntry.Delivery.Sending]). */
    fun withLocalPrompt(prompt: ChatEntry.User): EngineState = upsertChat(prompt)

    /** Where the local prompt [messageId] of [sessionId] stands now. */
    fun withDelivery(sessionId: String, messageId: String, delivery: ChatEntry.Delivery, failureCode: String? = null): EngineState {
        val chat = chats[sessionId] ?: return this
        return copy(chats = chats + (sessionId to chat.settle(messageId, delivery, failureCode)))
    }

    /** The host's capabilities, from the session that just opened. */
    fun withCapabilities(capabilities: Set<Capability>): EngineState = copy(capabilities = capabilities)

    // --- The agent's terminal: chat or terminal -------------------------------------------------------

    /**
     * Whether [sessionId]'s agent terminal is this device's: the engine's
     * `Session.agent_terminal_open_on` is this device's `welcome.terminal_device`.
     */
    fun agentTerminalIsHere(sessionId: String): Boolean =
        terminalDevice != null && sessions[sessionId]?.agentTerminalOpenOn == terminalDevice

    /**
     * The one rule of what a session's agent view shows on this device: its terminal when it is this device's, its chat
     * otherwise; a Chat/Terminal button the engine has not confirmed yet shows at once ([agentTerminalChoices]). Whether there is a terminal to show at all (an agent that has one,
     * a session that runs) is the screen's. While the engine decides ([isDecidingAgentView]) the page draws neither, and
     * this is what this device opens sessions in ([opensInTerminal]), so that the switch's entry changes at most once.
     */
    fun showsAgentTerminal(sessionId: String, opensInTerminal: Boolean = false): Boolean =
        if (isDecidingAgentView(sessionId)) opensInTerminal else agentTerminalChoices[sessionId] ?: agentTerminalIsHere(sessionId)

    /**
     * Whether the engine is still deciding if [sessionId], which the user just opened, shows its terminal here: drawing
     * the chat meanwhile flashes it before the terminal. It ends with the engine's answer (the terminal's, once the
     * session says it is here), with the connection, or with the user's own choice.
     */
    fun isDecidingAgentView(sessionId: String): Boolean = sessionId in openingViews

    /** The user opened [sessionId] on this device, and its engine is asked which view it shows. */
    fun withOpeningView(sessionId: String): EngineState = copy(openingViews = openingViews + sessionId).settled()

    /** The engine answered that [sessionId] shows its chat here, or it will not answer: what it last said decides. */
    fun withoutOpeningView(sessionId: String): EngineState =
        if (sessionId in openingViews) copy(openingViews = openingViews - sessionId) else this

    /** The connection went: the list is no longer current, and the engine will not say which view a session opens in. */
    fun disconnected(): EngineState =
        if (sessionsCurrent || openingViews.isNotEmpty()) copy(sessionsCurrent = false, openingViews = emptySet()) else this

    /**
     * The user pressed Terminal ([terminal] true) or Chat on [sessionId]'s agent; null drops a choice not confirmed (its
     * terminal could not start, or ended), and the view follows the engine again.
     */
    fun withAgentTerminalChoice(sessionId: String, terminal: Boolean?): EngineState =
        copy(
            agentTerminalChoices = if (terminal == null) agentTerminalChoices - sessionId else agentTerminalChoices + (sessionId to terminal),
            openingViews = openingViews - sessionId,
        ).settled()

    /**
     * This device's name for terminals on the session that just opened ([terminalDevice]). The choices not confirmed go
     * with the connection they were made on: the engine's word decides again.
     */
    fun withTerminalDevice(device: String?): EngineState = copy(terminalDevice = device, agentTerminalChoices = emptyMap())

    /**
     * The choices of sessions that are gone, and those the engine now agrees with, are over; so is the wait for the view
     * of a session that is gone or whose terminal is here.
     */
    private fun settled(): EngineState {
        if (agentTerminalChoices.isEmpty() && openingViews.isEmpty()) return this
        val open = agentTerminalChoices.filter { (id, terminal) -> id in sessions && agentTerminalIsHere(id) != terminal }
        val opening = openingViews.filterTo(mutableSetOf()) { id -> id in sessions && !agentTerminalIsHere(id) }
        if (open.size == agentTerminalChoices.size && opening.size == openingViews.size) return this
        return copy(agentTerminalChoices = open, openingViews = opening)
    }

    /** Whether this host can do [action]: every one but those of a capability it does not announce. */
    fun offers(action: EngineAction): Boolean = action.capability == null || action.capability in capabilities
}

/**
 * The lists held whether or not a screen asked for them, in the order they load: Koe's inbox and agent and the engine's
 * alerts, «What's waiting for you» and switches, which the session list and Settings show at once, the subscription
 * meter, which every chat's status line shows, and the agent settings. Loaded with the sessions on every connection.
 */
internal val STANDING_LISTS: List<HeldList<*, *>> = listOf(
    DecisionInboxRef,
    KoeAgentRef,
    AlertListRef,
    WaitingListRef,
    AlertSettingsRef,
    SubscriptionUsageRef,
    AgentSettingsRef,
)
