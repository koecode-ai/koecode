// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import Foundation
import Testing
@testable import KoeCode

/// The launch's decision (`EngineLaunch`) on a Mac where the old app ran, and the cut-over's
/// gate: when the cut-over runs and the launches it holds back. The first launch of a fresh
/// install is `EngineLaunchTests`; the cut-over scenarios check the same against the harness
/// engine.
@MainActor
@Suite("Cut-over launch", .serialized)
struct CutOverLaunchTests {
    private func suite() -> UserDefaults {
        let name = "ai.koecode.tests.cutover-launch.\(UUID().uuidString)"
        let defaults = UserDefaults(suiteName: name)!
        defaults.removePersistentDomain(forName: name)
        return defaults
    }

    static let debug = EngineLaunch.Conditions(isReleaseBuild: false, isTestHost: false)
    static let release = EngineLaunch.Conditions(isReleaseBuild: true, isTestHost: false)

    /// The decision on a Mac where the old app ran.
    private func decide(_ defaults: UserDefaults, _ conditions: EngineLaunch.Conditions) -> EngineLaunch.Decision {
        EngineLaunch.decide(defaults: defaults, conditions: conditions, oldAppIsPresent: { true })
    }

    // MARK: When it runs

    private static let testHosts = [EngineLaunch.Conditions(isReleaseBuild: false, isTestHost: true),
                                    EngineLaunch.Conditions(isReleaseBuild: true, isTestHost: true)]

    /// A Mac coming from the old version, without the marker, runs the cut-over in Release and
    /// in Debug without any setting.
    @Test func aNewLaunchRunsInReleaseAndInDebug() {
        let defaults = suite()
        #expect(decide(defaults, Self.release) == .cutOver)
        #expect(decide(defaults, Self.debug) == .cutOver)
    }

    /// With the marker nothing runs, in any build, with the old app or without it, and
    /// whatever the hidden setting says.
    @Test func aDoneCutOverNeverRunsAgain() {
        let defaults = suite()
        EngineLaunch.markDone(in: defaults)
        for disabled in [false, true] {
            defaults.set(disabled, forKey: CutOverLaunch.disableKey)
            for conditions in [Self.release, Self.debug] + Self.testHosts {
                for oldApp in [false, true] {
                    #expect(EngineLaunch.decide(defaults: defaults, conditions: conditions,
                                                oldAppIsPresent: { oldApp }) == .alreadyDone,
                            "\(conditions), disabled \(disabled), old app \(oldApp)")
                }
            }
        }
    }

    /// The marker keeps the key the old version wrote.
    @Test func theMarkerKeepsItsKey() {
        #expect(EngineLaunch.markerKey == "engineCutOverCompleted")
        let defaults = suite()
        defaults.set(true, forKey: "engineCutOverCompleted")
        #expect(EngineLaunch.isDone(in: defaults))
    }

    /// The test host's own launch runs nothing without the marker.
    @Test func theTestHostRunsNothing() {
        let defaults = suite()
        for conditions in Self.testHosts {
            #expect(decide(defaults, conditions) == .testHost)
        }
        defaults.set(true, forKey: CutOverLaunch.disableKey)
        #expect(decide(defaults, Self.testHosts[0]) == .testHost)
    }

    /// The hidden setting keeps a Debug build from running the cut-over (it opens on the
    /// engine without the old data); a Release build ignores it. Without the old app it changes
    /// nothing: the first launch runs.
    @Test func theHiddenSettingDisablesOnlyDebug() {
        let defaults = suite()
        defaults.set(true, forKey: CutOverLaunch.disableKey)
        #expect(decide(defaults, Self.debug) == .cutOverDisabled)
        #expect(decide(defaults, Self.release) == .cutOver)
        #expect(EngineLaunch.decide(defaults: defaults, conditions: Self.debug, oldAppIsPresent: { false }) == .firstLaunch)

        defaults.set(false, forKey: CutOverLaunch.disableKey)
        #expect(decide(defaults, Self.debug) == .cutOver)
    }

    /// The old request key no longer changes any decision.
    @Test func theOldRequestKeyChangesNothing() {
        let defaults = suite()
        // Spelled in two so that a search for the old key finds no trace of it.
        let oldRequestKey = "engine" + "CutOverRequested"
        defaults.set(true, forKey: oldRequestKey)
        #expect(decide(defaults, Self.debug) == .cutOver)
        defaults.set(false, forKey: oldRequestKey)
        #expect(decide(defaults, Self.debug) == .cutOver)
        #expect(decide(defaults, Self.release) == .cutOver)
    }

    @Test func theAppsOwnLaunchUnderTheTestHostNeverRuns() {
        #expect(EngineLaunch.Conditions.thisProcess.isTestHost)
        #expect(decide(suite(), .thisProcess) == .testHost)
    }

    @Test func disabledOrWithTheMarkerNothingIsAsked() async {
        let probe = Probe()
        let defaults = suite()
        Probe.seedOldApp(in: defaults)
        defaults.set(true, forKey: CutOverLaunch.disableKey)
        let gate = CutOverGate()
        #expect(await EngineLaunch.launch(probe.environment(defaults), conditions: Self.debug, gate: gate) == nil)
        #expect(probe.engineAsked == 0)

        EngineLaunch.markDone(in: defaults)
        #expect(await EngineLaunch.launch(probe.environment(defaults), conditions: Self.release, gate: gate) == nil)
        #expect(probe.engineAsked == 0)
        #expect(probe.firstLaunchEngineAsked == 0)
        #expect(!gate.isRunning)
    }

    @Test func aRunHoldsTheGateUntilItEnds() async {
        let probe = Probe()
        let gate = CutOverGate()
        let defaults = suite()
        Probe.seedOldApp(in: defaults)
        probe.onEngine = { #expect(gate.isRunning) }
        let result = await EngineLaunch.launch(probe.environment(defaults), conditions: Self.release, gate: gate)?.cutOver
        #expect(probe.engineAsked == 1)
        #expect(probe.firstLaunchEngineAsked == 0)
        // The probe's engine fails step 1: nothing after it, no marker.
        #expect(result?.failure?.step == .legacyImport)
        #expect(!EngineLaunch.isDone(in: defaults))
        #expect(!gate.isRunning)
    }

    // MARK: Launches asked meanwhile

    @Test func launchesAskedDuringTheCutOverWaitAndGoOnAfterIt() async {
        let gate = CutOverGate()
        var launched: [String] = []
        #expect(!gate.deferWhileRunning("before") { launched.append("before") })

        gate.begin()
        #expect(gate.deferWhileRunning("a") { launched.append("a") })
        #expect(gate.deferWhileRunning("b") { launched.append("b") })
        await Task.yield()
        #expect(launched.isEmpty)

        gate.end()
        for _ in 0..<20 where launched.count < 2 { await Task.yield() }
        #expect(Set(launched) == ["a", "b"])
        await gate.waitUntilDone()
    }

    @Test func sessionManagerHoldsLaunchesBehindTheGate() async throws {
        // The manager reads and saves the standard store.
        try TestHostIsolation.require()
        // Koe of the app on `.engine`: once resumed, the launch returns without starting
        // anything, so the test never runs an agent.
        let manager = MacOpenPanels()
        let gate = CutOverGate()
        manager.actions.cutOverGate = gate
        gate.begin()
        var config = SessionSnapshot.create(workingDirectory: FileManager.default.temporaryDirectory,
                                            type: .agent, customName: "held")
        config.isOrchestrator = true
        manager.launchSession(config)
        manager.actions.createSession(config: config)
        for _ in 0..<20 where gate.waitingCount < 2 { await Task.yield() }
        #expect(gate.waitingCount == 2)
        #expect(manager.mounted.isEmpty)

        gate.end()
        for _ in 0..<20 { await Task.yield() }
        #expect(gate.waitingCount == 0)
        #expect(manager.mounted.isEmpty)
    }

    // MARK: The hidden setting and the log

    /// No view or menu shows or changes the hidden setting: its key appears in the app's
    /// sources only where `CutOverLaunch` reads it.
    @Test func onlyTheLaunchReadsTheHiddenSetting() throws {
        let app = URL(fileURLWithPath: #filePath).deletingLastPathComponent().deletingLastPathComponent()
        let allowed = "macOS/Engine/CutOver/CutOverLaunch.swift"
        var offenders: [String] = []
        var readers: [String] = []
        for folder in ["macOS", "Shared", "iOS", "watchOS"] {
            let root = app.appendingPathComponent(folder)
            guard let files = FileManager.default.enumerator(at: root, includingPropertiesForKeys: nil) else { continue }
            for case let url as URL in files where ["swift", "plist", "strings", "xib", "storyboard"].contains(url.pathExtension) {
                let relative = String(url.path.dropFirst(app.path.count + 1))
                let source = try String(contentsOf: url, encoding: .utf8)
                guard source.contains(CutOverLaunch.disableKey) || source.contains("CutOverLaunch.disableKey") else { continue }
                if relative == allowed { readers.append(relative) } else { offenders.append(relative) }
            }
        }
        #expect(readers == [allowed])
        #expect(offenders.isEmpty, "the hidden setting is used in \(offenders)")
    }

    /// The log's account of a run has one line per step with its outcome and one on
    /// the keychain key, whether it ended well or not.
    @Test func theLogHasALinePerStepAndOneOnTheKey() {
        var done = CutOverResult()
        done.completed = CutOverStep.allCases
        done.hadIdentity = true
        done.keyExported = true
        #expect(done.summary.map(\.text) == [
            "Cut-over step 1 legacy.import: done",
            "Cut-over step 2 identity.import: done",
            "Cut-over step 3 koe.ensure: done",
            "Cut-over step 4 hand-over: done",
            "Cut-over step 5 marker: done",
            "Cut-over keychain key: exported from the keychain; the engine has the app's identity and its devices",
        ])
        #expect(done.summary.allSatisfy { !$0.isProblem })

        var failed = CutOverResult()
        failed.completed = [.legacyImport, .identity]
        failed.failure = CutOverFailure(step: .koe, reason: "koe.ensure gave conflict")
        failed.hadIdentity = true
        failed.keyExported = false
        failed.keyExportProblem = "errSecInteractionNotAllowed"
        let lines = failed.summary
        #expect(lines.count == CutOverStep.allCases.count + 1)
        #expect(lines[2] == .init(text: "Cut-over step 3 koe.ensure: failed: koe.ensure gave conflict", isProblem: true))
        #expect(lines[3].text == "Cut-over step 4 hand-over: not run")
        #expect(lines[4].text == "Cut-over step 5 marker: not run")
        #expect(lines[5].isProblem)
        #expect(lines[5].text.contains("could not be exported from the keychain (errSecInteractionNotAllowed)"))

        var noEngine = CutOverResult()
        noEngine.failure = CutOverFailure(step: .legacyImport, reason: "no engine")
        #expect(noEngine.summary.first?.text == "Cut-over step 1 legacy.import: failed: no engine")
        #expect(noEngine.summary.last?.text == "Cut-over keychain key: not tried: step 2 did not run")

        var cut = CutOverResult()
        cut.completed = [.legacyImport]
        cut.abandoned = true
        cut.abandonedAt = .identity
        cut.hadIdentity = false
        cut.keyExported = false
        #expect(cut.summary[1].text == "Cut-over step 2 identity.import: cut short")
        #expect(cut.summary.last?.text == "Cut-over keychain key: none: the app had no identity, a new one went to the engine")
    }

    @Test func aRunThatFailsLogsItsSummaryToo() async {
        let probe = Probe()
        let defaults = suite()
        Probe.seedOldApp(in: defaults)
        let result = await EngineLaunch.launch(probe.environment(defaults), conditions: Self.release,
                                               gate: CutOverGate())?.cutOver
        let summary = result?.summary.map(\.text) ?? []
        #expect(summary.first?.hasPrefix("Cut-over step 1 legacy.import: failed: ") == true)
        #expect(summary.dropFirst().prefix(4).allSatisfy { $0.hasSuffix(": not run") })
    }

    // MARK: Helpers

    /// An environment whose engines cannot be reached: it counts the asks, the cut-over's and
    /// the first launch's apart.
    @MainActor
    final class Probe {
        var engineAsked = 0
        var firstLaunchEngineAsked = 0
        var onEngine: () -> Void = {}
        /// Never created: nothing of the probe's runs gets past step 1.
        let stateFolder = FileManager.default.temporaryDirectory
            .appendingPathComponent("cutover-launch-state-\(UUID().uuidString)", isDirectory: true)

        /// What the old app leaves in the defaults: its (here empty) list of sessions.
        static func seedOldApp(in defaults: UserDefaults) {
            defaults.set(Data("[]".utf8), forKey: SessionStore.sessionsDefaultsKey)
        }

        func environment(_ defaults: UserDefaults) -> EngineLaunchEnvironment {
            EngineLaunchEnvironment(
                firstLaunch: EngineFirstLaunchEnvironment(
                    engine: { [self] in
                        firstLaunchEngineAsked += 1
                        throw EngineServiceError.shutDown
                    },
                    defaults: defaults,
                    commonName: "KoeCode-test"),
                cutOver: cutOverEnvironment(defaults))
        }

        func cutOverEnvironment(_ defaults: UserDefaults) -> CutOverEnvironment {
            CutOverEnvironment(
                engine: { [self] in
                    engineAsked += 1
                    onEngine()
                    throw EngineServiceError.shutDown
                },
                defaults: defaults,
                identity: NoIdentity(),
                stateFolder: stateFolder,
                ensureKoe: {})
        }
    }

    @MainActor
    struct NoIdentity: CutOverIdentitySource {
        var hasIdentity: Bool { false }
        func exportIdentity() -> CertificateService.IdentityExport { .none }
        func trustedDevicesFile() throws -> Data? { nil }
        var freshIdentityCommonName: String { "KoeCode-test" }
    }
}
