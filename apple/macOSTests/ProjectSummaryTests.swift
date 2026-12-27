// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.
//
// Tests for the session list's project (ProjectSummary).

import Testing
import Foundation
@testable import KoeCode

@Suite("ProjectSummary Tests")
struct ProjectSummaryTests {

    private let projectId = UUID()

    @Test("Valores por defecto de un proyecto mínimo")
    func minimalDefaults() {
        let project = ProjectSummary(id: projectId, name: "KoeCode", color: "purple", icon: "star.fill")

        #expect(project.customIconData == nil)
        #expect(project.rootDirectory == nil)
        #expect(project.mainSessionId == nil)
        #expect(project.context == nil)
        #expect(project.contextChange == nil)
        #expect(project.processes.isEmpty)
        #expect(project.openPlans.isEmpty)
    }

    @Test("El init por parámetros convierte textos vacíos en nil")
    func emptyStringsNormalisedInMemberwiseInit() {
        let project = ProjectSummary(
            id: projectId, name: "KoeCode", color: "purple", icon: "star.fill",
            rootDirectory: "", context: ""
        )

        #expect(project.rootDirectory == nil)
        #expect(project.context == nil)
    }
}
