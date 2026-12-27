// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.
//
// Made-up state for the marketing screenshots (scripts/screenshots.sh) and
// the view captures (scripts/capture-views.sh). The launch argument
// `-KoeScreenshot <scene>` fills the app with demo projects, sessions and a
// conversation (Shared/Models/DemoContent.swift) and never connects to a
// Mac, so no real project, path or client ever reaches a screenshot. Debug
// builds only.
//
// The data fills the same `AppState` the engine's session list and chat fill,
// so the screens are the real ones.

#if DEBUG
import KoeWire
import Network
import PencilKit
import SwiftUI

extension EnvironmentValues {
    @Entry var workPopover: ScreenshotDemo.WorkPopover?
}

enum ScreenshotDemo {
    enum Scene: String {
        /// A session's chat after a voice exchange.
        case session
        /// The session starting, before its agent has said anything, and with an earlier conversation.
        case sessionStarting
        case sessionStartingAgain
        /// The same session on its project's Contexto tab (iPad), under the screen's header.
        case sessionContext
        /// The iPad's session in three panels, the agent on the left and Files over Tasks on the
        /// right, with the focus (its border) on Tasks; on the iPhone, as `session`.
        case panels
        /// The same three panels with the menu of the Files tab open, as a long press opens it:
        /// «Dividir…» toward each side of the focused panel, those that fit, and «Cerrar panel».
        case panelsMenu
        /// The same three panels with the Git tab held over the bottom edge of the agent's panel,
        /// as a drag from the bar draws it: the preview of the panel it would take.
        case panelsDrop
        /// The page alone in the session's panel with the Git tab held over its bottom edge.
        case panelsDropPage
        /// The agent beside Files with the Tasks tab held over the middle of Files: the preview of
        /// the whole panel it would join.
        case panelsDropFiles
        /// The agent over Files with the Tasks tab held in the strip along the right edge of both:
        /// the preview of the whole side it would take; and the three panels once dropped.
        case panelsEdgeRight
        case panelsEdgeRightDropped
        /// The same with the agent beside Files and the bottom edge of both.
        case panelsEdgeBottom
        case panelsEdgeBottomDropped
        /// The iPad's session in two panels, the agent beside Files, with the focus on the agent:
        /// the title's island with the agent's capsule (the grey icon, view, clear, «Cerrar panel»).
        case islandAgent
        /// The agent beside the shell, the focus on the shell: its grey icon and one ×.
        case islandShell
        /// The agent beside the page, the focus on the page: its grey icon and one ×.
        case islandWeb
        /// The agent beside Files, the focus on Files: its grey icon and «Cerrar panel».
        case islandFiles
        /// The agent beside Tasks, the focus on Tasks: the focus frame with two panels.
        case frameTwo
        /// The agent, Files and Tasks side by side, the focus on Tasks: the frame with three panels.
        case frameThree
        /// The Settings walk on the iPad, one scene per step, through the window's stack
        /// (`settingsWalkSteps`): the recipes session; Settings opened over it; Connection; this
        /// Mac's engine pushed; back to Connection; back to the session.
        case settingsWalk1Session = "settingsWalk1"
        case settingsWalk2Settings = "settingsWalk2"
        case settingsWalk3Connection = "settingsWalk3"
        case settingsWalk4Engine = "settingsWalk4"
        case settingsWalk5Back = "settingsWalk5"
        case settingsWalk6Back = "settingsWalk6"
        /// Pages the stack pushes deeper in Settings on the iPad: a license from the list of
        /// Advanced, and Account over this Mac's engine, as its «Sign In» without Pro opens it.
        case settingsLicense
        case settingsEngineAccount
        /// The session list by project: one session working, one waiting and one with Koe's footprint.
        case list
        /// The same list with three engines, each with its colour on the strip above it: this
        /// Mac's and «Portátil» connected, «Servidor de la oficina» off (its last colour).
        case listEngines
        /// The same list with its «Activas» filter: each session's own row, Koe's fox on the
        /// «Blog de viajes» session it carries.
        case listActive
        /// The same list with its «Lo que te espera» filter: Koe's escalation, a permission and a
        /// question, newest first, with the counter on the filter.
        case listInbox
        /// The same list inside the «Recetas» project.
        case listProject
        /// Nothing but Koe yet: the home, with its ways in (`HomeView`).
        case home
        /// The guide on its first page: on the iPad its sheet over the home, with the index; on the
        /// iPhone its index pushed over the list.
        case guide
        /// The same session while the user speaks.
        case listening
        /// Onboarding, entering the PIN shown on the Mac.
        case pairing
        /// Onboarding, two Macs found on the network.
        case discovery
        /// «Add Mac» over the session list, two Macs found on the network.
        case addMac
        /// The connection screen: the only engine does not answer, or another case of `Connecting`
        /// (`disconnected-connecting`, `disconnected-pairAgain`…).
        case disconnected
        /// The debug panel with its state machines.
        case debug
        /// The usage view over the session (dark), with made-up figures for two agents.
        case usage
        /// The same in light mode.
        case usageLight
        /// The usage view with the session's tokens alone (no subscription figures): the context,
        /// the share of the auto-compact window with its bar, and the note.
        case usageTokens
        /// The iPad's session with its status bar's usage popover open, with the usage scene's
        /// figures and the session's tokens.
        case usagePopover
        /// Settings, from the session list.
        case settings
        case settingsGeneral
        case mcpList, mcpPaste, mcpEdit, mcpRemove, mcpReview, mcpMany, mcpAdded, mcpError, mcpPending, mcpLegacy, mcpOffline, mcpDestination
        case agentsList, agentsOpen, agentsAdd, agentsError, agentsOffline
        case settingsConversation
        /// Settings › Help: the licences and the version.
        case settingsHelp
        case settingsRecording
        /// Settings › Notifications with simulated permission states.
        case notificationsPending, notificationsDenied
        case settingsNotifications
        /// Delivery with the app closed.
        case settingsNotificationsPro
        /// Settings › Account with no account: the address field.
        case accountSignedOut, accountMenu
        /// Settings › Account signed in to an account with Pro.
        case accountPro
        /// Sign-in, subscription states and session confirmations.
        case accountLimit, accountCode, accountTrial, accountEnding, accountEnded, accountNoPro, accountOffline, accountClock, accountLegacy, accountHere, accountOther, accountAll
        /// «Add Mac» without Pro while an engine is paired: the refusal of a second engine.
        case pairingRefused
        /// The session list with the one notice of engines out of view.
        case proEnded
        /// Settings › Connection without Pro with three engines paired: the earliest one, and the other two
        /// «Needs Pro».
        case connectionNeedsPro
        /// The page of one of them, on the iPhone (the iPad shows the list, its pages are sheets): why, «Sign in»
        /// and «Unpair».
        case engineNeedsPro
        /// A session blocked by its agent's usage limit, with the time it is available again: in
        /// the iPad's status bar, and in «Lo que te espera» on the iPhone, whose chat does not word
        /// the session's state.
        case sessionBlocked
        /// The session's tasks, from its chat.
        case tasks
        /// The «Recetas» project's processes, from its page.
        case processes
        /// The «Recetas» project's context and knowledge, from its page.
        case project
        /// The «Recetas» project's plan, from its plan card.
        case plan
        /// Koe's escalation open from «Lo que te espera»: its context, options and recommendation.
        case decision
        /// «New session» over the session list, with three agents to choose from and their models;
        /// with its project's menu open, «New project…» last; and with several engines paired, the
        /// engine's row first.
        case newSession
        case newSessionMenu
        case newSessionEngines
        /// What it pushes: «New project» filled in, with a picture too, and the engine's folders;
        /// and the project back in «New session», not made yet.
        case newProject
        case newProjectPicture
        case newProjectFolders
        case newSessionDraft
        /// The session's Archivos tab (iPad), a source file longer than the screen open; on the
        /// iPhone, the files screen pushed from the chat's ⋯ menu, on its tree.
        case files
        /// The same file open on the iPhone's files screen; on the iPad, the same as `files`.
        case fileOpen
        /// A file outside the project's folder that the agent opened.
        case fileOutside
        /// The question over a file with unsaved text that the agent changed meanwhile.
        case fileConflict
        /// A four-page PDF of the project open in its viewer, on the iPhone's files screen and in the
        /// iPad's Archivos tab.
        case filePreview
        /// A large video of the project downloading from the engine, its progress with «Cancel».
        case fileDownload
        /// Koe's session: its chat, with the tabs (iPad) or the menu (iPhone) Koe has.
        case koe
        /// The global knowledge base with nothing saved yet: Koe's Conocimiento tab (iPad), the
        /// screen pushed from Koe's menu (iPhone).
        case knowledge
        /// The session's chat with the agent's question and three messages waiting, the line folded.
        case sessionQueue
        /// The same with the waiting messages' list open.
        case sessionQueueOpen
        /// The session's chat with a call the agent's automatic mode blocked, with its reason.
        case sessionDeniedCall
        /// The session's chat with a subagent's final report, folded.
        case sessionSubagentReport
        case sessionBackgroundChildren
        /// The same report unfolded.
        case sessionSubagentReportOpen
        /// The session's chat with its agent's subscription as a ring in the bar (Claude Code at
        /// 91 % of its week, near the limit).
        case sessionUsageRing
        /// The session's chat with the agent's question while Koe has it first («Koe is looking at it»).
        case sessionKoeQuestion
        /// The same question once Koe hands it to the user, with Koe's note.
        case sessionKoeNote
        /// The recipes session with Koe's footprint (the fox in its header) and a message of Koe's
        /// in its chat.
        case sessionKoeMessage
        /// The web preview of a page of the engine's computer (pushed on the iPhone, the session's
        /// Web tab on the iPad) with an engine that does not announce `localhost_tunnel`.
        case previewUpdateEngine
        /// The same page while another app of the device holds its port.
        case previewPortBusy
        /// The same page while the engine does not serve its port (nothing it admits listens there).
        case previewPortNotServed
        /// The same page waiting for the port mirror, with no connection to the engine.
        case previewOpening
        /// A page of the engine's computer loaded in the preview (`previewPageURL`, the made-up
        /// page `previewPageHTML`): the preview's frame over a real page.
        case previewPage
        /// The same page opened by the agent with `split`: on the iPad, on the right of the chat,
        /// with the divider between them (on the iPhone, as `previewPage`).
        case previewSplit
        /// The same split with the menu of the Files tab open, as a long press opens it.
        case previewSplitMenu
        /// The same page's screenshot open in the annotation editor, with a stroke drawn on it.
        case previewAnnotation
        /// The iPad's session on its project's MCP tab: the four groups, a server off and lacking a value, a local one, one that Codex
        /// does not get, every value masked as the engine sends it to a device.
        case mcp
        /// A session whose agent's terminal is another device's: its chat, with the Terminal
        /// button that takes it.
        case terminalOpenElsewhere
        /// The work thread: the recipes session with an ACP agent at work,
        /// the agent's plan above the bar and an edit in course.
        case imageEmpty, imageOne, imageSeveral, imageSent, imageExpired
        case chatACPWorking
        /// The same waiting for the user to let it run a command: the card in the thread, with the agent's options.
        case chatACPPermission
        /// The same turn finished: the answered permission as a step, the turn's time.
        case chatACPDone
        /// The same three moments with Claude Code in chat mode: TodoWrite as the plan, Edit's diffs and Bash's
        /// output without an exit code.
        case chatClaudeWorking
        case chatClaudePermission
        case chatClaudeDone
        case chatLongWorking, chatLongPermission, chatLongDone
        case chatFailureWorking, chatFailurePermission, chatFailureDone
    }

    /// The work thread's session and moment the scene shows; nil for any other scene.
    static var threadDemo: (agent: DemoThread.Scenario, moment: DemoThread.Moment)? {
        switch scene {
        case .chatACPWorking: (.acp, .working)
        case .chatACPPermission: (.acp, .permission)
        case .chatACPDone: (.acp, .done)
        case .chatFailureWorking: (.failure, .working)
        case .chatFailurePermission: (.failure, .permission)
        case .chatFailureDone: (.failure, .done)
        case .chatLongWorking: (.long, .working)
        case .chatLongPermission: (.long, .permission)
        case .chatLongDone: (.long, .done)
        case .chatClaudeWorking: (.claude, .working)
        case .chatClaudePermission: (.claude, .permission)
        case .chatClaudeDone: (.claude, .done)
        default: nil
        }
    }

    /// The page the preview scenes open, a dev server's on the engine's computer.
    static let previewURL = URL(string: "http://localhost:5173/")!
    /// The page `previewPage` shows, with a path, as an agent opens one.
    static let previewPageURL = URL(string: "http://localhost:5173/recetas/tortilla-de-patatas")!
    /// The page the preview scene opens.
    static var previewSceneURL: URL { isPagePreview ? previewPageURL : previewURL }
    /// The preview scenes with `previewPageURL` loaded.
    static var isPagePreview: Bool {
        scene == .previewPage || scene == .previewAnnotation || scene == .panelsDropPage || scene == .islandWeb
            || isSplitPreview
    }
    /// The preview scenes where the agent asks for the page on the right.
    static var isSplitPreview: Bool { scene == .previewSplit || scene == .previewSplitMenu }
    /// Whether the preview opens the annotation editor over its page once it has loaded.
    static var opensAnnotation: Bool { scene == .previewAnnotation }
    /// What the preview scenes' engine admits: the page's port only in `previewPortBusy`.
    private static let previewOtherPort: Int64 = 8787

    /// The web preview scenes, each with one of its error pages or its wait.
    static var isPreview: Bool {
        scene == .previewUpdateEngine || scene == .previewPortBusy || scene == .previewPortNotServed
            || scene == .previewOpening || isPagePreview
    }

    /// The document of `previewPageURL` in `previewPage`, loaded in place of the network (the
    /// scene has no engine to tunnel to); nil for any other URL or scene.
    static func previewPageHTML(for url: URL) -> String? {
        isPagePreview && url == previewPageURL ? previewPageDocument : nil
    }

    private static let previewPageDocument = """
        <!doctype html>
        <html lang="es"><head>
        <meta charset="utf-8">
        <meta name="viewport" content="width=device-width, initial-scale=1, viewport-fit=cover">
        <meta name="color-scheme" content="light dark">
        <title>Tortilla de patatas · Recetas</title>
        <style>
          :root { --bg: #fbf7f0; --card: #ffffff; --ink: #2b2118; --soft: #8a7a6a; --accent: #e8772e; }
          @media (prefers-color-scheme: dark) {
            :root { --bg: #1b1612; --card: #2a221c; --ink: #f4ece3; --soft: #b3a393; --accent: #f29a52; }
          }
          body { margin: 0; font: 17px -apple-system, system-ui, sans-serif; background: var(--bg); color: var(--ink); }
          header { padding: calc(env(safe-area-inset-top) + 72px) 22px 28px;
                   background: linear-gradient(160deg, #f6b26b, #e8772e 55%, #c2502a); color: #fff; }
          header small { opacity: .85; letter-spacing: .08em; text-transform: uppercase; font-size: 12px; }
          header h1 { margin: 8px 0 6px; font-size: 34px; line-height: 1.1; }
          header p { margin: 0; opacity: .92; }
          main { padding: 18px 16px 40px; }
          .card { background: var(--card); border-radius: 18px; padding: 16px 18px; margin-bottom: 14px;
                  box-shadow: 0 1px 3px rgba(0,0,0,.08); }
          h2 { font-size: 20px; margin: 4px 0 10px; }
          li { margin: 6px 0; color: var(--ink); }
          .meta { display: flex; gap: 10px; }
          .meta div { flex: 1; text-align: center; background: var(--card); border-radius: 14px; padding: 12px 6px; }
          .meta b { display: block; font-size: 20px; color: var(--accent); }
          .meta span { font-size: 13px; color: var(--soft); }
          ol li { margin: 10px 0; }
        </style></head>
        <body>
        <header><small>Cocina española</small><h1>Tortilla de patatas</h1>
        <p>Jugosa por dentro, dorada por fuera.</p></header>
        <main>
        <div class="meta card" style="padding:0;background:none;box-shadow:none">
          <div><b>40</b><span>minutos</span></div><div><b>4</b><span>raciones</span></div><div><b>Fácil</b><span>dificultad</span></div>
        </div>
        <div class="card"><h2>Ingredientes</h2><ul>
          <li>600 g de patatas</li><li>6 huevos camperos</li><li>1 cebolla</li>
          <li>Aceite de oliva virgen extra</li><li>Sal</li></ul></div>
        <div class="card"><h2>Preparación</h2><ol>
          <li>Pela las patatas y córtalas en láminas finas.</li>
          <li>Pocha la patata y la cebolla en abundante aceite, a fuego medio.</li>
          <li>Bate los huevos con sal y mezcla con la patata escurrida.</li>
          <li>Cuaja la tortilla por un lado, dale la vuelta con un plato y termina.</li>
          <li>Deja reposar dos minutos antes de servir.</li></ol></div>
        <div class="card"><h2>Consejo</h2><p>Deja la mezcla de huevo y patata reposar diez minutos: queda más jugosa.</p></div>
        </main></body></html>
        """

    /// The stroke `previewAnnotation` shows on the screenshot: a loop around the page's title, in
    /// the editor's red pen, in the canvas's points.
    static func annotationDemoDrawing(in size: CGSize) -> PKDrawing {
        let center = CGPoint(x: size.width * 0.42, y: size.height * 0.22)
        let radius = CGSize(width: size.width * 0.4, height: size.height * 0.06)
        let points = (0...72).map { step -> PKStrokePoint in
            let angle = Double(step) / 72 * 2.15 * .pi - .pi * 0.9
            let location = CGPoint(x: center.x + radius.width * cos(angle), y: center.y + radius.height * sin(angle))
            return PKStrokePoint(location: location, timeOffset: Double(step) * 0.01, size: CGSize(width: 5, height: 5),
                                 opacity: 1, force: 1, azimuth: 0, altitude: .pi / 2)
        }
        let ink = PKInk(.pen, color: .systemRed)
        return PKDrawing(strokes: [PKStroke(ink: ink, path: PKStrokePath(controlPoints: points, creationDate: Date()))])
    }

    /// The socket that stands for another app holding the page's port in `previewPortBusy`.
    /// Kept open for the whole run.
    nonisolated(unsafe) private static var busyPortSocket: Int32 = -1

    static let argument = "KoeScreenshot"
    /// The optional suffix replays connection signals over the existing demo scene.
    private static let parts = UserDefaults.standard.string(forKey: argument)?.components(separatedBy: "-")
    static let scene = parts?.first.flatMap(Scene.init(rawValue:))
    static let homeWithoutKoe = scene == .home && parts?.last == "withoutKoe"
    static let welcomeStep = scene == .discovery ? parts?.dropFirst().first : nil
    static let notificationEnd = parts?.last == "notificationEnd"
    static let work = parts?.dropFirst().first.flatMap(Work.init(rawValue:))

    enum EnginePage: String { case detail, offline, connections }
    static let enginePage = scene == .settingsWalk3Connection
        ? parts?.dropFirst().first.flatMap(EnginePage.init(rawValue:)) : nil

    @MainActor
    static var engineDetails: EngineConnectionInfo? {
        guard enginePage == .detail || enginePage == .connections else { return nil }
        let auth = AuthStatus(authenticated: true, protocolVersion: 5, minProtocolVersion: 5,
                              appVersion: "1.0", hostname: "studio")
        let engine = EngineInfo(engineID: "demo", engineName: "Estudio", kind: .macAppBundled,
                                os: "darwin", arch: "arm64", engineVersion: "1.0")
        let welcome = Welcome(protocolVersion: 5, authenticated: true, engine: engine, clientID: "demo",
                              capabilities: [], maxFrameBytes: 1048576, lastSeq: 0)
        return EngineConnectionInfo(authStatus: auth, welcome: welcome)
    }

    static func connectionSettings(_ client: EngineClient) -> EngineConnectionSettings {
        let settings = EngineConnectionSettings(role: .local)
        settings.connected(client, generation: 1, id: "demo")
        settings.confirm(RemoteStatus(enabled: true, state: .running, forwardNodeKey: "",
                                      relay: .init(kind: .koecode)), generation: 1)
        settings.confirm(LocalNetworkStatus(enabled: true, tcp: .init(state: .listening),
            addresses: [.init(kind: .localName, host: "studio-14.local", port: 8765),
                        .init(kind: .shortName, host: "studio-14", port: 8765),
                        .init(kind: .ip, host: "192.0.2.34", port: 8765),
                        .init(kind: .ip, host: "198.51.100.108", port: 8765),
                        .init(kind: .ip, host: "2001:db8:176::2", port: 8765),
                        .init(kind: .ip, host: "2001:db8:115c:a1e0::abcd:1234", port: 8765),
                        .init(kind: .ip, host: "2001:db8:da0f::2", port: 8765)]), generation: 1)
        return settings
    }

    enum Work: String {
        case first, returning, failed, open, revoked, engineOld, appOld, recovered

        var opensNotice: Bool {
            switch self {
            case .open, .revoked, .engineOld, .appOld: true
            default: false
            }
        }

        var presentation: EnginePresentation {
            var state = EnginePresentation()
            if self != .first { state.receive(.connected) }
            state.receive(.connecting)
            switch self {
            case .first, .returning: break
            case .revoked: state.receive(.revoked)
            case .engineOld: state.receive(.macNeedsUpdate)
            case .appOld: state.receive(.updateRequired(nil))
            case .failed, .open: state.receive(.unreachable)
            case .recovered:
                state.receive(.unreachable)
                state.receive(.connecting)
                state.receive(.connected)
            }
            return state
        }
    }

    /// The cases of the connection screen.
    enum Connecting: String {
        case connecting, connectingSeveral, failed, failedSeveral, failedMixed, pairAgain, updateEngine, updateApp, noNetwork, longName

        var engines: [ConnectingEngine] {
            let reasons: [EngineConnectionNotice.Reason?] = switch self {
            case .connecting: [nil]
            case .connectingSeveral: [.unreachable, nil]
            case .failed, .noNetwork, .longName: [.unreachable]
            case .failedSeveral: [.unreachable, .unreachable]
            case .failedMixed: [.unreachable, .pairAgain]
            case .pairAgain: [.pairAgain]
            case .updateEngine: [.updateEngine]
            case .updateApp: [.updateApp]
            }
            let name = self == .longName
                ? DemoText.text("MacBook Pro de la sala de reuniones", en: "MacBook Pro in the meeting room") : DemoContent.macName
            return zip([DemoContent.Ids.mac, DemoContent.Ids.otherMac], zip([name, DemoContent.otherMacName], reasons)).map {
                ConnectingEngine(id: $0, name: $1.0, reason: $1.1, attemptFailed: $1.1 != nil)
            }
        }
    }

    static let connecting = parts?.dropFirst().first.flatMap(Connecting.init(rawValue:)) ?? .failed

    enum WorkPopover { case avatar, header, menu }

    static var workPopover: WorkPopover? {
        guard work?.opensNotice == true else { return nil }
        return isList ? .header : .avatar
    }

    /// `-KoeScreenshotTheme light` takes a scene in light mode; dark otherwise.
    static let themeArgument = "KoeScreenshotTheme"
    static let sessionNameArgument = "KoeScreenshotSessionName"
    /// `-KoeScreenshotDraft <text>`: the open session out of voice mode, with that draft in its chat field (none
    /// when empty), to see the bar with and without text.
    static let draftArgument = "KoeScreenshotDraft"
    /// `-KoeScreenshotKoeWorking YES` shows Koe at work.
    static let koeWorkingArgument = "KoeScreenshotKoeWorking"
    /// `-KoeScreenshotLongList YES` adds projects, so the list scrolls.
    static let longListArgument = "KoeScreenshotLongList"
    /// `-KoeScreenshotEnginesFound 1` has the pairing scenes (`discovery`, `addMac`) find that many
    /// engines on the network, 0 to 2; two when it is not given.
    static let enginesFoundArgument = "KoeScreenshotEnginesFound"
    /// `-KoeScreenshotScroll 0.5` scrolls the screen's list to that fraction of its height.
    static let scrollArgument = "KoeScreenshotScroll"
    /// `-KoeScreenshotPlansFile <path>`: the plan scene shows these plans (a JSON array of the engine's plans)
    /// as the demo project's, instead of its own (`DemoContent.recipesStepPlan`), and
    /// `-KoeScreenshotPlan <uuid>` selects one of them.
    static let plansFileArgument = "KoeScreenshotPlansFile"
    static let planArgument = "KoeScreenshotPlan"
    /// Where the scene writes the orientation it is shown in (`portrait`, `landscapeLeft`…), in
    /// the app's temporary folder. `simctl io screenshot` always saves the screen as the device's
    /// portrait, so scripts/capture-views.sh reads it to turn the image upright. The scene keeps
    /// the simulator's orientation: iPadOS ignores an app's request while it supports multitasking.
    static var shownOrientationFile: URL {
        FileManager.default.temporaryDirectory.appending(path: "koe-screenshot-orientation")
    }

    /// Present while the scene still brings something up after launch (a tab's menu), in the app's
    /// temporary folder: scripts/capture-views.sh waits for it to go before taking the screenshot.
    static var pendingFile: URL {
        FileManager.default.temporaryDirectory.appending(path: "koe-screenshot-pending")
    }

    static let macName = DemoContent.macName
    static let pairingPin = DemoContent.pairingPin

    /// Scenes that start from onboarding, with no Mac paired.
    private static var isOnboarding: Bool { scene?.startsOnboarding == true }

    /// The session list scenes: the list on its own, no session open.
    private static var isList: Bool {
        scene == .list || scene == .listActive || scene == .listInbox || scene == .listProject || scene == .listEngines
    }

    /// The blocked session's scene on the iPhone, which shows it in «Lo que te espera».
    private static var blockedOnList: Bool { scene?.blocksOnList == true }

    /// The scenes over the session list, with no session open.
    private static var isOverList: Bool {
        isList || showsNewSession || isSettings || scene == .proEnded || scene == .processes || scene == .project
            || (scene == .plan && UIDevice.current.userInterfaceIdiom == .phone) || scene == .decision
    }

    /// The scenes of the engines out of view without Pro.
    private static var needsProScene: Bool { scene?.needsPro == true }

    /// The scenes that open Settings.
    private static var isSettings: Bool {
        initialSettingsCategory != nil || scene == .settings
    }

    /// The account the scene shows (`ProAccount.showForDemo`): Pro where the screen is the one with Pro,
    /// and «Add Mac», which shows the pairing only with Pro; none elsewhere.
    static var account: ProAccount.Demo {
        switch scene {
        case .settings, .accountMenu, .accountPro, .settingsNotificationsPro, .addMac, .listEngines, .newSessionEngines: .pro
        case .accountLimit: .limit
        case .accountCode: .code
        case .accountTrial: .trial
        case .accountEnding: .ending
        case .accountEnded: .ended
        case .accountNoPro: .noPro
        case .accountOffline: .offline
        case .accountClock: .clock
        case .accountLegacy: .legacy
        case .accountHere: .here
        case .accountOther: .other
        case .accountAll: .all
        default: .signedOut
        }
    }

    /// The project the list scene opens in.
    static var initialProjectId: UUID? {
        switch scene {
        case .listProject, .processes, .project, .plan: DemoContent.Ids.recipesProject
        default: nil
        }
    }

    /// The screens the scene opens over the iPhone's root, as the user would push them.
    static var initialRoutes: [PhoneRoute] {
        if enginePage != nil { return [.settings, .engine(DemoContent.Ids.mac)] }
        if scene == .settingsWalk3Connection { return [.settings] }
        return switch scene {
        case .accountMenu, .settings, .settingsGeneral, .settingsConversation, .settingsHelp, .settingsRecording, .notificationsPending, .notificationsDenied, .settingsNotifications, .settingsNotificationsPro,
             .mcpList, .mcpPaste, .mcpEdit, .mcpRemove, .mcpReview, .mcpMany, .mcpAdded, .mcpError, .mcpPending, .mcpLegacy, .mcpOffline, .mcpDestination,
             .agentsList, .agentsOpen, .agentsAdd, .agentsError, .agentsOffline,
             .accountSignedOut, .accountPro, .accountLimit,
             .accountCode, .accountTrial, .accountEnding, .accountEnded, .accountNoPro, .accountOffline, .accountClock, .accountLegacy, .accountHere, .accountOther, .accountAll, .connectionNeedsPro:
            [.settings]
        case .engineNeedsPro: [.settings, .engine(DemoContent.Ids.otherMac)]
        case .tasks: [.tasks(session: DemoContent.Ids.recipes)]
        case .usage, .usageLight, .usageTokens: [.usage(session: DemoContent.Ids.recipes)]
        case .files, .fileOpen, .fileOutside, .fileConflict, .filePreview, .fileDownload: [.files(session: DemoContent.Ids.recipes)]
        case .processes: [.processes(project: DemoContent.Ids.recipesProject)]
        case .project: [.projectContext(project: DemoContent.Ids.recipesProject)]
        case .plan: [.plan(project: DemoContent.Ids.recipesProject)]
        case .knowledge: [.globalKnowledge]
        case .guide: [.guide]
        case .previewUpdateEngine, .previewPortBusy, .previewPortNotServed, .previewOpening, .previewPage, .previewAnnotation,
             .previewSplit, .previewSplitMenu:
            [.web(AppState.WebViewRequest(url: previewSceneURL, sessionId: DemoContent.Ids.recipes))]
        default: []
        }
    }

    /// The settings category the scene opens (iPhone: pushed over Settings; iPad: in its sidebar).
    static var initialSettingsCategory: SettingsCategory? {
        switch scene {
        case .settingsGeneral: .general
        case .mcpList, .mcpPaste, .mcpEdit, .mcpRemove, .mcpReview, .mcpMany, .mcpAdded, .mcpError, .mcpPending, .mcpLegacy, .mcpOffline, .mcpDestination: .mcp
        case .agentsList, .agentsOpen, .agentsAdd, .agentsError, .agentsOffline: .agent
        case .settingsConversation: .conversation
        case .settingsHelp: .help
        case .settingsRecording: .recording
        case .notificationsPending, .notificationsDenied, .settingsNotifications, .settingsNotificationsPro: .notifications
        case .accountSignedOut, .accountPro, .accountLimit,
             .accountCode, .accountTrial, .accountEnding, .accountEnded, .accountNoPro, .accountOffline, .accountClock, .accountLegacy, .accountHere, .accountOther, .accountAll: .account
        case .connectionNeedsPro, .engineNeedsPro, .settingsWalk3Connection: .engines
        default: nil
        }
    }

    /// Whether the scene opens the usage view.
    static var showsUsage: Bool {
        scene == .usage || scene == .usageLight || scene == .usageTokens
    }

    /// Whether the iPad's status bar opens with its usage popover shown.
    static var showsUsagePopover: Bool {
        scene == .usagePopover
    }

    /// Whether the scene opens «New session».
    static var showsNewSession: Bool {
        switch scene {
        case .newSession, .newSessionMenu, .newSessionEngines, .newProject, .newProjectPicture, .newProjectFolders,
             .newSessionDraft: true
        default: false
        }
    }

    /// The tab the iPad's session opens on (saved as its panels by `apply`).
    static var initialSessionTab: SessionTab {
        switch scene {
        case .sessionContext: .context
        // The iPhone pushes its plan screen over the list; the iPad opens the session's Plan tab.
        case .plan: .plan
        case .files, .fileOpen, .fileOutside, .fileConflict, .filePreview, .fileDownload: .files
        case .knowledge: .knowledge
        case .previewUpdateEngine, .previewPortBusy, .previewPortNotServed, .previewOpening, .previewPage, .previewAnnotation,
             .panelsDropPage: .web
        case .mcp: .mcp
        default: .agent
        }
    }

    /// The island and frame scenes' panels: the tabs set to the right of the agent, in order,
    /// and the index of the panel with the focus (the agent is 0). Nil for any other scene.
    static var islandPanels: (tabs: [SessionTab], focused: Int)? {
        switch scene {
        case .islandAgent: ([.files], 0)
        case .islandShell: ([.shell], 1)
        case .islandWeb: ([.web], 1)
        case .islandFiles: ([.files], 1)
        case .frameTwo: ([.tasks], 1)
        case .frameThree: ([.files, .tasks], 2)
        default: nil
        }
    }

    /// The outer edge scenes: the side the Tasks tab takes of the agent and Files, stacked for the
    /// right one and side by side for the bottom one, and whether it is dropped. Nil for any other.
    private static var outerEdge: (side: PanelEdge, isDropped: Bool)? {
        switch scene {
        case .panelsEdgeRight: (.right, false)
        case .panelsEdgeRightDropped: (.right, true)
        case .panelsEdgeBottom: (.bottom, false)
        case .panelsEdgeBottomDropped: (.bottom, true)
        default: nil
        }
    }

    /// The scenes that hide the iPad's sidebar, so their panels fit in portrait.
    static var hidesSidebar: Bool { islandPanels != nil || outerEdge != nil }

    /// The Settings walk's steps up to the scene's, each an operation of the window's stack as the
    /// island's buttons and the sidebar do it; empty for any other scene.
    static var settingsWalkSteps: [(inout AppNavigation) -> Void] {
        if scene == .settingsLicense {
            let license = ThirdPartyNotices.bundled().first?.id ?? ""
            return [{ $0.open() }, { $0.section(.help) }, { $0.push(.licenses) }, { $0.push(.license(license)) }]
        }
        if scene == .settingsEngineAccount {
            return [{ $0.open() }, { $0.section(.engines) }, { $0.push(.engine(DemoContent.Ids.mac)) },
                    { $0.push(.section(.account)) }]
        }
        let steps: [(inout AppNavigation) -> Void] = [
            { $0.select(.session(DemoContent.Ids.recipes)) },
            { $0.open() },
            { $0.section(.engines) },
            { $0.push(.engine(DemoContent.Ids.mac)) },
            { $0.back() },
            { $0.back() },
        ]
        let count = switch scene {
        case .settingsWalk1Session: 1
        case .settingsWalk2Settings: 2
        case .settingsWalk3Connection: 3
        case .settingsWalk4Engine: 4
        case .settingsWalk5Back: 5
        case .settingsWalk6Back: 6
        default: 0
        }
        return Array(steps.prefix(count))
    }

    /// Walks the window's stack through the scene's steps once the window is up, one at a time as
    /// a user would, so each screen is pushed or popped as it is in use. Holds `pendingFile` until
    /// the last step has settled.
    @MainActor
    static func walkSettings(_ navigation: AppNavigationModel) async {
        let steps = settingsWalkSteps
        guard !steps.isEmpty else { return }
        try? Data().write(to: pendingFile)
        defer { try? FileManager.default.removeItem(at: pendingFile) }
        for step in steps {
            try? await Task.sleep(for: .milliseconds(800))
            step(&navigation.stack)
        }
        try? await Task.sleep(for: .milliseconds(enginePage == nil ? 1500 : 3200))
    }

    /// The files the Archivos tab shows in the `files` scene, instead of the engine's.
    static var filesDataSource: FileExplorerDataSource? {
        [.files, .fileOpen, .fileOutside, .fileConflict, .filePreview, .fileDownload].contains(scene) ? DemoFiles.shared : nil
    }

    // MARK: - Before the services exist

    /// What the services read when they are built: the paired Mac, the finished onboarding and the
    /// notes already seen. None of it lands where the app keeps the user's own, so a scene launched on a
    /// real device leaves its pairings as they were: the registry is the demo's
    /// (`MacRegistryStorage.demo`), and so are the pins and the identity (`makeCertificateService`).
    static func prepareStorage() {
        guard let scene else { return }
        prepareStorage(for: scene, registry: .demo, defaults: .standard)
    }

    /// The same for `scene`, into `registry`; the app's settings go to `defaults` as volatile values
    /// (`showSettings`).
    static func prepareStorage(for scene: Scene, registry: MacRegistryStorage, defaults: UserDefaults) {
        var settings: [String: Any] = [:]
        if let version = AppVersion.current {
            settings[WhatsNewTracker.lastSeenKey] = version.string
        }
        // The light/dark choice of the user's own device must not decide it.
        let light = scene == .usageLight || defaults.string(forKey: themeArgument) == "light"
        settings["appTheme"] = (light ? AppTheme.light : AppTheme.dark).rawValue
        // Nor the list filter the device was left on.
        let filter: SharedSessionListFilter = scene == .listActive ? .active
            : scene == .listInbox || scene == .decision || scene.blocksOnList ? .inbox : .projects
        settings["sessionListFilter"] = filter.rawValue
        settings["setupComplete"] = !scene.startsOnboarding
        settings["onboardingResumeStep"] = 0
        settings["welcomeVoiceCompleted"] = scene == .discovery && (welcomeStep == "finish" || welcomeStep == "completed")
        showSettings(settings, in: defaults)

        // The registry starts afresh in every scene.
        let store = registry.defaults
        for key in ["activeMacId", "engines.toldHidden", "engines.hiddenNotice"] {
            store.removeObject(forKey: key)
        }
        try? FileManager.default.removeItem(at: registry.storeURL)
        try? FileManager.default.createDirectory(at: registry.storeURL.deletingLastPathComponent(),
                                                 withIntermediateDirectories: true)
        // The notice of engines out of view as the registry reads it at launch, only in its scene.
        // Settings › Connection with engines out of view is about the list: they were told of already.
        if scene.needsPro {
            store.set([DemoContent.Ids.otherMac, officeEngine].map(\.uuidString).sorted(), forKey: "engines.toldHidden")
        }
        store.set(scene == .proEnded, forKey: "engines.hiddenNotice")
        guard !scene.startsOnboarding else { return }
        let macs = scene == .listEngines || scene == .newSessionEngines || scene == .accountHere || scene == .accountAll || scene.needsPro ? enginesWithColours : [pairedMac]
        if let data = try? JSONEncoder().encode(macs) {
            try? data.write(to: registry.storeURL)
        }
        store.set(DemoContent.Ids.mac.uuidString, forKey: "activeMacId")
    }

    /// Settings read before the user's own and never saved: they join the launch arguments' domain,
    /// which UserDefaults searches first and keeps in memory only. The arguments stay as given.
    static func showSettings(_ values: [String: Any], in defaults: UserDefaults) {
        let domain = UserDefaults.argumentDomain
        let arguments = defaults.volatileDomain(forName: domain)
        defaults.removeVolatileDomain(forName: domain)
        defaults.setVolatileDomain(arguments.merging(values) { _, scene in scene }, forName: domain)
    }

    /// The pins and the identity of the demo scenes: a file and a keychain item of their own, so a scene
    /// neither reads nor replaces the user's. `iOSServices` pins the demo Mac with its own certificate.
    static func makeCertificateService() -> CertificateService {
        CertificateService(identityLabel: "com.koecode.identity.demo", trustedDevicesFileName: "demo_trusted_devices.json")
    }

    private static var pairedMac: PairedMac {
        PairedMac(
            id: DemoContent.Ids.mac,
            name: enginePage == .offline ? DemoContent.otherMacName : DemoContent.macName,
            localHost: enginePage == .offline ? "portatil.local" : "estudio.local",
            remoteHost: nil,
            port: PairingLink.defaultPort,
            deviceId: DemoContent.Ids.device,
            addedAt: Date(),
            lastConnectedAt: Date()
        )
    }

    private static var otherMac: PairedMac {
        PairedMac(
            id: DemoContent.Ids.otherMac,
            name: DemoContent.otherMacName,
            localHost: "portatil.local",
            remoteHost: nil,
            port: PairingLink.defaultPort,
            deviceId: DemoContent.Ids.device,
            addedAt: Date(),
            lastConnectedAt: nil
        )
    }

    /// The office's engine of `listEngines`, which is off.
    static let officeEngine = UUID(uuidString: "D3E0C0DE-0000-4000-8000-000000000004")!

    /// `listEngines`' three engines, each with the colour it said last.
    private static var enginesWithColours: [PairedMac] {
        var mac = pairedMac
        mac.engineColor = .blue
        var laptop = otherMac
        laptop.engineColor = .purple
        laptop.lastConnectedAt = Date()
        var office = PairedMac(id: officeEngine, name: DemoText.text("Servidor de la oficina", en: "Office server"),
                               localHost: DemoText.text("oficina.local", en: "office.local"),
                               remoteHost: nil, port: PairingLink.defaultPort, deviceId: DemoContent.Ids.device,
                               addedAt: Date(), lastConnectedAt: nil)
        office.engineColor = .orange
        if scene == .listEngines && parts?.last == "pair" { return [mac, laptop] }
        return [mac, laptop, office]
    }

    /// Macs «found» on the network by the pairing screens.
    @MainActor
    static let addState = scene == .addMac ? parts?.dropFirst().first : nil

    static var discoveredMacs: [MacBrowser.DiscoveredService] {
        if addState == "empty" { return [] }
        let found = UserDefaults.standard.object(forKey: enginesFoundArgument) == nil
            ? 2 : UserDefaults.standard.integer(forKey: enginesFoundArgument)
        return [(DemoContent.macName, "estudio.local"), (DemoContent.otherMacName, "portatil.local")]
            .prefix(max(0, found)).map { name, host in
                MacBrowser.DiscoveredService(
                    id: name,
                    name: name,
                    endpoint: .hostPort(host: NWEndpoint.Host(host), port: NWEndpoint.Port(integerLiteral: PairingLink.defaultPort))
                )
            }
    }

    // MARK: - Once the services exist

    @MainActor
    static func apply(shared: SharedServices, ios: iOSServices) {
        guard let scene else { return }
        try? FileManager.default.removeItem(at: shownOrientationFile)
        try? FileManager.default.removeItem(at: pendingFile)
        Task { await writeShownOrientation() }
        // The account as the service's answer would leave it; `KoeCodeApp` never asks the service in a scene.
        ProAccount.shared.showForDemo(account)
        if scene == .discovery || scene == .addMac || scene == .pairingRefused {
            shared.macBrowser.showForScreenshots(discoveredMacs)
        }
        guard !isOnboarding else { return }
        // Connected as far as the screens go; no connection is ever opened
        // (`iOSServices` does not connect while a scene is set).
        var presentation = EnginePresentation()
        presentation.receive(.connected)
        if let work { presentation = work.presentation }
        if let enginePage {
            presentation.receive(.connected, path: .tailcatRelay)
            if enginePage == .offline { presentation.receive(.unreachable) }
        }
        ios.hostConnection?.showForScreenshots(presentation)
        if let info = engineDetails {
            ios.hostConnection?.engineName.apply(.list(EngineNameState(name: info.engine.engineName,
                                                                      color: .blue)))
        }
        ios.hostConnection?.openPlansForScreenshots = DemoContent.openPlans
        if showsNewSession {
            ios.hostConnection?.sessionAgentsForScreenshots = DemoContent.sessionAgents
            if scene == .newSessionMenu { presentFirstMenu() }
        }

        let appState = ios.appState
        // Listening: the user answers the agent's question, so the chat
        // stops at it.
        let conversation = scene == .sessionDeniedCall ? DemoContent.deniedCallConversation
            : scene == .sessionKoeMessage ? DemoContent.koeMessageConversation
            : scene == .sessionBackgroundChildren ? DemoContent.backgroundChildren
            : isSubagentReport ? DemoContent.subagentReportConversation : DemoContent.conversation
        DemoContent.fill(appState, recipesWorking: isOverList || scene == .addMac || scene == .pairingRefused,
                         messages: scene == .sessionStarting ? [] : scene == .listening ? Array(conversation.prefix(9)) : conversation)
        if scene == .listEngines || scene == .newSessionEngines { spreadOverEngines(ios) }
        if scene == .home || scene == .guide {
            appState.projects = []
            appState.sessions = homeWithoutKoe ? [:] : appState.sessions.filter { $0.value.isOrchestrator }
        }
        // The projects' folders are repositories: their sessions show Git, as with an engine.
        for session in appState.sessions.values where session.projectId != nil {
            ios.hostConnection?.gitDiffs.noteRepositories(true, for: session.id)
        }

        // The recipes project's list, so its board and the pending tasks' dot have something to show.
        ios.hostConnection?.projectData.tasks(for: DemoContent.Ids.recipesProject).store
            .applyRemoteSnapshot(DemoContent.recipesTasks)

        if UserDefaults.standard.bool(forKey: koeWorkingArgument) {
            appState.updateSession(DemoContent.Ids.koe) {
                $0.isProcessing = true
                $0.currentToolName = "Bash"
            }
        }
        if UserDefaults.standard.bool(forKey: longListArgument) {
            DemoContent.addLongList(appState)
        }
        let scroll = UserDefaults.standard.double(forKey: scrollArgument)
        if scroll > 0 {
            scrollList(to: scroll)
        }

        // `-KoeScreenshotSessionName <name>` renames the open session, to see how its header takes a long name.
        if let name = UserDefaults.standard.string(forKey: sessionNameArgument) {
            appState.updateSession(DemoContent.Ids.recipes) { $0.name = name }
        }

        // «Lo que te espera», as the engine's `waiting.list` fills it: its counter shows on every
        // list scene, and the decision scene opens the escalation's detail.
        if scene != .home && scene != .guide {
            DemoContent.fillWaiting(blockedRecipes: scene == .sessionBlocked)
        }
        if scene == .decision {
            WaitingNavigation.shared.escalation = WaitingNavigation.EscalationKey(
                engineID: DemoContent.Ids.engine, decisionID: DemoContent.Ids.escalation.uuidString.lowercased())
        }
        if scene == .sessionKoeMessage {
            appState.updateSession(DemoContent.Ids.recipes) { $0.hasKoeFootprint = true }
        }
        if scene == .guide && UIDevice.current.userInterfaceIdiom == .pad {
            GuideNavigation.shared.open(.quickstart)
        }

        if scene == .plan {
            applyPlans(ios.hostConnection)
        }

        switch scene {
        case .list, .listActive, .listInbox, .listProject, .listEngines, .home, .guide, .addMac, .disconnected, .debug,
             .accountMenu, .settings, .settingsGeneral, .settingsConversation, .settingsHelp, .settingsRecording, .processes, .project, .decision, .newSession,
             .mcpList, .mcpPaste, .mcpEdit, .mcpRemove, .mcpReview, .mcpMany, .mcpAdded, .mcpError, .mcpPending, .mcpLegacy, .mcpOffline, .mcpDestination,
             .agentsList, .agentsOpen, .agentsAdd, .agentsError, .agentsOffline,
             .newSessionMenu, .newSessionEngines, .newProject, .newProjectPicture, .newProjectFolders, .newSessionDraft,
             .accountSignedOut, .accountPro, .accountLimit,
             .accountCode, .accountTrial, .accountEnding, .accountEnded, .accountNoPro, .accountOffline, .accountClock, .accountLegacy, .accountHere, .accountOther, .accountAll, .pairingRefused, .proEnded, .connectionNeedsPro,
             .engineNeedsPro:
            appState.activeSessionId = nil
        case .plan:
            // The iPhone pushes its plan screen over the list; the iPad opens the session's Plan tab.
            appState.activeSessionId = isOverList ? nil : DemoContent.Ids.recipes
        case .notificationsPending, .notificationsDenied, .settingsNotifications, .settingsNotificationsPro:
            appState.activeSessionId = nil
            // An engine's switches, as its feed reads them on connecting.
            let demo = AlertSettings(needsYou: true, planFinished: true, koeMessage: true, turnEnded: false)
            EngineAlertSwitches.shared.received(demo, from: UUID()) { _ in demo }
        case .session, .sessionContext, .panels, .panelsMenu, .panelsDrop, .panelsDropFiles,
             .panelsEdgeRight, .panelsEdgeRightDropped, .panelsEdgeBottom, .panelsEdgeBottomDropped, .tasks, .sessionBackgroundChildren, .sessionSubagentReport, .sessionSubagentReportOpen,
             .sessionKoeMessage, .islandAgent, .islandShell, .islandFiles, .frameTwo, .frameThree,
             .settingsWalk1Session, .settingsWalk2Settings, .settingsWalk3Connection, .settingsWalk4Engine,
             .settingsWalk5Back, .settingsWalk6Back, .settingsLicense, .settingsEngineAccount:
            appState.activeSessionId = DemoContent.Ids.recipes
            appState.voiceFSMState = .listeningReady
            if scene == .panelsMenu { presentTabMenu(.files) }
        case .terminalOpenElsewhere:
            appState.activeSessionId = DemoContent.Ids.recipes
            appState.voiceFSMState = .listeningReady
        case .imageEmpty, .imageOne, .imageSeveral, .imageSent, .imageExpired:
            DemoContent.chatImages(scene.rawValue, state: appState)
        case .chatACPWorking, .chatACPPermission, .chatACPDone,
             .chatFailureWorking, .chatFailurePermission, .chatFailureDone,
             .chatLongWorking, .chatLongPermission, .chatLongDone,
             .chatClaudeWorking, .chatClaudePermission, .chatClaudeDone:
            appState.activeSessionId = DemoContent.Ids.recipes
            appState.voiceFSMState = .listeningReady
            if let demo = threadDemo {
                appState.updateSession(DemoContent.Ids.recipes) { DemoThread.apply(demo.agent, demo.moment, to: &$0) }
            }
        case .sessionQueue, .sessionQueueOpen, .sessionDeniedCall, .sessionKoeQuestion, .sessionKoeNote,
             .sessionBlocked, .sessionStarting, .sessionStartingAgain:
            appState.activeSessionId = blockedOnList ? nil : DemoContent.Ids.recipes
            appState.voiceFSMState = .listeningReady
            applySessionState(appState)
            if scene == .sessionStarting || scene == .sessionStartingAgain {
                appState.observedSession(for: DemoContent.Ids.recipes).chooseAgentTerminal(false)
            }
        case .koe:
            appState.activeSessionId = DemoContent.Ids.koe
            appState.voiceFSMState = .listeningReady
        case .mcp:
            appState.activeSessionId = DemoContent.Ids.recipes
            appState.voiceFSMState = .listeningReady
            applyMCP(ios.hostConnection, folder: appState.sessions[DemoContent.Ids.recipes]?.fullPath)
        case .knowledge:
            appState.activeSessionId = DemoContent.Ids.koe
            appState.voiceFSMState = .listeningReady
            ios.hostConnection?.projectData.knowledge(for: .global).showForDemo([])
        case .files, .fileOpen, .fileOutside, .fileConflict, .filePreview, .fileDownload:
            appState.activeSessionId = DemoContent.Ids.recipes
            appState.voiceFSMState = .listeningReady
            guard let folder = appState.sessions[DemoContent.Ids.recipes]?.fullPath else { break }
            let name = switch scene {
            case .filePreview: FilePreviewSamples.pdfName
            case .fileDownload: FilePreviewSamples.videoName
            default: DemoFiles.openFile
            }
            let request = OpenFileRequest(
                sessionId: DemoContent.Ids.recipes,
                fileURL: scene == .fileOutside ? DemoFiles.outsideFile
                    : URL(fileURLWithPath: folder, isDirectory: true).appendingPathComponent(name))
            if scene == .fileConflict {
                let edits = EditorStateRegistry.shared.edits(for: DemoContent.Ids.recipes)
                let text = "import Foundation\n\n/// The recipes, by course.\nstruct RecipeStore {\n    var starters: [Recipe] = []\n    var mains: [Recipe] = []\n}\n"
                edits.edit(edits.mount(request.fileURL, text: "", version: nil), text: text)
                edits.save(request.fileURL, write: { _, _ in .changed })
            }
            if UIDevice.current.userInterfaceIdiom == .pad {
                // The tree beside the open file.
                EditorStateRegistry.shared.setPendingOpen(sessionId: DemoContent.Ids.recipes, request: request)
            } else if scene != .files {
                // The tree first, then the file over it, as a tap on its row does.
                DispatchQueue.main.asyncAfter(deadline: .now() + 2) {
                    NotificationCenter.default.post(name: .openFileRequested, object: nil,
                                                    userInfo: ["request": request])
                }
            }
        case .usage, .usageLight, .usageTokens, .usagePopover, .sessionUsageRing:
            appState.activeSessionId = DemoContent.Ids.recipes
            appState.voiceFSMState = .listeningReady
            if scene != .usageTokens {
                ios.hostConnection?.subscriptionUsage.apply(.list(demoSubscriptionUsage))
            }
            appState.updateSession(DemoContent.Ids.recipes) { $0.tokenUsage = demoTokenUsage }
            if scene == .sessionUsageRing {
                // The ring is the session's agent's: the demo's sessions name none elsewhere.
                appState.updateSession(DemoContent.Ids.recipes) { $0.agentProvider = "claude_code" }
            }
        case .listening:
            appState.activeSessionId = DemoContent.Ids.recipes
            appState.voiceFSMState = .capturing
            appState.isSpeechDetected = true
            animateVoiceLevel()
        case .previewUpdateEngine, .previewPortBusy, .previewPortNotServed, .previewOpening, .previewPage, .previewAnnotation,
             .previewSplit, .previewSplitMenu, .panelsDropPage, .islandWeb:
            appState.activeSessionId = DemoContent.Ids.recipes
            appState.voiceFSMState = .listeningReady
            appState.updateSession(DemoContent.Ids.recipes) { session in
                session.webViewURL = previewSceneURL
                // As an agent's open_webview with `split`: the rule every app shares places it.
                if isSplitPreview { session.webViewPresentation = "split" }
            }
            applyPreviewMirror(scene, connection: ios.hostConnection)
            if scene == .previewSplitMenu { presentTabMenu(.files) }
        case .pairing, .discovery:
            break
        }

        if work != nil {
            if let id = appState.activeSessionId {
                appState.observedSession(for: id).chooseAgentTerminal(false)
            }
            appState.voiceFSMState = .inactive
            if scene == .koe {
                appState.updateSession(DemoContent.Ids.koe) { $0.messages = conversation }
            }
        }

        // Out of voice mode, so the bar shows its field: an empty one, or holding the draft given.
        if let draft = UserDefaults.standard.string(forKey: draftArgument) {
            appState.voiceFSMState = .inactive
            if !draft.isEmpty { ios.chatDrafts.setDraft(draft, for: DemoContent.Ids.recipes) }
        }

        // The iPad's session on the scene's tab, whatever panels an earlier scene left saved.
        ios.panelLayouts.retain(only: [])
        if let id = appState.activeSessionId {
            var layout = PanelLayout.agentAlone
            layout.join(initialSessionTab, into: layout.focus)
            let agent = layout.focus
            if scene == .panels || scene == .panelsMenu || scene == .panelsDrop {
                layout.split(.files, beside: layout.focus, edge: .right)
                layout.split(.tasks, beside: layout.focus, edge: .bottom)
            }
            if scene == .panelsDropFiles {
                layout.split(.files, beside: layout.focus, edge: .right)
            }
            if let (tabs, focused) = islandPanels {
                for tab in tabs { layout.split(tab, beside: layout.focus, edge: .right) }
                layout.moveFocus(to: layout.leaves[focused].id)
            }
            if let (side, isDropped) = outerEdge {
                layout.split(.files, beside: agent, edge: side == .right ? .bottom : .right)
                layout.moveFocus(to: agent)
                if isDropped {
                    layout.splitRoot(.tasks, edge: side)
                } else {
                    SessionTabDragMonitor.shared.seeded = PanelDragSeed(tab: .tasks, target: .root(side))
                }
            }
            ios.panelLayouts.set(layout, for: id)
            // A drag drawn without one, as the Mac's captures seed it (`PanelDragSeed`).
            switch scene {
            case .panelsDrop:
                SessionTabDragMonitor.shared.seeded = PanelDragSeed(
                    tab: .git, target: PanelDropTarget(leaf: agent, zone: .bottom))
            case .panelsDropPage:
                SessionTabDragMonitor.shared.seeded = PanelDragSeed(
                    tab: .git, target: PanelDropTarget(leaf: layout.focus, zone: .bottom))
            case .panelsDropFiles:
                SessionTabDragMonitor.shared.seeded = PanelDragSeed(
                    tab: .tasks, target: PanelDropTarget(leaf: layout.focus, zone: .center))
            default:
                break
            }
        }
    }

    /// `listEngines` and `newSessionEngines`: the travel blog is «Portátil»'s and the portfolio the office's, the rest
    /// this Mac's; «Portátil» shows as connected once its connection is open.
    @MainActor
    private static func spreadOverEngines(_ ios: iOSServices) {
        let appState = ios.appState
        let owner: [UUID: UUID] = [DemoContent.Ids.travelProject: DemoContent.Ids.otherMac,
                                   DemoContent.Ids.portfolioProject: parts?.last == "pair" ? DemoContent.Ids.otherMac : officeEngine]
        let projects = appState.projects
        let sessions = appState.sessions
        appState.sessions = [:]
        for engine in [DemoContent.Ids.mac, DemoContent.Ids.otherMac, officeEngine] {
            appState.mergeSessions(sessions.filter { ($0.value.projectId.flatMap { owner[$0] } ?? DemoContent.Ids.mac) == engine }, from: engine)
            appState.mergeProjects(projects.filter { (owner[$0.id] ?? DemoContent.Ids.mac) == engine }, from: engine)
        }
        Task { @MainActor in
            for _ in 0..<40 where ios.activeHost.connections[DemoContent.Ids.otherMac] == nil {
                try? await Task.sleep(for: .milliseconds(50))
            }
            ios.activeHost.connections[DemoContent.Ids.otherMac]?.showsConnectedForScreenshots = true
        }
    }

    @MainActor
    private static func applyPlans(_ connection: HostConnection?) {
        guard let connection else { return }
        var plans = [DemoContent.recipesStepPlan()]
        if let path = UserDefaults.standard.string(forKey: plansFileArgument),
           let data = FileManager.default.contents(atPath: path),
           let fromFile = try? JSONDecoder().decode([KoeWire.Plan].self, from: data) {
            plans = fromFile
        }
        let project = DemoContent.Ids.recipesProject
        for index in plans.indices { plans[index].projectID = EngineID.wire(project) }
        connection.projectData.plans(for: project).showForDemo(plans)
        if let id = UserDefaults.standard.string(forKey: planArgument).flatMap(UUID.init(uuidString:)) {
            connection.projectData.planSelection(for: project).wrappedValue = id
        }
    }

    /// The MCP scene's project servers, as an engine with each project's own sends them to a
    /// device: every value masked (`••••`).
    private static func applyMCP(_ connection: HostConnection?, folder: String?) {
        guard let connection else { return }
        let masked = "••••"
        let root = folder ?? "/"
        let servers = [
            McpServer(name: "linear", origin: .engine,
                      definition: McpServerDefinition(type: .http, url: "https://mcp.linear.app/mcp",
                                                      headers: ["Authorization": masked]),
                      enabled: false, disabled: true, overrides: false, missingValues: ["Authorization"]),
            McpServer(name: "supabase", origin: .engine,
                      definition: McpServerDefinition(type: .stdio, command: "npx",
                                                      args: ["-y", "@supabase/mcp-server-supabase"],
                                                      env: ["SUPABASE_ACCESS_TOKEN": masked]),
                      // Saved in the project, its copy still in Claude Code's configuration: marked.
                      enabled: true, disabled: false, overrides: false, localCopy: true),
            McpServer(name: "figma", origin: .local,
                      definition: McpServerDefinition(type: .http, url: "http://127.0.0.1:3845/mcp"),
                      enabled: true, disabled: false, overrides: false),
            McpServer(name: "playwright", origin: .project,
                      definition: McpServerDefinition(type: .stdio, command: "npx", args: ["@playwright/mcp"]),
                      enabled: true, disabled: false, approval: .approved, overrides: false,
                      projectFile: root + "/.mcp.json"),
            McpServer(name: "events", origin: .user,
                      definition: McpServerDefinition(type: .sse, url: "https://events.example.com/sse"),
                      enabled: true, disabled: false, overrides: false, agentsSkipping: [.codex]),
            McpServer(name: "github", origin: .user,
                      definition: McpServerDefinition(type: .http, url: "https://api.githubcopilot.com/mcp/",
                                                      headers: ["Authorization": masked]),
                      enabled: true, disabled: false, overrides: false),
            McpServer(name: "sentry", origin: .user,
                      definition: McpServerDefinition(type: .http, url: "https://mcp.sentry.dev/mcp"),
                      enabled: false, disabled: true, overrides: false),
        ]
        connection.projectData.mcpConfig(for: DemoContent.Ids.recipesProject)
            // A session in a subfolder and one outside the root: the line under the header names the
            // root and, as the exception, the folder outside it.
            .showForDemo(McpConfigGetResult(folders: [root, root + "/web", "/srv/infra"], servers: servers))
    }

    /// The engine's side of the preview scenes. The page's error comes from the real port mirror
    /// and the preview's gate, as with an engine: only what the engine would say is made up.
    @MainActor
    private static func applyPreviewMirror(_ scene: Scene, connection: HostConnection?) {
        let port = Int64(previewURL.port ?? 80)
        switch scene {
        case .previewUpdateEngine:
            connection?.showLoopbackMirrorForScreenshots(offersTunnel: false, ports: [])
        case .previewPortBusy:
            // Another app of the device: a listener on the page's port before the mirror binds it.
            // The simulator shares the Mac's network, so this is the same port on the Mac.
            busyPortSocket = holdLoopbackPort(UInt16(port))
            connection?.showLoopbackMirrorForScreenshots(offersTunnel: true, ports: [port, previewOtherPort])
        case .previewPortNotServed:
            connection?.showLoopbackMirrorForScreenshots(offersTunnel: true, ports: [previewOtherPort])
        case .previewOpening:
            // No list of ports yet: the page waits for the mirror.
            connection?.showLoopbackMirrorForScreenshots(offersTunnel: true, ports: nil)
        case .previewPage, .previewAnnotation, .previewSplit, .previewSplitMenu, .panelsDropPage, .islandWeb:
            // The page's port served: the gate lets it through, and its document is `previewPageHTML`.
            connection?.showLoopbackMirrorForScreenshots(offersTunnel: true, ports: [port])
        default:
            break
        }
    }

    /// A listening socket on `127.0.0.1:<port>`, or -1 when the port could not be held.
    private static func holdLoopbackPort(_ port: UInt16) -> Int32 {
        let fd = socket(AF_INET, SOCK_STREAM, 0)
        guard fd >= 0 else { return -1 }
        var address = sockaddr_in()
        address.sin_len = UInt8(MemoryLayout<sockaddr_in>.size)
        address.sin_family = sa_family_t(AF_INET)
        address.sin_port = port.bigEndian
        address.sin_addr.s_addr = inet_addr("127.0.0.1")
        let bound = withUnsafePointer(to: &address) {
            $0.withMemoryRebound(to: sockaddr.self, capacity: 1) {
                bind(fd, $0, socklen_t(MemoryLayout<sockaddr_in>.size))
            }
        }
        guard bound == 0, listen(fd, 1) == 0 else {
            close(fd)
            return -1
        }
        return fd
    }

    /// The open questions of the waiting-messages and Koe scenes, on the recipes session.
    @MainActor
    private static func applySessionState(_ appState: AppState) {
        appState.updateSession(DemoContent.Ids.recipes) { session in
            switch scene {
            case .sessionQueue, .sessionQueueOpen:
                session.isWaitingPermission = true
                session.pendingPermissionTool = "AskUserQuestion"
                session.pendingAskUserQuestion = DemoContent.question
                session.engineState = .waiting(.question)
                session.queuedMessages = queueEntries?.count ?? 0
            case .sessionKoeQuestion, .sessionKoeNote:
                session.isWaitingPermission = true
                session.pendingPermissionTool = "AskUserQuestion"
                session.pendingAskUserQuestion = DemoContent.question
                session.engineState = .waiting(.question)
                session.pendingRequestRouting = scene == .sessionKoeQuestion
                    ? PendingRequestRouting(route: "koe", routedAt: 1_000)
                    : PendingRequestRouting(route: "user", routedAt: 2_000,
                                            koeNote: DemoContent.koeNote)
            case .sessionBlocked:
                // Available again at 18:00 today, a time that reads the same in every capture.
                let retry = Calendar.current.date(bySettingHour: 18, minute: 0, second: 0, of: Date())
                session.engineState = .waiting(.blocked(reason: .usageLimit, retryAt: retry))
            case .sessionStarting, .sessionStartingAgain:
                session.isSessionStarting = true
                session.isSessionReady = false
            default:
                break
            }
        }
    }

    private static var isSubagentReport: Bool {
        scene == .sessionSubagentReport || scene == .sessionSubagentReportOpen
    }

    /// The subagent report scene that shows the report unfolded.
    static var opensSubagentReport: Bool { scene == .sessionSubagentReportOpen }

    /// The waiting messages the chat's line shows instead of following the engine, in the queue scenes.
    static var queueEntries: [QueueEntry]? {
        scene == .sessionQueue || scene == .sessionQueueOpen ? DemoContent.queueEntries : nil
    }

    /// The queue scene that opens the waiting messages' list.
    static var opensQueue: Bool { scene == .sessionQueueOpen }

    /// Two agents' subscriptions: Claude Code near its weekly limit, which the engine marks
    /// as the one that limits it, and Codex with room left.
    private static var demoSubscriptionUsage: EngineSubscriptionUsageState {
        let now = Date()
        func millis(_ date: Date) -> Int64 { Int64(date.timeIntervalSince1970 * 1000) }
        func window(_ id: String, _ code: String, _ text: String, _ percent: Int64, hours: Double) -> UsageWindow {
            UsageWindow(id: id, label: TextType(code: code, text: text), usedPercent: percent,
                        resetsAt: millis(now.addingTimeInterval(hours * 3600)), reportedAt: millis(now))
        }
        let checked = millis(now.addingTimeInterval(-180))
        var claude = SubscriptionUsage(agentID: "claude_code", windows: [
            window("five_hour", "usage_window_five_hour", "5 h", 34, hours: 2.3),
            window("seven_day", "usage_window_weekly", "weekly", 91, hours: 61),
        ])
        claude.bindingWindow = "seven_day"
        claude.account = SubscriptionAccount(id: "demo", label: DemoContent.accountLabel)
        claude.checkedAt = checked
        var codex = SubscriptionUsage(agentID: "codex", windows: [
            window("primary", "usage_window_five_hour", "5 h", 12, hours: 4.1),
            window("secondary", "usage_window_weekly", "weekly", 40, hours: 100),
        ])
        codex.bindingWindow = "secondary"
        codex.checkedAt = checked
        return EngineSubscriptionUsageState(agents: [claude, codex])
    }

    /// What the recipes session consumed, as Claude Code reports it.
    private static var demoTokenUsage: SessionTokenUsage {
        SessionTokenUsage(inputTokens: 48_200, outputTokens: 12_900, cacheReadTokens: 1_240_000,
                          cacheWriteTokens: 86_400, model: "claude-opus-5-6", contextTokens: 50_600,
                          compactionWindowUsedPercent: 13)
    }

    /// Writes down the orientation the scene is shown in, once the window's scene exists.
    @MainActor
    private static func writeShownOrientation() async {
        var windowScene: UIWindowScene?
        for _ in 0..<50 {
            windowScene = UIApplication.shared.connectedScenes.compactMap { $0 as? UIWindowScene }.first
            if windowScene != nil { break }
            try? await Task.sleep(for: .milliseconds(100))
        }
        guard let windowScene else { return }
        let shown = switch windowScene.effectiveGeometry.interfaceOrientation {
        case .landscapeLeft: "landscapeLeft"
        case .landscapeRight: "landscapeRight"
        case .portraitUpsideDown: "portraitUpsideDown"
        default: "portrait"
        }
        try? shown.write(to: shownOrientationFile, atomically: true, encoding: .utf8)
    }

    /// Scrolls the tallest scroll view on screen to `fraction` of its range, once it is laid out.
    @MainActor
    private static func scrollList(to fraction: Double) {
        Task { @MainActor in
            try? await Task.sleep(for: .seconds(2))
            let windows = UIApplication.shared.connectedScenes.compactMap { $0 as? UIWindowScene }
                .flatMap(\.windows)
            @MainActor func scrollViews(in view: UIView) -> [UIScrollView] {
                ((view as? UIScrollView).map { [$0] } ?? []) + view.subviews.flatMap { scrollViews(in: $0) }
            }
            guard let list = windows.flatMap({ scrollViews(in: $0) })
                .filter({ $0.contentSize.height > $0.bounds.height })
                .max(by: { $0.bounds.height < $1.bounds.height }) else { return }
            let top = -list.adjustedContentInset.top
            let bottom = list.contentSize.height + list.adjustedContentInset.bottom - list.bounds.height
            list.setContentOffset(CGPoint(x: list.contentOffset.x, y: top + (bottom - top) * fraction),
                                  animated: false)
        }
    }

    /// Opens the menu of a tab of the iPad's session, as a long press does, once it is on screen:
    /// a capture cannot touch the screen. Through the private `_presentMenuAtLocation:` of the
    /// context menu interaction under the tab (`SessionTabFrames`; a Debug build's demo only).
    /// The session lays itself out again as its panels and its page arrive, which can take the
    /// menu down or leave the tab elsewhere, so it asks again until the menu is up, and holds
    /// `pendingFile` until the menu has settled.
    @MainActor
    private static func presentTabMenu(_ tab: SessionTab) {
        guard UIDevice.current.userInterfaceIdiom == .pad else { return }
        try? Data().write(to: pendingFile)
        Task { @MainActor in
            defer { try? FileManager.default.removeItem(at: pendingFile) }
            for _ in 0..<40 {
                try? await Task.sleep(for: .milliseconds(500))
                let windows = UIApplication.shared.connectedScenes.compactMap { $0 as? UIWindowScene }
                    .flatMap(\.windows)
                if windows.contains(where: showsContextMenu) {
                    // Its appearing animation, then a check that it stayed.
                    try? await Task.sleep(for: .seconds(1))
                    if windows.contains(where: showsContextMenu) { return }
                    continue
                }
                guard let window = windows.first(where: \.isKeyWindow) ?? windows.first,
                      let frame = SessionTabFrames.frames[tab] else { continue }
                let point = CGPoint(x: frame.midX, y: frame.midY)
                @MainActor func interaction(in view: UIView) -> (UIContextMenuInteraction, UIView)? {
                    for child in view.subviews.reversed() {
                        if let found = interaction(in: child) { return found }
                    }
                    guard view.bounds.contains(view.convert(point, from: window)),
                          let menu = view.interactions.compactMap({ $0 as? UIContextMenuInteraction }).first else { return nil }
                    return (menu, view)
                }
                let selector = NSSelectorFromString("_presentMenuAtLocation:")
                guard let (menu, view) = interaction(in: window), menu.responds(to: selector) else { continue }
                typealias Present = @convention(c) (AnyObject, Selector, CGPoint) -> Void
                unsafeBitCast(menu.method(for: selector), to: Present.self)(menu, selector, view.convert(point, from: window))
            }
        }
    }

    /// Opens the menu of the topmost menu button of the sheet on screen, as a touch does, and holds
    /// `pendingFile` until it has settled.
    @MainActor
    private static func presentFirstMenu() {
        try? Data().write(to: pendingFile)
        Task { @MainActor in
            defer { try? FileManager.default.removeItem(at: pendingFile) }
            for _ in 0..<20 {
                try? await Task.sleep(for: .milliseconds(500))
                let windows = UIApplication.shared.connectedScenes.compactMap { $0 as? UIWindowScene }.flatMap(\.windows)
                guard let sheet = windows.lazy.compactMap({ $0.rootViewController?.presentedViewController }).first,
                      !sheet.isBeingPresented else { continue }
                @MainActor func menus(in view: UIView) -> [UIButton] {
                    ((view as? UIButton).map { $0.showsMenuAsPrimaryAction ? [$0] : [] } ?? []) + view.subviews.flatMap { menus(in: $0) }
                }
                guard let button = menus(in: sheet.view).min(by: {
                    $0.convert($0.bounds, to: nil).minY < $1.convert($1.bounds, to: nil).minY
                }) else { continue }
                button.performPrimaryAction()
                try? await Task.sleep(for: .seconds(1))
                return
            }
        }
    }

    /// Whether a context menu is on screen in `view`: UIKit's container of a presented menu.
    @MainActor
    private static func showsContextMenu(_ view: UIView) -> Bool {
        NSStringFromClass(type(of: view)).contains("ContextMenuContainerView")
            || view.subviews.contains(where: showsContextMenu)
    }

    /// A speaking voice, for the meter.
    @MainActor
    private static func animateVoiceLevel() {
        Task { @MainActor in
            var phase = 0.0
            while true {
                phase += 0.35
                let level = 0.45 + 0.3 * sin(phase) + 0.15 * sin(phase * 2.7)
                AudioLevelState.shared.level = Float(max(0.1, min(0.95, level)))
                try? await Task.sleep(for: .milliseconds(80))
            }
        }
    }

    // MARK: - Files

    /// A made-up project folder for the `files` scene: two folders and a
    /// source file long enough to scroll through.
    final class DemoFiles: FileExplorerDataSource {
        static let shared = DemoFiles()
        static let openFile = "RecipeStore.swift"
        static let outsideFile = URL(fileURLWithPath: "/Users/demo/Documentos/menu-de-invierno.md")

        func children(of directory: URL, depth: Int) async -> [FileExplorerNode] {
            guard depth == 0 else { return [] }
            let folders = ["Sources", "Tests"].map {
                FileExplorerNode(url: directory.appendingPathComponent($0, isDirectory: true), isDirectory: true, depth: depth)
            }
            let files = ["Package.swift", FilePreviewSamples.videoName, "README.md", FilePreviewSamples.pdfName, Self.openFile]
                .map { FileExplorerNode(url: directory.appendingPathComponent($0), isDirectory: false, depth: depth) }
            return folders + files
        }

        func readFile(at url: URL) async -> FileReadOutcome {
            if url.hasDirectoryPath { return .directory }
            if let sample = FilePreviewSamples.readFile(at: url) { return sample }
            if url == Self.outsideFile { return .text("# Menú de invierno\n\n- Cocido\n- Fabada\n- Sopa de ajo\n") }
            return .text(url.lastPathComponent == Self.openFile ? Self.source : "")
        }


        func readRange(at url: URL, offset: Int64, length: Int64) async -> FileRangeOutcome {
            await FilePreviewSamples.readRange(at: url, offset: offset, length: length)
        }

        func writeFile(at url: URL, content: String, replacing version: String?) async -> FileWriteOutcome { .saved() }

        func gitStatus(workingDirectory: URL, invalidate: Bool) async -> [URL: GitFileStatus]? { [:] }

        func watchChanges(workingDirectory: URL, onChange: @escaping @MainActor ([URL]) -> Void) -> FileExplorerWatchToken? {
            nil
        }

        /// Forty small methods, about two hundred and fifty lines: several screens on any iPad.
        private static let source: String = {
            let dishes = ["Gazpacho", "Tortilla", "Paella", "Salmorejo", "Croquetas", "Fabada", "Pisto", "Cocido"]
            var lines = ["import Foundation", "", "/// The recipes of the book, kept in memory.", "struct RecipeStore {",
                         "    private var recipes: [String: Recipe] = [:]", ""]
            for index in 0..<40 {
                let dish = dishes[index % dishes.count]
                lines += [
                    "    /// \(dish), version \(index / dishes.count + 1).",
                    "    mutating func add\(dish)\(index)(servings: Int) {",
                    "        let recipe = Recipe(name: \"\(dish)\", servings: servings, minutes: \(15 + index * 5))",
                    "        recipes[recipe.name] = recipe",
                    "    }",
                    "",
                ]
            }
            lines.append("}")
            return lines.joined(separator: "\n")
        }()
    }

    // MARK: - Screens shown on their own

    /// Whether the scene replaces the app's root with `RootView`.
    static var replacesRoot: Bool {
        scene == .disconnected || scene == .debug
    }

    /// The connection screen and the debug panel, built with the arguments
    /// their callers pass, without a connection to fail or a ladybug to tap.
    struct RootView: View {
        @Environment(AppState.self) private var appState
        @State private var machines: DemoContent.StateMachines?

        var body: some View {
            switch ScreenshotDemo.scene {
            case .disconnected:
                let demo = ScreenshotDemo.connecting
                DisconnectedView(engines: demo.engines, hasNetwork: demo != .noNetwork, onSettings: {})
                    .dynamicTypeSize(demo == .longName ? .accessibility2 : .large)
            case .debug:
                ZStack {
                    Color(.systemBackground).ignoresSafeArea()
                    if let machines {
                        DebugPanelView(
                            voiceAdapter: machines.voice,
                            sessionId: machines.sessionId,
                            audioController: machines.audioRoute,
                            onClose: {}
                        )
                    }
                }
                .onAppear { machines = DemoContent.stateMachines(appState: appState) }
            default:
                EmptyView()
            }
        }
    }
}

extension ScreenshotDemo.Scene {
    /// Scenes that start from onboarding, with no Mac paired.
    var startsOnboarding: Bool { self == .pairing || self == .discovery }

    /// The blocked session's scene on the iPhone, which shows it in «Lo que te espera».
    var blocksOnList: Bool { self == .sessionBlocked && UIDevice.current.userInterfaceIdiom == .phone }

    /// The scenes of the engines out of view without Pro.
    var needsPro: Bool { self == .connectionNeedsPro || self == .engineNeedsPro }
}
#endif
