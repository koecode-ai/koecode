// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.
//
// The two made-up sessions of the work thread's captures, each in its
// three moments: an ACP agent (Gemini CLI) paginating the recipes search, the mockup's session,
// and Claude Code in chat mode putting thumbnails in the recipe list, with TodoWrite as its plan,
// Edit's diffs and Bash's output without an exit code. Both are written as the engine's KoeWire
// chat items and go through the history's conversion (`HostSessionFeed.messages(for:)`), so the
// captures show what an engine would make the app draw. The iPhone and iPad take them
// through ScreenshotDemo's `chat…` scenes and the Mac through ViewCaptureTests.chatThreadSessions.
// Debug builds only.

#if DEBUG
import Foundation
import KoeWire

@MainActor
enum DemoThread {
    enum Scenario: String, CaseIterable {
        case acp, failure, long
        case claude
    }

    enum Moment: String, CaseIterable {
        /// The turn at work, an edit in course and the plan above the composer.
        case working
        /// The agent waits for the user to let it run a command: the card in the thread.
        case permission
        /// The turn finished: the answered permission as a step, the final text and
        /// the turn's time.
        case done
    }

    /// The pending permission of the `permission` moment, as the session's state keeps it.
    struct Pending {
        let requestId: String
        let tool: String
        let toolUseId: String
        let message: String
        let options: [PermissionChoice]
    }

    /// Fills the session the way the engine's session list and chat would in `moment`: its
    /// chat, its turn in course, its pending permission and its agent, with the agent's
    /// terminal on no device, so the agent's view is the chat.
    static func apply(_ agent: Scenario, _ moment: Moment, to session: inout SessionSnapshot, now: Date = Date()) {
        let folder = session.fullPath
        session.messages = messages(agent, moment, folder: folder, now: now)
        let working = moment != .done
        session.isProcessing = working
        session.isThinking = working
        session.currentToolName = moment == .working ? (agent == .claude ? "Edit" : nil) : nil
        let pending = moment == .permission ? pending(agent, folder: folder) : nil
        session.isWaitingPermission = pending != nil
        session.pendingPermissionTool = pending?.tool
        session.pendingPermissionRequestId = pending?.requestId
        session.pendingPermissionToolUseId = pending?.toolUseId
        session.pendingPermissionMessage = pending?.message
        session.pendingPermissionOptions = pending?.options
        session.pendingPermissionAllowAlways = true
        session.engineState = pending != nil ? .waiting(.permission) : working ? .working : .idle
        switch agent {
        case .acp, .failure, .long:
            session.agentProvider = AgentProvider.acp.rawValue
            session.agentCatalogId = "gemini"
            session.agentCapabilities = []
        case .claude:
            session.agentProvider = AgentProvider.claudeCode.rawValue
            session.agentCatalogId = nil
            session.agentCapabilities = nil
        }
        // The engine says where terminals are open and the agent's is open on none: the agent's
        // view is its chat on every device, Claude Code's too.
        session.terminalDevice = session.terminalDevice ?? "demo-device"
        session.agentTerminalOpenOn = nil
    }

    /// The session's chat in `moment`. The finished turn runs from 9:33 to 9:37 today; a turn
    /// at work started a minute ago, so its line reads «Working · 1 min …».
    static func messages(_ agent: Scenario, _ moment: Moment, folder: String, now: Date = Date()) -> [ChatMessage] {
        let start = moment == .done
            ? Calendar.current.startOfDay(for: now).addingTimeInterval(9 * 3600 + 33 * 60)
            : now.addingTimeInterval(-62)
        let items = switch agent {
        case .acp, .failure, .long: acpItems(moment, scenario: agent)
        case .claude: claudeItems(moment, folder: folder)
        }
        return HostSessionFeed.messages(for: items.compactMap { chatItem($0, start: start) })
    }

    // MARK: - The ACP session (the mockup's)

    private static func acpItems(_ moment: Moment, scenario: Scenario = .acp) -> [Item] {
        let search = "src/api/busqueda.ts", list = "src/components/ListaBusqueda.tsx"
        let test = "src/api/busqueda.test.ts"
        var items: [Item] = [
            user("u1", at: 0, DemoText.text(
                "La búsqueda de recetas se cuelga con muchos resultados. Pagínala y añade una prueba.",
                en: "The recipe search hangs with many results. Paginate it and add a test.")),
            thought("t1", at: 5, ms: 6_000, DemoText.text(
                "La búsqueda devuelve todo de una vez. Antes de tocar nada quiero ver la consulta del API y cómo pinta la lista los resultados; si el componente ya admite scroll infinito, basta con paginar el endpoint.",
                en: "The search returns everything at once. Before touching anything I want to see the API's query and how the list draws the results; if the component already supports infinite scroll, paginating the endpoint is enough.")),
            plan(at: 12, acpPlan(moment)),
            tool("r1", at: 14, name: search, kind: "read", locations: [search], ms: 40),
            tool("s1", at: 15, name: "buscarRecetas en src", kind: "search", input: ["pattern": "buscarRecetas"], ms: 120),
            tool("r2", at: 16, name: list, kind: "read", locations: [list], ms: 35),
            tool("r3", at: 17, name: "src/hooks/useBusqueda.ts", kind: "read", locations: ["src/hooks/useBusqueda.ts"], ms: 30),
            assistant("a1", at: 40, DemoText.text(
                "La consulta pide las 400 recetas de golpe y la lista las pinta todas. Voy a paginar el endpoint con un cursor de 20 en 20 y a pedir la página siguiente al llegar al final de la lista.",
                en: "The query asks for all 400 recipes at once and the list draws them all. I'll paginate the endpoint with a cursor, 20 at a time, and ask for the next page at the end of the list.")),
        ]
        if moment == .working {
            items.append(tool("e1", at: 52, name: search, kind: "edit", state: "running", locations: [search],
                              line: 12, diff: acpSearchDiff))
            return items
        }
        items += [
            tool("e1", at: 52, name: search, kind: "edit", locations: [search], line: 12, ms: 60, diff: acpSearchDiff),
            tool("e2", at: 80, name: list, kind: "edit", locations: [list], line: 8, ms: 50, diff: acpListDiff),
            tool("e3", at: 110, name: test, kind: "edit", locations: [test], ms: 45, diff: acpTestDiff),
        ]
        let install = "npm install --save-dev msw"
        let options: [[String: Any]] = [
            ["option_id": "allow_once", "kind": "allow_once", "name": DemoText.text("Permitir una vez", en: "Allow once")],
            ["option_id": "allow_always", "kind": "allow_always",
             "name": DemoText.text("Permitir siempre «npm install»", en: "Always allow «npm install»")],
            ["option_id": "reject_once", "kind": "reject_once", "name": DemoText.text("Rechazar", en: "Reject")],
        ]
        if moment == .permission {
            items += [
                tool("x1", at: 130, name: install, kind: "execute", state: "running", input: ["command": install]),
                permission("p1", at: 131, tool: install, toolUseId: "x1", command: install, options: options),
            ]
            return items
        }
        items += [
            tool("x1", at: 130, name: install, kind: "execute", input: ["command": install],
                 output: ["text": "added 18 packages, and audited 642 packages in 3s\n\nfound 0 vulnerabilities", "exit_code": 0],
                 ms: 3_100),
            permission("p1", at: 131, tool: install, toolUseId: "x1", command: install, options: options,
                       chosen: "allow_once"),
        ]
        if scenario == .failure {
            items += [
                command("x0", 190, "npm test -- busqueda", "ListaBusqueda.test.tsx\nTypeError: cargarMas is not a function\n1 failed | 5 passed", exit: 1),
                assistant("fix", at: 198, DemoText.text("El hook todavía no devuelve `cargarMas`. Lo corrijo y repito las pruebas.",
                                                      en: "The hook doesn't return `cargarMas` yet. I'll fix it and rerun the tests.")),
                edit("e4", 204, "src/hooks/useBusqueda.ts", "return { recetas }", "return { recetas, cargarMas }"),
            ]
        }
        items.append(command("x2", 212, "npm test -- busqueda", acpTestOutput, ms: 8_000))
        if scenario == .long { items += filterItems() }
        items += [
            assistant("a2", at: 240, DemoText.text(
                "Listo. La búsqueda pide ahora 20 recetas por página y la lista carga la siguiente al llegar al final, así que con 400 resultados ya no se cuelga. He añadido `busqueda.test.ts` con tres casos y las 6 pruebas pasan. ¿Quieres que lo suba a una rama?",
                en: "Done. The search now asks for 20 recipes a page and the list loads the next one at its end, so it no longer hangs with 400 results. I added `busqueda.test.ts` with three cases and the 6 tests pass. Shall I push it to a branch?")),
            files(at: 241, [(search, "modified", acpSearchDiff), (list, "modified", acpListDiff), (test, "added", acpTestDiff)]),
        ]
        return items
    }

    private static func command(_ id: String, _ at: TimeInterval, _ name: String, _ text: String,
                                exit: Int = 0, ms: Int = 6_000) -> Item {
        tool(id, at: at, name: name, kind: "execute", state: exit == 0 ? "succeeded" : "failed",
             input: ["command": name], output: ["text": text, "exit_code": exit], ms: ms)
    }

    private static func edit(_ id: String, _ at: TimeInterval, _ path: String, _ old: String, _ new: String) -> Item {
        tool(id, at: at, name: path, kind: "edit", locations: [path], line: 12, ms: 1_000,
             diff: Diff(file: path, hunks: [(12, 1, 12, 1, ["-" + old, "+" + new])]))
    }

    private static func filterItems() -> [Item] {
        let hook = "src/hooks/useFiltros.ts", bar = "src/components/BarraFiltros.tsx", doc = "docs/busqueda.md"
        return [
            assistant("filters", at: 213, DemoText.text("Ahora miro por qué se pierden los filtros al cambiar de página.",
                                                       en: "I'll check why changing pages loses the filters.")),
            tool("f1", at: 214, name: hook, kind: "read", locations: [hook], ms: 40),
            tool("f2", at: 215, name: bar, kind: "read", locations: [bar], ms: 35),
            tool("f3", at: 216, name: "useFiltros", kind: "search", input: ["pattern": "useFiltros"], ms: 120),
            assistant("url", at: 217, DemoText.text("Paso el filtro a la dirección de la página para poder compartir el enlace.",
                                                   en: "I'll put the filter in the URL so the link can be shared.")),
            edit("f4", 218, hook, "const [f] = useState({})", "const [params] = useSearchParams()"),
            edit("f5", 219, "src/lib/filtros.ts", "return {}", "return { dieta: params.get('dieta') }"),
            edit("f6", 220, bar, "cambiar(e.target.value)", "cambiar('dieta', e.target.value)"),
            command("f7", 221, "npm run typecheck", "src/components/BarraFiltros.tsx(31,24): error TS2554\nExpected 1 arguments, but got 2.", exit: 2),
            assistant("signature", at: 222, DemoText.text("Corrijo la firma del hook y paso las pruebas de la lista.",
                                                         en: "I'll fix the hook signature and run the list tests.")),
            edit("f8", 223, hook, "const cambiar = f => setParams(f)", "const cambiar = (k, v) => setParams({ [k]: v })"),
            command("f9", 224, "npm run typecheck", "Found 0 errors."),
            command("f10", 225, "npm test -- filtros busqueda", "7 passed"),
            assistant("docs", at: 226, DemoText.text("Todo en verde. Compruebo la dirección antigua y lo documento.",
                                                    en: "All green. I'll check the old URL and document it.")),
            tool("f11", at: 227, name: doc, kind: "read", locations: [doc], ms: 40),
            edit("f12", 228, doc, "/recetas", "/recetas?dieta=vegana"),
            command("f13", 229, "curl -s localhost:5173/recetas?pagina=2 | head -5", "<!doctype html>", ms: 1_000),
            command("f14", 230, "git diff --stat", "7 files changed", ms: 1_000),
        ]
    }

    private static func acpPlan(_ moment: Moment) -> [[String: Any]] {
        let steps = [
            DemoText.text("Localizar la consulta de búsqueda", en: "Find the search query"),
            DemoText.text("Paginar el endpoint con cursor", en: "Paginate the endpoint with a cursor"),
            DemoText.text("Cargar más al final de la lista", en: "Load more at the end of the list"),
            DemoText.text("Añadir una prueba", en: "Add a test"),
            DemoText.text("Pasar las pruebas", en: "Run the tests"),
        ]
        let done = switch moment {
        case .working: 1
        case .permission: 3
        case .done: 5
        }
        return steps.enumerated().map { index, content in
            var entry: [String: Any] = [
                "content": content,
                "status": index < done ? "completed" : index == done ? "in_progress" : "pending",
            ]
            if index == 1 { entry["priority"] = "high" }
            return entry
        }
    }

    private static let acpSearchDiff = Diff(file: "src/api/busqueda.ts", hunks: [
        (12, 6, 12, 12, [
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
        ]),
    ])

    private static let acpListDiff = Diff(file: "src/components/ListaBusqueda.tsx", hunks: [
        (8, 2, 8, 2, [
            "-  const { recetas } = useBusqueda(texto)",
            "+  const { recetas, cargarMas, cargando } = useBusqueda(texto)",
            " ",
        ]),
        (41, 1, 41, 8, [
            "-  return <FlatList data={recetas} renderItem={Tarjeta} />",
            "+  return (",
            "+    <FlatList",
            "+      data={recetas}",
            "+      renderItem={Tarjeta}",
            "+      onEndReached={cargarMas}",
            "+      ListFooterComponent={cargando ? <Cargando /> : null}",
            "+    />",
            "+  )",
        ]),
    ])

    private static let acpTestDiff = Diff(file: "src/api/busqueda.test.ts", isNew: true, hunks: [
        (0, 0, 1, 18, [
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
        ]),
    ])

    private static let acpTestOutput = """
        > recetas@2.4.0 test
        > vitest run busqueda

         ✓ src/api/busqueda.test.ts (3)
         ✓ src/components/ListaBusqueda.test.tsx (3)

         Test Files  2 passed (2)
              Tests  6 passed (6)
           Duration  1.82s
        """

    // MARK: - The Claude Code session

    private static func claudeItems(_ moment: Moment, folder: String) -> [Item] {
        // Claude Code's input names the files by their absolute path; the engine gives the
        // locations, diffs and files inside the session's folder relative to it (KoeWire).
        func path(_ relative: String) -> String { (folder as NSString).appendingPathComponent(relative) }
        let card = "src/components/TarjetaReceta.tsx", photos = "src/api/fotos.ts"
        var items: [Item] = [
            user("u1", at: 0, DemoText.text(
                "Las fotos de la lista de recetas tardan mucho en salir. ¿Puedes usar miniaturas?",
                en: "The photos in the recipe list take ages to show up. Can you use thumbnails?")),
            // Claude Code often keeps its thinking to itself: a thought without text.
            thought("t1", at: 3, ms: 4_000, ""),
            plan(at: 8, claudePlan(moment)),
            tool("r1", at: 10, name: "Read", kind: "read", input: ["file_path": path(card)], locations: [card], ms: 30),
            tool("s1", at: 11, name: "Grep", kind: "search", input: ["pattern": "foto_url", "path": path("src")],
                 locations: ["src"], ms: 90),
            tool("r2", at: 12, name: "Read", kind: "read", input: ["file_path": path(photos)], locations: [photos], ms: 25),
            assistant("a1", at: 30, DemoText.text(
                "Cada tarjeta descarga la foto original, de unos 3 MB. Voy a generar una miniatura de 400 px al subir la foto y a usarla en la lista.",
                en: "Every card downloads the original photo, about 3 MB. I'll make a 400 px thumbnail when the photo is uploaded and use it in the list.")),
        ]
        let photosDiff = claudePhotosDiff(photos), cardDiff = claudeCardDiff(card)
        let photosInput: [String: Any] = ["file_path": path(photos), "old_string": "export async function guardarFoto(",
                                          "new_string": "import sharp from 'sharp'\n\nexport async function guardarFoto("]
        if moment == .working {
            items.append(tool("e1", at: 45, name: "Edit", kind: "edit", state: "running", input: photosInput,
                              locations: [photos]))
            return items
        }
        let cardInput: [String: Any] = ["file_path": path(card), "old_string": "src={receta.foto_url}",
                                        "new_string": "src={receta.miniatura_url ?? receta.foto_url}"]
        items += [
            tool("e1", at: 45, name: "Edit", kind: "edit", input: photosInput, locations: [photos], ms: 40, diff: photosDiff),
            tool("e2", at: 70, name: "Edit", kind: "edit", input: cardInput, locations: [card], ms: 35, diff: cardDiff),
        ]
        let install = "npm install sharp"
        let installInput: [String: Any] = ["command": install, "description": "Install sharp"]
        // Claude Code's options as the engine gives them: its own ids, no names.
        let options: [[String: Any]] = [
            ["option_id": "allow_once", "kind": "allow_once"],
            ["option_id": "allow_always", "kind": "allow_always"],
            ["option_id": "reject_once", "kind": "reject_once"],
        ]
        if moment == .permission {
            items += [
                tool("x1", at: 90, name: "Bash", kind: "execute", state: "running", input: installInput),
                permission("p1", at: 91, tool: "Bash", toolUseId: "x1", command: install, options: options),
            ]
            return items
        }
        items += [
            // Bash's result has no exit status: the output alone.
            tool("x1", at: 90, name: "Bash", kind: "execute", input: installInput,
                 output: ["text": "added 7 packages, and audited 649 packages in 4s\n\nfound 0 vulnerabilities"], ms: 4_200),
            permission("p1", at: 91, tool: "Bash", toolUseId: "x1", command: install, options: options,
                       chosen: "allow_once"),
            tool("x2", at: 150, name: "Bash", kind: "execute",
                 input: ["command": "npm test -- fotos", "description": "Run the photo tests"],
                 output: ["text": claudeTestOutput], ms: 5_400),
            assistant("a2", at: 240, DemoText.text(
                "Hecho: al subir una foto se guarda también una miniatura de 400 px en WebP, y la tarjeta la usa si existe. Cada tarjeta baja ahora unos 30 KB en vez de 3 MB. Las pruebas de fotos pasan.",
                en: "Done: uploading a photo now also saves a 400 px WebP thumbnail, and the card uses it when there is one. Each card now downloads about 30 KB instead of 3 MB. The photo tests pass.")),
            files(at: 241, [(photos, "modified", photosDiff), (card, "modified", cardDiff)]),
        ]
        return items
    }

    private static func claudePlan(_ moment: Moment) -> [[String: Any]] {
        let steps = [
            DemoText.text("Ver cómo se cargan las fotos", en: "See how the photos load"),
            DemoText.text("Generar una miniatura al subir la foto", en: "Make a thumbnail on upload"),
            DemoText.text("Usar la miniatura en la tarjeta", en: "Use the thumbnail in the card"),
            DemoText.text("Instalar sharp y pasar las pruebas", en: "Install sharp and run the tests"),
        ]
        let done = switch moment {
        case .working: 1
        case .permission: 3
        case .done: 4
        }
        return steps.enumerated().map { index, content in
            ["content": content, "status": index < done ? "completed" : index == done ? "in_progress" : "pending"]
        }
    }

    private static func claudePhotosDiff(_ file: String) -> Diff {
        Diff(file: file, hunks: [
            (1, 2, 1, 4, [
                "+import sharp from 'sharp'",
                "+",
                " import { almacen } from './almacen'",
                " ",
            ]),
            (14, 4, 16, 6, [
                " export async function guardarFoto(receta: Receta, foto: Buffer) {",
                "   const url = await almacen.subir(`fotos/${receta.id}.jpg`, foto)",
                "-  return { foto_url: url }",
                "+  const miniatura = await sharp(foto).resize(400).webp({ quality: 80 }).toBuffer()",
                "+  const miniaturaUrl = await almacen.subir(`miniaturas/${receta.id}.webp`, miniatura)",
                "+  return { foto_url: url, miniatura_url: miniaturaUrl }",
                " }",
            ]),
        ])
    }

    private static func claudeCardDiff(_ file: String) -> Diff {
        Diff(file: file, hunks: [
            (22, 3, 22, 3, [
                "     <img",
                "-      src={receta.foto_url}",
                "+      src={receta.miniatura_url ?? receta.foto_url}",
                "       alt={receta.titulo}",
            ]),
        ])
    }

    private static let claudeTestOutput = """
        > recetas@2.4.0 test
        > vitest run fotos

         ✓ src/api/fotos.test.ts (4)
         ✓ src/components/TarjetaReceta.test.tsx (2)

         Test Files  2 passed (2)
              Tests  6 passed (6)
           Duration  1.24s
        """

    // MARK: - The pending permission

    /// The moment's permission item as the session's state keeps the request (`PermissionInfo`).
    private static func pending(_ agent: Scenario, folder: String) -> Pending? {
        let items = agent != .claude ? acpItems(.permission) : claudeItems(.permission, folder: folder)
        guard let item = items.last(where: { $0.json["kind"] as? String == "permission" }),
              let permission = chatItem(item, start: Date())?.permission else { return nil }
        return Pending(requestId: permission.requestID, tool: permission.tool, toolUseId: permission.toolUseID ?? "", message: permission.message.text,
                       options: EngineSessionTranslator.permissionChoices(permission.options) ?? [])
    }

    // MARK: - KoeWire items

    /// A chat item as the engine sends it, timed `at` seconds after the turn's start.
    private struct Item {
        let at: TimeInterval
        let json: [String: Any]
    }

    /// A diff as KoeWire's `Diff`: the hunks' ranges and their unified lines.
    private struct Diff {
        let file: String
        var isNew = false
        let hunks: [(Int, Int, Int, Int, [String])]

        var additions: Int { hunks.flatMap(\.4).filter { $0.hasPrefix("+") }.count }
        var deletions: Int { hunks.flatMap(\.4).filter { $0.hasPrefix("-") }.count }

        var json: [String: Any] {
            ["file_path": file, "is_new_file": isNew, "truncated": false,
             "hunks": hunks.map { ["old_start": $0.0, "old_lines": $0.1, "new_start": $0.2, "new_lines": $0.3, "lines": $0.4] }]
        }
    }

    private static func chatItem(_ item: Item, start: Date) -> ChatItem? {
        var json = item.json
        json["session_id"] = "d3e0c0de-0000-4000-8000-000000000020"
        json["rev"] = 1
        json["ts"] = Int64((start.addingTimeInterval(item.at).timeIntervalSince1970 * 1000).rounded())
        guard let data = try? JSONSerialization.data(withJSONObject: json),
              let value = try? KoeJSON.read(data) else { return nil }
        return try? ChatItem(value: value)
    }

    private static func user(_ id: String, at: TimeInterval, _ text: String) -> Item {
        Item(at: at, json: ["id": id, "kind": "user", "user": ["text": text, "voice": false, "delivery": "delivered"]])
    }

    private static func assistant(_ id: String, at: TimeInterval, _ text: String) -> Item {
        Item(at: at, json: ["id": id, "kind": "assistant", "assistant": ["text": text]])
    }

    private static func thought(_ id: String, at: TimeInterval, ms: Int, _ text: String) -> Item {
        Item(at: at, json: ["id": id, "kind": "thought", "thought": ["text": text, "duration_ms": ms]])
    }

    private static func plan(at: TimeInterval, _ entries: [[String: Any]]) -> Item {
        Item(at: at, json: ["id": "plan-1", "kind": "plan", "plan": ["entries": entries]])
    }

    private static func tool(_ id: String, at: TimeInterval, name: String, kind: String, state: String = "succeeded",
                             input: [String: Any] = [:], locations: [String] = [], line: Int? = nil,
                             output: [String: Any]? = nil, ms: Int? = nil, diff: Diff? = nil) -> Item {
        var tool: [String: Any] = ["tool_use_id": id, "name": name, "input": input, "state": state, "kind": kind]
        if !locations.isEmpty {
            tool["locations"] = locations.map { path -> [String: Any] in
                var location: [String: Any] = ["path": path]
                if let line { location["line"] = line }
                return location
            }
        }
        if var output {
            output["truncated"] = output["truncated"] ?? false
            tool["output"] = output
        }
        if let ms { tool["duration_ms"] = ms }
        if let diff { tool["diff"] = diff.json }
        return Item(at: at, json: ["id": id, "kind": "tool", "tool": tool])
    }

    private static func permission(_ id: String, at: TimeInterval, tool: String, toolUseId: String, command: String,
                                   options: [[String: Any]], chosen: String? = nil) -> Item {
        var permission: [String: Any] = [
            "request_id": id, "tool": tool, "tool_use_id": toolUseId, "options": options,
            "message": ["code": "permission_run", "args": ["command": command], "text": command],
        ]
        if let chosen {
            permission["outcome"] = "allowed"
            permission["option_id"] = chosen
        }
        return Item(at: at, json: ["id": id, "kind": "permission", "permission": permission])
    }

    private static func files(at: TimeInterval, _ changes: [(String, String, Diff)]) -> Item {
        let files = changes.map { path, status, diff -> [String: Any] in
            ["path": path, "status": status, "additions": diff.additions, "deletions": diff.deletions]
        }
        return Item(at: at, json: ["id": "files-1", "kind": "files", "files": ["files": files]])
    }
}
#endif
