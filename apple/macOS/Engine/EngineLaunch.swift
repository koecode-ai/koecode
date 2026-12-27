// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import Foundation
import os

/// Everything the launch can run, injected: the first launch's and the cut-over's own.
@MainActor
struct EngineLaunchEnvironment {
    var firstLaunch: EngineFirstLaunchEnvironment
    var cutOver: CutOverEnvironment
}

/// What the app's launch does with its engine before any session is restored: once, it gives
/// the engine its identity. On a fresh install that is the first launch (`EngineFirstLaunch`);
/// on a Mac where the version before the engine ran, the cut-over (`CutOver/`), which also
/// moves that version's data. The app calls it in `KoeCodeApp.init`; the tests call the same
/// `launch` with everything injected.
///
/// The cut-over's part is the `.cutOver` branch and the question «did the old app run here?»
/// (`CutOverLaunch.oldAppIsPresent`): retiring the cut-over leaves the first launch alone.
@MainActor
enum EngineLaunch {
    /// The marker: `true` once the engine has the app's identity, from the first launch or
    /// from the cut-over. Nothing of either runs again then. Both share the key.
    static let markerKey = "engineCutOverCompleted"

    static func isDone(in defaults: UserDefaults) -> Bool {
        defaults.bool(forKey: markerKey)
    }

    static func markDone(in defaults: UserDefaults) {
        defaults.set(true, forKey: markerKey)
    }

    /// What decides what runs, besides the defaults.
    struct Conditions: Sendable, Equatable {
        /// A Release build: nothing can keep it from running the cut-over.
        var isReleaseBuild: Bool
        /// The process hosts the unit tests: the app's own launch never runs anything there.
        var isTestHost: Bool

        static var thisProcess: Conditions {
            #if DEBUG
            Conditions(isReleaseBuild: false, isTestHost: TestHost.isActive)
            #else
            Conditions(isReleaseBuild: true, isTestHost: TestHost.isActive)
            #endif
        }
    }

    enum Decision: Sendable, Equatable {
        /// The marker is there: nothing runs again.
        case alreadyDone
        /// The test host's own launch.
        case testHost
        /// No old app on this Mac: only the engine's identity.
        case firstLaunch
        /// The old app ran here: the cut-over, also over an attempt an earlier launch cut short
        /// or that failed.
        case cutOver
        /// The old app ran here but a Debug build has the cut-over's hidden setting
        /// (`CutOverLaunch.isDisabled`): the app opens on the engine without its data.
        case cutOverDisabled
    }

    /// `oldAppIsPresent` is asked only when the marker is missing outside the test host.
    static func decide(defaults: UserDefaults, conditions: Conditions,
                       oldAppIsPresent: () -> Bool) -> Decision {
        if isDone(in: defaults) { return .alreadyDone }
        if conditions.isTestHost { return .testHost }
        guard oldAppIsPresent() else { return .firstLaunch }
        if CutOverLaunch.isDisabled(in: defaults, conditions: conditions) { return .cutOverDisabled }
        return .cutOver
    }

    static func decide(_ environment: EngineLaunchEnvironment, conditions: Conditions) -> Decision {
        decide(defaults: environment.firstLaunch.defaults, conditions: conditions) {
            CutOverLaunch.oldAppIsPresent(environment.cutOver)
        }
    }

    /// What a launch ran.
    enum Outcome: Sendable {
        case firstLaunch(EngineFirstLaunchResult)
        case cutOver(CutOverResult)

        var cutOver: CutOverResult? {
            if case .cutOver(let result) = self { return result }
            return nil
        }

        var firstLaunch: EngineFirstLaunchResult? {
            if case .firstLaunch(let result) = self { return result }
            return nil
        }
    }

    /// The decision for the app's own launch, taken synchronously in `KoeCodeApp.init`: with
    /// a cut-over to run, the gate holds back session launches from that moment, before the
    /// launch task gets to run. The first launch holds nothing back: a fresh install has no
    /// session to restore.
    @discardableResult
    static func holdLaunchesAtAppLaunch(_ services: MacOSServices, gate: CutOverGate? = nil) -> Decision {
        let gate = gate ?? .shared
        let decision = decide(environment(services), conditions: .thisProcess)
        if decision == .cutOver { gate.begin() }
        return decision
    }

    /// Runs what `decide` says. Returns what ran, or nil when nothing did.
    @discardableResult
    static func launch(_ environment: EngineLaunchEnvironment, conditions: Conditions,
                       gate: CutOverGate? = nil) async -> Outcome? {
        let gate = gate ?? .shared
        let decision = decide(environment, conditions: conditions)
        switch decision {
        case .alreadyDone, .testHost, .cutOverDisabled:
            gate.end()
            Logger.engine.info("Launch: nothing to give the engine (\(String(describing: decision), privacy: .public))")
            return nil
        case .firstLaunch:
            gate.end()
            Logger.engine.notice("Launch: first launch, no old app on this Mac")
            return .firstLaunch(await EngineFirstLaunch.run(environment.firstLaunch))
        case .cutOver:
            return .cutOver(await CutOverLaunch.run(environment.cutOver, conditions: conditions, gate: gate))
        }
    }

    /// The app's own wiring. Under the test host nothing runs.
    static func atAppLaunch(_ services: MacOSServices, gate: CutOverGate? = nil) async -> Outcome? {
        await launch(environment(services), conditions: .thisProcess, gate: gate)
    }

    /// The app's engine, the standard suite, the keychain's identity and «Koe on the engine».
    static func environment(_ services: MacOSServices) -> EngineLaunchEnvironment {
        let engine: () async throws -> EngineClient = { [weak engineService = services.engineService] in
            guard let engineService else { throw EngineServiceError.shutDown }
            return try await engineService.engine()
        }
        return EngineLaunchEnvironment(
            firstLaunch: EngineFirstLaunchEnvironment(engine: engine, defaults: .standard,
                                                      commonName: "KoeCode-\(MacComputerName.current)"),
            cutOver: CutOverLaunch.environment(services, engine: engine))
    }
}
