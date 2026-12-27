// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.
//
// Made-up projects, sessions, a conversation and state-machine histories for
// the screenshots: the iPhone/iPad marketing and view captures
// (iOS/Services/ScreenshotDemo.swift) and the Mac view captures
// (macOSTests/ViewCaptureTests.swift). No real project, path or client ever
// reaches a screenshot. Debug builds only.

#if DEBUG
import Foundation
import CoreGraphics
import KoeWire

enum DemoContent {
    @MainActor static func chatImages(_ scene: String, state: AppState) {
        let id = Ids.recipes
        state.activeSessionId = id
        state.voiceFSMState = .inactive
        let session = state.observedSession(for: id)
        session.imageInput = true
        let photos = [0.2, 0.6, 0.9].compactMap { hue -> PromptImage? in
            guard let canvas = CGContext(data: nil, width: 360, height: 260, bitsPerComponent: 8,
                                         bytesPerRow: 0, space: CGColorSpaceCreateDeviceRGB(),
                                         bitmapInfo: CGImageAlphaInfo.noneSkipLast.rawValue) else { return nil }
            canvas.setFillColor(red: hue, green: 0.69, blue: 1 - hue / 2, alpha: 1)
            canvas.fill(CGRect(x: 0, y: 0, width: 360, height: 260))
            canvas.setFillColor(red: 1, green: 0.9, blue: 0.6, alpha: 1)
            canvas.fillEllipse(in: CGRect(x: 210, y: 140, width: 80, height: 80))
            for x in [-80, 120] {
                canvas.setFillColor(red: 0.14, green: 0.34, blue: 0.4, alpha: 1)
                canvas.fillEllipse(in: CGRect(x: x, y: -140, width: 320, height: 260))
            }
            return canvas.makeImage().flatMap { PromptImageEncoding.encode($0) }
        }
        let sent = scene == "imageSent" || scene == "imageExpired"
        session.imageDraft.images = sent || scene == "imageEmpty" ? [] :
            photos.prefix(scene == "imageSeveral" ? 3 : 1).map(ChatAttachment.init)
        session.loadChatImage = { _ in
            ChatImageResult(data: photos.first?.data ?? Data(), expired: scene == "imageExpired")
        }
        state.updateSession(id) {
            DemoThread.apply(.acp, .done, to: &$0)
            if sent {
                var message = ChatMessage(text: DemoText.text("¿Qué te parece esta portada?", en: "How is this cover?"),
                                          isUser: true, timestamp: Date())
                message.imageIDs = ["cover"]
                $0.messages.append(message)
            }
        }
    }

    static var macName: String { DemoText.Names.mac }
    static var otherMacName: String { DemoText.text("Portátil", en: "Laptop") }
    /// The account the demo subscription figures are of.
    static var accountLabel: String { DemoText.text("ana@ejemplo.com", en: "ana@example.com") }
    static let pairingPin = "482"

    enum Ids {
        static let mac = UUID(uuidString: "D3E0C0DE-0000-4000-8000-000000000001")!
        static let device = UUID(uuidString: "D3E0C0DE-0000-4000-8000-000000000002")!
        static let otherMac = UUID(uuidString: "D3E0C0DE-0000-4000-8000-000000000003")!
        static let recipesProject = UUID(uuidString: "D3E0C0DE-0000-4000-8000-000000000010")!
        static let shopProject = UUID(uuidString: "D3E0C0DE-0000-4000-8000-000000000011")!
        static let travelProject = UUID(uuidString: "D3E0C0DE-0000-4000-8000-000000000012")!
        static let portfolioProject = UUID(uuidString: "D3E0C0DE-0000-4000-8000-000000000013")!
        static let recipes = UUID(uuidString: "D3E0C0DE-0000-4000-8000-000000000020")!
        static let recipesApi = UUID(uuidString: "D3E0C0DE-0000-4000-8000-000000000021")!
        static let shop = UUID(uuidString: "D3E0C0DE-0000-4000-8000-000000000022")!
        static let travel = UUID(uuidString: "D3E0C0DE-0000-4000-8000-000000000023")!
        static let portfolio = UUID(uuidString: "D3E0C0DE-0000-4000-8000-000000000024")!
        static let koe = UUID(uuidString: "D3E0C0DE-0000-4000-8000-000000000025")!
        static let escalation = UUID(uuidString: "D3E0C0DE-0000-4000-8000-000000000030")!
        /// Koe's escalation without a topic, and its action, in «Lo que te espera».
        static let escalationNoTopic = UUID(uuidString: "D3E0C0DE-0000-4000-8000-000000000031")!
        static let escalationAction = UUID(uuidString: "D3E0C0DE-0000-4000-8000-000000000032")!
        /// The engine the demo's «Lo que te espera» comes from.
        static let engine = "demo-engine"
    }

    // MARK: - Projects and sessions

    private static var projectsFolder: String { DemoText.text("Proyectos", en: "Projects") }

    private static func project(_ id: UUID, _ name: String, color: String, icon: String, folder: String, main: UUID) -> ProjectSummary {
        ProjectSummary(id: id, name: name, color: color, icon: icon,
                       rootDirectory: "/Users/demo/\(projectsFolder)/\(folder)", mainSessionId: main)
    }

    private static func session(
        _ id: UUID, _ name: String, project: UUID?, folder: String, order: Int,
        running: Bool = true, processing: Bool = false, waiting: (tool: String, message: String)? = nil,
        orchestrator: Bool = false, tool: String? = nil, koeFootprint: Bool = false
    ) -> SessionSnapshot {
        var snapshot = SessionSnapshot(id: id)
        snapshot.name = name
        snapshot.path = "~/\(projectsFolder)/\(folder)"
        snapshot.fullPath = "/Users/demo/\(projectsFolder)/\(folder)"
        snapshot.isRunning = running
        snapshot.sessionType = "claude_code"
        snapshot.projectId = project
        snapshot.isOrchestrator = orchestrator
        snapshot.hasKoeFootprint = koeFootprint
        snapshot.sortOrder = order
        snapshot.isProcessing = processing
        snapshot.isWaitingPermission = waiting != nil
        snapshot.isSessionReady = running
        snapshot.currentToolName = tool
        snapshot.pendingPermissionTool = waiting?.tool
        snapshot.pendingPermissionMessage = waiting?.message
        return snapshot
    }

    static var projects: [ProjectSummary] {
        [
            project(Ids.recipesProject, DemoText.Names.recipes, color: "orange", icon: "fork.knife", folder: DemoText.text("recetas", en: "recipes"), main: Ids.recipes),
            project(Ids.shopProject, DemoText.Names.shop, color: "blue", icon: "cart.fill", folder: DemoText.text("tienda", en: "shop"), main: Ids.shop),
            project(Ids.travelProject, DemoText.Names.travel, color: "green", icon: "airplane", folder: DemoText.text("blog-viajes", en: "travel-blog"), main: Ids.travel),
            project(Ids.portfolioProject, "Portfolio", color: "purple", icon: "paintpalette.fill", folder: "portfolio", main: Ids.portfolio),
        ]
    }

    /// The recipes session is working (`recipesWorking`, as in the list) or
    /// done with its turn (as in the chat).
    static func sessions(recipesWorking: Bool) -> [SessionSnapshot] {
        [
            session(Ids.recipes, DemoText.Names.recipes, project: Ids.recipesProject, folder: DemoText.text("recetas", en: "recipes"), order: 0,
                    processing: recipesWorking, tool: recipesWorking ? "Edit" : nil),
            session(Ids.recipesApi, DemoText.Names.recipesApi, project: Ids.recipesProject,
                    folder: DemoText.text("recetas/api", en: "recipes/api"), order: 1),
            session(Ids.shop, DemoText.Names.shop, project: Ids.shopProject, folder: DemoText.text("tienda", en: "shop"), order: 2,
                    waiting: ("Bash", "npm run deploy:staging")),
            session(Ids.travel, DemoText.Names.travel, project: Ids.travelProject,
                    folder: DemoText.text("blog-viajes", en: "travel-blog"), order: 3,
                    koeFootprint: true),
            session(Ids.portfolio, "Portfolio", project: Ids.portfolioProject, folder: "portfolio", order: 4, running: false),
            session(Ids.koe, "Koe", project: nil, folder: "koe", order: 5, orchestrator: true),
        ]
    }

    /// The recipes project's tasks: one urgent, one under way, one done.
    static var recipesTasks: [TaskItem] {
        [
            TaskItem(title: DemoText.text("Probar la lista de recetas con 3G", en: "Test the recipe list on 3G"), priority: .high),
            TaskItem(title: DemoText.text("Miniaturas en la vista de detalle", en: "Thumbnails in the detail view"), priority: .medium),
            TaskItem(title: DemoText.text("Paginar las búsquedas", en: "Paginate the searches"), status: .inProgress),
            TaskItem(title: DemoText.text("Lista de recetas: paginación y miniaturas", en: "Recipe list: pagination and thumbnails"), status: .done),
        ]
    }

    /// Five minutes of work on the recipes app, the last request made by
    /// voice, ending before the 9:41 of the status bar.
    static var conversation: [ChatMessage] {
        let start = Calendar.current.startOfDay(for: Date()).addingTimeInterval(9 * 3600 + 33 * 60)
        var messages: [ChatMessage] = []
        func add(_ type: MessageType, _ text: String, at offset: TimeInterval) {
            messages.append(ChatMessage(id: "demo-\(messages.count)", text: text, type: type,
                                        timestamp: start.addingTimeInterval(offset)))
        }
        func tool(_ name: String) -> MessageType { .tool(name: name, success: true) }
        add(.user, DemoText.text("En el móvil la lista de recetas tarda mucho en cargar. ¿Puedes mirar por qué y arreglarlo?", en: "On the phone the recipe list takes ages to load. Can you find out why and fix it?"), at: 0)
        add(tool("Read"), DemoText.text("Read: ListaRecetas.tsx", en: "Read: RecipeList.tsx"), at: 8)
        add(tool("Grep"), DemoText.text("Grep: fetchRecetas", en: "Grep: fetchRecipes"), at: 12)
        add(tool("Read"), DemoText.text("Read: recetas.ts", en: "Read: recipes.ts"), at: 15)
        add(.assistant, DemoText.text("La lista pide las 400 recetas de golpe y descarga cada foto a tamaño completo. Voy a paginarla de 20 en 20 y a usar miniaturas.", en: "The list asks for all 400 recipes at once and downloads every photo at full size. I'll page it 20 at a time and use thumbnails."), at: 40)
        add(tool("Edit"), DemoText.text("Edit: recetas.ts", en: "Edit: recipes.ts"), at: 70)
        add(tool("Edit"), DemoText.text("Edit: ListaRecetas.tsx", en: "Edit: RecipeList.tsx"), at: 95)
        add(tool("Bash"), "Bash: npm test", at: 120)
        add(.assistant, DemoText.text("Listo: ahora carga en menos de un segundo y los 42 tests pasan. ¿Lo pruebo también con una conexión lenta?", en: "Done: it now loads in under a second and the 42 tests pass. Shall I try it on a slow connection too?"), at: 150)
        add(.user, DemoText.text("Sí, pruébalo con 3G y, si va bien, haz el commit.", en: "Yes, try it on 3G and, if it's fine, commit it."), at: 210)
        add(tool("Bash"), "Bash: npm run test:3g", at: 225)
        add(.assistant, DemoText.text("Con 3G simulado carga en 1,4 segundos. He hecho el commit «Lista de recetas: paginación y miniaturas» en main.", en: "On simulated 3G it loads in 1.4 seconds. I committed “Recipe list: pagination and thumbnails” to main."), at: 280)
        return messages
    }

    // MARK: - Waiting messages and blocked calls

    /// 9:33, the start of the recipes conversation.
    private static var conversationStart: Date {
        Calendar.current.startOfDay(for: Date()).addingTimeInterval(9 * 3600 + 33 * 60)
    }

    private static func unixMs(_ date: Date) -> Int64 { Int64(date.timeIntervalSince1970 * 1000) }

    /// The agent's question while three messages wait for the recipes session.
    static var question: AskUserQuestionData {
        AskUserQuestionData(questions: [AskUserQuestionItem(
            question: DemoText.text("Hay 37 recetas sin foto. ¿Qué hago con sus miniaturas?", en: "37 recipes have no photo. What should I do with their thumbnails?"),
            header: DemoText.text("Miniaturas", en: "Thumbnails"),
            options: [
                AskUserQuestionOption(label: DemoText.text("Usar una imagen genérica", en: "Use a placeholder image"), description: DemoText.text("La misma para todas las recetas sin foto.", en: "The same one for every recipe without a photo.")),
                AskUserQuestionOption(label: DemoText.text("Dejar el hueco vacío", en: "Leave the space empty"), description: DemoText.text("La tarjeta se queda sin imagen.", en: "The card shows no image.")),
                AskUserQuestionOption(label: DemoText.text("Ocultar esas recetas", en: "Hide those recipes"), description: DemoText.text("No salen en la lista hasta que tengan foto.", en: "They stay off the list until they have a photo.")),
            ])])
    }

    /// Koe's recommendation on the recipes session's question, once Koe hands it to the user.
    static var koeNote: String { DemoText.text("Yo usaría la imagen genérica: el diseño ya tiene una para las tarjetas vacías y ocultar recetas confundiría a quien las busca.", en: "I'd use the placeholder: the design already has one for empty cards, and hiding recipes would confuse anyone looking for them.") }

    /// The recipes session's queue: a session's message waiting for the user's answer, one of
    /// Koe's, and a long one that folds.
    static var queueEntries: [QueueEntry] {
        let now = conversationStart.addingTimeInterval(8 * 60)
        let api = QueueSender(kind: .session, sessionID: Ids.recipesApi.uuidString.lowercased(), name: DemoText.Names.recipesApi)
        let shop = QueueSender(kind: .session, sessionID: Ids.shop.uuidString.lowercased(), name: DemoText.Names.shop)
        return [
            QueueEntry(id: "demo-queue-1", sender: api, kind: .session, queuedAt: unixMs(now.addingTimeInterval(-120)),
                       excerpt: DemoText.text("El endpoint /recetas ya devuelve miniaturas de 320 px en el campo thumb_url.", en: "The /recipes endpoint now returns 320 px thumbnails in the thumb_url field."),
                       waiting: .user),
            QueueEntry(id: "demo-queue-2", sender: QueueSender(kind: .koe), kind: .koe,
                       queuedAt: unixMs(now.addingTimeInterval(-60)),
                       excerpt: DemoText.text("No hagas el commit hasta que revise los tests de 3G.", en: "Don't commit until I've checked the 3G tests."),
                       waiting: .behind),
            QueueEntry(id: "demo-queue-3", sender: shop, kind: .session, queuedAt: unixMs(now),
                       excerpt: ([DemoText.text("La tienda usa el mismo componente de tarjeta que la lista de recetas.", en: "The shop uses the same card component as the recipe list."),
                                  DemoText.text("Si cambias su altura, avísame: el carrito depende de ella.", en: "If you change its height, tell me: the cart depends on it."),
                                  DemoText.text("También comparte la caché de imágenes.", en: "It shares the image cache too."),
                                  DemoText.text("Y el placeholder de carga.", en: "And the loading placeholder."),
                                  DemoText.text("Lo revisaré cuando termines.", en: "I'll check it when you're done.")]).joined(separator: "\n"),
                       waiting: .behind),
        ]
    }

    /// The recipes chat with a call the agent's automatic mode blocked, with its reason.
    static var deniedCallConversation: [ChatMessage] {
        var messages = conversation
        let start = conversationStart
        messages.append(.toolCall(name: "Bash", inputJSON: #"{"command":"git fetch origin"}"#, id: "demo-tool-fetch",
                                  success: true, isComplete: true, timestamp: start.addingTimeInterval(330)))
        messages.append(.toolCall(name: "Bash", inputJSON: #"{"command":"git push --force origin miniaturas:main"}"#,
                                  id: "demo-tool-push", success: false, isComplete: true,
                                  denialReason: "Force-pushing to the default branch rewrites shared history; the user asked for a push, not a force push.",
                                  timestamp: start.addingTimeInterval(340)))
        messages.append(ChatMessage(id: "demo-after-block", text: DemoText.text("El modo automático ha bloqueado el push forzado. Lo hago sin forzar.", en: "Auto mode blocked the force push. I'll push without forcing."),
                                    type: .assistant, timestamp: start.addingTimeInterval(350)))
        return messages
    }

    static var backgroundChildren: [ChatMessage] {
        let start = conversationStart
        let first = SubagentActivity(agentId: "a", toolUseId: "", type: "Explore",
                                     description: DemoText.text("Revisar la paginación", en: "Review pagination"),
                                     currentTool: "Read", toolCount: 8)
        let second = SubagentActivity(agentId: "b", toolUseId: "", type: "general-purpose",
                                      description: DemoText.text("Comprobar las traducciones", en: "Check translations"),
                                      toolCount: 12, isRunning: false)
        return [
            ChatMessage(text: DemoText.text("Revisa la paginación y las traducciones.", en: "Review pagination and translations."),
                        type: .user, timestamp: start),
            .subagentCard(first, timestamp: start.addingTimeInterval(2)),
            .subagentCard(second, timestamp: start.addingTimeInterval(4)),
            ChatMessage(text: DemoText.text("Te avisaré cuando terminen las dos revisiones.", en: "I'll let you know when both reviews finish."),
                        type: .assistant, timestamp: start.addingTimeInterval(6))
        ]
    }

    /// The recipes chat with a subagent's review: the agent delegates it, the subagent's final
    /// report comes back folded, and the agent answers from it.
    static var subagentReportConversation: [ChatMessage] {
        var messages = conversation
        let start = conversationStart
        messages.append(.toolCall(name: "Agent", inputJSON: #"{"description":"\#(DemoText.text("Revisar la paginación", en: "Review the pagination"))","subagent_type":"general-purpose"}"#,
                                  id: "demo-tool-agent", success: true, isComplete: true,
                                  timestamp: start.addingTimeInterval(300)))
        messages.append(.peer(PeerMessageInfo(
            id: "demo-subagent-report", peerName: nil, isOutgoing: false,
            text: [DemoText.text("## Revisión de la paginación", en: "## Pagination review"),
                   "",
                   DemoText.text("- **Correcto:** las páginas de 20 y el cursor por fecha no repiten recetas.", en: "- **Correct:** pages of 20 and the date cursor never repeat a recipe."),
                   DemoText.text("- **A corregir:** `ListaRecetas.tsx` pide la página siguiente dos veces si el usuario hace scroll rápido.", en: "- **To fix:** `RecipeList.tsx` asks for the next page twice when the user scrolls fast."),
                   DemoText.text("- Las miniaturas de 320 px bastan en todas las pantallas probadas.", en: "- 320 px thumbnails are enough on every screen tested.")].joined(separator: "\n"),
            isSubagent: true), timestamp: start.addingTimeInterval(400)))
        messages.append(ChatMessage(id: "demo-after-report",
                                    text: DemoText.text("La revisión encuentra una petición doble con scroll rápido. La corrijo con un cerrojo en la carga.", en: "The review found a double request on fast scrolling. I'm fixing it with a lock on loading."),
                                    type: .assistant, timestamp: start.addingTimeInterval(410)))
        return messages
    }

    // MARK: - Koe and «Lo que te espera»

    /// What Koe told the recipes session, shown in its chat with Koe's fox.
    static var koeMessage: String { DemoText.text("Antes del commit, prueba también la lista sin conexión: la mitad de los usuarios la abren en el metro.", en: "Before the commit, try the list offline too: half the users open it on the subway.") }

    /// The recipes chat with the footprint's session receiving a message from Koe.
    static var koeMessageConversation: [ChatMessage] {
        var messages = conversation
        let start = conversationStart
        messages.append(.peer(PeerMessageInfo(id: "demo-koe-message", peerName: "Koe", isOutgoing: false,
                                              text: koeMessage, isKoe: true),
                              timestamp: start.addingTimeInterval(300)))
        messages.append(ChatMessage(id: "demo-after-koe",
                                    text: DemoText.text("Pruebo la lista sin conexión antes de hacer el commit.", en: "I'll try the list offline before committing."),
                                    type: .assistant, timestamp: start.addingTimeInterval(310)))
        return messages
    }

    /// The topic of Koe's escalation in «Lo que te espera», and its question: the engine keeps
    /// its title as «topic: question» and words its alert with the topic as the title.
    static let escalationTopic = DemoText.text("Recetas 2.3", en: "Recipes 2.3")
    static let escalationQuestion = DemoText.text("¿La publico ya?", en: "Shall I release it now?")

    /// Koe's escalation in «Lo que te espera»: its context, options and recommendation.
    static func escalation(at date: Date) -> UserDecision {
        UserDecision(
            id: Ids.escalation, kind: .decision,
            title: escalationTopic + ": " + escalationQuestion,
            context: DemoText.text("El plan «Modo sin conexión» ha terminado y todos sus pasos están revisados. Falta decidir si sale ya o espera a la traducción al catalán.", en: "The “Offline mode” plan is done and every step is reviewed. What's left is whether it ships now or waits for the Catalan translation."),
            options: [UserDecision.Option(label: DemoText.text("Publicar ahora", en: "Release now"), detail: DemoText.text("El catalán llega en la 2.3.1.", en: "Catalan comes in 2.3.1.")),
                      UserDecision.Option(label: DemoText.text("Esperar a la traducción", en: "Wait for the translation"), detail: DemoText.text("Unos tres días más.", en: "About three more days."))],
            recommendation: 0,
            recommendationReason: DemoText.text("El modo sin conexión es lo que más piden las reseñas; la traducción no lo bloquea.", en: "Offline mode is what the reviews ask for most; the translation doesn't block it."),
            projectId: Ids.recipesProject, createdAt: date)
    }

    /// The engine's list of what waits for the user, newest first: Koe's escalations (one with a
    /// topic, one without, and something only the user can do), a session's permission and
    /// another's question; with `blockedRecipes`, the recipes session blocked by its agent's usage
    /// limit on top.
    static func waitingList(now: Date = Date(), blockedRecipes: Bool = false) -> EngineWaitingList {
        func ms(_ minutesAgo: Double) -> Int64 { unixMs(now.addingTimeInterval(-minutesAgo * 60)) }
        func id(_ uuid: UUID) -> String { uuid.uuidString.lowercased() }
        func title(_ text: String) -> TextType { TextType(code: "push_title", args: ["title": .string(text)], text: text) }
        let apiQuestion = DemoText.text("¿Filtro también por alérgenos?", en: "Should I filter by allergens too?")
        let noTopic = DemoText.text("¿Activo la copia en la nube también en el iPad?", en: "Shall I turn on the cloud backup on the iPad too?")
        let action = DemoText.text("Renueva la clave del proveedor de correo", en: "Renew the email provider's key")
        var alerts = [
            Alert(id: "demo-escalation", family: .escalation, reason: .escalation, title: title(escalationTopic),
                  body: TextType(code: "alert_decision", args: ["title": .string(escalationQuestion)],
                                 text: "Decide: " + escalationQuestion),
                  since: ms(2), decisionID: id(Ids.escalation), projectID: id(Ids.recipesProject)),
            Alert(id: "demo-escalation-no-topic", family: .escalation, reason: .escalation, title: title("Koe"),
                  body: TextType(code: "alert_decision", args: ["title": .string(noTopic)], text: "Decide: " + noTopic),
                  since: ms(40), decisionID: id(Ids.escalationNoTopic), projectID: id(Ids.recipesProject)),
            Alert(id: "demo-escalation-action", family: .escalation, reason: .escalation,
                  title: title(DemoText.text("Correo de la tienda", en: "Shop email")),
                  body: TextType(code: "alert_action", args: ["title": .string(action)], text: "Your turn: " + action),
                  since: ms(90), decisionID: id(Ids.escalationAction), projectID: id(Ids.shopProject)),
            Alert(id: "demo-permission", family: .needsYou, reason: .permission, title: title(DemoText.Names.shop),
                  body: TextType(code: "alert_permission", args: ["request": .string("Bash: npm run deploy:staging")],
                                 text: "Asks for permission: Bash: npm run deploy:staging"),
                  since: ms(6), sessionID: id(Ids.shop), projectID: id(Ids.shopProject)),
            Alert(id: "demo-question", family: .needsYou, reason: .question, title: title(DemoText.Names.recipesApi),
                  body: TextType(code: "alert_question", args: ["question": .string(apiQuestion)],
                                 text: "Asks: " + apiQuestion),
                  since: ms(25), sessionID: id(Ids.recipesApi), projectID: id(Ids.recipesProject)),
        ]
        if blockedRecipes {
            alerts.insert(Alert(id: "demo-blocked", family: .needsYou, reason: .blocked, blockReason: .usageLimit,
                                title: title(DemoText.Names.recipes),
                                body: TextType(code: "alert_blocked_usage_limit", text: "Blocked by the agent's usage limit."),
                                since: ms(1), sessionID: id(Ids.recipes), projectID: id(Ids.recipesProject)), at: 0)
        }
        return EngineWaitingList(alerts: alerts, engineID: Ids.engine, engineName: macName)
    }

    /// Fills «Lo que te espera» with `waitingList` and lets its escalation's detail read
    /// `escalation`, as the engine's decisions mirror would.
    @MainActor
    static func fillWaiting(blockedRecipes: Bool = false) {
        let now = Date()
        EngineWaitingBoard.shared.received(waitingList(now: now, blockedRecipes: blockedRecipes),
                                           from: Ids.mac) { _ in }
        let decision = escalation(at: now.addingTimeInterval(-120))
        WaitingNavigation.shared.decision = { key in
            key.decisionID.lowercased() == Ids.escalation.uuidString.lowercased() ? decision : nil
        }
    }

    /// Fills `appState` the way the engine's session list and chat fill it.
    @MainActor
    static func fill(_ appState: AppState, recipesWorking: Bool, messages: [ChatMessage]? = nil) {
        appState.projects = projects
        appState.sessions = Dictionary(uniqueKeysWithValues: sessions(recipesWorking: recipesWorking).map { ($0.id, $0) })
        appState.isLoadingSessions = false
        appState.hasSessionList = true
        appState.updateSession(Ids.recipes) { $0.messages = messages ?? conversation }
        appState.sessionLastMessages = lastMessages
    }

    /// More projects, each with its main session, so the list is long enough to scroll.
    @MainActor
    static func addLongList(_ appState: AppState) {
        let extra: [(String, String, String)] = [
            (DemoText.text("Tiempo", en: "Weather"), "teal", "cloud.sun.fill"), (DemoText.text("Notas", en: "Notes"), "yellow", "note.text"),
            (DemoText.text("Gimnasio", en: "Gym"), "red", "figure.run"), (DemoText.text("Finanzas", en: "Finances"), "mint", "eurosign.circle.fill"),
            (DemoText.text("Fotos", en: "Photos"), "pink", "camera.fill"), (DemoText.text("Huerto", en: "Garden"), "green", "leaf.fill"),
            (DemoText.text("Club de lectura", en: "Book club"), "indigo", "book.fill"), (DemoText.text("Música", en: "Music"), "purple", "music.note"),
        ]
        for (index, item) in extra.enumerated() {
            let projectId = UUID(uuidString: String(format: "D3E0C0DE-0000-4000-8000-0000000001%02d", index))!
            let sessionId = UUID(uuidString: String(format: "D3E0C0DE-0000-4000-8000-0000000002%02d", index))!
            let folder = item.0.lowercased().replacingOccurrences(of: " ", with: "-")
            appState.projects.append(project(projectId, item.0, color: item.1, icon: item.2,
                                             folder: folder, main: sessionId))
            appState.sessions[sessionId] = session(sessionId, item.0, project: projectId, folder: folder,
                                                   order: 10 + index)
        }
    }

    /// The last thing said in each session, as the list's rows show it.
    static var lastMessages: [UUID: String] {
        [
            Ids.recipes: DemoText.text("Con 3G simulado carga en 1,4 segundos. He hecho el commit «Lista de recetas: paginación y miniaturas» en main.", en: "On simulated 3G it loads in 1.4 seconds. I committed “Recipe list: pagination and thumbnails” to main."),
            Ids.recipesApi: DemoText.text("El endpoint de búsqueda ya filtra por ingrediente y tiene sus tests.", en: "The search endpoint now filters by ingredient, with its tests."),
            Ids.shop: DemoText.text("Despliego en staging para que revises el nuevo carrito.", en: "Deploying to staging so you can review the new cart."),
            Ids.travel: DemoText.text("Escribe la entrada de Lisboa con las fotos de la carpeta nueva.", en: "Write the Lisbon post with the photos in the new folder."),
        ]
    }

    /// The open plan of the recipes project, as its page shows it.
    static var openPlans: [UUID: [ProjectPlanSummary]] {
        [Ids.recipesProject: [ProjectPlanSummary(number: 2, title: DemoText.text("Modo sin conexión", en: "Offline mode"), status: .running,
                                                 done: 3, total: 7)]]
    }

    // MARK: - The recipes' plan

    /// The recipes project's plan, after «Offline mode», as the engine sends it a
    /// little over three hours after its launch: its first block done (its contract approved,
    /// its work built, and reviewed twice: the first review found a duplicate, which the
    /// correction the engine added fixed), and two blocks at work side by side: the apps' sync,
    /// with the iPhone app done and the Android app being built at the same time, and sharing
    /// the list with the household, whose contract waits for approval. Each step goes in full,
    /// as `plan.step` gives it (brief, contract, verdict, handoff), which
    /// `EnginePlanSource.showForDemo` serves to its detail. The window captures of the Plan
    /// tab show it, on the Mac, the iPhone and the iPad.
    static func recipesStepPlan(now: Date = Date()) -> KoeWire.Plan {
        func id(_ n: Int) -> String { String(format: "D3E0C0DE-0000-4000-8000-0000000005%02d", n).lowercased() }
        func ms(_ minutesAgo: Double) -> Int64 { unixMs(now.addingTimeInterval(-minutesAgo * 60)) }
        func text(_ es: String, _ en: String) -> String { DemoText.text(es, en: en) }
        /// A step, `started` and `finished` minutes ago; one an agent does (`turns`) has its
        /// agent's metrics, and once finished what it took.
        func step(_ n: Int, _ title: String, _ kind: PlanStepKind = .work, mode: PlanStepMode = .serial, in parent: Int? = nil,
                  _ status: PlanStepStatus, started: Double? = nil, finished: Double? = nil, turns: Int64 = 0) -> PlanStep {
            var step = PlanStep(id: id(n), number: Int64(n), title: title, kind: kind, mode: mode, dependsOn: [],
                                checkpoint: kind == .contract, planner: false, workspace: false, auto: false)
            step.parentID = parent.map(id)
            step.status = status
            step.startedAt = started.map(ms)
            step.finishedAt = finished.map(ms)
            // What the engine launches an agent's step with, which nobody chose.
            if turns > 0 || status == .pending || status == .ready {
                step.launch = PlanStepLaunch(agent: "claude_code", model: nil)
            }
            if turns > 0 {
                var metrics = PlanStepMetrics(agents: 1)
                metrics.agent = "claude_code"
                metrics.tokens = PlanTokens(agents: 1, input: turns * 5_400, output: turns * 1_250,
                                            cacheRead: turns * 41_000, cacheWrite: turns * 2_300)
                step.metrics = metrics
                if let started, let finished {
                    step.usage = KoeWire.AgentUsage(wallClockMs: Int64((started - finished) * 60_000), turns: turns,
                                                      inputTokens: 0, outputTokens: 0, costMicroUsd: nil,
                                                      models: ["Opus 5.6"])
                }
            }
            return step
        }
        /// A step with a contract, which holds the steps that write it, build it and review it.
        func block(_ n: Int, _ title: String, in parent: Int? = nil, _ status: PlanStepStatus, started: Double,
                   finished: Double? = nil, brief: String, contract: [PlanCriterion]) -> PlanStep {
            var block = step(n, title, in: parent, status, started: started, finished: finished)
            block.workspace = true
            block.hasContract = true
            block.brief = brief
            block.contract = PlanContract(criteria: contract)
            return block
        }

        // The list on the server: done, reviewed twice.
        let serverCriteria = [
            PlanCriterion(text: text("Un artículo añadido en un móvil llega a los demás en su siguiente sincronización",
                                     "An item added on one phone reaches the others at their next sync"),
                          check: text("La prueba de sincronización con dos clientes", "The sync test with two clients")),
            PlanCriterion(text: text("Lo cambiado sin conexión se aplica al volver, sin perder nada",
                                     "Changes made offline are applied once the phone is back, none lost"),
                          check: text("La prueba de la cola sin conexión", "The offline queue test")),
            PlanCriterion(text: text("Dos móviles que añaden el mismo artículo a la vez lo dejan una sola vez en la lista",
                                     "Two phones adding the same item at once leave it once on the list"),
                          check: text("La prueba de ediciones simultáneas", "The concurrent edits test")),
            PlanCriterion(text: text("La API de recetas sigue pasando sus pruebas", "The recipes API keeps passing its tests"),
                          check: "npm test"),
        ]
        let pagingNote = PlanFinding(kind: .note, text: text(
            "La respuesta de la sincronización lleva la lista entera cada vez: vale a este tamaño, convendría paginar pasados 500 artículos.",
            "The sync answer carries the whole list every time: fine at this size, worth paging past 500 items."))
        var server = block(1, text("Lista en el servidor", "Shopping list on the server"), .done, started: 188, finished: 89,
                           brief: text("Guardar la lista del súper en el servidor y sincronizarla entre los móviles de una casa.",
                                       "Keep the shopping list on the server and sync it between a household's phones."),
                           contract: serverCriteria)
        var serverMetrics = PlanStepMetrics(agents: 0)
        serverMetrics.rounds = 1
        server.metrics = serverMetrics
        var serverContract = step(2, text("Contrato", "Contract"), .contract, in: 1, .done, started: 188, finished: 176, turns: 21)
        serverContract.brief = text("Escribe el contrato del bloque: qué debe cumplir la lista en el servidor y cómo se comprueba cada cosa.",
                                    "Write the block's contract: what the list on the server must meet and how each point is checked.")
        var api = step(3, text("API de la lista con sincronización", "List API with sync"), in: 1, .done,
                       started: 175, finished: 131, turns: 64)
        api.brief = text("Añade a la API las listas del súper y su sincronización: cada móvil manda lo que cambió y recibe lo que se perdió.",
                         "Add shopping lists to the API and their sync: each phone sends what it changed and gets what it missed.")
        api.deliverable = text("La sincronización de la lista, con sus pruebas.", "The list's sync, with its tests.")
        api.handoff = PlanHandoff(
            done: text("Listas compartidas en el servidor: `/lists/:id/sync` toma los cambios de cada móvil desde su última sincronización y devuelve los que le faltan.",
                       "Shared lists on the server: `/lists/:id/sync` takes each phone's changes since its last sync and returns the ones it missed."),
            deviations: "", doubts: "",
            next: text("Las apps mandan sus cambios sin conexión a `/lists/:id/sync` de una vez.",
                       "The apps send their offline changes to `/lists/:id/sync` in one batch."))
        var firstReview = step(4, text("Revisión", "Review"), .review, in: 1, .done, started: 130, finished: 118, turns: 26)
        firstReview.brief = text("Juzga el bloque contra su contrato, criterio a criterio.", "Judge the block against its contract, point by point.")
        firstReview.metrics?.round = 1
        firstReview.metrics?.findings = PlanFindingCounts(blocking: 1, notes: 1, preexisting: 0)
        firstReview.verdict = PlanStepVerdict(
            criteria: [
                PlanCriterionVerdict(met: true, evidence: text("La prueba pasa: el segundo cliente recibe el artículo en su siguiente llamada.",
                                                               "The test passes: the second client gets the item at its next call.")),
                PlanCriterionVerdict(met: true, evidence: text("La prueba pasa con 200 cambios en cola.", "The test passes with 200 queued changes.")),
                PlanCriterionVerdict(met: false, evidence: text("Dos clientes que añaden «huevos» a la vez dejan dos filas.",
                                                                "Two clients adding “eggs” at once leave two rows.")),
                PlanCriterionVerdict(met: true, evidence: text("npm test: pasan 118 pruebas.", "npm test: 118 tests pass.")),
            ],
            findings: [
                PlanFinding(kind: .blocking, text: text("Añadir a la vez el mismo artículo lo duplica: nada lo hace único en su lista.",
                                                        "Adding the same item at once duplicates it: nothing makes an item unique in its list.")),
                pagingNote,
            ])
        // The steps the engine added after the first review's blocking finding, with the
        // engine's own titles and briefs: the titles also as texts of its catalog, which the
        // app shows in its language; the briefs, for the agents, in English.
        var correction = step(16, "Correct what review #4 found", in: 1, .done, started: 118, finished: 101, turns: 23)
        correction.titleText = TextType(code: "plan_step_correction_title", args: ["review": .int(4)], text: correction.title)
        correction.auto = true
        correction.reviewID = id(4)
        correction.brief = "Correct the blocking findings of review #4, and nothing else."
        correction.handoff = PlanHandoff(
            done: text("Cada artículo es único en su lista por su nombre normalizado; añadirlo otra vez se une al que ya estaba.",
                       "Each item is unique in its list by its normalized name; adding it again merges into the one already there."),
            deviations: "", doubts: "", next: "")
        var secondReview = step(17, "Review the correction of what #4 found", .review, in: 1, .done,
                                started: 100, finished: 89, turns: 19)
        secondReview.titleText = TextType(code: "plan_step_correction_review_title", args: ["review": .int(4)],
                                          text: secondReview.title)
        secondReview.auto = true
        secondReview.reviewID = id(4)
        secondReview.brief = "Judge the correction of the blocking findings of review #4."
        secondReview.metrics?.round = 2
        secondReview.metrics?.findings = PlanFindingCounts(blocking: 0, notes: 1, preexisting: 0)
        secondReview.verdict = PlanStepVerdict(
            criteria: [
                PlanCriterionVerdict(met: true, evidence: text("La prueba de sincronización sigue pasando.", "The sync test still passes.")),
                PlanCriterionVerdict(met: true, evidence: text("La prueba de la cola sigue pasando.", "The offline queue test still passes.")),
                PlanCriterionVerdict(met: true, evidence: text("La prueba de ediciones simultáneas pasa 50 veces seguidas.",
                                                               "The concurrent edits test passes 50 runs in a row.")),
                PlanCriterionVerdict(met: true, evidence: text("npm test: pasan 121 pruebas.", "npm test: 121 tests pass.")),
            ],
            findings: [pagingNote])

        // Two blocks side by side: the apps' sync, building, and sharing, whose contract waits.
        // A step that holds a stopped one reads as stopped too.
        let together = step(5, text("Apps y compartir", "Apps and sharing"), mode: .parallel, .stopped, started: 88)
        let apps = block(6, text("Sincronización en las apps", "Sync in the apps"), in: 5, .running, started: 88,
                         brief: text("Las apps del iPhone y de Android sincronizan la lista con el servidor, también sin conexión.",
                                     "The iPhone and Android apps sync the list with the server, offline too."),
                         contract: [
                            PlanCriterion(text: text("Las apps del iPhone y de Android muestran la misma lista tras sincronizar",
                                                     "The iPhone and Android apps show the same list after a sync"),
                                          check: text("Las pruebas de interfaz de las apps contra la API de staging",
                                                      "The apps' UI tests against the staging API")),
                            PlanCriterion(text: text("Tachar un artículo en un móvil lo tacha en el otro en 5 segundos",
                                                     "Ticking an item off on one phone ticks it off on the other within 5 seconds"),
                                          check: text("La prueba con dos dispositivos", "The two-device test")),
                            PlanCriterion(text: text("Sin conexión la lista se abre y admite artículos nuevos, que se mandan al volver",
                                                     "With no connection the list opens and takes new items, sent once back online"),
                                          check: text("La prueba de interfaz en modo avión", "The airplane-mode UI test")),
                         ])
        var appsContract = step(7, text("Contrato", "Contract"), .contract, in: 6, .done, started: 88, finished: 79, turns: 17)
        appsContract.brief = text("Escribe el contrato del bloque: qué deben cumplir las apps al sincronizar y cómo se comprueba.",
                                  "Write the block's contract: what the apps must meet when they sync and how it is checked.")
        let build = step(8, text("Construcción", "Build"), mode: .parallel, in: 6, .running, started: 78)
        var iPhone = step(9, text("App del iPhone", "iPhone app"), in: 8, .done, started: 78, finished: 26, turns: 71)
        iPhone.brief = text("Sincroniza la lista en la app del iPhone, con una cola para lo que se cambia sin conexión.",
                            "Sync the list in the iPhone app, with a queue for what changes offline.")
        iPhone.deliverable = text("La lista sincronizada en el iPhone, con sus pruebas de interfaz.", "The list synced on the iPhone, with its UI tests.")
        iPhone.handoff = PlanHandoff(
            done: text("La app sincroniza al abrir la lista, en cada cambio y cada 30 s en primer plano; lo cambiado sin conexión espera en una cola local.",
                       "The app syncs when the list opens, on every change and every 30 s in the foreground; offline changes wait in a local queue."),
            deviations: "", doubts: "",
            next: text("Android puede usar el mismo formato de cola: `SyncChange` en la documentación de la API.",
                       "Android can use the same queue format: `SyncChange` in the API docs."))
        var android = step(10, text("App de Android", "Android app"), in: 8, .running, started: 78, turns: 58)
        android.brief = text("Sincroniza la lista en la app de Android, con una cola para lo que se cambia sin conexión.",
                             "Sync the list in the Android app, with a queue for what changes offline.")
        android.deliverable = text("La lista sincronizada en Android, con sus pruebas de interfaz.", "The list synced on Android, with its UI tests.")
        var appsReview = step(11, text("Revisión", "Review"), .review, in: 6, .pending)
        appsReview.brief = firstReview.brief

        let sharing = block(12, text("Compartir con la casa", "Share with the household"), in: 5, .stopped, started: 88,
                            brief: text("Ana invita a quien vive con ella a su lista, y puede quitarle el acceso.",
                                        "Ana invites the people she lives with to her list, and can take their access away."),
                            contract: [
                               PlanCriterion(text: text("Ana invita a alguien a su lista con un enlace", "Ana can invite someone to her list with a link"),
                                             check: text("La prueba de invitación: el enlace abre la lista en una segunda cuenta",
                                                         "The invite test: the link opens the list on a second account")),
                               PlanCriterion(text: text("Quien se une añade y tacha artículos, pero no puede borrar la lista",
                                                        "Whoever joins can add and tick off items, but cannot delete the list"),
                                             check: text("Las pruebas de permisos", "The permission tests")),
                               PlanCriterion(text: text("Quitar a alguien le retira la lista en su siguiente sincronización",
                                                        "Removing someone takes the list off their phone at its next sync"),
                                             check: text("La prueba de revocar", "The revoke test")),
                               PlanCriterion(text: text("Un enlace de invitación caduca a los 7 días", "An invite link expires after 7 days"),
                                             check: text("La prueba de caducidad, con el reloj adelantado", "The expiry test, with the clock moved forward")),
                            ])
        var sharingContract = step(13, text("Contrato", "Contract"), .contract, in: 12, .stopped, started: 88, turns: 14)
        sharingContract.brief = text("Escribe el contrato del bloque: qué debe cumplir compartir la lista y cómo se comprueba cada cosa.",
                                     "Write the block's contract: what sharing the list must meet and how each point is checked.")
        sharingContract.stop = PlanStop(
            reason: .approval,
            text: TextType(code: "plan_stop_contract_written",
                           args: ["number": .int(12), "title": .string(sharing.title), "criteria": .int(4)],
                           text: "It wrote the contract of step #12 “\(sharing.title)”, which waits for approval. Criteria: 4."),
            at: ms(81), approval: .contract, answers: [.asIs, .text])
        var invites = step(14, text("Invitaciones y listas compartidas", "Invites and shared lists"), in: 12, .pending)
        invites.brief = text("Invitar con un enlace, unirse a una lista y quitar a alguien, en el servidor y en las dos apps.",
                             "Invite with a link, join a list and remove someone, on the server and in both apps.")
        var sharingReview = step(15, text("Revisión", "Review"), .review, in: 12, .pending)
        sharingReview.brief = firstReview.brief
        sharingReview.launch = PlanStepLaunch(agent: "codex", model: "GPT-6.3 Astra")

        var plan = KoeWire.Plan(
            id: id(0), projectID: Ids.recipesProject.uuidString.lowercased(), number: 3,
            title: text("Lista del súper compartida", "Shared shopping list"),
            goal: text("Los ingredientes de una receta van a una lista del súper que comparte toda la casa, al día en cada móvil.",
                       "A recipe's ingredients go to one shopping list the whole household shares, up to date on every phone."),
            status: .running, createdAt: ms(205))
        plan.startedAt = ms(188)
        // In the engine's order: each step right before the steps it holds, a correction right after its review.
        plan.steps = [server, serverContract, api, firstReview, correction, secondReview,
                      together, apps, appsContract, build, iPhone, android, appsReview,
                      sharing, sharingContract, invites, sharingReview]
        plan.run = KoeWire.PlanRunInfo(branch: text("plan/lista-compartida", "plan/shared-list"), worktrees: [])
        plan.spend = PlanSpend(agents: 9,
                               usage: KoeWire.AgentUsage(wallClockMs: 242 * 60_000, turns: 313, inputTokens: 0, outputTokens: 0,
                                                           costMicroUsd: nil, models: ["Opus 5.6"]),
                               tokens: PlanTokens(agents: 9, input: 1_690_000, output: 391_000, cacheRead: 12_830_000,
                                                  cacheWrite: 720_000))
        return plan
    }

    // MARK: - The agents' terminals

    /// Claude Code's screen as the engine's PTY sends it for a terminal of `cols` columns, drawn
    /// to the terminal's width as Claude Code draws itself: the transcripts of the demo's sessions
    /// (`recipesTerminal`, `koeTerminal`, and the Mac captures' shop) are written with it, line by line.
    /// Claude Code's own words stay in English.
    nonisolated struct ClaudeCodeScreen {
        static let esc = "\u{1B}["
        static let off = esc + "0m", bold = esc + "1m", dim = esc + "2m"
        static let green = esc + "38;2;78;186;101m", orange = esc + "38;2;215;119;87m", violet = esc + "38;2;175;135;255m"
        static let removedBackground = esc + "48;2;105;38;48m", addedBackground = esc + "48;2;34;84;44m"

        let width: Int
        private var lines: [String] = []

        init(cols: Int) {
            width = max(cols, 40)
        }

        /// A line as it is, or an empty one.
        mutating func line(_ text: String = "") {
            lines.append(text)
        }

        /// Prose, wrapped to the terminal: its first line after `lead`, the rest indented.
        mutating func say(_ lead: String, _ prose: String) {
            var wrapped: [String] = [""]
            for word in prose.split(separator: " ") {
                if !wrapped[wrapped.count - 1].isEmpty, 2 + wrapped[wrapped.count - 1].count + 1 + word.count > width - 2 {
                    wrapped.append(String(word))
                } else {
                    wrapped[wrapped.count - 1] += (wrapped[wrapped.count - 1].isEmpty ? "" : " ") + word
                }
            }
            for (index, line) in wrapped.enumerated() { lines.append((index == 0 ? lead : "  ") + line) }
            lines.append("")
        }

        /// A tool call that went well, with what it gave; an MCP tool's call without arguments
        /// has no `argument`.
        mutating func tool(_ name: String, _ argument: String?, _ result: [String], blank: Bool = true) {
            lines.append("\(Self.green)●\(Self.off) \(Self.bold)\(name)\(Self.off)" + (argument.map { "(\($0))" } ?? ""))
            for (index, line) in result.enumerated() {
                lines.append(index == 0 ? "  \(Self.dim)⎿\(Self.off)  \(line)" : "     \(line)")
            }
            if blank { lines.append("") }
        }

        /// A line of the diff: its number, `-`, `+` or none, the code, its background to the edge.
        mutating func diff(_ number: Int, _ sign: Character?, _ code: String) {
            let plain = String(format: "%4d ", number) + (sign.map { "\($0) " } ?? "  ") + code
            let padding = String(repeating: " ", count: max(0, width - 7 - plain.count))
            switch sign {
            case "-": lines.append("      \(Self.removedBackground)\(plain)\(padding)\(Self.off)")
            case "+": lines.append("      \(Self.addedBackground)\(plain)\(padding)\(Self.off)")
            default: lines.append("      \(Self.dim)\(plain)\(Self.off)")
            }
        }

        /// Claude Code's spinner while it works on the last request.
        mutating func working(_ verb: String, seconds: Int) {
            lines += ["\(Self.orange)✻ \(verb)…\(Self.off) \(Self.dim)(\(seconds)s · esc to interrupt)\(Self.off)", ""]
        }

        /// The screen of `rows` rows: the welcome box above when it has room for it, the
        /// transcript, and the prompt at the foot. A full repaint, as the engine's buffer of a
        /// terminal that has drawn itself: the screen and its scrollback cleared, and the
        /// terminal's cursor hidden behind the agent's own.
        func data(rows: Int) -> Data {
            let (off, bold, dim, orange, esc) = (Self.off, Self.bold, Self.dim, Self.orange, Self.esc)
            let welcomeWidth = min(width, 58)
            func boxed(_ content: String, _ visible: Int) -> String {
                "\(orange)│\(off) \(content)\(String(repeating: " ", count: max(0, welcomeWidth - 4 - visible))) \(orange)│\(off)"
            }
            let welcome = [
                "\(orange)╭\(String(repeating: "─", count: welcomeWidth - 2))╮\(off)",
                boxed("\(orange)✻\(off) Welcome to \(bold)Claude Code\(off)!", 25),
                boxed("", 0),
                boxed("  \(dim)/help for help, /status for your current setup\(off)", 48),
                "\(orange)╰\(String(repeating: "─", count: welcomeWidth - 2))╯\(off)",
                "",
            ]
            // The prompt at the foot: its rules, the empty field with Claude Code's own cursor, the mode.
            let rule = dim + String(repeating: "─", count: width) + off
            let prompt = [rule, "> \(esc)7m \(off)", rule,
                          "  \(Self.violet)⏵⏵ accept edits on\(off) \(dim)(shift+tab to cycle)\(off)"]
            var screen = lines
            if screen.count + welcome.count + prompt.count <= rows { screen.insert(contentsOf: welcome, at: 0) }
            screen += prompt
            return Data(("\(esc)?25l\(esc)H\(esc)2J\(esc)3J" + screen.joined(separator: "\r\n")).utf8)
        }
    }

    /// The moments of the recipes session's voice demo, in its order: the user speaking over the
    /// session's earlier work (`listening`), Claude Code at work on the request (`working`) and
    /// its answer (`answered`); `next` is the whole window's, with the next request under way.
    nonisolated enum RecipesMoment: Sendable {
        case listening, working, answered, next
    }

    /// Claude Code's terminal in the recipes session, for a terminal of `cols` × `rows` (the
    /// Mac's whole window capture): the request of `conversation`, the files read, the change
    /// with its diff and `npm test`, its answer, and the next request under way above the empty
    /// prompt. What the user and the agent say, and the project's files, follow the demo's
    /// language. `english` is `DemoText.english`, read on the main actor: the fake engine asks
    /// from its own thread.
    nonisolated static func recipesTerminal(cols: Int, rows: Int, english: Bool) -> Data {
        recipesTerminal(cols: cols, rows: rows, english: english, at: .next)
    }

    /// `recipesTerminal` at one `moment` of the voice demo. Before `next`, two short exchanges
    /// the session finished earlier (a typo, a search box) come above the request.
    nonisolated static func recipesTerminal(cols: Int, rows: Int, english: Bool, at moment: RecipesMoment) -> Data {
        func text(_ es: String, _ en: String) -> String { english ? en : es }
        let (off, bold, dim, green) = (ClaudeCodeScreen.off, ClaudeCodeScreen.bold, ClaudeCodeScreen.dim, ClaudeCodeScreen.green)
        var screen = ClaudeCodeScreen(cols: cols)

        let api = text("src/api/recetas.ts", "src/api/recipes.ts")
        let list = text("src/components/ListaRecetas.tsx", "src/components/RecipeList.tsx")
        let fetch = text("fetchRecetas", "fetchRecipes")
        let recipes = text("recetas", "recipes")

        if moment != .next {
            let card = text("src/components/TarjetaReceta.tsx", "src/components/RecipeCard.tsx")
            let (typo, word) = (text("Ingredentes", "Ingredents"), text("Ingredientes", "Ingredients"))
            screen.say("\(dim)>\(off) ", text("Corrige la errata de la tarjeta de receta: pone «\(typo)».",
                                               "Fix the typo on the recipe card: it says “\(typo)”."))
            screen.tool("Search", "pattern: \"\(typo)\"", ["Found \(bold)1\(off) file"])
            screen.tool("Update", card, ["Updated \(bold)\(card)\(off) with \(bold)1\(off) addition and \(bold)1\(off) removal"],
                        blank: false)
            screen.diff(23, "-", "      <h3>\(typo)</h3>")
            screen.diff(23, "+", "      <h3>\(word)</h3>")
            screen.line()
            screen.say("● ", text("Corregido: la tarjeta ya pone «\(word)».", "Fixed: the card now says “\(word)”."))
            screen.say("\(dim)>\(off) ", text("Pon un buscador encima de la lista que filtre las recetas por nombre.",
                                               "Add a search box above the list that filters recipes by name."))
            screen.tool("Update", list, ["Updated \(bold)\(list)\(off) with \(bold)3\(off) additions"], blank: false)
            screen.diff(8, "+", "  const [query, setQuery] = useState(\"\");")
            screen.diff(9, "+", "  const shown = \(recipes).filter((r) => r.name.toLowerCase().includes(query.toLowerCase()));")
            screen.diff(31, "+", "      <SearchBox value={query} onChange={setQuery} placeholder=\"\(text("Buscar recetas", "Search recipes"))\" />")
            screen.line()
            screen.tool("Bash", "npm test", ["Tests  \(green)38 passed\(off) (38)"])
            screen.say("● ", text("Hecho: el buscador filtra mientras escribes y pasan los 38 tests.",
                                   "Done: the search box filters as you type, and the 38 tests pass."))
            if moment == .listening { return screen.data(rows: rows) }
        }

        screen.say("\(dim)>\(off) ", text("En el móvil la lista de recetas tarda mucho en cargar. ¿Puedes mirar por qué y arreglarlo?",
                                           "On the phone the recipe list takes ages to load. Can you find out why and fix it?"))
        screen.tool("Read", list, ["Read \(bold)86\(off) lines"])
        screen.tool("Read", api, ["Read \(bold)54\(off) lines"])
        screen.say("● ", text("La lista pide las 400 recetas de golpe y descarga cada foto a tamaño completo. Voy a paginarla de 20 en 20 y a usar miniaturas.",
                               "The list asks for all 400 recipes at once and downloads every photo at full size. I'll page it 20 at a time and use thumbnails."))
        screen.tool("Update", api, ["Updated \(bold)\(api)\(off) with \(bold)4\(off) additions and \(bold)2\(off) removals"], blank: false)
        screen.diff(11, "-", "export async function \(fetch)(): Promise<\(text("Receta", "Recipe"))[]> {")
        screen.diff(12, "-", "  const res = await fetch(`${API}/\(recipes)`);")
        screen.diff(11, "+", "export async function \(fetch)(cursor?: string): Promise<\(text("PaginaRecetas", "RecipePage"))> {")
        screen.diff(12, "+", "  const query = new URLSearchParams({ limit: \"20\", fields: \"thumb_url\" });")
        screen.diff(13, "+", "  if (cursor) query.set(\"after\", cursor);")
        screen.diff(14, "+", "  const res = await fetch(`${API}/\(recipes)?${query}`);")
        screen.line()
        screen.tool("Update", list, ["Updated \(bold)\(list)\(off) with \(bold)9\(off) additions and \(bold)4\(off) removals"])
        if moment == .working {
            // The tests under way: Claude Code's spinner while it waits for them.
            screen.tool("Bash", "npm test", ["Running…"])
            screen.working("Simmering", seconds: 38)
            return screen.data(rows: rows)
        }
        screen.tool("Bash", "npm test", [
            "> \(recipes)@1.4.0 test",
            "\(dim)… +9 lines (ctrl+o to expand)\(off)",
            " Test Files  \(green)9 passed\(off) (9)",
            "      Tests  \(green)42 passed\(off) (42)",
        ])
        screen.say("● ", text("Listo: ahora carga en menos de un segundo y los 42 tests pasan. ¿Lo pruebo también con una conexión lenta?",
                               "Done: it now loads in under a second and the 42 tests pass. Shall I try it on a slow connection too?"))
        if moment == .answered { return screen.data(rows: rows) }
        // The next request, under way: Claude Code's spinner while it works.
        screen.say("\(dim)>\(off) ", text("Sí, pruébalo con 3G y, si va bien, haz el commit.", "Yes, try it on 3G and, if it's fine, commit it."))
        screen.working("Simmering", seconds: 14)
        return screen.data(rows: rows)
    }

    /// Koe's terminal, Claude Code at work as Koe, as `recipesTerminal`: what the plans did
    /// overnight, then the user leaves it the
    /// sessions, and Koe looks at them, sends the recipes session and the travel blog their next
    /// step (`koeMessage` and the blog's last message), and leaves the release of Recipes 2.3 to
    /// the user (`escalation`) with what else waits for them.
    nonisolated static func koeTerminal(cols: Int, rows: Int, english: Bool) -> Data {
        func text(_ es: String, _ en: String) -> String { english ? en : es }
        let (off, bold, dim) = (ClaudeCodeScreen.off, ClaudeCodeScreen.bold, ClaudeCodeScreen.dim)
        var screen = ClaudeCodeScreen(cols: cols)
        let recipes = text("Recetas", "Recipes"), travel = text("Blog de viajes", "Travel blog")

        screen.say("\(dim)>\(off) ", text("Buenos días, Koe. ¿Qué han hecho los planes esta noche?", "Morning, Koe. What did the plans do overnight?"))
        screen.tool("koecode - list_plans (MCP)", nil, [
            text("\(bold)\(recipes)\(off) «Modo sin conexión»: 7 de 7 pasos terminados", "\(bold)\(recipes)\(off) “Offline mode”: 7 of 7 steps finished"),
            text("\(bold)\(travel)\(off) «Boletín»: 3 de 7 pasos terminados, 2 en marcha", "\(bold)\(travel)\(off) “Newsletter”: 3 of 7 steps finished, 2 under way"),
        ])
        screen.say("● ", text("El modo sin conexión de Recetas terminó esta noche con todo revisado. El boletín del blog va por 3 de 7: ahora construye la plantilla del resumen semanal.",
                               "Recipes' offline mode finished overnight with everything reviewed. The blog's newsletter is at 3 of 7: it's building the weekly digest template now."))
        screen.say("\(dim)>\(off) ", text("Salgo hasta la hora de comer. Lleva tú Recetas y el blog de viajes, y tráeme solo lo que me necesite.",
                                           "I'm out until lunch. Keep Recipes and the travel blog moving, and bring me only what needs me."))
        screen.tool("koecode - list_sessions (MCP)", nil, [
            "\(bold)\(recipes)\(off) \(text("trabajando", "working")) · \(bold)\(text("Recetas · API", "Recipes · API"))\(off) \(text("pregunta", "asks a question")) · "
                + "\(bold)\(text("Tienda online", "Online shop"))\(off) \(text("pide permiso", "asks for permission")) · \(bold)\(travel)\(off) \(text("libre", "idle"))",
        ])
        screen.tool("koecode - send_message (MCP)", "to: \"\(recipes)\"", [text("Entregado a \(recipes)", "Delivered to \(recipes)")])
        screen.tool("koecode - send_message (MCP)", "to: \"\(travel)\"", [text("Entregado a \(travel)", "Delivered to \(travel)")])
        screen.tool("koecode - post_decision (MCP)", text("title: \"¿Publico la versión 2.3 de Recetas?\"", "title: \"Shall I release Recipes 2.3?\""), [
            text("En «Lo que te espera» · recomiendo: Publicar ahora", "In What's waiting for you · recommended: Release now"),
        ])
        screen.say("● ", text("Recetas y el blog de viajes tienen su siguiente paso y los sigo yo. Te esperan tres cosas: publicar Recetas 2.3 (yo publicaría ya), el despliegue de la tienda en staging y la pregunta de la API sobre alérgenos.",
                               "Recipes and the travel blog have their next step, and I'm keeping an eye on them. Three things wait for you: releasing Recipes 2.3 (I'd release now), the shop's staging deploy and the API's question about allergens."))
        return screen.data(rows: rows)
    }

    // MARK: - State machines for the debug panel

    /// The state machines of the debug panel, each after a short voice
    /// turn on the recipes session. Their delegates are left unset, so the
    /// events move the machines without running any effect (no audio, no
    /// agent).
    struct StateMachines {
        let voice: VoiceServicesAdapter
        let audioRoute: AudioRouteController
        let sessionId: UUID
    }

    @MainActor
    static func stateMachines(appState: AppState) -> StateMachines {
        let sessionId = Ids.recipes

        let voice = VoiceServicesAdapter(appState: appState)
        let voiceController = voice.controller(for: sessionId)
        voiceController.delegate = nil
        voiceController.isEnabled = true
        voiceController.send([
            .userActivatedVoice, .servicesReady, .readyToneCompleted, .speechStarted,
            .speechEnded(audioSamples: []), .transcriptionCompleted(text: DemoText.text("Sí, pruébalo con 3G", en: "Yes, try it on 3G")),
            .agentProcessingStarted, .toolStarted(tool: "Bash"), .userSkippedTTS,
        ])

        let audioRoute = AudioRouteController()
        audioRoute.currentInputDeviceName = DemoText.text("Micrófono del MacBook Pro", en: "MacBook Pro Microphone")
        _ = audioRoute.send(.startRequested(origin: .user))
        _ = audioRoute.send(.startSucceeded(routeHasBluetooth: false))
        _ = audioRoute.send(.inputDeviceChanged)
        _ = audioRoute.send(.startRequested(origin: .user))

        return StateMachines(voice: voice, audioRoute: audioRoute, sessionId: sessionId)
    }
}
#endif
