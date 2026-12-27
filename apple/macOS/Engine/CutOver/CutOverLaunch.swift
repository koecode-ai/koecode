// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import Foundation
import os

/// Holds back every session launch while the cut-over runs: a launch asked meanwhile
/// (by the user, by Koe, by a notification) waits for it to end and then goes on on the engine,
/// with what the cut-over imported.
@MainActor
final class CutOverGate {
    static let shared = CutOverGate()

    private(set) var isRunning = false
    private var waiters: [CheckedContinuation<Void, Never>] = []

    /// The launches waiting for the cut-over to end.
    var waitingCount: Int { waiters.count }

    init() {}

    func begin() {
        isRunning = true
    }

    func end() {
        isRunning = false
        let waiting = waiters
        waiters = []
        for waiter in waiting { waiter.resume() }
    }

    /// Returns at once without a cut-over running, otherwise once it ended.
    func waitUntilDone() async {
        guard isRunning else { return }
        await withCheckedContinuation { waiters.append($0) }
    }

    /// With a cut-over running, `launch` runs once it ended and this returns true; without
    /// one it returns false and the caller launches now.
    func deferWhileRunning(_ what: String, _ launch: @escaping @MainActor () -> Void) -> Bool {
        guard isRunning else { return false }
        Logger.cutOver.info("Cut-over running: \(what, privacy: .public) waits for it to end")
        Task { @MainActor in
            await self.waitUntilDone()
            launch()
        }
        return true
    }
}

/// The cut-over's part of the launch (`EngineLaunch`): whether the old app ran on this Mac,
/// its hidden development setting, and the run itself, holding every session launch until it
/// ends.
@MainActor
enum CutOverLaunch {
    /// The hidden development setting: keeps a Debug build from running the cut-over, for a
    /// developer with data not to hand over yet. A Release build ignores it. No view or menu
    /// reads or writes it; only `defaults write ai.koecode.mac engineCutOverDisabled -bool YES`.
    static let disableKey = "engineCutOverDisabled"

    static func isDisabled(in defaults: UserDefaults, conditions: EngineLaunch.Conditions) -> Bool {
        !conditions.isReleaseBuild && defaults.bool(forKey: disableKey)
    }

    /// Whether the version before the engine ran on this Mac: its project or session list in
    /// the defaults, its identity in the keychain, its `trusted_devices.json`, or the journal of
    /// an attempt cut short. The new app writes none of them, so once found they stay until the
    /// cut-over writes the marker.
    static func oldAppIsPresent(_ environment: CutOverEnvironment) -> Bool {
        let defaults = environment.defaults
        return defaults.object(forKey: SessionStore.projectsDefaultsKey) != nil
            || defaults.object(forKey: SessionStore.sessionsDefaultsKey) != nil
            || environment.identity.hasIdentity
            || ((try? environment.identity.trustedDevicesFile()) ?? nil) != nil
            || CutOverJournal(folder: environment.stateFolder).isPending
    }

    /// Runs the cut-over, holding every session launch until it ends.
    static func run(_ environment: CutOverEnvironment, conditions: EngineLaunch.Conditions,
                    gate: CutOverGate) async -> CutOverResult {
        let build = conditions.isReleaseBuild ? "Release" : "Debug"
        Logger.cutOver.notice("Cut-over: runs at this launch (\(build, privacy: .public) build, no marker)")
        gate.begin()
        defer { gate.end() }
        return await CutOverService(environment: environment).run()
    }

    /// The app's own wiring: its engine, the standard suite and the keychain's identity.
    static func environment(_ services: MacOSServices,
                            engine: @escaping () async throws -> EngineClient) -> CutOverEnvironment {
        CutOverEnvironment(
            engine: engine,
            defaults: .standard,
            identity: KeychainCutOverIdentitySource(certificates: services.shared.certificateService,
                                                    appDataFolder: appDataFolder),
            stateFolder: stateFolder,
            ensureKoe: { [weak openPanels = services.openPanels] in
                guard let openPanels else { throw EngineRPCError.notConnected }
                try await openPanels.ensureEngineKoe()
            })
    }

    /// `~/Library/Application Support/KoeCode`, where `trusted_devices.json` lives.
    static var appDataFolder: URL {
        FileManager.default.urls(for: .applicationSupportDirectory, in: .userDomainMask)[0]
            .appendingPathComponent("KoeCode", isDirectory: true)
    }

    /// The cut-over's own folder in the app's data folder (`CutOverJournal`).
    static var stateFolder: URL {
        appDataFolder.appendingPathComponent("CutOver", isDirectory: true)
    }
}
