// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android.feature.sessions

import ai.koecode.android.common.messageOneLine
import ai.koecode.android.feature.common.explain
import ai.koecode.android.feature.processes.ProcessSummary
import ai.koecode.android.settings.SessionListFilter
import ai.koecode.connection.engine.ConnectionNotice
import ai.koecode.connection.engine.ConnectionState
import ai.koecode.connection.engine.attemptFailed
import ai.koecode.koewire.EngineColor
import ai.koecode.koewire.PlanStatus
import ai.koecode.koewire.Project
import ai.koecode.koewire.Session
import ai.koecode.koewire.SessionStatus
import ai.koecode.state.Attention
import ai.koecode.state.ClientState
import ai.koecode.state.EngineAction
import ai.koecode.state.EngineStatus
import ai.koecode.state.EngineView
import ai.koecode.state.SessionBell
import ai.koecode.state.SessionBlock
import ai.koecode.state.SessionOrder
import ai.koecode.state.SessionPhase
import ai.koecode.state.SessionRef
import ai.koecode.state.attention
import ai.koecode.state.bell
import ai.koecode.state.block
import ai.koecode.state.hasKoeFootprint
import ai.koecode.state.isKoe
import ai.koecode.state.isRunning
import ai.koecode.state.lastMessage
import ai.koecode.state.messageText
import ai.koecode.state.phase
import ai.koecode.state.plans.PlanScopeRef
import ai.koecode.state.processes.ProcessScopeRef

/** What the user can do with one session from the list. */
enum class SessionAction {
    /** Start a stopped session's agent (`session.start`). */
    Start,

    /** Stop the agent; the session stays (`session.close`). */
    Close,

    /** Restart with an empty context (`session.clear`). */
    Clear,

    /** Mark its answer as read (`session.dismiss`). */
    Dismiss,

    /** Delete it, after asking (`session.delete`). */
    Delete,

    /** «Llévala tú, Koe»: give the session to Koe (`session.set_koe_footprint` `koe: true`). */
    GiveToKoe,

    /** «La llevo yo»: take it from Koe (`session.set_koe_footprint` `koe: false`). */
    TakeFromKoe,
}

/**
 * A session's status dot, as the iPhone colours it (`SessionSnapshot.statusColor`): orange when it waits on the
 * user in its terminal or a prompt, purple compacting, blue working, green ready, grey when not running (or
 * still starting). [Off] is also the dot of a session that is not running.
 */
enum class StatusTone {
    Failure,
    Attempt,
    Attention,
    Compacting,
    Working,
    Ready,
    Off,
    ;

    companion object {
        /** A project's dot: the most urgent of its running sessions (the iPhone's `SessionStatusAggregator`); null when none runs. */
        fun aggregate(tones: List<StatusTone>): StatusTone? = tones.minOrNull()
    }
}

/**
 * A project's badge (the iPhone's `ProjectIconView`): its picture when it has one ([imageHash], drawn from
 * [ProjectImages]), otherwise its colour, its symbol, its own icon, and the name for the monogram.
 */
data class ProjectBadge(
    val name: String,
    /** A colour name (`blue`, `orange`…) or a hex, as the apps store it. */
    val color: String,
    /** The SF Symbol name the Mac stores; `folder.fill` is the default, drawn as the monogram. */
    val icon: String,
    /** An emoji or an asset name. */
    val customIcon: String?,
    /** The hash of its picture (`project.image`), null when it has none. */
    val imageHash: String? = null,
) {
    companion object {
        /** [project]'s badge. */
        fun of(project: Project) = ProjectBadge(
            name = project.name,
            color = project.color,
            icon = project.icon,
            customIcon = project.customIcon,
            imageHash = project.image?.hash,
        )
    }
}

/** An open plan of a project at a glance (the iPhone's `ProjectPlanCard`). */
data class PlanCard(
    val number: Long,
    val title: String,
    val status: PlanStatus,
    /** Its steps done or skipped, of all of them (`done_step_count` of `step_count`); 0 of 0 when it has none yet. */
    val done: Long,
    val total: Long,
    val id: String = "",
) {
    val needsAttention: Boolean get() = status == PlanStatus.NeedsAttention
}

/** One session as the list shows it. */
data class SessionRow(
    val ref: SessionRef,
    val name: String,
    /** Its project's name; null outside any project (or a project not known yet). */
    val projectName: String?,
    /** Its project's badge, for the rows that show it (the main session). */
    val badge: ProjectBadge?,
    /** It is its project's main session: it wears the project's badge and goes first. */
    val isMain: Boolean,
    /** The working directory, as the host shows it. */
    val path: String,
    val phase: SessionPhase,
    /** Its status dot. */
    val tone: StatusTone,
    /** The agent's process runs (or starts): its name is stressed and its dot coloured. */
    val running: Boolean,
    /** Why it needs the user, or null. */
    val attention: Attention?,
    /** The text of the last message held of its chat, if any (the chats are loaded when opened, and live while on screen). */
    val lastMessage: String?,
    /** Its engine is connected: the actions can be sent. */
    val online: Boolean,
    /** What its menu offers: only what the host has and the session's state allows. */
    val actions: List<SessionAction>,
    /** Its agent, named when it is not Claude Code (the default, left unnamed as before); null for Claude Code and a shell. */
    val agent: SessionAgent? = null,
    /** Its engine's name, shown while the list mixes engines ([SessionListModel.labelsRows]); null otherwise. */
    val engineName: String? = null,
    /** How many messages wait for it (`queued_messages`), shown next to its state when above 0. */
    val queued: Int = 0,
    /** Why it is blocked (`waiting_for` `blocked`), with when it can be used again; null when it is not. */
    val block: SessionBlock? = null,
    /** Koe looks after it (`koe_footprint` `koe`): its row wears the 🦊. Never Koe's own session. */
    val hasKoeFootprint: Boolean = false,
    /** Why its row has the bell; null without it. */
    val bell: SessionBell? = null,
)

/** A project of an engine: level 1 shows it as a card, level 2 opens it. Two engines may share an id: it is (engine, id). */
data class ProjectCard(
    val engineId: String,
    val projectId: String,
    val name: String,
    val badge: ProjectBadge,
    /** Its sessions, the main one first, then in the host's order. */
    val sessions: List<SessionRow>,
    /** The dot of its running sessions; null when none runs. */
    val tone: StatusTone?,
    /** Its open plans, the one needing the user first. */
    val openPlans: List<PlanCard>,
    /** Its engine's name, shown on the card while the list mixes engines (see [SessionListModel.labelsRows]). */
    val engineName: String? = null,
    /** Its engine is connected: its processes (the iPhone's ▶ button) and its context and knowledge (ⓘ) can be opened. */
    val online: Boolean = false,
    /**
     * Its processes, for the icon of its top bar: from the `process.list` its engine's state holds (the processes
     * screen's same list, kept by `process.upsert` and `process.removed`); [ProcessSummary.None] while none is held.
     */
    val processes: ProcessSummary = ProcessSummary.None,
) {
    /** Its running sessions, for «Activas». */
    val running: List<SessionRow> get() = sessions.filter { it.running }

    /** The bell of the rows of its sessions; one that waits goes first. */
    val bell: SessionBell? get() = sessions.mapNotNull { it.bell }.minOrNull()

    val key: ProjectKey get() = ProjectKey(engineId, projectId)
}

/** A project of one engine: the one open in the list (level 2). */
data class ProjectKey(val engineId: String, val projectId: String)

/** A paired engine, for the engine strip and header. */
data class EngineChoice(
    val engineId: String,
    val name: String,
    val status: EngineStatus,
    /** The engine's colour, which tints its chip in the strip; null: the neutral chip. */
    val color: EngineColor? = null,
    val notice: ConnectionNotice? = null,
    /** Its last attempt is over, and failed ([ConnectionState.attemptFailed]). */
    val attemptFailed: Boolean = false,
)

/**
 * Koe's band at the foot of the list, one per engine with Koe; [koe] carries its engine's name while the strip shows. Its
 * «⋯» is Koe's menu: «Pausar a Koe» or «Reanudar a Koe» as [paused] says (null while it is not loaded or the engine
 * is not connected), then «What Koe did».
 */
data class KoeBandRow(val koe: SessionRow, val paused: Boolean? = null)

/**
 * An engine of «Nueva sesión»: a connected one, with its projects, or one not connected
 * ([offline]), which offers nothing to choose but says why ([explanation]) and can be retried or paired again.
 */
data class CreateTarget(
    val engineId: String,
    val engineName: String,
    val projects: List<ProjectChoice>,
    /** The agents a session can run on this engine: its catalogue. */
    val agents: AgentOptions = AgentOptions.Loading,
    /** Its dot in the engine picker; anything but connected makes it [offline]. */
    val status: EngineStatus = EngineStatus.Connected,
    val notice: ConnectionNotice? = ConnectionNotice.Connected,
) {
    /** Not connected: no project, folder, agent nor name to choose, and nothing to create. */
    val offline: Boolean get() = status != EngineStatus.Connected

    /**
     * The agents of a session at [place]: they start on the agent the engine says for its project. [picked] is the one
     * the user chose by hand, which stays wherever the folder goes.
     */
    fun agentsAt(place: FolderPlace, picked: String?): AgentOptions = when (agents) {
        AgentOptions.Loading -> agents
        // A hidden agent can only have been chosen here in a project that has it.
        is AgentOptions.Catalog -> agents.startingOn(
            (place as? FolderPlace.InProject)?.project?.starting ?: agents.starting,
            picked?.takeIf { id -> projects.any { it.starting?.id == id } },
        )
    }

    val explanation get() = notice?.explain(engineId, engineName)

    companion object {
        /** An engine not connected, as «Nueva sesión» lists it: its name and its state, nothing to choose. */
        fun offline(engine: EngineView) = CreateTarget(
            engineId = engine.engineId,
            engineName = engine.name,
            projects = emptyList(),
            status = engine.status,
            notice = engine.notice,
        )
    }
}

/**
 * A project a session can go in: [root] is its root folder on the engine's machine, which decides it ([FolderPlace]).
 * [pending]: not on the engine yet, the project «Nuevo proyecto…» drafted in «Nueva sesión» ([NewProjectDraft.choice]),
 * with no id; «Crear» makes it with the session. [starting]: the agent its sessions start on, as the
 * engine says it; null while it has said none for it, and then it is the engine's for any other ([AgentOptions.Catalog.starting]).
 */
data class ProjectChoice(
    val projectId: String,
    val name: String,
    val root: String? = null,
    val pending: Boolean = false,
    val starting: StartingAgent? = null,
)

/**
 * The session list, as the iPhone's (`SessionSelectionView`): every paired engine's projects, sessions outside any
 * project and «Lo que te espera» together, the engines in the registry's order and each one's in [SessionOrder]'s. With
 * more than one engine listed, a strip of engines above the general lists filters them to one ([engineFilter]), and
 * while it shows unfiltered every row names its engine. Koe's bands at the foot (one per engine with Koe) and «Lo que
 * te espera» are not filtered. The screen picks the view ([SessionListFilter]) and the project open (level 2).
 */
data class SessionListModel(
    /** No engine paired: the screen shows its empty state. */
    val noEngines: Boolean = true,
    /** Every paired engine, in the registry's order: the strip's chips. */
    val engines: List<EngineChoice> = emptyList(),
    /** The engine strip shows: the list holds things of more than one engine ([showsEngineStrip]). */
    val showsEngineStrip: Boolean = false,
    /** The engine the list is filtered to; null for «Todos» (also when the filter's engine is gone or the strip hides). */
    val engineFilter: String? = null,
    /** The engine in focus: the filter's, else the first paired. */
    val engineId: String? = null,
    val engineName: String = "",
    val status: EngineStatus = EngineStatus.Disconnected,
    /** What each engine of the list (the one filtered to, else every paired one) has said about its lists. */
    val lists: List<EngineLists> = emptyList(),
    /** The projects shown, engine after engine, each in the host's order. */
    val projects: List<ProjectCard> = emptyList(),
    /** The sessions shown outside any project (or of a project not known yet), Koe aside. */
    val loose: List<SessionRow> = emptyList(),
    /** Koe's bands at the foot, one per engine with Koe, in the registry's order; never filtered. */
    val koe: List<KoeBandRow> = emptyList(),
    /** «Lo que te espera» of every connected engine, newest first; never filtered. */
    val waiting: WaitingForYou = WaitingForYou(),
    /** The engines of «Nueva sesión», in the registry's order: those not connected say why. */
    val createTargets: List<CreateTarget> = emptyList(),
    /** The plan lists to load for the cards, by engine: its projects whose plans are not held yet. */
    val plansToLoad: Map<String, List<PlanScopeRef>> = emptyMap(),
    /** The pictures the list draws: (engine, project, hash) of each project with one. */
    val images: List<Triple<String, String, String>> = emptyList(),
) {
    val offlineHeaders get() = engines.filter { engineFilter == null || it.engineId == engineFilter }
        .mapNotNull { it.notice?.explain(it.engineId, it.name) }

    /** Show «+» while at least one engine is online. */
    val showsNewSession: Boolean get() = engines.any { it.status == EngineStatus.Connected }

    /**
     * The engine «Nueva sesión» starts on: the filter's, else the first connected one, in the registry's
     * order (the iPhone's `NewSessionSheet`); the first listed when none is.
     */
    val newSessionEngine: String?
        get() = (createTargets.firstOrNull { it.engineId == engineFilter } ?: createTargets.firstOrNull { !it.offline } ?: createTargets.firstOrNull())
            ?.engineId

    /** The rows name their engine: the strip shows and no engine is chosen in it. */
    val labelsRows: Boolean get() = showsEngineStrip && engineFilter == null

    /**
     * What shows in place of a list with nothing to pick (the iPhone's `NoSessionPlaceholder`): the empty home only
     * once every engine has said, both lists, that it holds no project and no session but Koe's (whose band stays at
     * the foot); filtered to an engine, only the loading state or the list.
     */
    val placeholder: NoSessionPlaceholder
        get() = NoSessionPlaceholder.resolve(lists, hasSomethingToPick = projects.isNotEmpty() || loose.isNotEmpty())
            // Filtered to an engine: never the home, and the card above the list says when it is not connected.
            .let { if (engineFilter != null && it != NoSessionPlaceholder.Loading) NoSessionPlaceholder.PickSession else it }

    /** The empty home shows in place of the list ([placeholder]). */
    val showsHome: Boolean get() = placeholder == NoSessionPlaceholder.Home

    /** The inline explanation occupies the list body alone. Koe keeps its separate band below it. */
    val showsInlineNotice: Boolean
        get() = projects.isEmpty() && loose.isEmpty() && offlineHeaders.isNotEmpty() &&
            (koe.isEmpty() || placeholder == NoSessionPlaceholder.Unreachable || engineFilter != null)

    /** Nothing shown: neither projects nor sessions nor Koe. */
    val isEmpty: Boolean get() = projects.isEmpty() && loose.isEmpty() && koe.isEmpty()

    /** Nothing to show, and no connected engine has said yet that it holds nothing: the connection screen takes the list's place. */
    val waitsForEngines: Boolean
        get() = !noEngines && isEmpty && engineFilter == null &&
            engines.zip(lists).none { (engine, said) -> engine.status == EngineStatus.Connected && said == EngineLists.Loaded }

    /** The project [key], if its engine has it. */
    fun project(key: ProjectKey): ProjectCard? = projects.firstOrNull { it.key == key }

    /** The open escalation [id] of [engineId], from «Lo que te espera». */
    fun decision(engineId: String, id: String): InboxItem? = waiting.decision(engineId, id)

    /** The running sessions outside any project, for «Activas». */
    val looseRunning: List<SessionRow> get() = loose.filter { it.running }

    /** No session runs: «Activas» is empty. */
    val noneRunning: Boolean get() = projects.all { it.running.isEmpty() } && looseRunning.isEmpty()

    /** Every session in the list: the chats to watch while it is on screen (their last message). */
    val visible: Set<SessionRef>
        get() = buildSet {
            projects.forEach { project -> project.sessions.forEach { add(it.ref) } }
            loose.forEach { add(it.ref) }
        }

    /** One engine's part of the list, before it is joined with the others'. */
    private class EnginePart(
        val engine: EngineView,
        val projects: List<ProjectCard>,
        val loose: List<SessionRow>,
        val koe: SessionRow?,
        val plansToLoad: List<PlanScopeRef>,
    ) {
        /** It counts for the strip: connected, or still with sessions or projects in the list. */
        val listed: Boolean get() = engine.isConnected || projects.isNotEmpty() || loose.isNotEmpty() || koe != null

        fun labelled(name: String?): EnginePart = if (name == null) this else EnginePart(
            engine,
            projects.map { card -> card.copy(engineName = name, sessions = card.sessions.map { it.copy(engineName = name) }) },
            loose.map { it.copy(engineName = name) },
            koe,
            plansToLoad,
        )
    }

    companion object {
        /**
         * The list of [state], filtered to [engineFilter] when the strip shows and that engine is paired (null: «Todos»).
         * [finished]: the sessions that finished unseen.
         */
        fun of(
            state: ClientState,
            engineFilter: String? = null,
            finished: Set<SessionRef> = emptySet(),
            preview: (SessionRef, String) -> String? = { _, text -> messageOneLine(text) },
        ): SessionListModel {
            if (state.engines.isEmpty()) return SessionListModel(noEngines = true)
            val choices = state.engines.map { EngineChoice(it.engineId, it.name, it.status, it.color, it.notice, it.host.attemptFailed) }
            val targets = state.engines
                .map { engine ->
                    if (!engine.isConnected) return@map CreateTarget.offline(engine)
                    val starting = engine.state.startingAgents
                    CreateTarget(
                        engineId = engine.engineId,
                        engineName = engine.name,
                        projects = engine.state.projects.values.map { ProjectChoice(it.id, it.name, it.rootDirectory, starting = starting?.let { said -> StartingAgent.of(said.agentIn(it.id)) }) },
                        agents = AgentOptions.of(engine),
                    )
                }
            val parts = state.engines.map { engine -> part(engine, preview) { state.bell(it, finished) } }
            val strip = showsEngineStrip(parts.count { it.listed })
            val filter = engineFilter?.takeIf { strip && state.engine(it) != null }
            val label = strip && filter == null
            val shown = parts.filter { filter == null || it.engine.engineId == filter }.map { it.labelled(it.engine.name.takeIf { label }) }
            val focus = state.engine(engineFilter.orEmpty()) ?: state.engines.first()
            return SessionListModel(
                noEngines = false,
                engines = choices,
                showsEngineStrip = strip,
                engineFilter = filter,
                engineId = focus.engineId,
                engineName = focus.name,
                status = focus.status,
                lists = shown.map { EngineLists.of(it.engine) },
                projects = shown.flatMap { it.projects },
                loose = shown.flatMap { it.loose },
                // Koe's, of every engine whatever the filter, named while the strip shows (as the iPhone's band).
                koe = parts.mapNotNull { part ->
                    part.koe?.let {
                        KoeBandRow(
                            koe = it.copy(engineName = part.engine.name.takeIf { strip }),
                            paused = part.engine.state.koe.inbox?.paused?.takeIf { part.engine.canDo(EngineAction.PauseKoe) },
                        )
                    }
                },
                waiting = WaitingForYou.of(state),
                createTargets = targets,
                plansToLoad = parts.associate { it.engine.engineId to it.plansToLoad },
                images = parts.flatMap { part ->
                    part.projects.mapNotNull { card -> card.badge.imageHash?.let { Triple(card.engineId, card.projectId, it) } }
                },
            )
        }

        /** The strip shows with things of more than one engine in the list. */
        internal fun showsEngineStrip(listedEngines: Int): Boolean = listedEngines > 1

        private fun part(engine: EngineView, preview: (SessionRef, String) -> String?, bell: (SessionRef) -> SessionBell?): EnginePart {
            val order = SessionOrder.of(engine.state)
            val cards = order.projects.map { (project, sessions) ->
                val rows = sessions.map { row(engine, it, project, preview, bell) }
                ProjectCard(
                    engineId = engine.engineId,
                    projectId = project.id,
                    name = project.name,
                    badge = ProjectBadge.of(project),
                    sessions = rows,
                    tone = StatusTone.aggregate(rows.filter { it.running }.map { it.tone }),
                    openPlans = engine.state.planLists[PlanScopeRef(project.id)]?.open.orEmpty().map {
                        PlanCard(it.number, it.title, it.status, it.doneStepCount ?: 0, it.stepCount ?: 0, it.id)
                    },
                    online = engine.isConnected,
                    processes = engine.state.processLists[ProcessScopeRef(project.id)]?.let { ProcessSummary.of(it.processes) } ?: ProcessSummary.None,
                )
            }
            val loose = order.loose.map { row(engine, it, null, preview, bell) }
            val koe = order.koe?.let { row(engine, it, null, preview, bell) }
            val plansToLoad = if (engine.canDo(EngineAction.ListPlans)) {
                order.projects.map { PlanScopeRef(it.first.id) }.filter { it !in engine.state.planLists }
            } else {
                emptyList()
            }
            return EnginePart(engine, cards, loose, koe, plansToLoad)
        }

        private fun row(
            engine: EngineView,
            session: Session,
            project: Project?,
            preview: (SessionRef, String) -> String?,
            bell: (SessionRef) -> SessionBell?,
        ): SessionRow {
            val online = engine.isConnected
            val isMain = project != null && project.mainSessionId == session.id
            val ref = engine.state.ref(session.id)
            return SessionRow(
                ref = ref,
                name = session.name,
                projectName = project?.name,
                badge = project?.let { ProjectBadge.of(it) },
                isMain = isMain,
                path = session.path,
                phase = session.phase,
                tone = session.tone.withConnection(engine.notice),
                running = session.isRunning,
                attention = session.attention,
                lastMessage = engine.state.chat(session.id).lastMessage?.messageText?.let { preview(ref, it) },
                online = online,
                actions = if (online) actions(session) else emptyList(),
                agent = SessionAgent.shown(session, engine.state.agentCatalog),
                queued = queuedCount(session),
                block = session.block,
                hasKoeFootprint = session.hasKoeFootprint && !session.isKoe,
                bell = bell(ref),
            )
        }

        /** The session's waiting messages, as its engine counts them; it leaves them out when there are none. */
        internal fun queuedCount(session: Session): Int = session.queuedMessages?.coerceIn(0, Int.MAX_VALUE.toLong())?.toInt() ?: 0

        /**
         * The actions that make sense in the session's state (the chat's menu offers some too). Koe is
         * never deleted: every engine has its own.
         */
        internal fun actions(session: Session): List<SessionAction> = buildList {
            val stopped = session.status == SessionStatus.Stopped
            if (stopped) add(SessionAction.Start)
            if (!stopped) add(SessionAction.Close)
            if (session.status == SessionStatus.Running) add(SessionAction.Clear)
            if (session.attention == Attention.Reply) add(SessionAction.Dismiss)
            footprintAction(session)?.let(::add)
            if (!session.isKoe) add(SessionAction.Delete)
        }

        /**
         * «Llévala tú, Koe» or «La llevo yo», as [session] has Koe's footprint or not: only for a running session that
         * is not Koe. Null otherwise.
         */
        internal fun footprintAction(session: Session): SessionAction? = when {
            session.isKoe || session.status != SessionStatus.Running -> null
            session.hasKoeFootprint -> SessionAction.TakeFromKoe
            else -> SessionAction.GiveToKoe
        }
    }
}

/** The waits answered in the session's terminal or outside it, not on a card. */
private val TERMINAL_WAITS = setOf(SessionPhase.Blocked, SessionPhase.SeemsWaiting)

fun StatusTone.withConnection(notice: ConnectionNotice?): StatusTone = when (notice) {
    ConnectionNotice.Disconnected -> StatusTone.Off
    is ConnectionNotice.Failed -> StatusTone.Failure
    ConnectionNotice.Connecting, ConnectionNotice.Reconnecting -> StatusTone.Attempt
    else -> this
}

/** [this] session's dot (see [StatusTone]), in the iPhone's order (`SessionStatusFields.statusColorName`). */
val Session.tone: StatusTone
    get() = when {
        // A block shows even while the agent starts (Claude Code's folder-trust prompt); one read from its screen too.
        phase in TERMINAL_WAITS -> StatusTone.Attention
        status == SessionStatus.Starting -> StatusTone.Working
        status != SessionStatus.Running -> StatusTone.Off
        phase == SessionPhase.Compacting -> StatusTone.Compacting
        phase == SessionPhase.NeedsPermission || phase == SessionPhase.HasQuestion -> StatusTone.Attention
        phase == SessionPhase.Working || phase == SessionPhase.WaitingForBackground || activeSubagentIds.isNotEmpty() ->
            StatusTone.Working
        else -> StatusTone.Ready
    }

/** What one engine has said about its sessions and projects (the iPhone's `NoSessionPlaceholder.EngineLists`). */
enum class EngineLists {
    /** Connecting, or connected with its first session or project list still on the way. */
    Waiting,

    /** Both its first `session.list` and its first `project.list` arrived (they stay known through a reconnection). */
    Loaded,

    /** It could not be reached, or will not talk to this app, before saying. */
    Unreachable,
    ;

    companion object {
        fun of(engine: EngineView): EngineLists {
            return when {
                engine.state.sessionsLoaded && engine.state.projectsSeq != null -> Loaded
                engine.notice is ConnectionNotice.Failed || engine.notice == ConnectionNotice.Disconnected -> Unreachable
                else -> Waiting
            }
        }
    }
}

/**
 * What a list with nothing to pick shows (the iPhone's `NoSessionPlaceholder`). The home tells the user there is
 * nothing yet, so it waits until that is known: an engine still on its way keeps a neutral loading state, and one
 * that cannot be reached shows its state.
 */
enum class NoSessionPlaceholder {
    Loading,
    Unreachable,
    PickSession,
    Home,
    ;

    companion object {
        /** The home only once every engine ([engines]) has said it holds nothing; something to pick is the list. */
        fun resolve(engines: List<EngineLists>, hasSomethingToPick: Boolean): NoSessionPlaceholder = when {
            hasSomethingToPick -> PickSession
            engines.isEmpty() || EngineLists.Waiting in engines -> Loading
            EngineLists.Unreachable in engines -> Unreachable
            else -> Home
        }
    }
}

/**
 * A single list collector sees every client change, even while the user is in a chat or terminal.
 * Keep just the previous list's inputs so unrelated changes never run Markdown's ICU matchers again.
 */
internal class SessionListProjection(private val format: (String) -> String? = ::messageOneLine) {
    private class Preview(val text: String, val line: String?)

    private var previous: Map<SessionRef, Preview> = emptyMap()

    fun project(state: ClientState, engineFilter: String?, finished: Set<SessionRef>): SessionListModel {
        val next = HashMap<SessionRef, Preview>()
        val list = SessionListModel.of(state, engineFilter, finished) { ref, text ->
            val preview = previous[ref]?.takeIf { it.text == text } ?: Preview(text, format(text))
            next[ref] = preview
            preview.line
        }
        previous = next
        return list
    }
}
