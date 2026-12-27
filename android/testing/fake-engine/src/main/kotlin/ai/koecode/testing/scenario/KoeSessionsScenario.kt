// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.testing.scenario

import ai.koecode.koewire.ChatAssistant
import ai.koecode.koewire.ChatItem
import ai.koecode.koewire.ChatItemKind
import ai.koecode.koewire.ChatPeer
import ai.koecode.koewire.ChatPeerKind
import ai.koecode.koewire.ChatPermission
import ai.koecode.koewire.ChatTool
import ai.koecode.koewire.ChatToolState
import ai.koecode.koewire.ChatUser
import ai.koecode.koewire.ChatUserDelivery
import ai.koecode.koewire.Frame
import ai.koecode.koewire.KoeValue
import ai.koecode.koewire.PendingPermission
import ai.koecode.koewire.ProjectUpsert
import ai.koecode.koewire.Question
import ai.koecode.koewire.QuestionItem
import ai.koecode.koewire.QuestionOption
import ai.koecode.koewire.QuestionRoute
import ai.koecode.koewire.QueueEntry
import ai.koecode.koewire.QueueEntryKind
import ai.koecode.koewire.QueueSender
import ai.koecode.koewire.QueueSenderKind
import ai.koecode.koewire.QueueWaiting
import ai.koecode.koewire.Session
import ai.koecode.koewire.SessionActivity
import ai.koecode.koewire.SessionBlockReason
import ai.koecode.koewire.SessionKoeFootprint
import ai.koecode.koewire.SessionState
import ai.koecode.koewire.SessionUpsert
import ai.koecode.koewire.SessionWait
import ai.koecode.koewire.SessionWaitKind
import ai.koecode.koewire.WaitSignal
import ai.koecode.testing.engine.domain.FakeAlerts
import ai.koecode.testing.fixtures.KoeWireFixtures

/** A message waiting for a session: its `session.queue` entry and the chat item it becomes once delivered. */
data class QueuedMessage(val entry: QueueEntry, val delivered: ChatItem)

/** The sessions of «koe-sessions» ([Scenarios.KOE_SESSIONS]), lower case. */
object KoeSessions {
    const val ORBIT = "2c7e4a10-5b3d-4f6e-9a8b-1c2d3e4f5a60"
    const val LIGHTHOUSE = "2c7e4a10-5b3d-4f6e-9a8b-1c2d3e4f5a61"
    const val WEB = "2c7e4a10-5b3d-4f6e-9a8b-1c2d3e4f5a62"
    const val API = "2c7e4a10-5b3d-4f6e-9a8b-1c2d3e4f5a63"
    const val REPORT = "2c7e4a10-5b3d-4f6e-9a8b-1c2d3e4f5a64"
    const val DATA = "2c7e4a10-5b3d-4f6e-9a8b-1c2d3e4f5a65"
    const val SETUP = "2c7e4a10-5b3d-4f6e-9a8b-1c2d3e4f5a66"
    const val MIGRATION = "2c7e4a10-5b3d-4f6e-9a8b-1c2d3e4f5a67"
    const val KOE = "2c7e4a10-5b3d-4f6e-9a8b-1c2d3e4f5a6f"

    /** web's pending Bash, the deploy Koe asked it for. */
    const val DEPLOY_TOOL_USE_ID = "toolu_01DEPLOY"

    /** api's tool blocked by the agent's auto mode, and its reason. */
    const val DENIED_TOOL_USE_ID = "toolu_01PURGE"
    const val DENIAL_REASON = "[Destructive or Unwanted Actions] Deleting the production cache was not asked for by the user."

    /** Koe's message to web, in its chat (`peer` of kind `koe`). */
    const val KOE_ITEM_ID = "pm-koe-7f3a"

    /** Koe's open escalations: a decision with options and an action without them, both with a topic, and a decision without one. */
    const val ESCALATION_DECISION = "d-koe-0001"
    const val ESCALATION_ACTION = "d-koe-0002"
    const val ESCALATION_NO_TOPIC = "d-koe-0003"

    /** The questions of report (Koe has it) and data (the user's, with Koe's note). */
    const val REPORT_QUESTION_ID = "toolu_01ASKREPORT"
    const val DATA_QUESTION_ID = "toolu_01ASKDATA"
    const val KOE_NOTE = "Recomiendo Postgres: el resto del proyecto ya lo usa y las copias de seguridad están montadas."
}

/**
 * «koe-sessions»: one project whose sessions show what the engine tells of each of them, in Spanish:
 *
 * - `orbit docs` working, with 4 messages waiting (lighthouse api's two, Koe's and a KoeCode notice); the
 *   control's `queue_deliver` hands it the next one;
 * - `lighthouse api` holding a peer message (`waiting_for` `permission`, `holding_peer_message`);
 * - `web` asking for a Bash permission for the deploy Koe asked it for, Koe's message in its chat;
 * - `api` blocked after a tool its auto mode denied (`blocked`, `auto_mode_denied`), with the reason;
 * - `informe` with Koe's footprint and a question Koe has (`route` `koe`), `datos` with one that is the
 *   user's, with Koe's note;
 * - `setup` blocked on a dialog before it starts (`startup_dialog`), `migración` on one of its agent
 *   (`agent_dialog`, `signal` `terminal`);
 * - two escalations of Koe's: a decision with options and an action.
 */
internal fun Scenarios.koeSessions(fixtures: Map<String, Frame>): Scenario {
    val t0 = Scenarios.T0
    val minute = 60_000L
    val base = fixtures.message<SessionUpsert>("session.upsert").session.live()
    val project = fixtures.message<ProjectUpsert>("project.upsert").project.copy(rev = 1, image = null, mainSessionId = KoeSessions.ORBIT)
    fun session(id: String, name: String, order: Int, change: Session.() -> Session) = base.copy(
        id = id, name = name, projectId = project.id, sortOrder = order.toLong(), taskArea = null,
        isOrchestrator = false, agentSessionId = null, state = SessionState.Idle,
    ).change()
    fun waiting(kind: SessionWaitKind, signal: WaitSignal, since: Long) =
        Triple(SessionState.WaitingForUser, SessionWait(kind = kind, signal = signal), since)

    fun question(text: String, header: String, options: List<QuestionOption>) =
        Question(questions = listOf(QuestionItem(question = text, header = header, options = options)), currentIndex = 0, answers = emptyList())

    val orbit = session(KoeSessions.ORBIT, "orbit docs", 0) {
        copy(state = SessionState.Working, activity = SessionActivity.Working, currentTool = "Bash", queuedMessages = 4)
    }
    val lighthouse = session(KoeSessions.LIGHTHOUSE, "lighthouse api", 1) {
        val (state, wait, since) = waiting(SessionWaitKind.Permission, WaitSignal.Protocol, t0 + 20 * minute)
        copy(state = state, waitingFor = wait, waitingSince = since, holdingPeerMessage = true)
    }
    val deploy = catalogText("permission_message", "message" to "Bash: ./deploy.sh production")
    val deployOptions = KoeWireFixtures.permissionOptions(allowAlways = false)
    val web = session(KoeSessions.WEB, "web", 2) {
        val (state, wait, since) = waiting(SessionWaitKind.Permission, WaitSignal.Hook, t0 + 32 * minute)
        copy(
            state = state, waitingFor = wait, waitingSince = since, activity = SessionActivity.WaitingPermission, currentTool = "Bash",
            pendingPermission = PendingPermission(
                requestId = "r-" + KoeSessions.DEPLOY_TOOL_USE_ID, toolUseId = KoeSessions.DEPLOY_TOOL_USE_ID, tool = "Bash",
                message = deploy,
                allowAlways = false, options = deployOptions,
            ),
        )
    }
    val api = session(KoeSessions.API, "api", 3) {
        copy(
            state = SessionState.WaitingForUser, waitingSince = t0 + 35 * minute,
            waitingFor = SessionWait(kind = SessionWaitKind.Blocked, signal = WaitSignal.Engine, reason = SessionBlockReason.AutoModeDenied, since = t0 + 35 * minute),
        )
    }
    val report = session(KoeSessions.REPORT, "informe", 4) {
        val (state, wait, since) = waiting(SessionWaitKind.Question, WaitSignal.Hook, t0 + 40 * minute)
        copy(
            state = state, waitingFor = wait, waitingSince = since, activity = SessionActivity.WaitingPermission,
            koeFootprint = SessionKoeFootprint.Koe, koeFootprintAt = t0 + 38 * minute,
            attentionRoute = QuestionRoute.Koe, attentionRoutedAt = t0 + 40 * minute,
            pendingPermission = PendingPermission(
                requestId = "r-" + KoeSessions.REPORT_QUESTION_ID, toolUseId = KoeSessions.REPORT_QUESTION_ID, tool = "AskUserQuestion",
                message = catalogText("permission_message", "message" to ""), allowAlways = false,
                question = question("¿Incluyo las ventas de octubre?", "Informe", listOf(QuestionOption(label = "Sí"), QuestionOption(label = "No"))),
                route = QuestionRoute.Koe, routedAt = t0 + 40 * minute,
            ),
        )
    }
    val data = session(KoeSessions.DATA, "datos", 5) {
        val (state, wait, since) = waiting(SessionWaitKind.Question, WaitSignal.Hook, t0 + 41 * minute)
        copy(
            state = state, waitingFor = wait, waitingSince = since, activity = SessionActivity.WaitingPermission,
            pendingPermission = PendingPermission(
                requestId = "r-" + KoeSessions.DATA_QUESTION_ID, toolUseId = KoeSessions.DATA_QUESTION_ID, tool = "AskUserQuestion",
                message = catalogText("permission_message", "message" to ""), allowAlways = false,
                question = question(
                    "¿Qué base de datos?", "Base de datos",
                    listOf(QuestionOption(label = "Postgres", description = "Relacional"), QuestionOption(label = "SQLite")),
                ),
                route = QuestionRoute.User, routedAt = t0 + 43 * minute, koeNote = KoeSessions.KOE_NOTE,
            ),
        )
    }
    val setup = session(KoeSessions.SETUP, "setup", 6) {
        val (state, wait, since) = waiting(SessionWaitKind.Blocked, WaitSignal.Protocol, t0 + 44 * minute)
        copy(state = state, waitingFor = wait.copy(reason = SessionBlockReason.StartupDialog, since = since), waitingSince = since, activity = SessionActivity.WaitingFolderTrust)
    }
    val migration = session(KoeSessions.MIGRATION, "migración", 7) {
        val (state, wait, since) = waiting(SessionWaitKind.Blocked, WaitSignal.Terminal, t0 + 45 * minute)
        copy(state = state, waitingFor = wait.copy(reason = SessionBlockReason.AgentDialog, since = since), waitingSince = since)
    }

    fun user(session: String, id: String, ts: Long, text: String) = ChatItem(
        id = id, sessionId = session, rev = 1, ts = ts, kind = ChatItemKind.User,
        user = ChatUser(text = text, voice = false, delivery = ChatUserDelivery.Delivered),
    )
    fun assistant(session: String, id: String, ts: Long, text: String) =
        ChatItem(id = id, sessionId = session, rev = 1, ts = ts, kind = ChatItemKind.Assistant, assistant = ChatAssistant(text = text))
    fun peer(session: String, id: String, ts: Long, peer: ChatPeer) =
        ChatItem(id = id, sessionId = session, rev = 1, ts = ts, kind = ChatItemKind.Peer, peer = peer)

    val chats = mapOf(
        KoeSessions.ORBIT to listOf(
            user(KoeSessions.ORBIT, "u-orbit-1", t0, "Actualiza la documentación de hoy y prepara el resumen"),
            assistant(KoeSessions.ORBIT, "a-orbit-1", t0 + minute, "Voy página a página; empiezo por las pendientes de revisión."),
        ),
        KoeSessions.LIGHTHOUSE to listOf(
            user(KoeSessions.LIGHTHOUSE, "u-lighthouse-1", t0 + 10 * minute, "Revisa los límites de la API"),
            assistant(KoeSessions.LIGHTHOUSE, "a-lighthouse-1", t0 + 19 * minute, "Le pregunto a orbit docs por la página 42 antes de seguir."),
        ),
        KoeSessions.WEB to listOf(
            user(KoeSessions.WEB, "u-web-1", t0 + 25 * minute, "Prepara la versión 2.4 de la web"),
            assistant(KoeSessions.WEB, "a-web-1", t0 + 29 * minute, "Lista: la build pasa y los tests también."),
            peer(
                KoeSessions.WEB, KoeSessions.KOE_ITEM_ID, t0 + 31 * minute,
                ChatPeer(
                    messageId = KoeSessions.KOE_ITEM_ID, text = "Despliega la 2.4 con ./deploy.sh production y avísame al acabar.",
                    outgoing = false, peerKind = ChatPeerKind.Koe, sessionName = "Koe",
                ),
            ),
            ChatItem(
                id = "perm-" + KoeSessions.DEPLOY_TOOL_USE_ID, sessionId = KoeSessions.WEB, rev = 1, ts = t0 + 32 * minute, kind = ChatItemKind.Permission,
                permission = ChatPermission(requestId = "r-" + KoeSessions.DEPLOY_TOOL_USE_ID, tool = "Bash", message = deploy, toolUseId = KoeSessions.DEPLOY_TOOL_USE_ID, options = deployOptions),
            ),
        ),
        KoeSessions.API to listOf(
            user(KoeSessions.API, "u-api-1", t0 + 33 * minute, "La API va lenta, mira qué pasa"),
            ChatItem(
                id = KoeSessions.DENIED_TOOL_USE_ID, sessionId = KoeSessions.API, rev = 2, ts = t0 + 34 * minute, kind = ChatItemKind.Tool,
                tool = ChatTool(
                    toolUseId = KoeSessions.DENIED_TOOL_USE_ID, name = "Bash",
                    input = mapOf("command" to KoeValue.Str("redis-cli -h prod FLUSHALL"), "description" to KoeValue.Str("Purge the production cache")),
                    state = ChatToolState.Denied, denialReason = KoeSessions.DENIAL_REASON,
                ),
            ),
            assistant(KoeSessions.API, "a-api-1", t0 + 35 * minute, "No he podido vaciar la caché de producción: el modo automático lo ha bloqueado. ¿Lo hago?"),
        ),
        KoeSessions.REPORT to listOf(
            user(KoeSessions.REPORT, "u-report-1", t0 + 38 * minute, "Haz el informe mensual de ventas"),
            assistant(KoeSessions.REPORT, "a-report-1", t0 + 39 * minute, "Antes, una pregunta."),
        ),
        KoeSessions.DATA to listOf(
            user(KoeSessions.DATA, "u-data-1", t0 + 39 * minute, "Añade la tabla de clientes"),
            assistant(KoeSessions.DATA, "a-data-1", t0 + 40 * minute, "Antes, una pregunta."),
        ),
    )

    val koe = QueueSender(kind = QueueSenderKind.Koe, sessionId = KoeSessions.KOE, name = "Koe")
    val lighthouseSender = QueueSender(kind = QueueSenderKind.Session, sessionId = KoeSessions.LIGHTHOUSE, name = "lighthouse api")
    fun entry(id: String, sender: QueueSender, kind: QueueEntryKind, at: Long, excerpt: String, waiting: QueueWaiting) =
        QueueEntry(id = id, sender = sender, kind = kind, queuedAt = at, excerpt = excerpt, waiting = waiting)
    fun peerOf(id: String, at: Long, text: String, kind: ChatPeerKind, name: String?) = peer(
        KoeSessions.ORBIT, id, at,
        ChatPeer(messageId = id, text = text, outgoing = false, peerKind = kind, sessionName = name),
    )
    val first = "orbit docs: ¿puedes revisar la página 42 antes de publicar?"
    val second = "orbit docs: la API ya devuelve las etiquetas de cada nota."
    val third = "Manda el resumen del día al equipo cuando acabes."
    val fourth = "KoeCode] Plan notice: the docs export is ready for review."
    val queue = listOf(
        QueuedMessage(
            entry("q-orbit-1", lighthouseSender, QueueEntryKind.Session, t0 + 21 * minute, first, QueueWaiting.TurnEnd),
            peerOf("q-orbit-1", t0 + 21 * minute, first, ChatPeerKind.Session, "lighthouse api"),
        ),
        QueuedMessage(
            entry("q-orbit-2", lighthouseSender, QueueEntryKind.Session, t0 + 24 * minute, second, QueueWaiting.Behind),
            peerOf("q-orbit-2", t0 + 24 * minute, second, ChatPeerKind.Session, "lighthouse api"),
        ),
        QueuedMessage(
            entry("q-orbit-3", koe, QueueEntryKind.Koe, t0 + 46 * minute, third, QueueWaiting.Behind),
            peerOf("q-orbit-3", t0 + 46 * minute, third, ChatPeerKind.Koe, "Koe"),
        ),
        QueuedMessage(
            entry("q-orbit-4", QueueSender(kind = QueueSenderKind.Engine), QueueEntryKind.Notice, t0 + 47 * minute, fourth, QueueWaiting.Behind),
            peerOf("q-orbit-4", t0 + 47 * minute, fourth, ChatPeerKind.App, null),
        ),
    )

    return Scenario(
        name = Scenarios.KOE_SESSIONS,
        hostName = "estudio",
        projects = listOf(project),
        sessions = listOf(orbit, lighthouse, web, api, report, data, setup, migration),
        chats = chats,
        language = Scenarios.SPANISH,
        queues = mapOf(KoeSessions.ORBIT to queue),
        escalations = listOf(
            FakeAlerts.escalation(
                KoeSessions.ESCALATION_DECISION, "Versión 2.4: ¿la publico hoy o el lunes?", "La build y los tests pasan; el lunes hay menos tráfico.",
                createdAt = t0 + 48 * minute, options = listOf("Hoy", "El lunes"), sessionId = KoeSessions.WEB, projectId = project.id,
            ),
            FakeAlerts.escalation(
                KoeSessions.ESCALATION_ACTION, "Correo: renueva la clave del proveedor", "Caduca mañana y solo tú tienes acceso a la consola.",
                createdAt = t0 + 49 * minute, projectId = project.id,
            ),
            FakeAlerts.escalation(
                KoeSessions.ESCALATION_NO_TOPIC, "¿Activo la copia en la nube también en la tablet?", "Hoy solo se copia el móvil.",
                createdAt = t0 + 47 * minute, options = listOf("Sí", "Ahora no"), projectId = project.id,
            ),
        ),
        escalationTopics = mapOf(KoeSessions.ESCALATION_DECISION to "Versión 2.4", KoeSessions.ESCALATION_ACTION to "Correo"),
    )
}
