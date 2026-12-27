// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import Foundation
import KoeWire
import Observation
import os

/// What «New project» holds while it is filled in, the same on the iPad, the iPhone and the Mac: the name, which follows the folder until one is typed, the root
/// folder, the project's agent and model, its colour, which starts on the one the engine would
/// give, its icon and its picture. Nothing of it is on the engine until `draft` is sent.
@MainActor @Observable
final class NewProjectForm {
    private(set) var name = ""
    private var nameTyped = false
    /// The root on the engine's machine, an absolute path.
    private(set) var folder: String?
    /// The root as the form shows it, with `~` for the home.
    private(set) var shownFolder: String?
    /// nil until the engine says which one it would give.
    private(set) var color: ProjectColor?
    private var colorChosen = false
    private(set) var icon: ProjectIcon = .default
    /// The picture to send, as a PNG: it shows instead of the icon.
    private(set) var picture: Data?
    /// Why the last file chosen is no picture.
    private(set) var pictureProblem: String?
    /// The agent and the model the person chose for the project.
    var agent = AgentSelection()
    @ObservationIgnored private var colorRound = 0

    init() {}

    // MARK: Name and folder

    func type(name typed: String) {
        // A text field also writes back the name it was given.
        guard typed != name else { return }
        name = typed
        nameTyped = true
    }

    /// The folder chosen, in the browser or in the Mac's open panel.
    func choose(folder path: String, shown: String) {
        folder = path
        shownFolder = shown
        if !nameTyped { name = EngineFolderPath(path).name }
    }

    // MARK: Colour, icon and picture

    /// The colour the engine would give, from its `project.list`; one chosen by hand stays.
    func loadColor(from engine: EngineClientProvider) async {
        colorRound += 1
        let asked = colorRound
        do {
            let next = try await engine().call(RPCMethods.ProjectList.self, .init()).nextColor
            guard asked == colorRound, !colorChosen else { return }
            color = next.flatMap(ProjectColor.init(rawValue:))
        } catch {
            // None is marked: the engine gives its own when the project is made.
            Logger.engine.info("project.list for the next colour failed: \(String(describing: error), privacy: .public)")
        }
    }

    func choose(color chosen: ProjectColor) {
        color = chosen
        colorChosen = true
    }

    /// An icon takes the picture's place, as in the engine.
    func choose(icon chosen: ProjectIcon) {
        icon = chosen
        removePicture()
    }

    /// A file or a photo; nil is one that could not be read. One that is no picture says why and
    /// leaves the one there was.
    func choose(picture data: Data?) {
        guard let png = data.flatMap(ProjectPicture.png(from:)) else {
            pictureProblem = L10n.projectImageRejected
            return
        }
        picture = png
        pictureProblem = nil
    }

    func removePicture() {
        picture = nil
        pictureProblem = nil
    }

    // MARK: The engine and the project

    /// Another engine: its own folders, agents and colours. What was typed and drawn stays.
    func changeEngine() {
        folder = nil
        shownFolder = nil
        if !nameTyped { name = "" }
        if !colorChosen { color = nil }
        colorRound += 1
        agent = AgentSelection()
    }

    private var trimmedName: String { name.trimmingCharacters(in: .whitespacesAndNewlines) }

    /// «Continue» or «Create»: a name, a folder and the engine there.
    func isComplete(connected: Bool) -> Bool {
        connected && folder != nil && !trimmedName.isEmpty
    }

    /// The project as filled in, with the agent and the model only if they were chosen here
    /// (`agents` are the engine's); nil while it lacks its name or its folder.
    func draft(agents: SessionAgents) -> ProjectDraft? {
        guard let folder, !trimmedName.isEmpty else { return nil }
        let chosen = SessionAgentForm(agents: agents, selection: agent)
        return ProjectDraft(name: trimmedName, rootDirectory: folder, color: color?.rawValue, icon: icon.rawValue,
                            agent: chosen.sentAgent?.id, model: chosen.sentModel, picture: picture)
    }
}

/// What «New session»'s project menu lists, in order. «New project…» is always there and always
/// last: an action, never the chosen project.
enum NewSessionProjectItem: Identifiable, Equatable {
    case project(ProjectSummary)
    /// The project «New project…» filled in, not made yet.
    case draft(ProjectDraft)
    case separator
    case newProject

    var id: String {
        switch self {
        case .project(let project): return project.id.uuidString
        case .draft(let draft): return draft.id.uuidString
        case .separator: return "separator"
        case .newProject: return "new"
        }
    }

    static func menu(projects: [ProjectSummary], draft: ProjectDraft?) -> [NewSessionProjectItem] {
        projects.map(Self.project) + [draft].compactMap(\.self).map(Self.draft) + [.separator, .newProject]
    }
}
