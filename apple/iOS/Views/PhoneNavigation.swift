// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.
//
// The iPhone's navigation: every screen opened from the app (a menu, the list, a decision) is a
// typed route pushed onto the one navigation stack of `ContentView`, full screen with the system
// back button. Short actions stay sheets. The iPad shows the same views in sheets and panes.

import SwiftUI

/// A screen of the iPhone's navigation stack.
enum PhoneRoute: Hashable {
    case settings
    /// A paired engine's detail.
    case engine(UUID)
    /// The global knowledge base.
    case globalKnowledge
    /// «Lo que hizo Koe».
    case autonomyLog
    /// The usage view; the session it was opened from goes first.
    case usage(session: UUID?)
    case tasks(session: UUID)
    case files(session: UUID)
    case git(session: UUID)
    case processes(project: UUID)
    /// A page the agent opened (`open_webview`), the chat's web page, or a link to a page of
    /// the engine's computer (`EngineLinkOpener`).
    case web(AppState.WebViewRequest)
    /// The guide's index.
    case guide
    /// A page of the guide: the home's voice card and «What Koe can do».
    case guidePage(GuidePage)
    case aboutKoe
    /// The project's context, root folder and knowledge base.
    case projectContext(project: UUID)
    /// The project's plans, on the plan its card asked for.
    case plan(project: UUID)
}

extension AppState.WebViewRequest: Hashable {
    public func hash(into hasher: inout Hasher) {
        hasher.combine(id)
    }
}

/// What the iPhone's screens can ask of its navigation; nil on the iPad, whose screens are
/// sheets and panes.
struct PhoneNavigation {
    /// Pushes a screen.
    let open: (PhoneRoute) -> Void
    /// Back to the root: the session list or the open chat.
    let popToRoot: () -> Void
    /// A project's page in the list, with nothing over it.
    let showProject: (UUID) -> Void
    /// Koe's band opens the chat with nothing over it.
    let openChat: (UUID) -> Void
}

extension EnvironmentValues {
    @Entry var phoneNavigation: PhoneNavigation?
}

/// The screen of a route. Each one is the view the iPad shows in a sheet or a pane.
struct PhoneRouteDestination: View {
    let route: PhoneRoute
    let navigation: PhoneNavigation

    @Environment(HostConnection.self) private var host
    @Environment(AppState.self) private var appState
    @Environment(iOSServices.self) private var services

    var body: some View {
        switch route {
        case .settings:
            SettingsView()
        case .engine(let engineId):
            MacDetailView(macId: engineId)
        case .globalKnowledge:
            GlobalKnowledgeScreen()
        case .autonomyLog:
            AutonomyLogScreen { selectSession($0) }
        case .usage(let sessionId):
            UsageScreen(session: sessionId.map { appState.observedSession(for: $0) },
                        engine: sessionId.flatMap { services.activeHost.connection(forSession: $0) } ?? host)
        case .tasks(let sessionId):
            // The project's board in its compact layout (one column at a time), on the session's area.
            AdaptiveScreen(L10n.tasks) {
                SessionTaskBoardView(sessionId: sessionId)
            }
        case .files(let sessionId):
            let engine = services.activeHost.connection(forSession: sessionId) ?? host
            SessionFilesScreen(sessionId: sessionId, session: appState.observedSession(for: sessionId), host: engine)
                .environment(engine)
        case .git(let sessionId):
            let engine = services.activeHost.connection(forSession: sessionId) ?? host
            PhoneGitScreen(sessionId: sessionId, session: appState.observedSession(for: sessionId), host: engine)
                .environment(engine)
        case .processes(let projectId):
            ProjectProcessesScreen(projectId: projectId)
        case .web(let request):
            // A process's link has no session: its page is registered for none, so the agent's
            // web view tools never reach it.
            let sessionId = request.sessionId
            let engine = request.engineId.flatMap { services.activeHost.connections[$0] }
                ?? sessionId.flatMap { services.activeHost.connection(forSession: $0) } ?? host
            let preview = sessionId.flatMap { id -> SessionWebPreview? in
                let session = appState.observedSession(for: id)
                guard let url = session.webViewURL, engine.deviceEffects.loadedURL(url) == request.url else { return nil }
                return session.preview(on: engine)
            }
            WebPreviewScreen(url: request.url, sessionId: sessionId, engine: engine, preview: preview)
                .id(request.id)
        case .guide:
            GuideIndexList()
                .navigationTitle(L10n.guideTitle)
                .navigationBarTitleDisplayMode(.inline)
        case .guidePage(let page):
            GuidePageView(page: page, guideLink: .push)
                .navigationTitle(page.title)
                .navigationBarTitleDisplayMode(.inline)
        case .aboutKoe:
            AboutKoeView()
                .navigationTitle(L10n.aboutKoe)
                .navigationBarTitleDisplayMode(.inline)
        case .projectContext(let projectId):
            let engine = projectHost(projectId)
            ProjectContextScreen(projectId: projectId, canSave: engine.isConnected,
                                 onSave: { engine.setProjectContext($0, for: projectId) })
        case .plan(let projectId):
            // The plans of a project are its own engine's.
            ProjectPlanScreen(projectId: projectId)
                .environment(projectHost(projectId).projectData)
        }
    }

    private func projectHost(_ projectId: UUID) -> HostConnection {
        services.activeHost.connection(forProject: projectId) ?? host
    }

    /// Opening a session shows its chat: nothing stays over it.
    private func selectSession(_ sessionId: UUID) {
        navigation.popToRoot()
        host.selectSession(sessionId)
    }
}
