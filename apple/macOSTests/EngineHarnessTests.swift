// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import Darwin
import XCTest

/// The engine harness's own tests: an isolated child engine, and nothing outlives a test or
/// touches anything of the user's. Outside the oracle they use the test host's bundled engine
/// and skip only what needs the fake claude; under the oracle (`KOE_ORACLE=1`) nothing may skip.
///
/// To drive the engine they run the engine's own test client (`koecode client`), so the
/// harness itself still speaks no KoeWire.
final class EngineHarnessTests: XCTestCase {
    private var configuration: EngineHarness.Configuration { .current }

    // MARK: An isolated child engine

    /// `start` returns once the socket accepts; the child runs `serve --embedded` with
    /// `--listen none` and its data dir and socket in a folder of its own.
    func testStartReturnsWhenTheSocketAcceptsWithEmbeddedArguments() throws {
        let engine = try EngineHarness.start(for: self)
        XCTAssertTrue(EngineHarness.connects(unixSocket: engine.socketPath))

        let args = try run("/bin/ps", ["-o", "args=", "-p", "\(engine.pid)"]).output
            .trimmingCharacters(in: .whitespacesAndNewlines)
        let words = args.split(separator: " ").map(String.init)
        XCTAssertEqual(words.first, engine.binary.path)
        XCTAssertTrue(words.contains("serve"), args)
        XCTAssertTrue(words.contains("--embedded"), args)
        XCTAssertEqual(value(after: "--listen", in: words), "none", args)
        let dataDir = try XCTUnwrap(value(after: "--data-dir", in: words), args)
        let socket = try XCTUnwrap(value(after: "--socket", in: words), args)
        XCTAssertEqual(dataDir, engine.dataDir.path)
        XCTAssertEqual(socket, engine.socketPath)
        XCTAssertTrue(dataDir.hasPrefix(engine.root.path + "/"))
        XCTAssertTrue(socket.hasPrefix(engine.root.path + "/"))
        XCTAssertTrue(engine.root.path.hasPrefix("/tmp/koeh-") || engine.root.path.hasPrefix("/private/tmp/koeh-"),
                      engine.root.path)
    }

    /// An engine that cannot start fails `start` well within 15 s, with its output.
    func testStartFailsQuicklyWithTheEngineOutput() throws {
        var options = EngineHarness.Options()
        options.extraArguments = ["--no-such-flag"]
        let began = Date()
        XCTAssertThrowsError(try EngineHarness.start(options, for: self)) { error in
            let text = String(describing: error)
            XCTAssertTrue(text.contains("did not get ready"), text)
            XCTAssertTrue(text.contains("no-such-flag"), "the engine's own output is missing: \(text)")
        }
        XCTAssertLessThan(Date().timeIntervalSince(began), 15)
    }

    /// The child's environment is the harness's, built from scratch: HOME, TMPDIR and
    /// KOECODE_APP_DIR inside its folder, PATH = fake claude + system folders, and no other
    /// KOECODE_*, CLAUDE_* or ANTHROPIC_* of the test process.
    func testChildEnvironmentIsBuiltFromScratch() throws {
        let leaks = ["KOECODE_HARNESS_LEAK_PROBE", "CLAUDE_HARNESS_LEAK_PROBE", "ANTHROPIC_HARNESS_LEAK_PROBE"]
        for name in leaks { setenv(name, "leak", 1) }
        addTeardownBlock { for name in leaks { unsetenv(name) } }

        let engine = try EngineHarness.start(for: self)
        let env = try XCTUnwrap(HarnessProcesses.environment(of: engine.pid), "cannot read the engine's environment")
        XCTAssertEqual(env, engine.environment, "the exposed environment is not the one the engine runs with")

        let root = engine.root.path + "/"
        for name in ["HOME", "TMPDIR", "KOECODE_APP_DIR"] {
            let value = try XCTUnwrap(env[name], name)
            XCTAssertTrue((value + "/").hasPrefix(root), "\(name)=\(value)")
        }
        let path = try XCTUnwrap(env["PATH"]).split(separator: ":").map(String.init)
        let expected = (configuration.fakeClaudeDir.map { [$0.path] } ?? []) + EngineHarness.systemPath
        XCTAssertEqual(path, expected)
        let allowed: Set<String> = ["KOECODE_APP_DIR", "KOECODE_APP_PREFS"]
        let foreign = env.keys.filter { key in
            !allowed.contains(key) && ["KOECODE_", "CLAUDE_", "ANTHROPIC_"].contains { key.hasPrefix($0) }
        }
        XCTAssertEqual(foreign, [], "variables that must not reach the engine")
    }

    /// With TCP, it listens on 127.0.0.1 only, on a free port that is not 8765.
    func testTCPListensOnLoopbackOnAFreePort() throws {
        var options = EngineHarness.Options()
        options.listenTCP = true
        let engine = try EngineHarness.start(options, for: self)
        let port = try XCTUnwrap(engine.port)
        XCTAssertNotEqual(port, 8765)
        XCTAssertTrue(engine.arguments.contains("127.0.0.1:\(port)"), engine.arguments.joined(separator: " "))
        XCTAssertTrue(EngineHarness.connects(loopbackPort: port))

        let lsof = try run("/usr/sbin/lsof", ["-nP", "-a", "-p", "\(engine.pid)", "-iTCP", "-sTCP:LISTEN", "-Fn"]).output
        let addresses = lsof.split(separator: "\n").filter { $0.hasPrefix("n") }.map { String($0.dropFirst()) }
        XCTAssertEqual(addresses, ["127.0.0.1:\(port)"], lsof)
    }

    /// The fake claude's script, the App Support and preferences fixtures and the
    /// `~/.claude.json` reach the engine as copies; the originals do not change.
    func testFixturesAreCopiedAndTheOriginalsStayTheSame() throws {
        let fixtures = try makeScratchFolder()
        let appSupport = fixtures.appendingPathComponent("KoeCode", isDirectory: true)
        try FileManager.default.createDirectory(at: appSupport.appendingPathComponent("Tasks"),
                                                withIntermediateDirectories: true)
        try Data("fixture\n".utf8).write(to: appSupport.appendingPathComponent("Tasks/fixture.txt"))
        let prefs = fixtures.appendingPathComponent("prefs.plist")
        try PropertyListSerialization.data(fromPropertyList: ["harnessFixture": true], format: .xml, options: 0)
            .write(to: prefs)
        let script = fixtures.appendingPathComponent("script.json")
        try Data(#"{"turns":[]}"#.utf8).write(to: script)
        let claudeJSON = fixtures.appendingPathComponent("claude.json")
        try Data(#"{"numStartups":1}"#.utf8).write(to: claudeJSON)
        let before = try fingerprint(of: fixtures)

        var options = EngineHarness.Options()
        options.appSupportFixture = appSupport
        options.appPreferencesFixture = prefs
        options.fakeClaudeScript = script
        options.claudeJSONFixture = claudeJSON
        let engine = try EngineHarness.start(options, for: self)
        let env = try XCTUnwrap(HarnessProcesses.environment(of: engine.pid))
        let root = engine.root.path + "/"

        let scriptCopy = try XCTUnwrap(env["FAKECLAUDE_SCRIPT"])
        XCTAssertTrue(scriptCopy.hasPrefix(root), scriptCopy)
        XCTAssertEqual(FileManager.default.contents(atPath: scriptCopy), try Data(contentsOf: script))
        let appDir = try XCTUnwrap(env["KOECODE_APP_DIR"])
        XCTAssertTrue(appDir.hasPrefix(root), appDir)
        XCTAssertEqual(FileManager.default.contents(atPath: appDir + "/Tasks/fixture.txt"), Data("fixture\n".utf8))
        let prefsCopy = try XCTUnwrap(env["KOECODE_APP_PREFS"])
        XCTAssertTrue(prefsCopy.hasPrefix(root), prefsCopy)
        XCTAssertEqual(FileManager.default.contents(atPath: prefsCopy), try Data(contentsOf: prefs))
        XCTAssertEqual(FileManager.default.contents(atPath: engine.home.appendingPathComponent(".claude.json").path),
                       try Data(contentsOf: claudeJSON))

        try engine.stop()
        engine.shutDown()
        XCTAssertEqual(try fingerprint(of: fixtures), before, "a fixture changed")
    }

    /// Kill (SIGKILL) and start again: another pid, the same data dir and socket (its
    /// stale file still there), accepting again; stop returns the exit status.
    func testKillThenStartAgainOnTheSameDataAndSocket() throws {
        let started = Date()
        let engine = try EngineHarness.start(for: self)
        XCTAssertLessThan(Date().timeIntervalSince(started), 5)
        let firstPid = engine.pid
        XCTAssertEqual(try engine.kill(), .signaled(SIGKILL))
        XCTAssertFalse(engine.isRunning)
        XCTAssertTrue(FileManager.default.fileExists(atPath: engine.socketPath), "SIGKILL leaves the socket's file")

        let restarted = Date()
        try engine.start()
        XCTAssertLessThan(Date().timeIntervalSince(restarted), 5)
        XCTAssertNotEqual(engine.pid, firstPid)
        XCTAssertEqual(value(after: "--data-dir", in: engine.arguments), engine.dataDir.path)
        XCTAssertEqual(value(after: "--socket", in: engine.arguments), engine.socketPath)
        XCTAssertTrue(EngineHarness.connects(unixSocket: engine.socketPath))
        XCTAssertEqual(engine.launchedPids, [firstPid, engine.pid])

        let exit = try engine.stop()
        XCTAssertEqual(exit, .exited(0), "a SIGTERM is a clean stop")
        XCTAssertEqual(engine.lastExit, exit)
        XCTAssertFalse(engine.isRunning)

        let launched = engine.launchedPids
        engine.shutDown()
        XCTAssertEqual(engine.liveProcesses(), [])
        XCTAssertEqual(launched.filter { Darwin.kill($0, 0) == 0 }, [])
        XCTAssertFalse(FileManager.default.fileExists(atPath: engine.root.path))
    }

    /// An engine that exits by itself (`engine.restart_when_idle`) gives its own exit
    /// code (75) and the harness does not start it again.
    func testOwnExitGivesItsCodeAndIsNotRestarted() throws {
        let engine = try EngineHarness.start(for: self)
        let reply = try client(engine, ["rpc", "engine.restart_when_idle", #"{"force":true}"#])
        XCTAssertEqual(reply.status, 0, reply.output)
        XCTAssertEqual(try engine.waitForExit(), .exited(75))
        usleep(500_000)
        XCTAssertFalse(engine.isRunning)
        XCTAssertEqual(engine.launchedPids.count, 1, "the harness restarted it")
        XCTAssertFalse(EngineHarness.connects(unixSocket: engine.socketPath))
    }

    /// Two engines share no folder, socket, port nor process.
    func testTwoEnginesShareNothing() throws {
        var options = EngineHarness.Options()
        options.listenTCP = true
        let a = try EngineHarness.start(options, for: self)
        let b = try EngineHarness.start(options, for: self)
        XCTAssertNotEqual(a.root, b.root)
        XCTAssertNotEqual(a.dataDir, b.dataDir)
        XCTAssertNotEqual(a.socketPath, b.socketPath)
        XCTAssertNotEqual(a.home, b.home)
        XCTAssertNotEqual(a.port, b.port)
        XCTAssertNotEqual(a.pid, b.pid)
        XCTAssertNotEqual(a.runToken, b.runToken)
        XCTAssertFalse(a.root.path.hasPrefix(b.root.path + "/") || b.root.path.hasPrefix(a.root.path + "/"))
    }

    /// An engine started on an empty App Support imported nothing.
    func testEmbeddedEngineImportsNothingAtStart() throws {
        let engine = try EngineHarness.start(for: self)
        // Any import at start would run right after the socket opens.
        usleep(1_000_000)
        XCTAssertTrue(engine.isRunning)
        for record in ["tasks/imported.json", "knowledge/imported.json", "processes/app-import.json",
                       "autonomy/imported.json"] {
            XCTAssertFalse(FileManager.default.fileExists(atPath: engine.dataDir.appendingPathComponent(record).path),
                           "the embedded engine imported at start: \(record)")
        }
    }

    // MARK: Nothing outlives a test, nothing of the user's is touched

    /// A project's process that ignores SIGHUP and SIGTERM, alive under the engine, and a
    /// failing test: after the teardown nothing the harness launched is alive and its folder
    /// is gone.
    func testNothingOutlivesAFailingTestWithAProjectProcess() throws {
        let check = expectNothingLeft()
        let engine = try EngineHarness.start(for: self)
        try startStubbornProjectProcess(engine)
        check.record(engine)
        XCTExpectFailure("on purpose: the cleanup must not depend on the test passing") {
            XCTFail("a failing test")
        }
    }

    /// An engine killed like a crash leaves its project's process behind, reparented
    /// to launchd; the teardown finds it by the harness's marker and kills it.
    func testOrphansOfAKilledEngineAreKilledAtTeardown() throws {
        let check = expectNothingLeft()
        let engine = try EngineHarness.start(for: self)
        let process = try startStubbornProjectProcess(engine)
        check.record(engine)
        try engine.kill()
        usleep(300_000)
        XCTAssertTrue(HarnessProcesses.verify(process), "the project's process died with the engine")
        XCTAssertEqual(engine.liveProcesses().map(\.pid), [process.pid])
    }

    /// A fake claude session alive in its PTY, and a failing test.
    func testNothingOutlivesAFailingTestWithAFakeClaudeSession() throws {
        var options = EngineHarness.Options()
        options.requiresFakeClaude = true
        try EngineHarness.require(fakeClaude: true)
        let check = expectNothingLeft()
        let engine = try EngineHarness.start(options, for: self)
        let project = try createProject(engine)
        let session = try client(engine, ["session", "create", project, "--name", "harness"])
        XCTAssertEqual(session.status, 0, session.output)
        let agent = try waitForDescendant(of: engine) { entry in
            HarnessProcesses.environment(of: entry.pid)?["FAKECLAUDE_SCRIPT"] != nil
                || HarnessProcesses.environment(of: entry.pid)?["FAKECLAUDE_LOG"] != nil
        }
        XCTAssertNotEqual(agent.ppid, 0)
        check.record(engine)
        XCTExpectFailure("on purpose: the cleanup must not depend on the test passing") {
            XCTFail("a failing test")
        }
    }

    /// Timeouts: XCTest kills the test runner when a test exceeds its allowance, so no
    /// teardown runs. The next harness sweeps what a dead test process's harness left (the
    /// processes its folder lists, its marked orphans, its folders and defaults suites), and
    /// nothing of a live one's.
    func testLeftoversOfADeadTestProcessAreSwept() throws {
        // `h<our pid>-1` names a process that no longer exists: our pid with another start.
        let deadOwner = "h\(getpid())-1"
        let deadMarker = "oracle-test.\(deadOwner).\(UUID().uuidString)"
        let liveMarker = "\(EngineHarness.ownerTag).\(UUID().uuidString)"
        let fm = FileManager.default
        func folder(marker: String) throws -> String {
            let path = "/tmp/koeh-sweep-\(UUID().uuidString.prefix(8))"
            try fm.createDirectory(atPath: path, withIntermediateDirectories: true)
            try Data(marker.utf8).write(to: URL(fileURLWithPath: path + "/" + EngineHarness.rootMarkerName))
            addTeardownBlock { try? fm.removeItem(atPath: path) }
            return path
        }
        let deadFolder = try folder(marker: deadMarker)
        let liveFolder = try folder(marker: liveMarker)

        // A platform binary hides its environment: found by the folder's list.
        let deadListed = try spawnOrphan(marker: deadMarker)
        let liveListed = try spawnOrphan(marker: liveMarker)
        try Data("\(deadListed.pid) \(deadListed.start)\n".utf8)
            .write(to: URL(fileURLWithPath: deadFolder + "/" + HarnessProcessTracker.fileName))
        try Data("\(liveListed.pid) \(liveListed.start)\n".utf8)
            .write(to: URL(fileURLWithPath: liveFolder + "/" + HarnessProcessTracker.fileName))
        // An engine left running: found by its marker alone.
        let engineArgs = ["serve", "--embedded", "--data-dir", deadFolder + "/data", "--socket", deadFolder + "/s",
                          "--listen", "none"]
        let deadEngine = try spawnOrphan(marker: deadMarker, executable: configuration.engineBinary.path,
                                         arguments: engineArgs)
        addTeardownBlock { HarnessProcesses.killTrees([deadListed, liveListed, deadEngine]) }
        XCTAssertEqual(HarnessProcesses.environment(of: deadEngine.pid)?[HarnessProcesses.markerVariable], deadMarker)

        let suite = "\(EngineHarness.defaultsSuitePrefix)\(deadOwner).\(UUID().uuidString)"
        let suitePlist = fm.homeDirectoryForCurrentUser.appendingPathComponent("Library/Preferences/\(suite).plist")
        try PropertyListSerialization.data(fromPropertyList: ["k": 1], format: .binary, options: 0).write(to: suitePlist)
        addTeardownBlock { try? fm.removeItem(at: suitePlist) }

        let swept = EngineHarness.sweepLeftovers()
        XCTAssertFalse(HarnessProcesses.verify(deadListed), "the dead owner's listed process is alive")
        XCTAssertFalse(HarnessProcesses.verify(deadEngine), "the dead owner's engine is alive")
        XCTAssertEqual(Set(swept.processes.map(\.pid)), [deadListed.pid, deadEngine.pid])
        XCTAssertTrue(HarnessProcesses.verify(liveListed), "a live owner's process was killed")
        XCTAssertFalse(fm.fileExists(atPath: deadFolder))
        XCTAssertTrue(fm.fileExists(atPath: liveFolder))
        XCTAssertFalse(fm.fileExists(atPath: suitePlist.path))
        XCTAssertEqual(swept.suites, [suite])
    }

    /// The running app can save preferences at any time. Check for this suite's
    /// writes in each persistent domain while the suite exists and after cleanup.
    func testDefaultsSuiteIsRemovedAndTheAppDomainsAreUntouched() throws {
        let engine = try EngineHarness(options: EngineHarness.Options())
        let (defaults, name) = engine.makeDefaultsSuite()
        XCTAssertTrue(name.hasPrefix(EngineHarness.defaultsSuitePrefix))
        let key = "harnessKey.\(name)"
        func checkAppDomains() {
            for domain in ["ai.koecode.mac", "ai.koecode.macos"] {
                let preferences = UserDefaults.standard.persistentDomain(forName: domain) ?? [:]
                XCTAssertFalse(preferences.keys.contains(key), domain)
                XCTAssertFalse(preferences.keys.contains(name), domain)
                XCTAssertFalse(preferences.values.contains { $0 as? String == name }, domain)
            }
        }
        defaults.set(name, forKey: key)
        XCTAssertEqual(UserDefaults(suiteName: name)?.string(forKey: key), name)
        checkAppDomains()
        engine.shutDown()

        XCTAssertNil(UserDefaults(suiteName: name)?.persistentDomain(forName: name)?[key])
        XCTAssertNil(UserDefaults(suiteName: name)?.object(forKey: key))
        let plist = FileManager.default.homeDirectoryForCurrentUser.appendingPathComponent("Library/Preferences/\(name).plist")
        XCTAssertFalse(FileManager.default.fileExists(atPath: plist.path))
        XCTAssertFalse(FileManager.default.fileExists(atPath: engine.root.path))
        checkAppDomains()
    }

    /// A process the harness did not launch (here named `koecode`, as the user's
    /// engine is) survives every start, stop, kill and sweep of the harness, with its pid.
    func testProcessesTheHarnessDidNotLaunchSurvive() throws {
        let scratch = try makeScratchFolder()
        let lookalike = scratch.appendingPathComponent("koecode")
        try FileManager.default.createSymbolicLink(at: lookalike, withDestinationURL: URL(fileURLWithPath: "/bin/sleep"))
        let foreign = try spawnOrphan(marker: nil, executable: lookalike.path)
        addTeardownBlock { HarnessProcesses.killTrees([foreign]) }

        let engine = try EngineHarness.start(for: self)
        try startStubbornProjectProcess(engine)
        try engine.kill()
        try engine.start()
        try engine.stop()
        engine.shutDown()
        EngineHarness.sweepLeftovers()

        XCTAssertTrue(HarnessProcesses.verify(foreign), "the harness killed a process it did not launch")
        XCTAssertEqual(engine.liveProcesses(), [])
    }

    // MARK: Helpers

    /// Checks, after the harness's own teardown (teardown blocks run last-registered first),
    /// that every process the harness had alive is gone and so is its folder.
    private final class LeftoverCheck {
        var engines: [(EngineHarness, [HarnessProcesses.Entry])] = []

        func record(_ engine: EngineHarness) {
            engines.append((engine, engine.liveProcesses()))
        }
    }

    private func expectNothingLeft() -> LeftoverCheck {
        let check = LeftoverCheck()
        addTeardownBlock {
            XCTAssertFalse(check.engines.isEmpty, "nothing was recorded")
            for (engine, processes) in check.engines {
                XCTAssertGreaterThan(processes.count, 1, "the engine had no descendant to clean")
                let alive = processes.filter(HarnessProcesses.verify)
                XCTAssertEqual(alive.map(\.pid), [], "alive after the teardown")
                XCTAssertEqual(engine.liveProcesses(), [])
                XCTAssertFalse(FileManager.default.fileExists(atPath: engine.root.path), engine.root.path)
            }
        }
        return check
    }

    @discardableResult
    private func startStubbornProjectProcess(_ engine: EngineHarness) throws -> HarnessProcesses.Entry {
        let project = try createProject(engine)
        let define = try client(engine, ["rpc", "process.define",
                                         #"{"project_id":"\#(project)","name":"stubborn","command":"trap '' HUP TERM INT; exec /bin/sleep 600"}"#])
        XCTAssertEqual(define.status, 0, define.output)
        let process = try XCTUnwrap(json(define.output)["process"] as? [String: Any], define.output)
        let processID = try XCTUnwrap(process["id"] as? String ?? process["process_id"] as? String, define.output)
        let start = try client(engine, ["rpc", "process.start", #"{"project_id":"\#(project)","process_id":"\#(processID)"}"#])
        XCTAssertEqual(start.status, 0, start.output)
        return try waitForDescendant(of: engine) { entry in
            (try? self.run("/bin/ps", ["-o", "args=", "-p", "\(entry.pid)"]).output.contains("sleep 600")) ?? false
        }
    }

    private func createProject(_ engine: EngineHarness) throws -> String {
        let folder = engine.root.appendingPathComponent("project", isDirectory: true)
        try FileManager.default.createDirectory(at: folder, withIntermediateDirectories: true)
        let reply = try client(engine, ["project", "create", "harness", folder.path])
        XCTAssertEqual(reply.status, 0, reply.output)
        return try XCTUnwrap(json(reply.output)["id"] as? String, reply.output)
    }

    private func waitForDescendant(of engine: EngineHarness, timeout: TimeInterval = 10,
                                   where matches: (HarnessProcesses.Entry) -> Bool) throws -> HarnessProcesses.Entry {
        let deadline = Date().addingTimeInterval(timeout)
        repeat {
            if let found = engine.descendants().first(where: matches) { return found }
            usleep(50_000)
        } while Date() < deadline
        throw EngineHarness.HarnessError.timeout("no such descendant of the engine within \(timeout) s; it has "
                                                 + "\(engine.descendants().map(\.pid))\n\(engine.logSinceStart())")
    }

    /// `koecode client <args> --socket … --json`, with the engine's environment and a client
    /// configuration inside its folder.
    private func client(_ engine: EngineHarness, _ args: [String]) throws -> (status: Int32, output: String) {
        try run(engine.binary.path, ["client"] + args + ["--socket", engine.socketPath,
                                            "--config-dir", engine.root.appendingPathComponent("client").path,
                                            "--json", "--timeout", "20s"],
                environment: engine.environment)
    }

    private func run(_ executable: String, _ args: [String], environment: [String: String]? = nil,
                     timeout: TimeInterval = 30) throws -> (status: Int32, output: String) {
        let process = Process()
        process.executableURL = URL(fileURLWithPath: executable)
        process.arguments = args
        process.environment = environment ?? ["PATH": EngineHarness.systemPath.joined(separator: ":")]
        let out = Pipe()
        process.standardOutput = out
        process.standardError = out
        process.standardInput = FileHandle.nullDevice
        try process.run()
        let data = out.fileHandleForReading.readDataToEndOfFile()
        let deadline = Date().addingTimeInterval(timeout)
        while process.isRunning && Date() < deadline { usleep(10_000) }
        if process.isRunning {
            process.terminate()
            throw EngineHarness.HarnessError.timeout("\(executable) \(args.joined(separator: " ")) did not end")
        }
        return (process.terminationStatus, String(decoding: data, as: UTF8.self))
    }

    /// A process reparented to launchd (its shell exits at once), with `marker` as its
    /// `KOE_HARNESS_RUN`, or none: by default `sleep 600`.
    private func spawnOrphan(marker: String?, executable: String = "/bin/sleep",
                             arguments: [String] = ["600"]) throws -> HarnessProcesses.Entry {
        var env = ["PATH": EngineHarness.systemPath.joined(separator: ":")]
        env[HarnessProcesses.markerVariable] = marker
        func quote(_ s: String) -> String { "'" + s.replacingOccurrences(of: "'", with: "'\\''") + "'" }
        let command = ([executable] + arguments).map(quote).joined(separator: " ")
        let reply = try run("/bin/sh", ["-c", "\(command) </dev/null >/dev/null 2>&1 & echo $!"], environment: env)
        let pid = try XCTUnwrap(pid_t(reply.output.trimmingCharacters(in: .whitespacesAndNewlines)), reply.output)
        // The shell's child can be reparented while it is still the forked shell or in the
        // middle of its exec, when `KERN_PROCARGS2` gives nothing: wait for the executable too,
        // so the test and the sweep read the environment of the process they mean.
        // realpath, not resolvingSymlinksInPath: Foundation drops `/private`, the kernel does not.
        var target = executable
        if let resolved = realpath(executable, nil) {
            target = String(cString: resolved)
            free(resolved)
        }
        let deadline = Date().addingTimeInterval(5)
        while Date() < deadline {
            if let entry = HarnessProcesses.entry(of: pid), entry.ppid == 1, executablePath(of: pid) == target {
                return entry
            }
            usleep(10_000)
        }
        throw EngineHarness.HarnessError.timeout("pid \(pid) was not reparented to launchd running \(target)")
    }

    private func executablePath(of pid: pid_t) -> String? {
        var buffer = [CChar](repeating: 0, count: Int(MAXPATHLEN) * 4)
        guard proc_pidpath(pid, &buffer, UInt32(buffer.count)) > 0 else { return nil }
        return String(cString: buffer)
    }

    private func makeScratchFolder() throws -> URL {
        let folder = FileManager.default.temporaryDirectory
            .appendingPathComponent("EngineHarnessTests-\(UUID().uuidString)", isDirectory: true)
        try FileManager.default.createDirectory(at: folder, withIntermediateDirectories: true)
        addTeardownBlock { try? FileManager.default.removeItem(at: folder) }
        return folder
    }

    /// Every file below `folder` with its contents and modification date.
    private func fingerprint(of folder: URL) throws -> [String: String] {
        var result: [String: String] = [:]
        let fm = FileManager.default
        let enumerator = fm.enumerator(at: folder, includingPropertiesForKeys: [.contentModificationDateKey])
        while let url = enumerator?.nextObject() as? URL {
            let date = (try? url.resourceValues(forKeys: [.contentModificationDateKey]))?.contentModificationDate
            let contents = fm.contents(atPath: url.path).map { $0.base64EncodedString() } ?? "<dir>"
            result[url.path] = "\(date?.timeIntervalSince1970 ?? 0) \(contents)"
        }
        return result
    }

    private func value(after flag: String, in words: [String]) -> String? {
        guard let i = words.firstIndex(of: flag), i + 1 < words.count else { return nil }
        return words[i + 1]
    }

    private func json(_ text: String) throws -> [String: Any] {
        let object = try JSONSerialization.jsonObject(with: Data(text.utf8))
        return try XCTUnwrap(object as? [String: Any], text)
    }
}
