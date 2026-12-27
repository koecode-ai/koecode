// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import Foundation
import KoeWire
import XCTest
@testable import KoeCode

// The cut-over at the app's first launch on its version,
// a second launch that does nothing, and a failure in each step undone and retried, against
// a child engine of the harness started as the app starts it (`CutOverFixture.swift`). Every
// launch goes through `EngineLaunch.launch`, the one entry point `KoeCodeApp.init` calls.

@MainActor
extension CutOverScenarios {
    // MARK: The whole cut-over at the first launch

    /// The engine gets one `legacy.import` per project, the global one, `identity.import`
    /// and `koe.ensure`, in that order; it has every session of the fixture with its
    /// `agent_session_id`; the marker is written; and a session asked for while
    /// the cut-over runs starts only after it, on the engine.
    func testFirstLaunchMovesTheWholeAppToTheEngine() async throws {
        let rig = try await cutOverRig()
        let held = rig.launchedSessions[1]
        var heldWhileRunning = false
        rig.onEngineAsked = { [unowned rig] in
            heldWhileRunning = rig.gate.isRunning
            rig.manager.launchSession(SessionSnapshot(legacy: held))
            XCTAssertTrue(rig.manager.mounted.isEmpty, "a session launched during the cut-over")
        }

        let started = ContinuousClock.now
        let result = await rig.launch()
        let elapsed = ContinuousClock.now - started
        let rpcsAtEnd = rig.rpcs.all

        rig.assertCutOverDone(result)
        XCTAssertTrue(heldWhileRunning, "the launch was not asked while the cut-over ran")
        XCTAssertLessThan(elapsed, .seconds(20), "the cut-over took \(elapsed)")

        let calls = rig.cutOverCalls()
        XCTAssertEqual(calls.map(\.method),
                       Array(repeating: RPCMethods.LegacyImport.name, count: 4)
                           + [RPCMethods.IdentityImport.name, RPCMethods.KoeEnsure.name])
        for (call, project) in zip(calls, rig.projects) {
            XCTAssertEqual(call.params["project_id"], .string(EngineID.wire(project.id)), "import of \(project.name)")
        }
        if calls.count > 3 { XCTAssertEqual(calls[3].params["global"], .bool(true), "the global import last") }
        for call in calls {
            if case .failure(let error) = call.outcome { XCTFail("\(call.method) failed: \(error)") }
        }
        XCTAssertEqual(result?.imports.count, 4)
        XCTAssertEqual(result?.keyExported, true)
        XCTAssertEqual(result?.hooksRemovedFrom.count, rig.folders.count)
        XCTAssertTrue(result?.skippedFolders.isEmpty ?? false)

        let listed = try await rig.engineSessions()
        for config in rig.sessions {
            let session = listed.first { $0.id.lowercased() == EngineID.wire(config.id) }
            XCTAssertNotNil(session, "\(config.name) is not in the engine")
            XCTAssertEqual(session?.agentSessionID, config.providerSessionId, "\(config.name)'s agent_session_id")
            XCTAssertEqual(session?.projectID?.lowercased(), config.projectId.map(EngineID.wire))
        }
        let tcp = try await rig.tcpStatus()
        XCTAssertEqual(tcp.state, .listening, "the engine on the port the P2 server had: \(tcp)")
        XCTAssertEqual(tcp.address, "127.0.0.1:\(rig.handoverPort)")
        rig.assertNoAppHooks()
        try await rig.assertNoDuplicates()
        // The app's plans (the fixture's `Plans/`) stay out of the engine.
        for project in rig.projects {
            let plans = try await rig.app.other.call(RPCMethods.PlanList.self, .init(projectID: EngineID.wire(project.id)),
                                                     timeout: .seconds(5)).plans
            XCTAssertTrue(plans.isEmpty, "plans of \(project.name) in the engine: \(plans.map(\.title))")
        }

        // Nothing the app launched started before the cut-over ended; the held launch went on
        // by the engine once it did.
        let lastCutOverRPC = try XCTUnwrap(rpcsAtEnd.lastIndex { $0.method == RPCMethods.EngineTcpStatus.name })
        try await waitUntil(20, "the held session open on the engine") {
            rig.manager.mounted.contains { $0.id == held.id && rig.manager.engineHost?.list?.feed(for: $0.id) != nil }
        }
        try await waitUntil(20, "its session.start") {
            rig.rpcs.calls(RPCMethods.SessionStart.name)
                .contains { $0.params["session_id"] == .string(EngineID.wire(held.id)) }
        }
        let firstStart = rig.rpcs.all.firstIndex { $0.method == RPCMethods.SessionStart.name }
        XCTAssertGreaterThan(firstStart ?? .max, lastCutOverRPC, "a session.start before the cut-over ended")
        XCTAssertFalse(rig.manager.mounted.contains { rig.manager.engineHost?.list?.feed(for: $0.id) == nil })
    }

    /// The engine's port is closed until the user turns the local network on: the cut-over ends
    /// all the same, or it would run at every launch.
    func testFirstLaunchEndsWithTheLocalNetworkOff() async throws {
        let rig = try await cutOverRig(localNetwork: false)
        rig.assertCutOverDone(await rig.launch())
        let tcp = try await rig.tcpStatus()
        XCTAssertEqual(tcp.state, .off, "the cut-over opened the port: \(tcp)")
        try await rig.assertNoDuplicates()
        let again = await rig.launch()
        XCTAssertNil(again, "the cut-over ran again")
    }

    /// The old app's sessions of no project: the cut-over leaves them out, as it did on the Macs
    /// that already ran it, and the step after it brings them once. The engine puts each in a
    /// project, the Mac shows them there and they open with their conversation.
    func testLooseSessionsReachTheEngineAfterTheCutOver() async throws {
        let rig = try await cutOverRig()
        func loose(_ name: String, in folder: URL) throws -> LegacySessionConfig {
            try FileManager.default.createDirectory(at: folder, withIntermediateDirectories: true)
            let config = LegacySessionConfig(name: name, workingDirectory: folder, type: .agent, agentProvider: .claudeCode,
                                             providerSessionId: UUID().uuidString.lowercased())
            SessionStore.shared.saveSession(config)
            return config
        }
        let p2 = rig.sessions[2]
        let inside = try loose("dentro", in: p2.workingDirectory.appendingPathComponent("api", isDirectory: true))
        let apart = try loose("aparte", in: p2.workingDirectory.deletingLastPathComponent().deletingLastPathComponent()
            .appendingPathComponent("aparte", isDirectory: true))
        UserDefaults.standard.synchronize()
        let host = rig.manager.engineHost

        let early = await CutOverLooseSessions.importIfNeeded(host: host)
        XCTAssertNil(early, "before the cut-over")
        rig.assertCutOverDone(await rig.launch())
        let left = Set(try await rig.engineSessions().map { $0.id.lowercased() })
        XCTAssertTrue(left.isDisjoint(with: [inside, apart].map { EngineID.wire($0.id) }))

        await CutOverLegacyProjects.moveIfNeeded(host: host, gate: rig.gate)
        let offline = await CutOverLooseSessions.importIfNeeded(host: nil)
        XCTAssertNil(offline)
        XCTAssertFalse(UserDefaults.standard.bool(forKey: CutOverLooseSessions.importedKey), "tried again at the next launch")
        let result = await CutOverLooseSessions.importIfNeeded(host: host)
        XCTAssertEqual(result?.imported.sessions, 2)
        XCTAssertEqual(result?.imported.projects, 1)

        try await waitUntil(10, "the Mac shows both in a project") {
            [inside, apart].allSatisfy { config in
                rig.manager.sidebar.sessions.contains { $0.id == config.id && $0.projectId != nil }
            }
        }
        XCTAssertEqual(rig.manager.sidebar.sessions.first { $0.id == inside.id }?.projectId, p2.projectId)
        let project = try XCTUnwrap(rig.manager.sidebar.projects.first { $0.mainSessionId == apart.id })
        XCTAssertEqual(project.name, "aparte")
        let shown = try XCTUnwrap(rig.manager.sidebar.sessions.first { $0.id == apart.id })
        rig.manager.launchSession(shown)
        try await waitUntil(20, "it runs in the engine") { rig.manager.engineHost?.session(apart.id)?.status == .running }
        XCTAssertEqual(rig.manager.engineHost?.session(apart.id)?.agentSessionID, apart.providerSessionId)

        let calls = rig.rpcs.count(RPCMethods.LegacyImport.name)
        let again = await CutOverLooseSessions.importIfNeeded(host: host)
        XCTAssertNil(again)
        XCTAssertEqual(rig.rpcs.count(RPCMethods.LegacyImport.name), calls, "asked once")
    }

    /// After the cut-over, one session of each project launched by `MacOpenPanels`
    /// opens with `HostSessionFeed` and `MacTerminal`, its `session.start` names
    /// the same id, and the engine's agent resumes its `agent_session_id`; nothing local.
    func testFirstLaunchSessionsOpenOnTheEngine() async throws {
        let rig = try await cutOverRig()
        rig.assertCutOverDone(await rig.launch())
        let before = rig.rpcs.all.count

        for config in rig.launchedSessions {
            try await waitUntil(15, "\(config.name) shown from the engine") {
                rig.manager.actions.isEngineSession(config.id)
            }
            let shown = try XCTUnwrap(rig.manager.sidebar.sessions.first { $0.id == config.id })
            rig.manager.launchSession(shown)
            let session = try XCTUnwrap(rig.manager.mounted.first { $0.id == config.id },
                                        "\(config.name) did not open")
            let provider = try XCTUnwrap(rig.manager.engineHost?.list?.feed(for: session.id), "not an HostSessionFeed")
            try await waitUntil(20, "\(config.name) running in the engine") { provider.session(session.id)?.status == .running }
            XCTAssertEqual(provider.session(session.id)?.agentSessionID, config.providerSessionId)
        }

        let starts = rig.rpcs.all.dropFirst(before).filter { $0.method == RPCMethods.SessionStart.name }
        for config in rig.launchedSessions {
            XCTAssertEqual(starts.filter { $0.params["session_id"] == .string(EngineID.wire(config.id)) }.count,
                           1, "one session.start of \(config.name)")
        }
        // The engine's agent runs with the imported conversation id (`--resume` when its
        // transcript is there, `--session-id` with that same id when it is not).
        for config in rig.launchedSessions {
            let agentId = try XCTUnwrap(config.providerSessionId)
            do {
                try await waitUntil(15, "the agent of \(config.name) started with \(agentId)") {
                    let log = rig.harness.fakeClaudeLog()
                    return log.contains("start --resume \(agentId)") || log.contains("start --session-id \(agentId)")
                }
            } catch {
                XCTFail("\(error)\nfake claude log:\n\(rig.harness.fakeClaudeLog())")
            }
        }
        XCTAssertFalse(rig.manager.mounted.contains { rig.manager.engineHost?.list?.feed(for: $0.id) == nil },
                       "a session off the engine was made")
        rig.app.assertAppKoeUntouched()
    }

    /// The sessions open when the old app quit are started on the engine by
    /// the restore of the cut-over's launch, though the engine reopens its own sessions
    /// and imported these stopped. The app's Koe, open too, stays out: the engine makes its
    /// own.
    func testTheOpenSessionsComeBackAfterTheCutOver() async throws {
        let rig = try await cutOverRig()
        let open = Array(rig.launchedSessions.prefix(2))
        UserDefaults.standard.set(open.map(\.id.uuidString) + [rig.app.appKoe.id.uuidString],
                                  forKey: MacSessionLaunch.lastRunningSessionIdsKey)
        let result = await rig.launch()
        rig.assertCutOverDone(result)
        rig.manager.restoreLastSessions(afterCutOver: result?.succeeded == true)

        for (name, agentId) in open.map({ ($0.name, $0.providerSessionId ?? "") }) {
            do {
                try await waitUntil(30, "\(name) started on the engine with \(agentId)") {
                    let log = rig.harness.fakeClaudeLog()
                    return log.contains("start --resume \(agentId)") || log.contains("start --session-id \(agentId)")
                }
            } catch {
                XCTFail("\(error)\nfake claude log:\n\(rig.harness.fakeClaudeLog())")
            }
        }
        for config in open {
            XCTAssertTrue(rig.manager.mounted.contains { $0.id == config.id },
                          "\(config.name) is not open on the engine")
        }
        let running = try await rig.runningEngineSessions().map { $0.id.lowercased() }
        for config in open {
            XCTAssertTrue(running.contains(EngineID.wire(config.id)), "\(config.name) not running")
        }
        XCTAssertFalse(running.contains(EngineID.wire(rig.app.appKoe.id)), "the app's Koe runs")
        rig.app.assertAppKoeUntouched()
    }

    /// With the marker, the next launch asks nothing and changes no folder.
    func testSecondLaunchDoesNothing() async throws {
        let rig = try await cutOverRig()
        rig.assertCutOverDone(await rig.launch())
        let settingsAfterFirst = rig.folders.map { rig.settings(in: $0) }
        let rpcsAfterFirst = rig.rpcs.all.count
        let asksAfterFirst = rig.engineAsks

        let result = await rig.launch()

        XCTAssertNil(result, "the cut-over ran again")
        XCTAssertEqual(rig.engineAsks, asksAfterFirst, "the engine was asked for")
        XCTAssertTrue(rig.cutOverCalls(from: rpcsAfterFirst).isEmpty,
                      "rpcs of the cut-over: \(rig.cutOverCalls(from: rpcsAfterFirst).map(\.method))")
        XCTAssertEqual(rig.folders.map { rig.settings(in: $0) }, settingsAfterFirst, "a settings.local.json changed")
        let tcp = try await rig.tcpStatus()
        XCTAssertEqual(tcp.state, .listening, "the engine keeps its port: \(tcp)")
        XCTAssertTrue(rig.markerWritten)
    }

    /// A Debug build with the hidden setting that disables
    /// the cut-over (and the test host's own launch) runs no step, does not ask for the engine
    /// and leaves the old app's data as it is; the app opens on the engine anyway.
    func testDebugDisabledRunsNothing() async throws {
        let rig = try await cutOverRig()
        // The fixture puts the setting back as it was in its teardown.
        UserDefaults.standard.set(true, forKey: CutOverLaunch.disableKey)

        let debug = await rig.launch(CutOverRig.debug)
        let testHost = await rig.launch(.thisProcess)

        XCTAssertNil(debug, "the cut-over ran in Debug with the setting that disables it")
        XCTAssertNil(testHost, "the cut-over ran by itself under the test host")
        XCTAssertEqual(rig.engineAsks, 0, "the engine was asked for")
        // The app's own mirror of the engine reads it; nothing of the cut-over is asked.
        XCTAssertTrue(rig.cutOverCalls().isEmpty, "rpcs: \(rig.cutOverCalls().map(\.method))")
        XCTAssertFalse(rig.markerWritten)
        rig.assertSettingsAsBefore("disabled")
        let tcp = try await rig.tcpStatus()
        XCTAssertEqual(tcp.state, .awaitingIdentity)
    }

    // MARK: A fresh install

    /// A Mac where the old app never ran (no project or session list in the defaults, no
    /// identity, no `trusted_devices.json`): the launch hands the engine a new identity with one
    /// `identity.import` and writes the marker, and the engine listens on its port. Nothing of
    /// the cut-over runs: its engine, Koe and journal are never asked for, no `legacy.import`
    /// is sent and the gate never holds a launch. A second launch does nothing.
    func testFreshInstallGetsItsIdentityWithoutTheCutOver() async throws {
        let scratch = try cutOverScratchFolder()
        var options = EngineHarness.Options()
        options.handoverListen = true
        options.requiresTestAppEngine = true
        let harness = try startEngine(options)
        let rpcs = SessionRPCLog()
        let client = cutOverClient(on: harness, name: "fresh app")
        await client.setRPCObserver(rpcs.observer)
        let other = cutOverClient(on: harness, name: "fresh other")
        for c in [client, other] {
            let connected = await c.connect()
            guard connected.isConnected else {
                throw TimedOut(what: "connecting to the engine: \(connected)\n\(harness.logSinceStart())")
            }
        }
        func tcpStatus() async throws -> TcpStatus {
            try await other.call(RPCMethods.EngineTcpStatus.self, .init(), timeout: .seconds(5)).tcp
        }
        let port = try XCTUnwrap(harness.port, "the engine has no deferred address")
        let before = try await tcpStatus()
        XCTAssertEqual(before.state, .awaitingIdentity, "the engine before the first launch: \(before)")

        let suiteName = "ai.koecode.tests.fresh-install.\(UUID().uuidString)"
        let defaults = try XCTUnwrap(UserDefaults(suiteName: suiteName))
        addTeardownBlock { UserDefaults.standard.removePersistentDomain(forName: suiteName) }
        let stateFolder = scratch.appendingPathComponent("CutOver", isDirectory: true)
        let asks = FreshInstallAsks()
        let gate = CutOverGate()
        let environment = EngineLaunchEnvironment(
            firstLaunch: EngineFirstLaunchEnvironment(
                engine: {
                    asks.firstLaunch += 1
                    asks.gateHeld = asks.gateHeld || gate.isRunning
                    return client
                },
                defaults: defaults, commonName: "KoeCode-Fresh"),
            cutOver: CutOverEnvironment(
                engine: {
                    asks.cutOver += 1
                    return client
                },
                defaults: defaults,
                identity: CutOverLaunchTests.NoIdentity(),
                stateFolder: stateFolder,
                ensureKoe: { asks.koe += 1 }))
        XCTAssertFalse(CutOverLaunch.oldAppIsPresent(environment.cutOver), "the fixture has the old app")
        rpcs.reset()

        let outcome = await EngineLaunch.launch(environment, conditions: CutOverRig.release, gate: gate)

        let first = try XCTUnwrap(outcome?.firstLaunch, "the first launch did not run: \(String(describing: outcome))")
        XCTAssertNil(first.failure)
        XCTAssertNotNil(first.engineID)
        XCTAssertEqual(asks.firstLaunch, 1)
        XCTAssertEqual(asks.cutOver, 0, "the cut-over asked for the engine")
        XCTAssertEqual(asks.koe, 0, "the cut-over's koe.ensure ran")
        XCTAssertFalse(asks.gateHeld, "the gate held launches")
        XCTAssertFalse(gate.isRunning)
        XCTAssertFalse(FileManager.default.fileExists(atPath: stateFolder.path), "the cut-over's journal was written")
        XCTAssertEqual(rpcs.all.map(\.method).filter { CutOverRig.cutOverMethods.contains($0) },
                       [RPCMethods.IdentityImport.name], "rpcs: \(rpcs.all.map(\.method))")
        XCTAssertTrue(EngineLaunch.isDone(in: defaults), "no marker")
        let tcp = try await tcpStatus()
        XCTAssertEqual(tcp.state, .listening, "the engine with its identity: \(tcp)")
        XCTAssertEqual(tcp.address, "127.0.0.1:\(port)")
        let devices = try await other.call(RPCMethods.DeviceList.self, .init(), timeout: .seconds(5)).devices
        XCTAssertTrue(devices.isEmpty, "devices after a first launch: \(devices.map(\.name))")

        let rpcsAfterFirst = rpcs.all.count
        let again = await EngineLaunch.launch(environment, conditions: CutOverRig.release, gate: gate)
        XCTAssertNil(again, "the second launch ran something")
        XCTAssertEqual(asks.firstLaunch, 1, "the second launch asked for the engine")
        XCTAssertEqual(rpcs.all.count, rpcsAfterFirst, "rpcs: \(rpcs.all.dropFirst(rpcsAfterFirst).map(\.method))")
    }

    // MARK: A failure is retried, nothing is undone

    /// Step 1 failing (the engine does not start, or the imports fail) runs no
    /// later step and keeps what was imported; the next launch does the whole cut-over with
    /// no duplicates.
    func testFailureInStepOneIsRetried() async throws {
        let rig = try await cutOverRig()

        let noEngine = await rig.launch(engineStarts: false)
        rig.assertFailedOnTheEngine(noEngine, failedAt: .legacyImport)
        rig.assertSettingsAsBefore("after step 1 failed")
        XCTAssertEqual(noEngine?.completed, [])
        XCTAssertTrue(rig.cutOverCalls().isEmpty, "rpcs without an engine: \(rig.cutOverCalls().map(\.method))")
        XCTAssertEqual(noEngine.map(CutOverNotice.notices(for:))?.map(\.kind), [.failed(.legacyImport)])

        let importFailed = await rig.launch(fault: .fail(at: .end(.legacyImport)))
        rig.assertFailedOnTheEngine(importFailed, failedAt: .legacyImport)
        XCTAssertEqual(rig.cutOverCalls().map(\.method), Array(repeating: RPCMethods.LegacyImport.name, count: 4),
                       "a step after the import ran")
        // What was imported stays (the next import replaces it).
        let engineProjects = try await rig.app.other.call(RPCMethods.ProjectList.self, .init(),
                                                          timeout: .seconds(5)).projects
        XCTAssertEqual(Set(engineProjects.map { $0.id.lowercased() }).intersection(rig.projects.map { EngineID.wire($0.id) }).count,
                       3, "the imported projects were removed")

        let retried = await rig.launch()
        rig.assertCutOverDone(retried)
        try await rig.assertNoDuplicates()
        rig.assertNoAppHooks()
    }

    /// A failure in step 2, 3 or 4 (in 4, once the hooks are
    /// out of some folders) undoes nothing: no marker, the engine keeps the identity it got,
    /// the folders it emptied stay without the old hooks, and the notice tells the failure. The
    /// next launch does it all.
    func testFailureInStepsTwoToFourIsRetried() async throws {
        let rig = try await cutOverRig()
        let faults: [(CutOverFault, CutOverStep)] = [
            (.fail(at: .end(.identity)), .identity),
            (.fail(at: .end(.koe)), .koe),
            (.fail(at: .afterHooksRemoved(count: 2)), .handOver),
            (.fail(at: .end(.handOver)), .handOver),
        ]
        for (fault, step) in faults {
            let result = await rig.launch(fault: fault)
            rig.assertFailedOnTheEngine(result, failedAt: step)
            let tcp = try await rig.tcpStatus()
            XCTAssertEqual(tcp.state, .listening, "the engine let go of its identity after \(fault): \(tcp)")
        }
        try await rig.assertNoDuplicates()

        let retried = await rig.launch()
        rig.assertCutOverDone(retried)
        try await rig.assertNoDuplicates()
        rig.assertNoAppHooks()
        let tcp = try await rig.tcpStatus()
        XCTAssertEqual(tcp.state, .listening)
    }

    /// An attempt cut short (the app quit) after step 2 or once the
    /// hooks are out of a folder, with nothing undone, is taken over by the next launch from
    /// step 1; a failure in that next attempt undoes nothing either, and the one after it
    /// finishes over what they all left.
    func testCutShortAttemptIsTakenOverByTheNext() async throws {
        let rig = try await cutOverRig()

        // A deleted session left its task file in the project's root.
        let orphan = rig.sessions[0].workingDirectory
            .appendingPathComponent(".koecode/tasks/\(UUID().uuidString).json")
        let task: [String: Any] = ["id": UUID().uuidString, "title": "orphan", "status": 0,
                                   "priority": 3, "createdAt": 800_000_000]
        try JSONSerialization.data(withJSONObject: [task]).write(to: orphan)

        let cutAfterIdentity = await rig.launch(fault: .abandon(at: .end(.identity)))
        XCTAssertEqual(cutAfterIdentity?.abandoned, true)
        let held = try await rig.tcpStatus()
        XCTAssertNotEqual(held.state, .awaitingIdentity, "the cut attempt left no identity: \(held)")

        let cutInHandOver = await rig.launch(fault: .abandon(at: .afterHooksRemoved(count: 1)))
        XCTAssertEqual(cutInHandOver?.abandoned, true)
        XCTAssertEqual(cutInHandOver?.completed, [.legacyImport, .identity, .koe])
        let interrupted = try await rig.engineSessions()
        let koe = try XCTUnwrap(interrupted.first { $0.isKoe })
        let emptied = try XCTUnwrap(cutInHandOver?.hooksRemovedFrom.first)
        XCTAssertTrue(rig.journalPending, "the cut attempt left no journal")

        let failed = await rig.launch(fault: .fail(at: .end(.koe)))
        rig.assertFailedOnTheEngine(failed, failedAt: .koe)
        XCTAssertFalse(CutOverAppHooks.hasAppHooks(in: emptied), "the old hooks came back to \(emptied.path)")

        let done = await rig.launch()
        rig.assertCutOverDone(done)
        try await rig.assertNoDuplicates(extraTasks: ["orphan"])
        let resumed = try await rig.engineSessions()
        XCTAssertEqual(resumed.filter { $0.isKoe }.map(\.id), [koe.id])
        rig.assertNoAppHooks()
    }
}

/// What the fresh install's launch asked for, by part.
@MainActor
private final class FreshInstallAsks {
    var firstLaunch = 0
    var cutOver = 0
    var koe = 0
    var gateHeld = false
}
