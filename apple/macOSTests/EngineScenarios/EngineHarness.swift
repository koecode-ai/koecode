// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import Foundation
import XCTest

/// A child `koecode serve --embedded` for one test, in a temporary folder of its own:
/// its own data dir, socket, HOME, TMPDIR and app data, an environment built from scratch and,
/// when the oracle gives one, the fake claude first on its PATH (else, for a test that asks for
/// it, a stand-in: `Options.standInClaude`). It never reads nor touches the
/// user's KoeCode, engine or data, and it speaks no KoeWire: readiness is the socket accepting a
/// connection (the client core does the rest).
///
/// Usage: `let engine = try EngineHarness.start(EngineHarness.Options(), for: self)`. The test
/// case's teardown stops it and removes its folder whether the test passed or not.
final class EngineHarness {
    // MARK: Configuration

    /// What the oracle (`scripts/engine-scenarios.sh`) hands the test process. xcodebuild passes
    /// `TEST_RUNNER_<NAME>` to the tests as `<NAME>`.
    struct Configuration {
        /// `KOE_ORACLE=1`: running under the oracle, where a missing requirement fails.
        let isOracle: Bool
        /// The engine binary: `KOE_ENGINE_BIN`, or the test host's own `Contents/Helpers/koecode`,
        /// a release build without `koecode_testapp`.
        let engineBinary: URL
        /// `KOE_ENGINE_TESTAPP=1`: the binary was built with `koecode_testapp`, so the test
        /// host is `mac_app` to it; otherwise it is `cli`.
        let engineIsTestApp: Bool
        /// `KOE_FAKECLAUDE_DIR`: the folder with the fake claude, named `claude`.
        let fakeClaudeDir: URL?
        /// `KOE_ORACLE_RUN`: the oracle run's token, in every child's environment, so the
        /// oracle can find anything a killed test process left behind.
        let oracleRun: String?

        static let current = Configuration(environment: ProcessInfo.processInfo.environment)

        init(environment env: [String: String]) {
            func value(_ name: String) -> String? {
                let v = env[name] ?? env["TEST_RUNNER_" + name]
                return (v?.isEmpty ?? true) ? nil : v
            }
            isOracle = value("KOE_ORACLE") == "1"
            if let bin = value("KOE_ENGINE_BIN") {
                engineBinary = URL(fileURLWithPath: bin)
                engineIsTestApp = value("KOE_ENGINE_TESTAPP") == "1"
            } else {
                engineBinary = Bundle.main.bundleURL.appendingPathComponent("Contents/Helpers/koecode")
                engineIsTestApp = false
            }
            fakeClaudeDir = value("KOE_FAKECLAUDE_DIR").map { URL(fileURLWithPath: $0, isDirectory: true) }
            oracleRun = value("KOE_ORACLE_RUN")
        }

        /// Why the harness cannot run a test with these requirements, or nil when it can.
        func missing(fakeClaude: Bool = false, testAppEngine: Bool = false) -> String? {
            let fm = FileManager.default
            if !fm.isExecutableFile(atPath: engineBinary.path) {
                return "no engine binary at \(engineBinary.path) (KOE_ENGINE_BIN)"
            }
            if testAppEngine && !engineIsTestApp {
                return "the engine \(engineBinary.path) is not a koecode_testapp build: the test host "
                    + "\(Bundle.main.bundleIdentifier ?? "?") is cli to it (run scripts/engine-scenarios.sh)"
            }
            if fakeClaude {
                guard let dir = fakeClaudeDir else {
                    return "no fake claude (KOE_FAKECLAUDE_DIR is not set: run scripts/engine-scenarios.sh)"
                }
                let claude = dir.appendingPathComponent("claude")
                if !fm.isExecutableFile(atPath: claude.path) {
                    return "no fake claude at \(claude.path) (KOE_FAKECLAUDE_DIR)"
                }
            }
            return nil
        }
    }

    /// Outside the oracle a missing requirement skips the test; under the oracle it fails it
    /// (a test the oracle skips would hide a gap).
    static func require(fakeClaude: Bool = false, testAppEngine: Bool = false,
                        configuration: Configuration = .current) throws {
        guard let reason = configuration.missing(fakeClaude: fakeClaude, testAppEngine: testAppEngine) else {
            return
        }
        if configuration.isOracle {
            throw HarnessError.requirementMissing(reason)
        }
        throw XCTSkip(reason)
    }

    // MARK: Options

    struct Options {
        /// Listen on TCP at 127.0.0.1 on a free port (never 8765 nor every interface);
        /// `--listen none` otherwise.
        var listenTCP = false
        /// With `listenTCP`, whether `start` also waits for the port to accept. An engine that
        /// opens TCP only after `identity.import` needs it off; the test then
        /// imports and waits itself.
        var waitForTCP = true
        /// The engine as the app runs it: no `--listen`, and
        /// `--handover-listen 127.0.0.1:<free port>`, where it listens only while it holds an
        /// identity the app handed over. `port` is that address; `start` never waits for it.
        /// Overrides `listenTCP`.
        var handoverListen = false
        /// Connections from the local network, off by default in the engine: an engine with a
        /// port gets them on unless this says no.
        var localNetwork = true
        /// Remote access (Tailcat), on by default as in any engine. Off, the engine starts with
        /// the user's setting off (`remote.json`): without `listenTCP` no device can reach it.
        var remoteAccess = true
        /// The fake claude's script (JSON of the engine's `script` package), copied into the
        /// temporary folder and named by `FAKECLAUDE_SCRIPT`.
        var fakeClaudeScript: URL?
        /// A KoeCode App Support folder (Tasks, Knowledge, autonomy…), copied and named by
        /// `KOECODE_APP_DIR`. Without it, an empty folder.
        var appSupportFixture: URL?
        /// The app's preferences as a property list (XML or binary),
        /// copied and named by `KOECODE_APP_PREFS`.
        var appPreferencesFixture: URL?
        /// A `~/.claude.json`, copied into the temporary HOME.
        var claudeJSONFixture: URL?
        /// The test needs the fake claude (skip or fail without it, see `require`).
        var requiresFakeClaude = false
        /// The test needs a session to exist and nothing of its agent. Outside the oracle the
        /// engine finds no agent at all and creates no session (`session.create` is
        /// `unavailable`), so the harness puts a stand-in `claude` first on the PATH: it answers
        /// `--version` as a CLI the engine runs and fails on anything else, so the session is
        /// created and its agent ends at once. With the oracle's fake claude there is no
        /// stand-in: the session runs the fake.
        var standInClaude = false
        /// The test needs a `koecode_testapp` engine (the test host as `mac_app`).
        var requiresTestAppEngine = false
        /// More `serve` flags (e.g. `--debug`, `--name`).
        var extraArguments: [String] = []
        /// More variables for the child, given explicitly by the test (e.g. `FAKECLAUDE_MCP_FAIL`).
        var extraEnvironment: [String: String] = [:]
        /// How long `start` waits for the socket to accept.
        var startTimeout: TimeInterval = 15

        init() {}
    }

    enum HarnessError: Error, CustomStringConvertible {
        case requirementMissing(String)
        case setup(String)
        case notReady(String)
        case notRunning
        case timeout(String)

        var description: String {
            switch self {
            case .requirementMissing(let r): return "engine harness: \(r)"
            case .setup(let r): return "engine harness: \(r)"
            case .notReady(let r): return "engine harness: the engine did not get ready: \(r)"
            case .notRunning: return "engine harness: the engine is not running"
            case .timeout(let r): return "engine harness: \(r)"
            }
        }
    }

    enum ExitStatus: Equatable, CustomStringConvertible {
        case exited(Int32)
        case signaled(Int32)

        var description: String {
            switch self {
            case .exited(let code): return "exit \(code)"
            case .signaled(let sig): return "signal \(sig)"
            }
        }
    }

    // MARK: State

    let configuration: Configuration
    let options: Options
    /// The binary this engine runs (so a test knows which role the test host gets).
    let binary: URL
    /// The temporary folder of this engine; everything below lives in it.
    let root: URL
    let dataDir: URL
    let socketPath: String
    let home: URL
    let tmpDir: URL
    let appDir: URL
    let logURL: URL
    let appPreferencesPath: String?
    let fakeClaudeScriptPath: String?
    /// The fake claude's own logs (`FAKECLAUDE_LOG`, `FAKECLAUDE_MCP_CALLS`, `FAKECLAUDE_ARGS`).
    let fakeClaudeLogPath: String
    let fakeClaudeMCPCallsPath: String
    let fakeClaudeArgsPath: String
    /// Marks every process this engine and its descendants run (`KOE_HARNESS_RUN`), so the
    /// cleanup finds the ones that outlived it without matching any name.
    let runToken: String
    /// The child's whole environment, built here and never inherited.
    let environment: [String: String]

    /// The running engine's pid; 0 when there is none.
    private(set) var pid: pid_t = 0
    /// The TCP port when `listenTCP`, or the deferred address's with `handoverListen`.
    private(set) var port: Int?
    /// The `serve` arguments of the last start (binary path excluded).
    private(set) var arguments: [String] = []
    /// How the last engine exited, once it did.
    private(set) var lastExit: ExitStatus?
    /// Every pid this harness launched (engines across restarts).
    private(set) var launchedPids: [pid_t] = []
    private var logOffsetAtStart: UInt64 = 0
    private var defaultsSuites: [String] = []
    private var isShutDown = false
    private lazy var tracker = HarnessProcessTracker(file: root.appendingPathComponent(HarnessProcessTracker.fileName))

    // MARK: Lifecycle

    /// Creates the folder and starts the engine; `testCase`'s teardown shuts it down.
    static func start(_ options: Options = Options(), for testCase: XCTestCase,
                      configuration: Configuration = .current) throws -> EngineHarness {
        try require(fakeClaude: options.requiresFakeClaude, testAppEngine: options.requiresTestAppEngine,
                    configuration: configuration)
        let harness = try EngineHarness(options: options, configuration: configuration)
        testCase.addTeardownBlock { harness.shutDown() }
        try harness.start()
        return harness
    }

    /// Creates the temporary folder, copies the fixtures and builds the environment. The
    /// engine starts with `start()`; call `shutDown()` (or use `start(_:for:)`) when done.
    init(options: Options = Options(), configuration: Configuration = .current) throws {
        self.options = options
        self.configuration = configuration
        binary = configuration.engineBinary
        if let reason = configuration.missing() {
            throw HarnessError.requirementMissing(reason)
        }
        Self.sweepLeftoversOnce()

        // A short root under /tmp: sockaddr_un holds 104 bytes on macOS and
        // NSTemporaryDirectory() alone takes about 50.
        var template = Array("/tmp/koeh-XXXXXX".utf8CString)
        guard let made = mkdtemp(&template) else {
            throw HarnessError.setup("mkdtemp failed: \(String(cString: strerror(errno)))")
        }
        let rootPath = URL(fileURLWithPath: String(cString: made)).resolvingSymlinksInPath().path
        root = URL(fileURLWithPath: rootPath, isDirectory: true)
        dataDir = root.appendingPathComponent("data", isDirectory: true)
        socketPath = root.appendingPathComponent("s").path
        home = root.appendingPathComponent("home", isDirectory: true)
        tmpDir = root.appendingPathComponent("tmp", isDirectory: true)
        appDir = root.appendingPathComponent("app", isDirectory: true)
        logURL = root.appendingPathComponent("engine.log")
        fakeClaudeLogPath = root.appendingPathComponent("fakeclaude.log").path
        fakeClaudeMCPCallsPath = root.appendingPathComponent("fakeclaude-mcp-calls.jsonl").path
        fakeClaudeArgsPath = root.appendingPathComponent("fakeclaude-args.jsonl").path
        runToken = (configuration.oracleRun.map { $0 + "." } ?? "") + Self.ownerTag + "." + UUID().uuidString
        var standInClaudeDir: URL?

        do {
            // sun_path must hold the path and its terminating NUL.
            let maxSocket = MemoryLayout.size(ofValue: sockaddr_un().sun_path) - 1
            if socketPath.utf8.count > maxSocket {
                throw HarnessError.setup("socket path \(socketPath) is \(socketPath.utf8.count) bytes; "
                                         + "a Unix socket path holds at most \(maxSocket)")
            }

            let fm = FileManager.default
            for dir in [dataDir, home, tmpDir] {
                try fm.createDirectory(at: dir, withIntermediateDirectories: true)
            }
            if let fixture = options.appSupportFixture {
                try fm.copyItem(at: fixture, to: appDir)
            } else {
                try fm.createDirectory(at: appDir, withIntermediateDirectories: true)
            }
            if let prefs = options.appPreferencesFixture {
                let copy = root.appendingPathComponent("app-preferences.plist")
                try fm.copyItem(at: prefs, to: copy)
                appPreferencesPath = copy.path
            } else {
                appPreferencesPath = nil
            }
            if let script = options.fakeClaudeScript {
                let copy = root.appendingPathComponent("fakeclaude-script.json")
                try fm.copyItem(at: script, to: copy)
                fakeClaudeScriptPath = copy.path
            } else {
                fakeClaudeScriptPath = nil
            }
            if let claudeJSON = options.claudeJSONFixture {
                try fm.copyItem(at: claudeJSON, to: home.appendingPathComponent(".claude.json"))
            }
            if options.standInClaude, configuration.fakeClaudeDir == nil {
                standInClaudeDir = try Self.makeStandInClaude(in: root)
            }
            guard fm.createFile(atPath: logURL.path, contents: nil) else {
                throw HarnessError.setup("cannot create \(logURL.path)")
            }
            // Names the folder's owner, so a later harness removes it if this test process
            // dies without its teardown (a test cut by its time allowance).
            try Data(runToken.utf8).write(to: root.appendingPathComponent(Self.rootMarkerName))
        } catch {
            try? FileManager.default.removeItem(at: root)
            throw error
        }

        environment = Self.childEnvironment(
            home: home, tmpDir: tmpDir, appDir: appDir, fakeClaudeDir: configuration.fakeClaudeDir,
            standInClaudeDir: standInClaudeDir,
            appPreferencesPath: appPreferencesPath, fakeClaudeScriptPath: fakeClaudeScriptPath,
            fakeClaudeLogs: (fakeClaudeLogPath, fakeClaudeMCPCallsPath, fakeClaudeArgsPath),
            runToken: runToken, extra: options.extraEnvironment)
    }

    deinit {
        shutDown()
    }

    /// The system folders the child's PATH holds after the fake claude's.
    static let systemPath = ["/usr/bin", "/bin", "/usr/sbin", "/sbin"]

    /// The version the stand-in claude answers: above any minimum the engine asks of the CLI.
    static let standInClaudeVersion = "9999.0.0"

    /// Writes the stand-in claude (`Options.standInClaude`) in a folder of its own under `root`
    /// and returns that folder.
    static func makeStandInClaude(in root: URL) throws -> URL {
        let dir = root.appendingPathComponent("stand-in", isDirectory: true)
        try FileManager.default.createDirectory(at: dir, withIntermediateDirectories: true)
        let script = """
            #!/bin/sh
            if [ "$#" -eq 1 ] && [ "$1" = "--version" ]; then
                echo "\(standInClaudeVersion) (Claude Code)"
                exit 0
            fi
            exit 1

            """
        let file = dir.appendingPathComponent("claude")
        try Data(script.utf8).write(to: file)
        try FileManager.default.setAttributes([.posixPermissions: 0o755], ofItemAtPath: file.path)
        return dir
    }

    static func childEnvironment(home: URL, tmpDir: URL, appDir: URL, fakeClaudeDir: URL?,
                                 standInClaudeDir: URL? = nil,
                                 appPreferencesPath: String?, fakeClaudeScriptPath: String?,
                                 fakeClaudeLogs: (log: String, mcpCalls: String, args: String),
                                 runToken: String, extra: [String: String]) -> [String: String] {
        var env: [String: String] = [
            "HOME": home.path,
            "TMPDIR": tmpDir.path + "/",
            "PATH": (((fakeClaudeDir ?? standInClaudeDir).map { [$0.path] } ?? []) + systemPath)
                .joined(separator: ":"),
            "LANG": "en_US.UTF-8",
            "USER": NSUserName(),
            "LOGNAME": NSUserName(),
            "SHELL": "/bin/zsh",
            "KOECODE_APP_DIR": appDir.path,
            "KOE_HARNESS_RUN": runToken,
        ]
        if let prefs = appPreferencesPath {
            env["KOECODE_APP_PREFS"] = prefs
        }
        if fakeClaudeDir != nil {
            env["FAKECLAUDE_LOG"] = fakeClaudeLogs.log
            env["FAKECLAUDE_MCP_CALLS"] = fakeClaudeLogs.mcpCalls
            env["FAKECLAUDE_ARGS"] = fakeClaudeLogs.args
        }
        if let script = fakeClaudeScriptPath {
            env["FAKECLAUDE_SCRIPT"] = script
        }
        env.merge(extra) { _, new in new }
        return env
    }

    /// Starts the engine (again, after it stopped or was killed: same data dir and socket).
    /// Returns once the socket accepts a connection, and the TCP port too when it listens.
    /// With `reusingPort`, a restart listens on the port of the last run (a client that
    /// reconnects to the same address) instead of a new free one.
    func start(reusingPort: Bool = false) throws {
        guard !isShutDown else { throw HarnessError.setup("start after shutDown") }
        if pid != 0 { reapIfExited() }
        guard pid == 0 else { throw HarnessError.setup("the engine is already running (pid \(pid))") }

        var lastFailure = ""
        let previousPort = reusingPort ? port : nil
        // A free port can be taken between choosing it and the engine binding it; the same
        // port can still be held for a moment by the run that just ended.
        let immediateTCP = options.listenTCP && !options.handoverListen
        for _ in 0..<(immediateTCP ? 5 : 1) {
            let wantsPort = options.listenTCP || options.handoverListen
            let chosenPort = wantsPort ? try previousPort ?? Self.freeLoopbackPort() : nil
            let listen: [String]
            if options.handoverListen, let chosenPort {
                listen = ["--handover-listen", "127.0.0.1:\(chosenPort)"]
            } else {
                listen = ["--listen", chosenPort.map { "127.0.0.1:\($0)" } ?? "none"]
            }
            if wantsPort, options.localNetwork { try turnOnLocalNetwork() }
            if !options.remoteAccess { try turnOffRemoteAccess() }
            arguments = ["serve", "--embedded", "--data-dir", dataDir.path, "--socket", socketPath]
                + listen + options.extraArguments
            port = chosenPort
            let logAttributes = try? FileManager.default.attributesOfItem(atPath: logURL.path)
            logOffsetAtStart = (logAttributes?[.size] as? NSNumber)?.uint64Value ?? 0
            lastExit = nil
            pid = try spawn(arguments)
            launchedPids.append(pid)
            tracker.follow(pid)
            do {
                try waitUntilReady(timeout: options.startTimeout)
                return
            } catch HarnessError.notReady(let reason) {
                lastFailure = reason
                if pid != 0 { _ = try? kill() }
                let log = logSinceStart()
                if immediateTCP, log.contains("address already in use") {
                    if previousPort != nil { Thread.sleep(forTimeInterval: 0.5) }
                    continue
                }
                break
            }
        }
        throw HarnessError.notReady(lastFailure)
    }

    /// Connections from the local network are off by default (the engine's
    /// `localnet.DefaultOn`): an engine that should listen gets them on, as the user turns
    /// them on, in its data folder (`local-network.json`), unless a setting is there already.
    private func turnOnLocalNetwork() throws {
        let setting = dataDir.appendingPathComponent("local-network.json")
        guard !FileManager.default.fileExists(atPath: setting.path) else { return }
        try FileManager.default.createDirectory(at: dataDir, withIntermediateDirectories: true)
        try Data(#"{"enabled": true}"#.utf8).write(to: setting, options: .atomic)
    }

    /// Remote access is on by default (the engine's `remote.Settings`): an engine that should
    /// have none gets it off, as the user turns it off, in its data folder (`remote.json`),
    /// unless a setting is there already.
    private func turnOffRemoteAccess() throws {
        let setting = dataDir.appendingPathComponent("remote.json")
        guard !FileManager.default.fileExists(atPath: setting.path) else { return }
        try FileManager.default.createDirectory(at: dataDir, withIntermediateDirectories: true)
        try Data(#"{"enabled": false}"#.utf8).write(to: setting, options: .atomic)
    }

    /// SIGTERM, then SIGKILL when the engine has not exited within `timeout`. Returns how it
    /// exited.
    @discardableResult
    func stop(timeout: TimeInterval = 10) throws -> ExitStatus {
        guard pid != 0 else {
            if let exit = lastExit { return exit }
            throw HarnessError.notRunning
        }
        Darwin.kill(pid, SIGTERM)
        if let exit = waitForExitStatus(timeout: timeout) { return exit }
        Darwin.kill(pid, SIGKILL)
        guard let exit = waitForExitStatus(timeout: 5) else {
            throw HarnessError.timeout("pid \(pid) did not exit after SIGKILL")
        }
        return exit
    }

    /// SIGKILL, like a crash: the socket's file stays on disk. Returns how it exited.
    @discardableResult
    func kill() throws -> ExitStatus {
        guard pid != 0 else { throw HarnessError.notRunning }
        // Its children outlive it, reparented to launchd: the cleanup finds them by this.
        tracker.sample(pid)
        Darwin.kill(pid, SIGKILL)
        guard let exit = waitForExitStatus(timeout: 5) else {
            throw HarnessError.timeout("pid \(pid) did not exit after SIGKILL")
        }
        return exit
    }

    /// Waits for the engine to exit on its own (`engine.shutdown`, `engine.restart_when_idle`)
    /// and returns how. It is never restarted by the harness.
    func waitForExit(timeout: TimeInterval = 15) throws -> ExitStatus {
        if pid == 0, let exit = lastExit { return exit }
        guard pid != 0 else { throw HarnessError.notRunning }
        guard let exit = waitForExitStatus(timeout: timeout) else {
            throw HarnessError.timeout("the engine (pid \(pid)) did not exit within \(timeout) s")
        }
        return exit
    }

    /// Kills the engine and every process that descends from it (walked by pid, never
    /// matched by name), then whatever carries this harness's marker but was reparented
    /// (the sessions of an engine `kill()` left behind), and removes its folder and defaults
    /// suites. Idempotent; the teardown of `start(_:for:)` calls it whether the test passed
    /// or not.
    func shutDown() {
        guard !isShutDown else { return }
        isShutDown = true
        if pid != 0 {
            reapIfExited()
        }
        if pid != 0 {
            tracker.sample(pid)
        }
        tracker.stop()
        // The engine, its descendants, and whatever any engine of this harness ran that is
        // still the same process (an orphan of a killed engine): all by pid.
        HarnessProcesses.killTrees(tracker.entries.filter(HarnessProcesses.verify))
        if pid != 0 {
            Darwin.kill(pid, SIGKILL)
            _ = waitForExitStatus(timeout: 5)
        }
        let token = runToken
        HarnessProcesses.killMarkedOrphans { $0 == token }
        for suite in defaultsSuites {
            Self.removeDefaultsSuite(suite)
        }
        defaultsSuites.removeAll()
        try? FileManager.default.removeItem(at: root)
    }

    /// The live processes that descend from the running engine (its sessions' agents in
    /// their PTYs, its projects' processes…).
    func descendants() -> [HarnessProcesses.Entry] {
        guard isRunning else { return [] }
        return HarnessProcesses.descendants(of: pid)
    }

    /// Every live process this harness launched or that carries its marker: the engine, its
    /// descendants and the orphans of an engine that was killed.
    func liveProcesses() -> [HarnessProcesses.Entry] {
        let token = runToken
        if pid != 0 { tracker.sample(pid) }
        let table = HarnessProcesses.snapshot()
        var roots = tracker.entries.filter(HarnessProcesses.verify)
        roots += HarnessProcesses.markedOrphans { $0 == token }
        var all: [pid_t: HarnessProcesses.Entry] = [:]
        for e in roots + HarnessProcesses.descendants(of: roots.map(\.pid), in: table) {
            all[e.pid] = e
        }
        return Array(all.values)
    }

    var isRunning: Bool {
        if pid != 0 { reapIfExited() }
        return pid != 0
    }

    /// The whole engine log (every start appends to it).
    func log() -> String {
        (try? String(contentsOf: logURL, encoding: .utf8)) ?? ""
    }

    /// The log since the last start.
    func logSinceStart() -> String {
        guard let handle = try? FileHandle(forReadingFrom: logURL) else { return "" }
        defer { try? handle.close() }
        try? handle.seek(toOffset: logOffsetAtStart)
        let data = (try? handle.readToEnd()) ?? Data()
        return String(decoding: data, as: UTF8.self)
    }

    // MARK: UserDefaults

    /// A defaults suite of this test only, removed at shutdown. Never the app's domains.
    func makeDefaultsSuite() -> (defaults: UserDefaults, name: String) {
        let name = "\(Self.defaultsSuitePrefix)\(Self.ownerTag).\(UUID().uuidString)"
        defaultsSuites.append(name)
        // swiftlint:disable:next force_unwrapping
        return (UserDefaults(suiteName: name)!, name)
    }

    static let defaultsSuitePrefix = "ai.koecode.harness."

    static func removeDefaultsSuite(_ name: String) {
        precondition(name.hasPrefix(defaultsSuitePrefix), "only the harness's own suites")
        UserDefaults(suiteName: name)?.removePersistentDomain(forName: name)
        UserDefaults.standard.removePersistentDomain(forName: name)
        CFPreferencesAppSynchronize(name as CFString)
        // Without this, cfprefsd writes the domain back as an empty plist when the test
        // process exits.
        let defaults = Process()
        defaults.executableURL = URL(fileURLWithPath: "/usr/bin/defaults")
        defaults.arguments = ["delete", name]
        defaults.environment = [:]
        defaults.standardOutput = FileHandle.nullDevice
        defaults.standardError = FileHandle.nullDevice
        if (try? defaults.run()) != nil { defaults.waitUntilExit() }
        let plist = FileManager.default.homeDirectoryForCurrentUser
            .appendingPathComponent("Library/Preferences/\(name).plist")
        try? FileManager.default.removeItem(at: plist)
    }

    // MARK: Leftovers of a dead test process

    /// `h<pid>-<start>` of this test process: part of every marker, folder marker and
    /// defaults suite, so a later harness can tell the leftovers of a test process that died
    /// without its teardown (XCTest kills the runner when a test exceeds its allowance).
    static let ownerTag: String = {
        let me = getpid()
        return "h\(me)-\(HarnessProcesses.entry(of: me)?.start ?? 0)"
    }()

    static let rootMarkerName = ".koe-harness-run"
    static let rootParent = "/tmp"
    static let rootPrefix = "koeh-"

    /// The owner tag a marker names (`[<oracle run>.]h<pid>-<start>.<uuid>`), or nil.
    static func ownerTag(ofMarker marker: String) -> String? {
        let parts = marker.split(separator: ".")
        guard parts.count >= 2 else { return nil }
        let tag = String(parts[parts.count - 2])
        return parseOwner(tag) == nil ? nil : tag
    }

    private static func parseOwner(_ tag: String) -> (pid: pid_t, start: UInt64)? {
        guard tag.hasPrefix("h") else { return nil }
        let fields = tag.dropFirst().split(separator: "-")
        guard fields.count == 2, let pid = pid_t(fields[0]), let start = UInt64(fields[1]) else { return nil }
        return (pid, start)
    }

    /// Whether the test process `tag` names is gone (or its pid now names another process).
    static func ownerIsDead(_ tag: String) -> Bool {
        guard let owner = parseOwner(tag) else { return false }
        guard let now = HarnessProcesses.entry(of: owner.pid) else { return true }
        return now.start != owner.start || now.isZombie
    }

    private static var sweptLeftovers = false

    private static func sweepLeftoversOnce() {
        guard !sweptLeftovers else { return }
        sweptLeftovers = true
        sweepLeftovers()
    }

    /// Kills the processes, and removes the folders and defaults suites, that a harness of a
    /// test process that is no longer alive left behind. Only what carries a harness marker
    /// whose owner is dead: never a process by its name, never another live test process's.
    /// Returns what it killed and removed.
    @discardableResult
    static func sweepLeftovers() -> (processes: [HarnessProcesses.Entry], folders: [String], suites: [String]) {
        var killed = HarnessProcesses.killMarkedOrphans { marker in
            ownerTag(ofMarker: marker).map(ownerIsDead) ?? false
        }

        let fm = FileManager.default
        var folders: [String] = []
        for name in (try? fm.contentsOfDirectory(atPath: rootParent)) ?? [] where name.hasPrefix(rootPrefix) {
            let folder = rootParent + "/" + name
            guard let data = fm.contents(atPath: folder + "/" + rootMarkerName),
                  let tag = ownerTag(ofMarker: String(decoding: data, as: UTF8.self)),
                  ownerIsDead(tag) else { continue }
            let tracked = HarnessProcessTracker.liveEntries(
                inFile: URL(fileURLWithPath: folder + "/" + HarnessProcessTracker.fileName))
            HarnessProcesses.killTrees(tracked)
            killed += tracked
            if (try? fm.removeItem(atPath: folder)) != nil { folders.append(folder) }
        }

        var suites: [String] = []
        let prefs = fm.homeDirectoryForCurrentUser.appendingPathComponent("Library/Preferences")
        for file in (try? fm.contentsOfDirectory(atPath: prefs.path)) ?? []
        where file.hasPrefix(defaultsSuitePrefix) && file.hasSuffix(".plist") {
            let suite = String(file.dropLast(".plist".count))
            let tag = suite.dropFirst(defaultsSuitePrefix.count).split(separator: ".").first.map(String.init)
            guard let tag, parseOwner(tag) != nil, ownerIsDead(tag) else { continue }
            removeDefaultsSuite(suite)
            suites.append(suite)
        }
        return (killed, folders, suites)
    }

    // MARK: Process

    private func spawn(_ args: [String]) throws -> pid_t {
        var attr: posix_spawnattr_t?
        posix_spawnattr_init(&attr)
        defer { posix_spawnattr_destroy(&attr) }
        // Its own process group, the default signal dispositions and mask (the test host's
        // are not the engine's), and no descriptor of the test process.
        posix_spawnattr_setpgroup(&attr, 0)
        var allSignals = sigset_t()
        sigfillset(&allSignals)
        posix_spawnattr_setsigdefault(&attr, &allSignals)
        var noSignals = sigset_t()
        sigemptyset(&noSignals)
        posix_spawnattr_setsigmask(&attr, &noSignals)
        posix_spawnattr_setflags(&attr, Int16(POSIX_SPAWN_SETPGROUP | POSIX_SPAWN_SETSIGDEF
                                              | POSIX_SPAWN_SETSIGMASK | POSIX_SPAWN_CLOEXEC_DEFAULT))

        var actions: posix_spawn_file_actions_t?
        posix_spawn_file_actions_init(&actions)
        defer { posix_spawn_file_actions_destroy(&actions) }
        posix_spawn_file_actions_addopen(&actions, 0, "/dev/null", O_RDONLY, 0)
        posix_spawn_file_actions_addopen(&actions, 1, logURL.path, O_WRONLY | O_APPEND | O_CREAT, 0o600)
        posix_spawn_file_actions_adddup2(&actions, 1, 2)
        posix_spawn_file_actions_addchdir(&actions, root.path)

        let argv = ([binary.path] + args).map { strdup($0) } + [nil]
        let envp = environment.sorted { $0.key < $1.key }.map { strdup("\($0.key)=\($0.value)") } + [nil]
        defer {
            argv.forEach { free($0) }
            envp.forEach { free($0) }
        }
        var child: pid_t = 0
        let rc = posix_spawn(&child, binary.path, &actions, &attr, argv, envp)
        guard rc == 0 else {
            throw HarnessError.setup("posix_spawn \(binary.path): \(String(cString: strerror(rc)))")
        }
        return child
    }

    private func waitUntilReady(timeout: TimeInterval) throws {
        let deadline = Date().addingTimeInterval(timeout)
        var socketReady = false
        while Date() < deadline {
            reapIfExited()
            if pid == 0 {
                throw HarnessError.notReady("it exited (\(lastExit?.description ?? "?")) before its socket "
                                            + "accepted. \(binary.path) \(arguments.joined(separator: " "))\n"
                                            + "Engine output:\n\(logSinceStart())")
            }
            if !socketReady { socketReady = Self.connects(unixSocket: socketPath) }
            let tcpReady = !options.waitForTCP || options.handoverListen
                || (port.map({ Self.connects(loopbackPort: $0) }) ?? true)
            if socketReady, tcpReady { return }
            usleep(20_000)
        }
        throw HarnessError.notReady("its socket \(socketPath) did not accept within \(timeout) s. "
                                    + "\(binary.path) \(arguments.joined(separator: " "))\n"
                                    + "Engine output:\n\(logSinceStart())")
    }

    /// Polls for the engine's exit and reaps it.
    private func waitForExitStatus(timeout: TimeInterval) -> ExitStatus? {
        let deadline = Date().addingTimeInterval(timeout)
        repeat {
            reapIfExited()
            if pid == 0 { return lastExit }
            usleep(10_000)
        } while Date() < deadline
        return nil
    }

    private func reapIfExited() {
        guard pid != 0 else { return }
        var status: Int32 = 0
        let r = waitpid(pid, &status, WNOHANG)
        if r == pid {
            lastExit = Self.decode(status)
            pid = 0
        } else if r == -1 && errno == ECHILD {
            lastExit = lastExit ?? .signaled(0)
            pid = 0
        }
    }

    static func decode(_ status: Int32) -> ExitStatus {
        let low = status & 0x7f
        return low == 0 ? .exited((status >> 8) & 0xff) : .signaled(low)
    }

    // MARK: Sockets

    static func connects(unixSocket path: String) -> Bool {
        let fd = socket(AF_UNIX, SOCK_STREAM, 0)
        guard fd >= 0 else { return false }
        defer { close(fd) }
        var addr = sockaddr_un()
        addr.sun_family = sa_family_t(AF_UNIX)
        let bytes = Array(path.utf8)
        guard bytes.count < MemoryLayout.size(ofValue: addr.sun_path) else { return false }
        withUnsafeMutableBytes(of: &addr.sun_path) { raw in
            raw.copyBytes(from: bytes)
            raw[bytes.count] = 0
        }
        addr.sun_len = UInt8(MemoryLayout<sockaddr_un>.size)
        return withUnsafePointer(to: &addr) {
            $0.withMemoryRebound(to: sockaddr.self, capacity: 1) {
                connect(fd, $0, socklen_t(MemoryLayout<sockaddr_un>.size)) == 0
            }
        }
    }

    static func connects(loopbackPort port: Int) -> Bool {
        let fd = socket(AF_INET, SOCK_STREAM, 0)
        guard fd >= 0 else { return false }
        defer { close(fd) }
        var addr = loopback(port: 0)
        addr.sin_port = in_port_t(UInt16(port).bigEndian)
        return withUnsafePointer(to: &addr) {
            $0.withMemoryRebound(to: sockaddr.self, capacity: 1) {
                connect(fd, $0, socklen_t(MemoryLayout<sockaddr_in>.size)) == 0
            }
        }
    }

    /// A port the system says is free on 127.0.0.1, never 8765 (the engine's default).
    static func freeLoopbackPort() throws -> Int {
        for _ in 0..<10 {
            let fd = socket(AF_INET, SOCK_STREAM, 0)
            guard fd >= 0 else { break }
            defer { close(fd) }
            var addr = loopback(port: 0)
            let bound = withUnsafePointer(to: &addr) {
                $0.withMemoryRebound(to: sockaddr.self, capacity: 1) {
                    bind(fd, $0, socklen_t(MemoryLayout<sockaddr_in>.size)) == 0
                }
            }
            guard bound else { continue }
            var len = socklen_t(MemoryLayout<sockaddr_in>.size)
            let named = withUnsafeMutablePointer(to: &addr) {
                $0.withMemoryRebound(to: sockaddr.self, capacity: 1) { getsockname(fd, $0, &len) == 0 }
            }
            let port = Int(UInt16(bigEndian: addr.sin_port))
            if named, port != 0, port != 8765 { return port }
        }
        throw HarnessError.setup("no free TCP port on 127.0.0.1")
    }

    private static func loopback(port: UInt16) -> sockaddr_in {
        var addr = sockaddr_in()
        addr.sin_len = UInt8(MemoryLayout<sockaddr_in>.size)
        addr.sin_family = sa_family_t(AF_INET)
        addr.sin_port = in_port_t(port.bigEndian)
        addr.sin_addr.s_addr = inet_addr("127.0.0.1")
        return addr
    }
}

extension EngineHarness {
    /// The fake claude's log (what it was typed and did); empty before it wrote any.
    func fakeClaudeLog() -> String {
        (try? String(contentsOfFile: fakeClaudeLogPath, encoding: .utf8)) ?? ""
    }
}
