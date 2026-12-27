// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import Foundation
import KoeWire
import SystemConfiguration

/// Everything `EngineService` needs that a test may replace: the binary,
/// where the engine keeps its data and socket, the child's environment, the app's protocol
/// range, the bundle's engine version and the agent. `forApp()` gives the app's own.
nonisolated struct EngineServiceConfiguration: Sendable {
    nonisolated struct Timing: Sendable, Equatable {
        /// How long to wait for the launchd service to accept connections.
        var readyTimeout: Duration = .seconds(15)
        /// A child that exits non-zero this many times in a row is not started again.
        /// A failure only counts as «in a row» when the child before it lived less than
        /// `stableUptime`: an engine that crashes right after the app connects still stops.
        var maxConsecutiveFailures = 5
        var stableUptime: Duration = .seconds(30)
        /// How often the socket is tried while a child gets ready.
        var readyPollInterval: Duration = .milliseconds(25)
        /// The wait before relaunching after a failure: doubling from the first to the cap.
        var relaunchInitialDelay: Duration = .milliseconds(250)
        var relaunchMaxDelay: Duration = .seconds(4)
        /// How long a SIGTERM'd child has before SIGKILL.
        var terminateGrace: Duration = .seconds(5)
        /// How long an engine that accepted `engine.shutdown` has to close (its own limit is 9 s).
        var stopTimeout: Duration = .seconds(15)

        init() {}

        /// The wait before relaunch `failure` (1 for the first failure in a row).
        func relaunchDelay(failure: Int) -> Duration {
            let doublings = max(0, min(failure - 1, 20))
            return min(relaunchInitialDelay * (1 << doublings), relaunchMaxDelay)
        }
    }

    /// Where the bundle's engine version comes from.
    nonisolated enum BundleVersion: Sendable, Equatable {
        /// The first line of `<binary> version` (`koecode <version> (…)`).
        case probe
        case fixed(String)
    }

    /// The `koecode` binary the child runs, and whose version is the bundle's.
    var binary: URL
    /// The engine's data folder when it is not its default (tests): passed as `--data-dir`.
    /// Without it the child runs on the engine's default, like the agent, so the engine
    /// finds the app's data to import (`--data-dir` would hide it).
    var dataDirOverride: URL?
    /// The socket when it is not `<data dir>/engine.sock` (tests): passed as `--socket`.
    var socketOverride: String?
    /// The engine's deferred TCP address (`--handover-listen`) when it is not the engine's
    /// default, `:8765` (tests give `127.0.0.1:<free port>`). The engine listens there only
    /// once the app handed over its identity, and only while the user's setting of
    /// connections from the local network is on: the app forces no port.
    var handoverListen: String?
    /// The child's whole environment; nil: the app's own, without what would leak from a
    /// shell the app was started from (`childEnvironment(from:)`).
    var environment: [String: String]?
    /// No engine is brought up nor adopted: `EngineService.engine()` refuses. The app's own
    /// configuration under the test host, whose default socket is the developer's engine.
    var refusesEngine = false
    /// The protocol lines the app speaks; injectable so a test can make them not overlap.
    var protocolRange: EngineProtocolRange = .current
    var bundleVersion: BundleVersion = .probe
    var agent: any EngineAgentRegistering
    /// Sent in `hello` (`kind = mac_app`).
    var client: ClientInfo
    var timing = Timing()
    var clientTiming = EngineClientConfiguration.Timing()
    /// The service's client writes it (the app passes `EngineClientPulse.app`, which the health
    /// monitor watches).
    var clientPulse: EngineClientPulse?
    /// Sees every rpc the service's connection sends (the tests count `restart_when_idle`).
    var rpcObserver: EngineRPCObserver?

    init(binary: URL, dataDirOverride: URL? = nil, socketOverride: String? = nil,
         handoverListen: String? = nil,
         environment: [String: String]? = nil, protocolRange: EngineProtocolRange = .current,
         bundleVersion: BundleVersion = .probe, agent: any EngineAgentRegistering,
         client: ClientInfo = EngineServiceConfiguration.appClient(), timing: Timing = Timing(),
         clientTiming: EngineClientConfiguration.Timing = .init(),
         clientPulse: EngineClientPulse? = nil,
         rpcObserver: EngineRPCObserver? = nil) {
        self.binary = binary
        self.dataDirOverride = dataDirOverride
        self.socketOverride = socketOverride
        self.handoverListen = handoverListen
        self.environment = environment
        self.protocolRange = protocolRange
        self.bundleVersion = bundleVersion
        self.agent = agent
        self.client = client
        self.timing = timing
        self.clientTiming = clientTiming
        self.clientPulse = clientPulse
        self.rpcObserver = rpcObserver
    }

    // MARK: Derived paths

    /// The engine's default data folder on macOS (daemon `platform.DefaultDirs`).
    static var defaultDataDir: URL {
        FileManager.default.homeDirectoryForCurrentUser
            .appendingPathComponent("Library/Application Support/KoeCode/engine", isDirectory: true)
    }

    static let socketName = "engine.sock"

    var dataDir: URL { dataDirOverride ?? Self.defaultDataDir }
    var socketPath: String { socketOverride ?? dataDir.appendingPathComponent(Self.socketName).path }
    /// The engine's own structured log (daemon `openEngineLog`): what the error state points at.
    var engineLogURL: URL { dataDir.appendingPathComponent("logs/engine.log") }
    /// Where a child's stdout and stderr go (a panic, a flag error before the log opens).
    var childOutputURL: URL { dataDir.appendingPathComponent("logs/engine-child.log") }

    /// `serve` as the agent's plist runs it, plus the overrides. No `--listen`: until the
    /// cut-over hands over the identity the engine has no TCP, and its port may be the old app's;
    /// after it, the engine's setting of connections from the local network decides.
    var childArguments: [String] {
        var arguments = ["serve", "--embedded"]
        if let handoverListen { arguments += ["--handover-listen", handoverListen] }
        if let dataDirOverride { arguments += ["--data-dir", dataDirOverride.path] }
        if let socketOverride { arguments += ["--socket", socketOverride] }
        return arguments
    }

    var childEnvironment: [String: String] {
        environment ?? Self.childEnvironment(from: ProcessInfo.processInfo.environment)
    }

    /// The app's environment for the child, without the variables of a Claude Code or KoeCode
    /// session the app may have been started from (they would point the engine at another
    /// folder or session) nor XCTest's.
    static func childEnvironment(from environment: [String: String]) -> [String: String] {
        environment.filter { key, _ in
            !(key.hasPrefix("KOECODE_") || key.hasPrefix("CLAUDE_") || key == "CLAUDECODE"
              || key.hasPrefix("XCTest") || key.hasPrefix("DYLD_") || key.hasPrefix("__XPC_"))
        }
    }

    // MARK: The app's configuration

    /// The engine inside this app's bundle: `Contents/Helpers/koecode`.
    static var bundledBinary: URL {
        Bundle.main.bundleURL.appendingPathComponent("Contents/Helpers/koecode")
    }

    static func appClient() -> ClientInfo {
        let info = Bundle.main.infoDictionary
        let version = (info?["CFBundleShortVersionString"] as? String) ?? "?"
        let build = (info?["CFBundleVersion"] as? String).map { "-b\($0)" } ?? ""
        // Not Host.current().localizedName: its reverse DNS lookup can block.
        let name = (SCDynamicStoreCopyComputerName(nil, nil) as String?).flatMap { $0.isEmpty ? nil : $0 } ?? "Mac"
        return ClientInfo(kind: .macApp, deviceName: name,
                          appVersion: version + build,
                          osVersion: ProcessInfo.processInfo.operatingSystemVersionString)
    }

    /// The app's own: the bundle's binary on the engine's default folder and socket, and the
    /// real agent (the absent one under the test host).
    @MainActor
    static func forApp() -> EngineServiceConfiguration {
        var configuration = EngineServiceConfiguration(binary: bundledBinary, agent: EngineAgents.forThisProcess(),
                                                       clientPulse: .app)
        // The services a test builds must never reach, or restart, the engine of the Mac they run on.
        configuration.refusesEngine = TestHost.isActive
        return configuration
    }
}
