// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import AppKit
import Foundation
import KoeWire
import SwiftUI
import XCTest
@testable import KoeCode

/// «New project» as it is filled in, and «New session»'s project menu.
@MainActor
final class NewProjectFormTests: XCTestCase {
    private static let png = MacProjectsScenarios.png
    private var agents: SessionAgents {
        var codex = EngineAgentCatalogTests.catalogue[1]
        codex.models = [PlanModelOption(value: "gpt-5.5", displayName: "GPT-5.5")]
        return SessionAgents(catalog: EngineAgentCatalogList(agents: [EngineAgentCatalogTests.catalogue[0], codex]))
    }

    /// An engine whose `project.list` answers `next`, or holds its answer.
    private func engine(next: String?) async -> (FakeEngine, EngineClient) {
        let fake = FakeEngine()
        fake.rpcResponder = { rpc in
            guard rpc.method == RPCMethods.ProjectList.name else { return nil }
            return RPCResult(id: rpc.id, RPCMethods.ProjectList.self, result: ProjectListResult(projects: [], nextColor: next))
        }
        let client = EngineClient(configuration: fake.configuration())
        _ = await client.connect()
        addTeardownBlock { await client.disconnect() }
        return (fake, client)
    }

    // MARK: Name and folder

    func testTheNameFollowsTheFolderUntilItIsTyped() {
        let form = NewProjectForm()
        XCTAssertFalse(form.isComplete(connected: true))
        form.choose(folder: "/home/ana/web", shown: "~/web")
        XCTAssertEqual(form.name, "web")
        XCTAssertEqual(form.shownFolder, "~/web")
        XCTAssertTrue(form.isComplete(connected: true))
        XCTAssertFalse(form.isComplete(connected: false), "the engine has to be there")
        form.type(name: "web")
        form.choose(folder: "C:\\Users\\ana\\tienda", shown: "~\\tienda")
        XCTAssertEqual(form.name, "tienda", "writing the same name back is not typing")
        form.type(name: "Tienda")
        form.choose(folder: "/home/ana/blog", shown: "~/blog")
        XCTAssertEqual(form.name, "Tienda")
        form.type(name: "  ")
        XCTAssertFalse(form.isComplete(connected: true))
        XCTAssertNil(form.draft(agents: agents))
    }

    /// The Mac's form opens without a folder: its row asks for one, and «Create» waits for it.
    func testTheMacsFormOpensWithoutAFolderAndCreateWaitsForIt() throws {
        try TestHostIsolation.require()
        AccessibilityProbe.setAssistiveAppAttached(true)
        defer { AccessibilityProbe.setAssistiveAppAttached(false) }
        let form = NewProjectForm()
        let window = NSWindow(contentRect: CGRect(x: 0, y: 0, width: 440, height: 700), styleMask: [.titled],
                              backing: .buffered, defer: false)
        window.isReleasedWhenClosed = false
        let host = NSHostingView(rootView: NewProjectView(openPanels: MacOpenPanels(), form: form) { _, _ in })
        window.contentView = host
        defer { window.contentView = nil }
        func create() throws -> AnyObject {
            for _ in 0..<10 {
                RunLoop.main.run(until: Date().addingTimeInterval(0.05))
                host.layoutSubtreeIfNeeded()
            }
            return try XCTUnwrap(AccessibilityProbe.element(named: L10n.create, in: host), "«Create»")
        }
        XCTAssertNil(form.folder)
        XCTAssertFalse(try create().isAccessibilityEnabled?() ?? true)
        XCTAssertNotNil(AccessibilityProbe.element(named: L10n.choose, in: host), "its folder's «Choose…»")

        form.choose(folder: "/tmp/web", shown: "/tmp/web")
        XCTAssertTrue(try create().isAccessibilityEnabled?() ?? false)
        XCTAssertEqual(form.name, "web")
    }

    // MARK: Colour

    func testTheColourIsTheOneTheEngineWouldGiveUnlessOneIsChosen() async {
        let (_, client) = await engine(next: "teal")
        let form = NewProjectForm()
        XCTAssertNil(form.color, "none is marked before the engine says")
        await form.loadColor { client }
        XCTAssertEqual(form.color, .teal)
        form.choose(color: .red)
        await form.loadColor { client }
        XCTAssertEqual(form.color, .red)
        form.changeEngine()
        XCTAssertEqual(form.color, .red, "chosen by hand, on any engine")

        let (_, old) = await engine(next: nil)
        let untold = NewProjectForm()
        await untold.loadColor { old }
        XCTAssertNil(untold.color)
        untold.choose(folder: "/tmp/web", shown: "/tmp/web")
        XCTAssertNil(untold.draft(agents: agents)?.color, "the engine gives its own")
    }

    // MARK: Icon and picture

    func testThePictureAndTheIconTakeEachOthersPlace() throws {
        let form = NewProjectForm()
        XCTAssertEqual(form.icon, .default)
        form.choose(picture: Self.png)
        let picture = try XCTUnwrap(form.picture)
        XCTAssertNotNil(NSImage(data: picture))
        form.choose(picture: Data("no es una imagen".utf8))
        XCTAssertEqual(form.picture, picture, "the one there was stays")
        XCTAssertEqual(form.pictureProblem, L10n.projectImageRejected)
        form.choose(picture: Self.png)
        XCTAssertNil(form.pictureProblem)
        form.choose(icon: .leaf)
        XCTAssertEqual(form.icon, .leaf)
        XCTAssertNil(form.picture)
        form.choose(picture: nil)
        XCTAssertNotNil(form.pictureProblem, "a file that could not be read")
        form.choose(picture: Self.png)
        form.removePicture()
        XCTAssertNil(form.picture)
        XCTAssertEqual(form.icon, .leaf)
    }

    func testAPictureIsSentSmallAndAsAPNG() throws {
        let context = try XCTUnwrap(CGContext(data: nil, width: 1600, height: 800, bitsPerComponent: 8, bytesPerRow: 0,
                                              space: CGColorSpaceCreateDeviceRGB(),
                                              bitmapInfo: CGImageAlphaInfo.premultipliedLast.rawValue))
        let large = NSBitmapImageRep(cgImage: try XCTUnwrap(context.makeImage()))
        for type in [NSBitmapImageRep.FileType.png, .jpeg, .gif] {
            let data = try XCTUnwrap(large.representation(using: type, properties: [:]))
            let sent = try XCTUnwrap(ProjectPicture.png(from: data))
            let image = try XCTUnwrap(NSBitmapImageRep(data: sent))
            XCTAssertEqual([image.pixelsWide, image.pixelsHigh], [512, 256])
            XCTAssertEqual(sent.prefix(4), Data([0x89, 0x50, 0x4E, 0x47]))
        }
    }

    // MARK: What is sent

    func testTheDraftCarriesTheAgentAndTheModelOnlyWhenTheyWereChosen() throws {
        let form = NewProjectForm()
        form.choose(folder: "/tmp/web", shown: "/tmp/web")
        form.choose(color: .green)
        var draft = try XCTUnwrap(form.draft(agents: agents))
        XCTAssertEqual([draft.name, draft.rootDirectory, draft.color, draft.icon], ["web", "/tmp/web", "green", ProjectIcon.default.rawValue])
        XCTAssertNil(draft.agent)
        XCTAssertNil(draft.model)

        form.agent.choose(agent: "codex")
        draft = try XCTUnwrap(form.draft(agents: agents))
        XCTAssertEqual([draft.agent, draft.model], ["codex", nil])

        form.agent = AgentSelection()
        form.agent.choose(model: "gpt-5.5", of: "codex")
        draft = try XCTUnwrap(form.draft(agents: agents))
        XCTAssertEqual([draft.agent, draft.model], ["codex", "gpt-5.5"], "a model alone takes its agent")
    }

    func testAnotherEngineStartsOverButKeepsWhatWasTyped() {
        let form = NewProjectForm()
        form.choose(folder: "/tmp/web", shown: "/tmp/web")
        form.choose(icon: .leaf)
        form.agent.choose(agent: "codex")
        form.changeEngine()
        XCTAssertNil(form.folder)
        XCTAssertNil(form.shownFolder)
        XCTAssertEqual(form.name, "", "it was the folder's")
        XCTAssertEqual(form.agent, AgentSelection())
        XCTAssertEqual(form.icon, .leaf)
        form.type(name: "Web")
        form.changeEngine()
        XCTAssertEqual(form.name, "Web")
    }

    // MARK: «New session»'s project menu

    func testNewProjectIsAlwaysTheLastItemOfTheMenu() {
        let web = ProjectSummary(id: UUID(), name: "Web", color: "blue", icon: "globe")
        let blog = ProjectSummary(id: UUID(), name: "Blog", color: "green", icon: "leaf.fill")
        let draft = ProjectDraft(name: "Nuevo", rootDirectory: "/tmp/n")
        let cases: [([ProjectSummary], ProjectDraft?, [NewSessionProjectItem])] = [
            ([], nil, []), ([web], nil, [.project(web)]), ([web, blog], nil, [.project(web), .project(blog)]),
            ([], draft, [.draft(draft)]), ([web, blog], draft, [.project(web), .project(blog), .draft(draft)]),
        ]
        for (projects, draft, listed) in cases {
            XCTAssertEqual(NewSessionProjectItem.menu(projects: projects, draft: draft), listed + [.separator, .newProject])
        }
    }
}
