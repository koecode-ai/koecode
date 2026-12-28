// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android.feature.chat

import ai.koecode.koewire.ChatPermission
import ai.koecode.koewire.KoeJson
import java.io.File
import ai.koecode.android.TestFixtures
import ai.koecode.android.feature.chat.ChatScrollRule.Action
import ai.koecode.android.feature.chat.ChatScrollRule.Event
import ai.koecode.android.feature.chat.ChatScrollRule.State
import ai.koecode.android.navigation.FilesRoute
import ai.koecode.koewire.ChatTool
import ai.koecode.koewire.ChatToolKind
import ai.koecode.koewire.ChatToolState
import ai.koecode.koewire.KoeValue
import ai.koecode.koewire.SessionActivity
import ai.koecode.state.ClientState
import ai.koecode.state.SessionRef
import ai.koecode.state.chat.ChatEntry
import ai.koecode.state.chat.ChatThreadBlock
import ai.koecode.state.chat.ChatThread
import ai.koecode.koewire.ChatFiles
import ai.koecode.state.chat.SessionChat
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNotEquals
import org.junit.Assert.assertNotNull
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test

/** The chat page's work thread: its blocks, the pending permission's card, the way into Files and the scroll rule. */
class ChatThreadPageTest {
    @Test fun appNoticeDisclosure() {
        val file = File(System.getProperty("koecode.chatThreadPaths")).resolveSibling("notices.json")
        for ((text, expected) in (KoeJson.read(file.readText()) as KoeValue.Obj).value) {
            assertEquals(text, (expected as KoeValue.Bool).value, canFoldNotice(text))
        }
    }

    @Test
    fun sharedScrollSequences() {
        val file = File(System.getProperty("koecode.chatThreadPaths")).resolveSibling("scroll.json")
        for (sequence in (KoeJson.read(file.readText()) as KoeValue.Arr).value) {
            var state = State()
            for (value in (sequence as KoeValue.Arr).value) {
                val step = (value as KoeValue.Str).value
                val event = when (step.substringBefore(' ')) {
                    "open", "close" -> {
                        state = ChatScrollRule.decide(state, Event.Disclosure).first
                        Event.ScrollEnded(step.contains(" visible "))
                    }
                    "up", "down" -> Event.ScrollEnded(step.startsWith("down"))
                    "send" -> Event.Sent
                    "permission" -> Event.PermissionArrived("p")
                    else -> Event.Arrived
                }
                state = ChatScrollRule.decide(state, event).first
                assertEquals(step, step.endsWith("follow"), state.following)
            }
        }
    }

    private val ref = SessionRef("e1", "s")

    @Test
    fun sharedProjectPathsReachFiles() {
        val table = File(System.getProperty("koecode.chatThreadPaths"))
        val paths = (KoeJson.read(table.readText()) as KoeValue.Obj).value
        for ((path, value) in paths) {
            val expected = (value as? KoeValue.Str)?.value
            assertEquals(path, expected?.let { FilesRoute("e1", "s", "/srv/$it", true, 42) },
                ThreadFileOpener.route(ref, "/srv", path, 42))
        }
    }

    private fun chat(vararg entries: ChatEntry) = SessionChat().upsertAll(entries.toList()).copy(loaded = true)

    private val prompt = ChatEntry.User("u1", "s", 1, 10, "Instala las dependencias", voice = false, delivery = ChatEntry.Delivery.Delivered, deviceName = null)

    /** The item the engine makes of the request [page]'s session waits on. */
    private val asking = ChatEntry.Permission(
        "perm-toolu_1", "s", 1, 21,
        TestFixtures.permission().let { ChatPermission(requestId = it.requestId, tool = it.tool, message = it.message, toolUseId = it.toolUseId, options = it.options) },
    )

    private val install = ChatEntry.Tool(
        "toolu_1", "s", 1, 20,
        ChatTool(toolUseId = "toolu_1", name = "Bash", input = mapOf("command" to KoeValue.Str("npm install")), state = ChatToolState.Running, kind = ChatToolKind.Execute),
    )

    private fun page(chat: SessionChat, ownView: SessionView = SessionView.Chat): ChatPageModel {
        val session = TestFixtures.session("s", activity = SessionActivity.WaitingPermission, pending = TestFixtures.permission("Bash"))
            .copy(agentTerminalOpenOn = TestFixtures.DEVICE.takeIf { ownView == SessionView.Terminal })
        val engine = TestFixtures.engine("e1", sessions = listOf(session), chats = mapOf("s" to chat))
        return ChatPageModel.of(ClientState(listOf(engine)), ref, ownView = ownView)!!
    }

    @Test
    fun filesOnlyExtendTheTurnAndTheClockOccupiesExactlyOnePlace() {
        val files = ChatEntry.Files("files", "s", 1, 21, ChatFiles(emptyList()))
        val calls = listOf(prompt, install, files, install.copy(id = "second", ts = 22, tool = install.tool.copy(toolUseId = "second")))
        val active = ThreadList(ChatThread.blocks(calls, working = true))
        assertEquals(listOf("u1", "steps-toolu_1"), active.entries.map { it.id })
        assertEquals(2, (active.entries.last() as ChatThreadBlock.Steps).steps.size)
        assertTrue(active.footerFor(active.entries.last())!!.working)
        assertNull(active.footerFor(active.entries.first()))
        val history = calls + ChatEntry.Assistant("answer", "s", 1, 30, "Finished") + files.copy(id = "last", ts = 40)
        for (working in listOf(true, false)) {
            val list = ThreadList(ChatThread.blocks(history, working))
            assertEquals(listOf("u1", "steps-toolu_1", "answer", "meta-u1"), list.entries.map { it.id })
            assertEquals(ChatThreadBlock.Meta("meta-u1", 10, 40, 2, working), list.entries.last())
            assertTrue(list.entries.all { list.footerFor(it) == null })
        }
    }

    @Test
    fun aPendingPermissionIsACardAtItsCall() {
        val page = page(chat(prompt, install, asking))
        val card = page.blocks.filterIsInstance<ChatThreadBlock.Permission>().single()
        assertEquals("toolu_1", card.call?.id)
        assertEquals("perm-toolu_1", card.id)
        assertNotNull(page.permission)
        assertTrue("no «Procesando» while the card waits", !page.processingLine)
        assertTrue("no working line while the card waits", page.blocks.none { it is ChatThreadBlock.Meta && it.working })
    }

    @Test
    fun aPendingPermissionWithoutItsCallIsACardAtTheEnd() {
        val page = page(chat(prompt, asking))
        assertEquals("perm-toolu_1", (page.blocks.last() as ChatThreadBlock.Permission).id)
        assertNull(page.blocks.filterIsInstance<ChatThreadBlock.Permission>().single().call)
    }

    /** Terminal → chat → terminal: the entries, the blocks and the permission card are the same on either side. */
    @Test
    fun theTerminalAndTheChatKeepTheSameThread() {
        val chat = chat(prompt, install, asking)
        val inChat = page(chat, SessionView.Chat)
        val inTerminal = page(chat, SessionView.Terminal)
        assertNotEquals(inChat.showsTerminal, inTerminal.showsTerminal)
        assertEquals(inChat.entries, inTerminal.entries)
        assertEquals(inChat.blocks, inTerminal.blocks)
        assertEquals(inChat.permission, inTerminal.permission)
        val back = page(chat, SessionView.Chat)
        assertEquals(inChat.blocks, back.blocks)
        assertEquals(inChat.permission, back.permission)
    }

    // --- «Abrir en Archivos» ----------------------------------------------------------------------------

    @Test
    fun aRelativePathOpensInTheSessionsFiles() {
        assertEquals(
            FilesRoute("e1", "s", "/srv/recetas/src/api/busqueda.ts", file = true),
            ThreadFileOpener.route(ref, "/srv/recetas", "src/api/busqueda.ts"),
        )
        assertEquals(FilesRoute("e1", "s", "/srv/recetas/a.ts", file = true), ThreadFileOpener.route(ref, "/srv/recetas/", "./a.ts"))
        assertEquals(FilesRoute("e1", "s", "C:\\proyectos\\notas\\a.txt", file = true), ThreadFileOpener.route(ref, "C:\\proyectos\\notas", "a.txt"))
    }

    @Test
    fun anAbsolutePathOrAnUnknownFolderOpensNothing() {
        for (path in listOf("src/a.ts", "./src/a.ts", "src//a.ts", "src\\a.ts")) {
            assertEquals(FilesRoute("e1", "s", "/srv/src/a.ts", true, 42), ThreadFileOpener.route(ref, "/srv", path, 42))
            assertEquals(FilesRoute("e1", "s", "C:\\p\\src\\a.ts", true), ThreadFileOpener.route(ref, "C:/p", path, 0))
        }
        for (path in listOf(".", " ", "../a", "src\\..\\a", "C:a", "./C:/a", "\\\\host\\a", "/a", "~/a", "a\u0000")) {
            assertNull(path, ThreadFileOpener.route(ref, "/srv", path))
        }
        for (folder in listOf("", "relative", "C:", "/srv/../tmp", "\\\\server")) {
            assertNull(folder, ThreadFileOpener.route(ref, folder, "src/a.ts"))
        }
        assertNull(ThreadFileOpener.route(ref, "/srv/recetas", "/etc/hosts"))
        assertNull(ThreadFileOpener.route(ref, "/srv/recetas", "C:\\x.txt"))
        assertNull(ThreadFileOpener.route(ref, "", "src/a.ts"))
    }

    // --- Scrolling --------------------------------------------------------------------------------------

    @Test
    fun theScrollRule() {
        val following = State(following = true)
        val up = State(following = false)
        val table = listOf(
            // A drag stops following; the end of a scroll at the bottom resumes it, elsewhere it does not.
            Triple(following, Event.Drag, up to Action.None),
            Triple(up, Event.ScrollEnded(atBottom = true), following to Action.None),
            Triple(following, Event.ScrollEnded(atBottom = false), up to Action.None),
            Triple(following, Event.Arrived, following to Action.ToBottom),
            Triple(up, Event.Arrived, up to Action.None),
            Triple(up, Event.Sent, following to Action.ToBottom),
            // A permission that arrives while scrolled up is brought into view; following, the bottom shows it.
            Triple(up, Event.PermissionArrived("perm-1"), up to Action.ToBlock("perm-1")),
            Triple(following, Event.PermissionArrived("perm-1"), following to Action.ToBottom),
            // A row opened: pause following before the detail changes size.
            Triple(following, Event.Disclosure, up to Action.None),
            Triple(up, Event.Disclosure, up to Action.None),
        )
        for ((state, event, expected) in table) assertEquals("$state $event", expected, ChatScrollRule.decide(state, event))
    }
}
