// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.
//
// Project knowledge must reach its sessions: a session created in a project's folder belongs to it.
// The procedures and the plugin folders are the engine's.

import Testing
import Foundation
@testable import KoeCode

@Suite("Knowledge reaches the sessions")
@MainActor
struct KnowledgeReachTests {
    private func project(_ name: String, root: String?) -> ProjectSummary {
        ProjectSummary(id: UUID(), name: name, color: "blue", icon: "folder.fill", rootDirectory: root)
    }

    @Test("A folder belongs to the project whose root contains it, the deepest root first")
    func projectContainingFolder() {
        let active = project("Proyectos", root: "/Users/demo/Proyectos/En Curso")
        let nested = project("Informe", root: "/Users/demo/Proyectos/En Curso/Informe")
        let lookalike = project("Otro", root: "/Users/demo/Proyectos/En")
        let legacy = project("Viejo", root: nil)
        let all = [lookalike, active, nested, legacy]
        func owner(_ path: String) -> String? {
            ProjectSummary.containing(URL(fileURLWithPath: path), in: all)?.name
        }
        #expect(owner("/Users/demo/Proyectos/En Curso") == "Proyectos")
        #expect(owner("/Users/demo/Proyectos/En Curso/") == "Proyectos")
        #expect(owner("/Users/demo/Proyectos/En Curso/orbit-docs") == "Proyectos")
        #expect(owner("/Users/demo/Proyectos/En Curso/Informe/anexos") == "Informe")
        #expect(owner("/Users/demo/Proyectos/Terminadas") == nil)
        let home = project("Casa", root: "~/Proyectos/casa")
        let inHome = NSString(string: "~/Proyectos/casa/web").expandingTildeInPath
        #expect(ProjectSummary.containing(URL(fileURLWithPath: inHome), in: [home])?.name == "Casa")
    }
}
