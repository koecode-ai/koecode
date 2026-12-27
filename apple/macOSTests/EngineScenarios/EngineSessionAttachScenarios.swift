// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import AppKit
import Foundation
import ScreenCaptureKit
import SwiftTerm
import KoeWire
import XCTest
@testable import KoeCode

/// A session running in the engine is open in the app whoever started it (Koe, a device, the
/// engine's reopen): the sidebar shows it running and working without the user opening it.
@MainActor
extension EngineScenarios {
    func testASessionStartedElsewhereIsOpenHereWithItsTurn() async throws {
        // The rig's session was created and started by another client, as Koe's
        // `create_session` does; the app never opens it.
        let rig = try await sessionRig(script: Self.lifecycleScript)
        try await waitUntil(15, "the session attached") { rig.session != nil }
        XCTAssertTrue(rig.manager.sidebar.index.isRunning(rig.sessionId), "the sidebar's dot is grey")
        try await waitUntil(10, "the provider loads it") { rig.provider?.session(rig.sessionId)?.status == .running }
        XCTAssertEqual(rig.agentStarts().count, 1, "attached, not started again")

        // A turn another client sent shows as working.
        _ = try await rig.other.call(RPCMethods.SessionSend.self,
                                     .init(sessionID: rig.engineId, messageID: UUID().uuidString.lowercased(),
                                           text: "trabaja"),
                                     timeout: .seconds(10))
        try await waitUntil(15, "the turn working in the app") { rig.snapshot?.isProcessing == true }
        _ = try await rig.other.call(RPCMethods.SessionCancel.self, .init(sessionID: rig.engineId),
                                     timeout: .seconds(10))
        try await rig.waitForIdle()

        // Closed here: it stays closed, though the engine reports it running for a moment.
        let session = try XCTUnwrap(rig.session)
        rig.manager.closeSession(session)
        try await waitUntil(10, "the session closed") {
            rig.session == nil
                && rig.manager.engineHost?.session(rig.sessionId)?.status == .stopped
        }
        try await Task.sleep(for: .seconds(1))
        XCTAssertNil(rig.session, "a session closed here was attached again")
        XCTAssertFalse(rig.manager.sidebar.index.isRunning(rig.sessionId))

        // Started again elsewhere: open here again.
        _ = try await rig.other.call(RPCMethods.SessionStart.self, .init(sessionID: rig.engineId),
                                     timeout: .seconds(10))
        try await waitUntil(15, "the session attached again") { rig.session != nil }
        XCTAssertTrue(rig.manager.sidebar.index.isRunning(rig.sessionId))
    }

    /// «Activas» is the engine's running set, as on the iPhone, the iPad, Android and the
    /// desktop app: a session another client stops (Koe's `stop_session`) leaves it as soon as
    /// the engine says so, though the app still has it open (its view and terminal stay, and
    /// opening it starts it again).
    func testASessionStoppedElsewhereLeavesTheActiveList() async throws {
        let rig = try await sessionRig(script: Self.lifecycleScript)
        try await waitUntil(15, "the session attached") { rig.session != nil }
        XCTAssertTrue(rig.manager.sidebar.index.isRunning(rig.sessionId))
        XCTAssertTrue(rig.manager.sidebar.index.aggregate(for: rig.project.id).hasRunning)

        _ = try await rig.other.call(RPCMethods.SessionClose.self, .init(sessionID: rig.engineId),
                                     timeout: .seconds(10))
        try await waitUntil(10, "the engine reports it stopped") {
            rig.manager.engineHost?.session(rig.sessionId)?.status == .stopped
        }
        try await waitUntil(5, "the session out of «Activas»") {
            !rig.manager.sidebar.index.isRunning(rig.sessionId)
        }
        XCTAssertFalse(rig.manager.sidebar.index.aggregate(for: rig.project.id).hasRunning,
                       "its project still shows in «Activas»")
        XCTAssertFalse(rig.manager.sidebar.index.hasRunningSessions)

        // Started again elsewhere: back in «Activas».
        _ = try await rig.other.call(RPCMethods.SessionStart.self, .init(sessionID: rig.engineId),
                                     timeout: .seconds(10))
        try await waitUntil(15, "the session back in «Activas»") {
            rig.manager.sidebar.index.isRunning(rig.sessionId)
        }
    }
}

@MainActor
extension EngineScenarios {
    func testLocalWindowFollowsDormantAndClosedSessionsAcrossRestart() async throws {
        try TestHostIsolation.require()
        let restore = AppWindowRig.cleanStore()
        defer { restore() }
        var options = EngineHarness.Options()
        let script = try engineScratchFolder().appendingPathComponent("script.json")
        try SessionAgentScript(turns: [[
            SessionAgentScript.print("\r\nAgent output: {{prompt}}\r\n"),
            SessionAgentScript.say("Received: {{prompt}}"), SessionAgentScript.stop
        ]]).write(to: script)
        options.fakeClaudeScript = script
        options.requiresFakeClaude = true
        let harness = try EngineHarness(options: options, configuration: configuration)
        addTeardownBlock { harness.shutDown() }
        let rpcs = SessionRPCLog()
        let service = makeService(on: harness, rpcObserver: rpcs.observer)
        let client = try await service.engine()
        let directory = harness.root.appendingPathComponent("Studio")
        try FileManager.default.createDirectory(at: directory, withIntermediateDirectories: true)
        let project = try await client.call(RPCMethods.ProjectCreate.self,
                                             .init(name: "Studio", rootDirectory: directory.path)).project
        let initial = try await client.call(RPCMethods.SessionCreate.self,
                                             .init(projectID: project.id, name: "Notes")).session
        let id = try XCTUnwrap(EngineID.app(initial.id))
        try await waitUntil(15, "first agent ready") {
            try await client.engineSession(initial.id)?.activity == .idle
        }
        let boot = try XCTUnwrap(connectedRun(service)?.bootID)
        try await service.restartNow()
        try await serviceWaitUntil(20, "engine restarted") {
            self.connectedRun(service).map { $0.bootID != boot } == true
        }
        let rig = try AppWindowRig(service: service)
        let manager = rig.services.openPanels
        manager.restoreLastSessions()
        let host = try XCTUnwrap(rig.services.macEngines.localHost)
        defer { manager.closeAllSessions() }
        try await serviceWaitUntil(15, "restored without starting") {
            host.session(id)?.dormant == true && manager.mounted.contains { $0.id == id }
        }
        XCTAssertTrue(host.client === client)
        XCTAssertNil(manager.selection.activeSessionId)
        UserDefaults.standard.set(SharedSessionListFilter.active.rawValue, forKey: "sessionListFilter")
        let window = AppWindowRig.layOutWindow(rig.window(), size: CGSize(width: 1180, height: 760), appearance: .aqua)
        window.center()
        window.makeKeyAndOrderFront(nil)
        defer { window.orderOut(nil) }
        XCTAssertNil(manager.activeSession)
        XCTAssertEqual(host.session(id)?.dormant, true)
        let output = ProcessInfo.processInfo.environment["KOE_WINDOW_CAPTURES"]
        let permitted = output != nil && CGPreflightScreenCaptureAccess()
        if output != nil { print("Window capture permission: \(permitted)") }

        func capture(_ name: String) async throws {
            guard permitted, let output else { return }
            window.displayIfNeeded()
            let content = try await SCShareableContent.excludingDesktopWindows(true, onScreenWindowsOnly: true)
            let target = try XCTUnwrap(content.windows.first { $0.windowID == CGWindowID(window.windowNumber) })
            let filter = SCContentFilter(desktopIndependentWindow: target)
            let config = SCStreamConfiguration()
            config.width = Int(target.frame.width * window.backingScaleFactor)
            config.height = Int(target.frame.height * window.backingScaleFactor)
            config.showsCursor = false
            let image = try await SCScreenshotManager.captureImage(contentFilter: filter, configuration: config)
            let png = try XCTUnwrap(NSBitmapImageRep(cgImage: image).representation(using: .png, properties: [:]))
            try png.write(to: URL(fileURLWithPath: output).appendingPathComponent(name + ".png"))
        }

        func verifyTerminal(_ sessionID: UUID, prompt: String) async throws {
            let session = try XCTUnwrap(manager.mounted.first { $0.id == sessionID })
            let terminal = session.agent
            let wire = EngineID.wire(sessionID)
            rig.services.appState.observedSession(for: sessionID).chooseAgentTerminal(true)
            try await serviceWaitUntil(15, "mounted terminal with its agent") {
                terminal.terminalView.window === window && terminal.isSubscribed &&
                    host.session(sessionID)?.dormant != true && host.session(sessionID)?.activity == .idle
            }
            _ = try await client.call(RPCMethods.SessionSend.self, .init(
                sessionID: wire, messageID: EngineID.wire(UUID()), text: prompt))
            try await serviceWaitUntil(15, "fresh agent output in SwiftTerm") {
                terminal.screenText.contains("Agent output: " + prompt)
            }
            let view = try XCTUnwrap(terminal.terminalView as? RendererAwareTerminalView)
            let dimensions = view.terminalDimensions
            XCTAssertGreaterThan(dimensions.cols, 0)
            XCTAssertEqual(terminal.size.cols, dimensions.cols)
            let sizing = try XCTUnwrap(rpcs.all.last {
                [RPCMethods.TerminalSubscribe.name, RPCMethods.TerminalResize.name, RPCMethods.TerminalDrive.name].contains($0.method)
                    && $0.params["session_id"] == .string(wire) && $0.params["slot"] == .string("agent")
                    && $0.params["cols"] != nil
            })
            XCTAssertEqual(sizing.params["cols"], .int(Int64(dimensions.cols)))
            print("SwiftTerm \(prompt): \(dimensions.cols) x \(dimensions.rows), agent output verified")
        }
        try await capture("01-restored")
        manager.selectSession(try XCTUnwrap(manager.sidebar.sessions.first { $0.id == id }))
        try await serviceWaitUntil(15, "visible agent running") {
            host.session(id)?.status == .running && host.session(id)?.dormant != true
        }
        try await capture("02-selected")
        let config = SessionSnapshot(name: "Draft", workingDirectory: directory, type: .agent,
                                     projectId: EngineID.app(project.id))
        let created = try await manager.actions.createEngineSession(config: config)
        try await serviceWaitUntil(15, "new agent ready") {
            host.session(created.id)?.activity == .idle && host.session(created.id)?.status == .running
        }
        XCTAssertEqual(manager.selection.activeSessionId, created.id)
        _ = try await client.call(RPCMethods.SessionSend.self, .init(
            sessionID: initial.id, messageID: EngineID.wire(UUID()), text: "background"))
        try await serviceWaitUntil(15, "reply to the session outside the detail") {
            rig.services.appState.sessions[id]?.messages.contains {
                $0.type == .assistant && $0.text.contains("Received: background")
            } == true
        }
        XCTAssertEqual(manager.selection.activeSessionId, created.id)
        try await verifyTerminal(created.id, prompt: "Created")
        try await capture("03-created")
        manager.actions.renameSession(created, newName: "Review")
        try await serviceWaitUntil(10, "the engine and window show the rename") {
            host.session(created.id)?.name == "Review" && manager.actions.title(created.id) == "Review"
        }
        let opened = try XCTUnwrap(manager.mounted.first { $0.id == created.id })
        XCTAssertEqual(manager.actions.title(opened.id), "Review")
        XCTAssertEqual(manager.sidebar.sessions.first { $0.id == created.id }?.name, "Review")
        manager.selectSession(try XCTUnwrap(manager.sidebar.sessions.first { $0.id == id }))
        let listed = try await client.engineSession(EngineID.wire(created.id))
        XCTAssertEqual(listed?.status, .running)
        XCTAssertEqual(manager.sidebar.sessions.first { $0.id == created.id }?.name, "Review")
        try await capture("04-renamed")
        manager.closeSession(opened)
        try await serviceWaitUntil(10, "closed in the window and engine") {
            host.session(created.id)?.status == .stopped && !manager.mounted.contains { $0.id == created.id }
        }
        try await capture("05-closed")
        let secondBoot = try XCTUnwrap(connectedRun(service)?.bootID)
        try await service.restartNow()
        try await serviceWaitUntil(20, "reconnected to the next boot") {
            self.connectedRun(service).map { $0.bootID != secondBoot } == true && host.isConnected
        }
        XCTAssertTrue(service.client === client)
        XCTAssertEqual(host.session(created.id)?.status, .stopped)
        XCTAssertEqual(manager.sidebar.sessions.filter { $0.id == id }.count, 1)
        try await verifyTerminal(id, prompt: "Restarted")
        try await capture("06-restarted")
        try await service.stopForGood()
    }
}
