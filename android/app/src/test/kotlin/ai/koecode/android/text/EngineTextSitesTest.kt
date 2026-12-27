// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android.text

import ai.koecode.android.common.ActionProblem
import ai.koecode.android.common.EngineRefusal
import ai.koecode.android.common.shown
import ai.koecode.android.feature.chat.shown
import ai.koecode.android.feature.chat.shownName
import ai.koecode.koewire.ChatError
import ai.koecode.koewire.ChatPeer
import ai.koecode.koewire.ChatPeerKind
import ai.koecode.koewire.Text
import org.junit.Assert.assertEquals
import org.junit.Test

/**
 * Every place where the app shows a text of the engine, resolved with the app's real
 * strings: the Spanish translation of a known code, and the English fallback of a code the app does not know.
 *
 * The permission's message (`PendingPermission.message`) is resolved here as the card (`engineTextRenderer`) and the
 * notification (`Context.engineText`) resolve it; voice speaks it in its own language (VoiceSessionReaderTest).
 */
class EngineTextSitesTest {
    private val english = AppStrings.english
    private val spanish = AppStrings.spanish

    @Test
    fun eachSiteTranslatesKnownCodesAndFallsBackForUnknownOnes() {
        data class Site(
            val known: Text, val translated: String, val original: String,
            val unknown: Text, val empty: String,
            val show: (Text, EngineTextRenderer) -> String,
        )
        val sites = listOf(
            Site(
                text("agent_start_timeout", "agent" to str("Codex"), "timeout" to int(30_000),
                    "error" to str("context deadline exceeded"), fallback = "The Codex server did not answer within 30s: context deadline exceeded"),
                "El servidor de Codex no respondió en 30 s: context deadline exceeded",
                "The Codex server did not answer within 30 s: context deadline exceeded",
                Text(code = "some_future_code", text = "Something new happened."), "Error",
            ) { message, renderer -> ChatError(message = message).shown(renderer) },
            Site(
                text("permission_run", "command" to str("rm -rf build/"), fallback = "Run: rm -rf build/"),
                "Ejecutar: rm -rf build/", "Run: rm -rf build/",
                Text(code = "permission_future", text = "Approve the deploy"), "",
            ) { message, renderer -> renderer.render(message) },
            Site(
                text("process_error_folder_missing", "folder" to str("/nope"), fallback = "The folder /nope does not exist."),
                "No existe la carpeta /nope.", "The folder /nope does not exist.",
                Text(code = "git_future_reason", text = "Nothing to commit"), "El motor no lo hizo. Inténtalo de nuevo.",
            ) { message, renderer -> EngineRefusal.Detail(message).shown(renderer) },
        )
        for (site in sites) {
            assertEquals(site.known.code, site.translated, site.show(site.known, spanish))
            assertEquals(site.known.code, site.original, site.show(site.known, english))
            assertEquals(site.unknown.code, site.unknown.text, site.show(site.unknown, spanish))
            assertEquals(site.unknown.code, site.empty, site.show(site.unknown.copy(text = ""), spanish))
        }
    }

    @Test
    fun permissionMessagesKeepTheCommandsOwnWords() {
        assertEquals("Editar archivo", spanish.render(Text(code = "permission_edit_file", text = "Edit file")))
        assertEquals("the CLI's own words, as they came", "¿Borro build/?", spanish.render(text("permission_message", "message" to str("¿Borro build/?"), fallback = "¿Borro build/?")))
    }

    // --- The other side of a message between sessions (ChatPeer.peer_kind) ---

    @Test
    fun eachPeerKindHasTheAppsLabel() {
        val spanishString = AppStrings.spanishString
        val englishString = AppStrings.englishString

        assertEquals("Koe, en tu nombre", peer(ChatPeerKind.Koe).shownName(spanishString))
        assertEquals("KoeCode", peer(ChatPeerKind.App).shownName(spanishString))
        assertEquals("Una tarea en segundo plano", peer(ChatPeerKind.BackgroundTask).shownName(spanishString))
        assertEquals("Koe, on your behalf", peer(ChatPeerKind.Koe).shownName(englishString))
        assertEquals("A background task", peer(ChatPeerKind.BackgroundTask).shownName(englishString))
        assertEquals("a name only goes with a session", "Koe, en tu nombre", peer(ChatPeerKind.Koe, "web").shownName(spanishString))
    }

    @Test
    fun aSessionPeerIsItsNameAsItCame() {
        val spanishString = AppStrings.spanishString

        assertEquals("web-api", peer(ChatPeerKind.Session, "web-api").shownName(spanishString))
        assertEquals("Otra sesión", peer(ChatPeerKind.Session).shownName(spanishString))
        assertEquals("Otra sesión", peer(ChatPeerKind.Session, " ").shownName(spanishString))
    }

    @Test
    fun aPeerKindTheAppDoesNotKnowIsNamedLikeASession() {
        val spanishString = AppStrings.spanishString

        assertEquals("Otra sesión", peer(ChatPeerKind.Unknown("robot")).shownName(spanishString))
        assertEquals("Robo", peer(ChatPeerKind.Unknown("robot"), "Robo").shownName(spanishString))
    }

    // --- A refused call: the processes' form and actions, Git's commit (RpcError.detail) ---

    @Test
    fun aRefusalWithoutDetailIsItsMessageAsBefore() {
        assertEquals("nothing to commit, working tree clean", EngineRefusal.Message("nothing to commit, working tree clean").shown(spanish))
    }

    // --- The snackbar of an action that was not done (ActionProblem): tasks, sessions, chat, knowledge… ---

    @Test
    fun aRefusedActionsSnackbarSaysTheEnginesReason() {
        val refused = ActionProblem.Failed(
            EngineRefusal.Detail(text("process_error_folder_missing", "folder" to str("/nope"), fallback = "The folder /nope does not exist.")),
        )

        assertEquals("No existe la carpeta /nope.", refused.shown(spanish, AppStrings.spanishString))
        assertEquals("locked", ActionProblem.Failed(EngineRefusal.Message("locked")).shown(spanish, AppStrings.spanishString))
        assertEquals("El motor no lo hizo. Inténtalo de nuevo.", ActionProblem.Failed().shown(spanish, AppStrings.spanishString))
    }

    private companion object {
        fun peer(kind: ChatPeerKind, sessionName: String? = null) =
            ChatPeer(messageId = "m1", text = "hola", outgoing = false, peerKind = kind, sessionName = sessionName)
    }
}
