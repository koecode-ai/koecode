// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.
//
// What the screenshots of «New session» and «New project» show: made-up agents with their
// models, a project half filled in and the folders of an engine's computer. Debug builds only.

#if DEBUG
import KoeWire
import SwiftUI

extension DemoContent {
    static var sessionAgents: SessionAgents {
        func agent(_ id: String, _ name: String, _ provider: AgentProvider, models: [(String, String)]) -> CatalogAgent {
            CatalogAgent(id: id, name: name, provider: provider, origin: .included, installed: true, login: .ok,
                         models: models.map { PlanModelOption(value: $0.0, displayName: $0.1) },
                         defaultModel: models.first?.0)
        }
        return SessionAgents(catalog: EngineAgentCatalogList(agents: [
            agent("claude_code", "Claude Code", .claudeCode, models: [("opus", "Opus"), ("sonnet", "Sonnet"), ("haiku", "Haiku")]),
            agent("codex", "Codex", .codex, models: [("gpt-codex", "GPT Codex"), ("gpt-mini", "GPT mini")]),
            agent("opencode", "OpenCode", .opencode, models: []),
        ]), starting: StartingAgentsList(AgentsStartingResult(agent: "claude_code", projects: [])))
    }

    static let home = "/home/demo"
    private static var projectsPath: String { "\(home)/\(DemoText.text("Proyectos", en: "Projects"))" }
    private static var newProjectName: String { DemoText.text("bitacora", en: "logbook") }

    /// The projects' folder, where one is already the recipes project's root.
    static var folders: FoldersListResult {
        FoldersListResult(path: projectsPath, parent: home, folders: [
            FolderEntry(name: newProjectName),
            FolderEntry(name: DemoText.text("fotos", en: "photos")),
            FolderEntry(name: DemoText.text("recetas", en: "recipes"), projectID: EngineID.wire(Ids.recipesProject)),
            FolderEntry(name: DemoText.text("talleres", en: "workshops")),
            FolderEntry(name: DemoText.text("tienda", en: "shop"), projectID: EngineID.wire(Ids.shopProject)),
        ])
    }

    /// «New project» as a person leaves it filled in.
    @MainActor
    static func fill(_ form: NewProjectForm, picture: Bool) {
        form.choose(folder: "\(projectsPath)/\(newProjectName)",
                    shown: "~/\(DemoText.text("Proyectos", en: "Projects"))/\(newProjectName)")
        form.type(name: DemoText.text("Bitácora", en: "Logbook"))
        form.choose(color: .purple)
        form.choose(icon: .bookmark)
        if picture { form.choose(picture: projectPicture) }
    }

    /// A drawn picture for a project.
    @MainActor
    private static var projectPicture: Data? {
        let drawing = ZStack {
            LinearGradient(colors: [.indigo, .orange], startPoint: .top, endPoint: .bottom)
            Image(systemName: "sailboat.fill").font(.system(size: 130)).foregroundStyle(.white)
        }
        .frame(width: 256, height: 256)
        #if os(macOS)
        return ImageRenderer(content: drawing).nsImage?.tiffRepresentation
        #else
        return ImageRenderer(content: drawing).uiImage?.pngData()
        #endif
    }
}
#endif
