// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.testing.scenario

import ai.koecode.koewire.AgentProvider
import ai.koecode.koewire.ChatItem
import ai.koecode.koewire.Frame
import ai.koecode.koewire.KoeValue
import ai.koecode.koewire.PendingPermission
import ai.koecode.koewire.ProjectUpsert
import ai.koecode.koewire.Session
import ai.koecode.koewire.SessionActivity
import ai.koecode.koewire.SessionState
import ai.koecode.koewire.SessionUpsert
import ai.koecode.koewire.SessionWait
import ai.koecode.koewire.SessionWaitKind
import ai.koecode.koewire.WaitSignal
import java.time.LocalDate
import java.time.LocalTime
import java.time.ZoneId

/**
 * The sessions of «chat-thread» ([Scenarios.CHAT_THREAD]): the chat's work thread as the engine sends it, the same turns as the Apple apps' demo (apple/Shared/Models/DemoThread.swift), in Spanish.
 */
object ChatThreadSessions {
    /** An ACP agent's turn: thought, plan, reads and a search, three edits (one a new file), two commands. */
    const val ACP_WORKING = "4c1f0d2a-7e3b-4a5c-9d6e-0f1a2b3c4d50"
    const val ACP_PERMISSION = "4c1f0d2a-7e3b-4a5c-9d6e-0f1a2b3c4d51"
    const val ACP_DONE = "4c1f0d2a-7e3b-4a5c-9d6e-0f1a2b3c4d52"

    const val ACP_FAILURE = "4c1f0d2a-7e3b-4a5c-9d6e-0f1a2b3c4d53"
    const val ACP_LONG = "4c1f0d2a-7e3b-4a5c-9d6e-0f1a2b3c4d54"

    /** A Claude Code turn in its chat: a thought without text, its to-do list, two edits and Bash without an exit code. */
    const val CLAUDE_WORKING = "4c1f0d2a-7e3b-4a5c-9d6e-0f1a2b3c4d60"
    const val CLAUDE_PERMISSION = "4c1f0d2a-7e3b-4a5c-9d6e-0f1a2b3c4d61"
    const val CLAUDE_DONE = "4c1f0d2a-7e3b-4a5c-9d6e-0f1a2b3c4d62"

    const val PROJECT = "4c1f0d2a-7e3b-4a5c-9d6e-0f1a2b3c4d4f"

    /** The command both permission moments wait on: its `tool_use_id`. */
    const val INSTALL_TOOL_USE_ID = "x1"

    /** The project's folder: Claude Code's input names files by their absolute path inside it. */
    const val FOLDER = "/home/dev/Desarrollos/recetas"

    /** The three moments of a turn, as the sessions' names end. */
    enum class Moment { Working, Permission, Done }
}

/**
 * «chat-thread»: one project, «recetas», with eight sessions including two alternate ACP endings, an ACP agent's and Claude Code's turn each at three moments:
 * working (an edit under way, the plan above the composer), waiting for a command's permission (the card in the thread),
 * and done (the permission answered, the final text, the turn's line, 9:33–9:37 today).
 * A turn under way started a minute before the scenario was built, so its line reads «Trabajando · 1 min …».
 */
internal fun Scenarios.chatThread(fixtures: Map<String, Frame>, now: Long = System.currentTimeMillis()): Scenario {
    val base = fixtures.message<SessionUpsert>("session.upsert").session.live()
    val project = fixtures.message<ProjectUpsert>("project.upsert@minimal").project.copy(
        id = ChatThreadSessions.PROJECT, rev = 1, name = "recetas", color = "orange", icon = "fork.knife", customIcon = null,
        rootDirectory = ChatThreadSessions.FOLDER, contextUpdatedBy = null, contextUpdatedBySession = null,
    )
    val zone = ZoneId.systemDefault()
    val doneStart = LocalDate.now(zone).atTime(LocalTime.of(9, 33)).atZone(zone).toInstant().toEpochMilli()
    val liveStart = now - 62_000

    val sessions = mutableListOf<Session>()
    val chats = mutableMapOf<String, List<ChatItem>>()
    var order = 0L
    for (acp in listOf(true, false)) {
        for (moment in ChatThreadSessions.Moment.entries) {
            val id = when (moment) {
                ChatThreadSessions.Moment.Working -> if (acp) ChatThreadSessions.ACP_WORKING else ChatThreadSessions.CLAUDE_WORKING
                ChatThreadSessions.Moment.Permission -> if (acp) ChatThreadSessions.ACP_PERMISSION else ChatThreadSessions.CLAUDE_PERMISSION
                ChatThreadSessions.Moment.Done -> if (acp) ChatThreadSessions.ACP_DONE else ChatThreadSessions.CLAUDE_DONE
            }
            val start = if (moment == ChatThreadSessions.Moment.Done) doneStart else liveStart
            val items = (if (acp) ChatThreadDemo.acp(moment) else ChatThreadDemo.claude(moment)).map { it.item(id, start) }
            val permission = items.lastOrNull { it.permission != null && it.permission!!.outcome == null }?.permission
            val session = base.copy(
                id = id, name = if (acp) "búsqueda" else "fotos", projectId = project.id, sortOrder = order++,
                path = "~/Desarrollos/recetas", fullPath = ChatThreadSessions.FOLDER, taskArea = null, isOrchestrator = false,
                agentSessionId = null,
                provider = if (acp) AgentProvider.Acp else AgentProvider.ClaudeCode,
                agent = if (acp) "gemini" else null,
                providerCapabilities = if (acp) emptyList() else base.providerCapabilities,
                state = when (moment) {
                    ChatThreadSessions.Moment.Working -> SessionState.Working
                    ChatThreadSessions.Moment.Permission -> SessionState.WaitingForUser
                    ChatThreadSessions.Moment.Done -> SessionState.Idle
                },
                activity = when (moment) {
                    ChatThreadSessions.Moment.Working -> SessionActivity.Working
                    ChatThreadSessions.Moment.Permission -> SessionActivity.WaitingPermission
                    ChatThreadSessions.Moment.Done -> SessionActivity.Idle
                },
                currentTool = if (moment == ChatThreadSessions.Moment.Working && !acp) "Edit" else null,
                waitingFor = permission?.let { SessionWait(kind = SessionWaitKind.Permission, signal = WaitSignal.Protocol) },
                waitingSince = permission?.let { liveStart + 91_000 },
                pendingPermission = permission?.let {
                    PendingPermission(
                        requestId = it.requestId, toolUseId = it.toolUseId, tool = it.tool, message = it.message, allowAlways = true, options = it.options,
                    )
                },
            )
            sessions += session
            chats[id] = items
            if (id == ChatThreadSessions.ACP_DONE) {
                for (ending in listOf(ChatThreadSessions.ACP_FAILURE, ChatThreadSessions.ACP_LONG)) {
                    sessions += session.copy(id = ending, sortOrder = order++)
                    chats[ending] = ChatThreadDemo.acp(moment, ending).map { it.item(ending, start) }
                }
            }
        }
    }
    return Scenario(
        name = Scenarios.CHAT_THREAD,
        hostName = "estudio",
        projects = listOf(project.copy(mainSessionId = ChatThreadSessions.ACP_DONE)),
        sessions = sessions,
        chats = chats,
    )
}

/** The items of the two turns, as DemoThread's: each at its second from the turn's start. */
private object ChatThreadDemo {
    class Item(val at: Int, val fields: Map<String, Any>) {
        fun item(sessionId: String, start: Long): ChatItem = ChatItem.fromValue(
            value(fields + mapOf("session_id" to sessionId, "rev" to 1, "ts" to start + at * 1_000L)),
        )
    }

    fun acp(moment: ChatThreadSessions.Moment, ending: String = ChatThreadSessions.ACP_DONE): List<Item> {
        val search = "src/api/busqueda.ts"
        val list = "src/components/ListaBusqueda.tsx"
        val test = "src/api/busqueda.test.ts"
        val items = mutableListOf(
            user("u1", 0, "La búsqueda de recetas se cuelga con muchos resultados. Pagínala y añade una prueba."),
            thought(
                "t1", 5, 6_000,
                "La búsqueda devuelve todo de una vez. Antes de tocar nada quiero ver la consulta del API y cómo pinta la lista " +
                    "los resultados; si el componente ya admite scroll infinito, basta con paginar el endpoint.",
            ),
            plan(12, acpPlan(moment)),
            tool("r1", 14, search, "read", locations = listOf(search), ms = 40),
            tool("s1", 15, "buscarRecetas en src", "search", input = mapOf("pattern" to "buscarRecetas"), ms = 120),
            tool("r2", 16, list, "read", locations = listOf(list), ms = 35),
            tool("r3", 17, "src/hooks/useBusqueda.ts", "read", locations = listOf("src/hooks/useBusqueda.ts"), ms = 30),
            assistant(
                "a1", 40,
                "La consulta pide las 400 recetas de golpe y la lista las pinta todas. Voy a paginar el endpoint con un cursor " +
                    "de 20 en 20 y a pedir la página siguiente al llegar al final de la lista.",
            ),
        )
        if (moment == ChatThreadSessions.Moment.Working) {
            items += tool("e1", 52, search, "edit", state = "running", locations = listOf(search), line = 12, diff = ACP_SEARCH_DIFF)
            return items
        }
        items += listOf(
            tool("e1", 52, search, "edit", locations = listOf(search), line = 12, ms = 60, diff = ACP_SEARCH_DIFF),
            tool("e2", 80, list, "edit", locations = listOf(list), line = 8, ms = 50, diff = ACP_LIST_DIFF),
            tool("e3", 110, test, "edit", locations = listOf(test), ms = 45, diff = ACP_TEST_DIFF),
        )
        val install = "npm install --save-dev msw"
        val options = listOf(
            mapOf("option_id" to "allow_once", "kind" to "allow_once", "name" to "Permitir una vez"),
            mapOf("option_id" to "allow_always", "kind" to "allow_always", "name" to "Permitir siempre «npm install»"),
            mapOf("option_id" to "reject_once", "kind" to "reject_once", "name" to "Rechazar"),
        )
        if (moment == ChatThreadSessions.Moment.Permission) {
            items += listOf(
                tool("x1", 130, install, "execute", state = "running", input = mapOf("command" to install)),
                permission("p1", 131, install, "x1", install, options),
            )
            return items
        }
        items += listOf(
            tool(
                "x1", 130, install, "execute", input = mapOf("command" to install),
                output = mapOf("text" to "added 18 packages, and audited 642 packages in 3s\n\nfound 0 vulnerabilities", "exit_code" to 0),
                ms = 3_100,
            ),
            permission("p1", 131, install, "x1", install, options, chosen = "allow_once"),
        )
        if (ending == ChatThreadSessions.ACP_FAILURE) {
            items += tool(
                "x2", 200, "npm test -- busqueda", "execute", state = "failed",
                input = mapOf("command" to "npm test -- busqueda"),
                output = mapOf("text" to "FAIL src/api/busqueda.test.ts\nExpected 20, received 400", "exit_code" to 1), ms = 8_000,
            )
            items += assistant("a2", 240, "Una prueba falla. La primera página devuelve 400 recetas en vez de 20.")
            return items
        }
        items += listOf(
            tool(
                "x2", 200, "npm test -- busqueda", "execute", input = mapOf("command" to "npm test -- busqueda"),
                output = mapOf("text" to ACP_TEST_OUTPUT, "exit_code" to 0), ms = 8_000,
            ),
        )
        if (ending == ChatThreadSessions.ACP_LONG) {
            fun command(id: String, at: Int, cmd: String, result: String, code: Int = 0) = tool(
                id, at, cmd, "execute", state = if (code == 0) "succeeded" else "failed",
                input = mapOf("command" to cmd), output = mapOf("text" to result, "exit_code" to code), ms = 1000,
            )
            fun edit(id: String, at: Int, file: String, before: String, after: String) = tool(
                id, at, file, "edit", locations = listOf(file), line = 1, ms = 100,
                diff = Diff(file, listOf(Diff.Hunk(1, 1, 1, 1, listOf("-$before", "+$after")))),
            )
            val hook = "src/hooks/useFiltros.ts"
            val bar = "src/components/BarraFiltros.tsx"
            val doc = "docs/busqueda.md"
            items += listOf(
                assistant("a3", 209, "La paginación ya va. Ahora miro cómo se guardan los filtros, porque al cambiar de página se pierden."),
                tool("r5", 210, hook, "read", locations = listOf(hook)),
                tool("r6", 211, bar, "read", locations = listOf(bar)),
                assistant("a4", 212, "El filtro vive en el estado del componente. Lo paso a la dirección de la página."),
                edit("e4", 213, hook, "const filtros = {};", "const filtros = leerFiltros(params);"),
                edit("e5", 214, "src/lib/filtros.ts", "return {};", "return { dieta: p.get('dieta') };"),
                edit("e6", 215, bar, "setFiltros({ dieta: v })", "cambiar('dieta', v)"),
                command("x3", 216, "npm run typecheck", "$bar(31,24): error TS2554\nExpected 1 arguments, but got 2.", 2),
                assistant("a5", 218, "Se me ha quedado la firma antigua en el hook. La corrijo y paso también las pruebas de la lista."),
                edit("e7", 219, hook, "const cambiar = setParams;", "const cambiar = (k, v) => setParams({ ...filtros, [k]: v });"),
                command("x4", 220, "npm run typecheck", "Found 0 errors."),
                command("x5", 222, "npm test -- filtros busqueda", "Tests 7 passed (7)"),
                assistant("a6", 224, "Todo en verde. Falta comprobar que la dirección vieja sigue funcionando y dejarlo escrito."),
                tool("r7", 225, doc, "read", locations = listOf(doc)),
                edit("e8", 226, doc, "Filtros", "Los filtros van en la dirección: `?dieta=vegana`."),
                command("x6", 227, "curl -s localhost:5173/recetas?pagina=2 | head -5", "<!doctype html>"),
                command("x7", 229, "git diff --stat", "7 files changed"),
            )
        }
        items += listOf(
            assistant(
                "a2", 240,
                "Listo. La búsqueda pide ahora 20 recetas por página y la lista carga la siguiente al llegar al final, así que " +
                    "con 400 resultados ya no se cuelga. He añadido `busqueda.test.ts` con tres casos y las 6 pruebas pasan. " +
                    "¿Quieres que lo suba a una rama?",
            ),
            files(241, listOf(Triple(search, "modified", ACP_SEARCH_DIFF), Triple(list, "modified", ACP_LIST_DIFF), Triple(test, "added", ACP_TEST_DIFF))),
        )
        return items
    }

    private fun acpPlan(moment: ChatThreadSessions.Moment): List<Map<String, Any>> {
        val steps = listOf(
            "Localizar la consulta de búsqueda",
            "Paginar el endpoint con cursor",
            "Cargar más al final de la lista",
            "Añadir una prueba",
            "Pasar las pruebas",
        )
        val done = when (moment) {
            ChatThreadSessions.Moment.Working -> 1
            ChatThreadSessions.Moment.Permission -> 3
            ChatThreadSessions.Moment.Done -> 5
        }
        return steps.mapIndexed { index, content ->
            buildMap {
                put("content", content)
                put("status", if (index < done) "completed" else if (index == done) "in_progress" else "pending")
                if (index == 1) put("priority", "high")
            }
        }
    }

    fun claude(moment: ChatThreadSessions.Moment): List<Item> {
        fun path(relative: String) = "${ChatThreadSessions.FOLDER}/$relative"
        val card = "src/components/TarjetaReceta.tsx"
        val photos = "src/api/fotos.ts"
        val items = mutableListOf(
            user("u1", 0, "Las fotos de la lista de recetas tardan mucho en salir. ¿Puedes usar miniaturas?"),
            // Claude Code often keeps its thinking to itself: a thought without text.
            thought("t1", 3, 4_000, ""),
            plan(8, claudePlan(moment)),
            tool("r1", 10, "Read", "read", input = mapOf("file_path" to path(card)), locations = listOf(card), ms = 30),
            tool("s1", 11, "Grep", "search", input = mapOf("pattern" to "foto_url", "path" to path("src")), locations = listOf("src"), ms = 90),
            tool("r2", 12, "Read", "read", input = mapOf("file_path" to path(photos)), locations = listOf(photos), ms = 25),
            assistant(
                "a1", 30,
                "Cada tarjeta descarga la foto original, de unos 3 MB. Voy a generar una miniatura de 400 px al subir la foto y " +
                    "a usarla en la lista.",
            ),
        )
        val photosDiff = claudePhotosDiff(photos)
        val cardDiff = claudeCardDiff(card)
        val photosInput = mapOf(
            "file_path" to path(photos), "old_string" to "export async function guardarFoto(",
            "new_string" to "import sharp from 'sharp'\n\nexport async function guardarFoto(",
        )
        if (moment == ChatThreadSessions.Moment.Working) {
            items += tool("e1", 45, "Edit", "edit", state = "running", input = photosInput, locations = listOf(photos))
            return items
        }
        val cardInput = mapOf(
            "file_path" to path(card), "old_string" to "src={receta.foto_url}",
            "new_string" to "src={receta.miniatura_url ?? receta.foto_url}",
        )
        items += listOf(
            tool("e1", 45, "Edit", "edit", input = photosInput, locations = listOf(photos), ms = 40, diff = photosDiff),
            tool("e2", 70, "Edit", "edit", input = cardInput, locations = listOf(card), ms = 35, diff = cardDiff),
        )
        val install = "npm install sharp"
        val installInput = mapOf("command" to install, "description" to "Install sharp")
        // Claude Code's options as the engine gives them: its own ids, no names.
        val options = listOf(
            mapOf("option_id" to "allow_once", "kind" to "allow_once"),
            mapOf("option_id" to "allow_always", "kind" to "allow_always"),
            mapOf("option_id" to "reject_once", "kind" to "reject_once"),
        )
        if (moment == ChatThreadSessions.Moment.Permission) {
            items += listOf(
                tool("x1", 90, "Bash", "execute", state = "running", input = installInput),
                permission("p1", 91, "Bash", "x1", install, options),
            )
            return items
        }
        items += listOf(
            // Bash's result has no exit status: the output alone.
            tool(
                "x1", 90, "Bash", "execute", input = installInput,
                output = mapOf("text" to "added 7 packages, and audited 649 packages in 4s\n\nfound 0 vulnerabilities"), ms = 4_200,
            ),
            permission("p1", 91, "Bash", "x1", install, options, chosen = "allow_once"),
            tool(
                "x2", 150, "Bash", "execute", input = mapOf("command" to "npm test -- fotos", "description" to "Run the photo tests"),
                output = mapOf("text" to CLAUDE_TEST_OUTPUT), ms = 5_400,
            ),
            assistant(
                "a2", 240,
                "Hecho: al subir una foto se guarda también una miniatura de 400 px en WebP, y la tarjeta la usa si existe. " +
                    "Cada tarjeta baja ahora unos 30 KB en vez de 3 MB. Las pruebas de fotos pasan.",
            ),
            files(241, listOf(Triple(photos, "modified", photosDiff), Triple(card, "modified", cardDiff))),
        )
        return items
    }

    private fun claudePlan(moment: ChatThreadSessions.Moment): List<Map<String, Any>> {
        val steps = listOf(
            "Ver cómo se cargan las fotos",
            "Generar una miniatura al subir la foto",
            "Usar la miniatura en la tarjeta",
            "Instalar sharp y pasar las pruebas",
        )
        val done = when (moment) {
            ChatThreadSessions.Moment.Working -> 1
            ChatThreadSessions.Moment.Permission -> 3
            ChatThreadSessions.Moment.Done -> 4
        }
        return steps.mapIndexed { index, content ->
            mapOf("content" to content, "status" to if (index < done) "completed" else if (index == done) "in_progress" else "pending")
        }
    }

    /** A diff as KoeWire's `Diff`: the hunks' ranges and their unified lines. */
    class Diff(val file: String, val hunks: List<Hunk>, val isNew: Boolean = false) {
        class Hunk(val oldStart: Int, val oldLines: Int, val newStart: Int, val newLines: Int, val lines: List<String>)

        val additions: Int get() = hunks.sumOf { hunk -> hunk.lines.count { it.startsWith("+") } }
        val deletions: Int get() = hunks.sumOf { hunk -> hunk.lines.count { it.startsWith("-") } }

        fun json(): Map<String, Any> = mapOf(
            "file_path" to file, "is_new_file" to isNew, "truncated" to false,
            "hunks" to hunks.map {
                mapOf("old_start" to it.oldStart, "old_lines" to it.oldLines, "new_start" to it.newStart, "new_lines" to it.newLines, "lines" to it.lines)
            },
        )
    }

    private val ACP_SEARCH_DIFF = Diff(
        "src/api/busqueda.ts",
        listOf(
            Diff.Hunk(
                12, 6, 12, 12,
                listOf(
                    " export async function buscarRecetas(",
                    "-  texto: string",
                    "+  texto: string,",
                    "+  cursor?: string,",
                    "+  limite = 20",
                    " ): Promise<PaginaRecetas> {",
                    "-  const resultados = await db.recetas.buscar(texto)",
                    "-  return { recetas: resultados }",
                    "+  const resultados = await db.recetas.buscar(texto, {",
                    "+    despuesDe: cursor,",
                    "+    limite: limite + 1,",
                    "+  })",
                    "+  const hayMas = resultados.length > limite",
                    "+  return { recetas: resultados.slice(0, limite), siguiente: hayMas ? resultados[limite - 1].id : undefined }",
                    " }",
                ),
            ),
        ),
    )

    private val ACP_LIST_DIFF = Diff(
        "src/components/ListaBusqueda.tsx",
        listOf(
            Diff.Hunk(
                8, 2, 8, 2,
                listOf("-  const { recetas } = useBusqueda(texto)", "+  const { recetas, cargarMas, cargando } = useBusqueda(texto)", " "),
            ),
            Diff.Hunk(
                41, 1, 41, 8,
                listOf(
                    "-  return <FlatList data={recetas} renderItem={Tarjeta} />",
                    "+  return (",
                    "+    <FlatList",
                    "+      data={recetas}",
                    "+      renderItem={Tarjeta}",
                    "+      onEndReached={cargarMas}",
                    "+      ListFooterComponent={cargando ? <Cargando /> : null}",
                    "+    />",
                    "+  )",
                ),
            ),
        ),
    )

    private val ACP_TEST_DIFF = Diff(
        "src/api/busqueda.test.ts",
        listOf(
            Diff.Hunk(
                0, 0, 1, 18,
                listOf(
                    "+import { buscarRecetas } from './busqueda'",
                    "+import { servidorDePrueba } from '../pruebas/servidor'",
                    "+",
                    "+test('devuelve 20 recetas y un cursor', async () => {",
                    "+  servidorDePrueba.conRecetas(400)",
                    "+  const pagina = await buscarRecetas('tarta')",
                    "+  expect(pagina.recetas).toHaveLength(20)",
                    "+  expect(pagina.siguiente).toBeDefined()",
                    "+})",
                    "+",
                    "+test('la última página no tiene cursor', async () => {",
                    "+  servidorDePrueba.conRecetas(30)",
                    "+  const primera = await buscarRecetas('tarta')",
                    "+  const segunda = await buscarRecetas('tarta', primera.siguiente)",
                    "+  expect(segunda.recetas).toHaveLength(10)",
                    "+  expect(segunda.siguiente).toBeUndefined()",
                    "+})",
                    "+",
                ),
            ),
        ),
        isNew = true,
    )

    private val ACP_TEST_OUTPUT = """
        > recetas@2.4.0 test
        > vitest run busqueda

         ✓ src/api/busqueda.test.ts (3)
         ✓ src/components/ListaBusqueda.test.tsx (3)

         Test Files  2 passed (2)
              Tests  6 passed (6)
           Duration  1.82s
    """.trimIndent()

    private fun claudePhotosDiff(file: String) = Diff(
        file,
        listOf(
            Diff.Hunk(1, 2, 1, 4, listOf("+import sharp from 'sharp'", "+", " import { almacen } from './almacen'", " ")),
            Diff.Hunk(
                14, 4, 16, 6,
                listOf(
                    " export async function guardarFoto(receta: Receta, foto: Buffer) {",
                    "   const url = await almacen.subir(`fotos/${'$'}{receta.id}.jpg`, foto)",
                    "-  return { foto_url: url }",
                    "+  const miniatura = await sharp(foto).resize(400).webp({ quality: 80 }).toBuffer()",
                    "+  const miniaturaUrl = await almacen.subir(`miniaturas/${'$'}{receta.id}.webp`, miniatura)",
                    "+  return { foto_url: url, miniatura_url: miniaturaUrl }",
                    " }",
                ),
            ),
        ),
    )

    private fun claudeCardDiff(file: String) = Diff(
        file,
        listOf(
            Diff.Hunk(
                22, 3, 22, 3,
                listOf("     <img", "-      src={receta.foto_url}", "+      src={receta.miniatura_url ?? receta.foto_url}", "       alt={receta.titulo}"),
            ),
        ),
    )

    private val CLAUDE_TEST_OUTPUT = """
        > recetas@2.4.0 test
        > vitest run fotos

         ✓ src/api/fotos.test.ts (4)
         ✓ src/components/TarjetaReceta.test.tsx (2)

         Test Files  2 passed (2)
              Tests  6 passed (6)
           Duration  1.24s
    """.trimIndent()

    private fun user(id: String, at: Int, text: String) =
        Item(at, mapOf("id" to id, "kind" to "user", "user" to mapOf("text" to text, "voice" to false, "delivery" to "delivered")))

    private fun assistant(id: String, at: Int, text: String) =
        Item(at, mapOf("id" to id, "kind" to "assistant", "assistant" to mapOf("text" to text)))

    private fun thought(id: String, at: Int, ms: Int, text: String) =
        Item(at, mapOf("id" to id, "kind" to "thought", "thought" to mapOf("text" to text, "duration_ms" to ms)))

    private fun plan(at: Int, entries: List<Map<String, Any>>) =
        Item(at, mapOf("id" to "plan-1", "kind" to "plan", "plan" to mapOf("entries" to entries)))

    private fun tool(
        id: String,
        at: Int,
        name: String,
        kind: String,
        state: String = "succeeded",
        input: Map<String, Any> = emptyMap(),
        locations: List<String> = emptyList(),
        line: Int? = null,
        output: Map<String, Any>? = null,
        ms: Int? = null,
        diff: Diff? = null,
    ): Item {
        val tool = buildMap<String, Any> {
            put("tool_use_id", id)
            put("name", name)
            put("input", input)
            put("state", state)
            put("kind", kind)
            if (locations.isNotEmpty()) put("locations", locations.map { path -> if (line != null) mapOf("path" to path, "line" to line) else mapOf("path" to path) })
            output?.let { put("output", mapOf("truncated" to false) + it) }
            ms?.let { put("duration_ms", it) }
            diff?.let { put("diff", it.json()) }
        }
        return Item(at, mapOf("id" to id, "kind" to "tool", "tool" to tool))
    }

    private fun permission(
        id: String,
        at: Int,
        tool: String,
        toolUseId: String,
        command: String,
        options: List<Map<String, Any>>,
        chosen: String? = null,
    ): Item {
        val permission = buildMap<String, Any> {
            put("request_id", "request-$id")
            put("tool", tool)
            put("tool_use_id", toolUseId)
            put("options", options)
            put("message", catalogText("permission_run", "command" to command).toValue())
            if (chosen != null) {
                put("outcome", "allowed")
                put("option_id", chosen)
            }
        }
        return Item(at, mapOf("id" to id, "kind" to "permission", "permission" to permission))
    }

    private fun files(at: Int, changes: List<Triple<String, String, Diff>>) = Item(
        at,
        mapOf(
            "id" to "files-1", "kind" to "files",
            "files" to mapOf(
                "files" to changes.map { (path, status, diff) ->
                    mapOf("path" to path, "status" to status, "additions" to diff.additions, "deletions" to diff.deletions)
                },
            ),
        ),
    )

    /** [any] as a KoeValue: maps, lists, strings, numbers, booleans and values. */
    private fun value(any: Any): KoeValue = when (any) {
        is KoeValue -> any
        is String -> KoeValue.Str(any)
        is Int -> KoeValue.Int(any.toLong())
        is Long -> KoeValue.Int(any)
        is Boolean -> KoeValue.Bool(any)
        is List<*> -> KoeValue.Arr(any.map { value(requireNotNull(it)) })
        is Map<*, *> -> KoeValue.Obj(any.entries.associate { (key, item) -> key as String to value(requireNotNull(item)) })
        else -> error("Not a KoeWire value: ${any::class.simpleName}")
    }
}
