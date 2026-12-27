// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import Foundation
import KoeWire
import Testing
@testable import KoeCode

/// The launch on a fresh install (`EngineLaunch`, `EngineFirstLaunch`) against the in-memory
/// `FakeEngine`: the engine gets a new identity and nothing of the cut-over runs. What tells
/// the launch that the old app ran on the Mac sends it to the cut-over instead. The scenario
/// `testFreshInstallGetsItsIdentityWithoutTheCutOver` checks the same against the
/// harness engine.
@MainActor
@Suite("Engine launch: fresh install", .serialized)
struct EngineLaunchTests {
    /// What the launch asked for outside the engine's rpcs.
    final class Asks {
        var cutOverEngine = 0
        var koe = 0
        var gateHeld = false
    }

    /// An identity source with the traces of the old app the test gives it.
    struct TraceIdentity: CutOverIdentitySource {
        var hasIdentity = false
        var devices: Data?
        func exportIdentity() -> CertificateService.IdentityExport { .none }
        func trustedDevicesFile() throws -> Data? { devices }
        var freshIdentityCommonName: String { "KoeCode-trace" }
    }

    @MainActor
    final class Rig {
        let script = CutOverUndoTests.Script()
        let engine = FakeEngine()
        let client: EngineClient
        let suiteName = "ai.koecode.tests.engine-launch.\(UUID().uuidString)"
        let defaults: UserDefaults
        let stateFolder = FileManager.default.temporaryDirectory
            .appendingPathComponent("engine-launch-state-\(UUID().uuidString)", isDirectory: true)
        let gate: CutOverGate
        let asks = Asks()

        init() async throws {
            gate = CutOverGate()
            let script = script
            engine.rpcResponder = { script.answer($0) }
            client = EngineClient(configuration: engine.configuration())
            let connected = await client.connect()
            #expect(connected.isConnected)
            defaults = try #require(UserDefaults(suiteName: suiteName))
        }

        func environment(identity: TraceIdentity? = nil) -> EngineLaunchEnvironment {
            let client = client
            let asks = asks
            let gate = gate
            return EngineLaunchEnvironment(
                firstLaunch: EngineFirstLaunchEnvironment(
                    engine: {
                        asks.gateHeld = asks.gateHeld || gate.isRunning
                        return client
                    },
                    defaults: defaults, commonName: "KoeCode-Fresh", rpcTimeout: .seconds(2)),
                cutOver: CutOverEnvironment(
                    engine: {
                        asks.cutOverEngine += 1
                        return client
                    },
                    defaults: defaults,
                    identity: identity ?? TraceIdentity(),
                    stateFolder: stateFolder,
                    ensureKoe: { asks.koe += 1 }))
        }

        func tearDown() {
            UserDefaults.standard.removePersistentDomain(forName: suiteName)
            try? FileManager.default.removeItem(at: stateFolder)
        }
    }

    @Test func aFreshInstallGetsItsIdentityWithoutTheCutOver() async throws {
        let rig = try await Rig()
        defer { rig.tearDown() }
        let environment = rig.environment()
        #expect(!CutOverLaunch.oldAppIsPresent(environment.cutOver))
        #expect(EngineLaunch.decide(environment, conditions: CutOverLaunchTests.release) == .firstLaunch)
        #expect(EngineLaunch.decide(environment, conditions: CutOverLaunchTests.debug) == .firstLaunch)

        let outcome = await EngineLaunch.launch(environment, conditions: CutOverLaunchTests.release, gate: rig.gate)

        let first = try #require(outcome?.firstLaunch)
        #expect(first.succeeded, "\(String(describing: first.failure))")
        #expect(first.engineID == "imported")
        #expect(first.tcp?.state == .listening)
        #expect(rig.script.methods == [RPCMethods.IdentityImport.name])
        #expect(rig.script.tcp == .listening)
        #expect(EngineLaunch.isDone(in: rig.defaults))
        #expect(rig.asks.cutOverEngine == 0)
        #expect(rig.asks.koe == 0)
        #expect(!rig.asks.gateHeld)
        #expect(!rig.gate.isRunning)
        #expect(!FileManager.default.fileExists(atPath: rig.stateFolder.path))

        let again = await EngineLaunch.launch(environment, conditions: CutOverLaunchTests.release, gate: rig.gate)
        #expect(again == nil)
        #expect(rig.script.methods == [RPCMethods.IdentityImport.name])
    }

    /// A first launch that fails writes no marker, shows no notice (there is no cut-over
    /// result) and runs again at the next launch.
    @Test func aFailedFirstLaunchRunsAgain() async throws {
        let rig = try await Rig()
        defer { rig.tearDown() }
        rig.script.failures[RPCMethods.IdentityImport.name] = .unavailable

        let failed = await EngineLaunch.launch(rig.environment(), conditions: CutOverLaunchTests.release, gate: rig.gate)
        #expect(failed?.firstLaunch?.succeeded == false)
        #expect(failed?.cutOver == nil)
        #expect(!EngineLaunch.isDone(in: rig.defaults))
        #expect(rig.script.tcp == .awaitingIdentity)

        rig.script.failures = [:]
        let retried = await EngineLaunch.launch(rig.environment(), conditions: CutOverLaunchTests.release, gate: rig.gate)
        #expect(retried?.firstLaunch?.succeeded == true)
        #expect(EngineLaunch.isDone(in: rig.defaults))
        #expect(rig.asks.cutOverEngine == 0)
    }

    /// The traces of the old app, each enough on its own for the cut-over to run.
    enum Trace: CaseIterable, Sendable {
        case projects, sessions, identity, trustedDevices, journal
    }

    @Test(arguments: Trace.allCases)
    func anyTraceOfTheOldAppRunsTheCutOver(_ trace: Trace) async throws {
        let rig = try await Rig()
        defer { rig.tearDown() }
        var identity = TraceIdentity()
        switch trace {
        case .projects: rig.defaults.set(Data("[]".utf8), forKey: SessionStore.projectsDefaultsKey)
        case .sessions: rig.defaults.set(Data("[]".utf8), forKey: SessionStore.sessionsDefaultsKey)
        case .identity: identity.hasIdentity = true
        case .trustedDevices: identity.devices = Data("[]".utf8)
        case .journal: try CutOverJournal(folder: rig.stateFolder).begin()
        }
        let environment = rig.environment(identity: identity)
        #expect(CutOverLaunch.oldAppIsPresent(environment.cutOver))
        #expect(EngineLaunch.decide(environment, conditions: CutOverLaunchTests.release) == .cutOver)

        let outcome = await EngineLaunch.launch(environment, conditions: CutOverLaunchTests.release, gate: rig.gate)
        #expect(outcome?.cutOver != nil)
        #expect(outcome?.firstLaunch == nil)
        #expect(rig.asks.cutOverEngine == 1)
        // An attempt past its first step has nothing left to import.
        let first = trace == .journal ? RPCMethods.IdentityImport.name : RPCMethods.SessionList.name
        #expect(rig.script.methods.first == first)
    }
}
