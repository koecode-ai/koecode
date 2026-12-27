// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import Testing
import Foundation
@testable import KoeCode

/// The test host is a KoeCode.app built like the real one, so its bundle carries the koecode
/// engine and its LaunchAgent. These tests only read the bundle and run
/// `koecode version` against a temporary data dir: no `serve`, no user data.
@Suite("Engine bundle")
struct EngineBundleTests {
    private let contents = Bundle.main.bundleURL.appendingPathComponent("Contents")
    // Contents/Helpers, not Contents/MacOS: on a case-insensitive volume MacOS/koecode would be
    // the app's own executable, MacOS/KoeCode.
    private var engine: URL { contents.appendingPathComponent("Helpers/koecode") }
    private var agentPlist: URL {
        contents.appendingPathComponent("Library/LaunchAgents/ai.koecode.engine.plist")
    }

    @Test func engineBinaryIsInTheBundle() {
        #expect(FileManager.default.isExecutableFile(atPath: engine.path))
    }

    @Test func engineArchitecturesFollowTheConfiguration() throws {
        let run = try Self.run("/usr/bin/lipo", ["-archs", engine.path])
        #expect(run.status == 0)
        let archs = Set(run.stdout.split(whereSeparator: \.isWhitespace).map(String.init))
        #if DEBUG
        #expect(archs == ["arm64"])
        #else
        #expect(archs == ["arm64", "x86_64"])
        #endif
    }

    @Test func engineBinaryAndAppAreSigned() throws {
        let binary = try Self.run("/usr/bin/codesign", ["--verify", "--strict", "--verbose=2", engine.path])
        #expect(binary.status == 0, "\(binary.stderr)")
        let app = try Self.run("/usr/bin/codesign",
                               ["--verify", "--deep", "--strict", "--verbose=2", Bundle.main.bundleURL.path])
        #expect(app.status == 0, "\(app.stderr)")
    }

    @Test func engineVersionRunsWithATemporaryDataDir() throws {
        let dataDir = FileManager.default.temporaryDirectory
            .appendingPathComponent("koecode-bundle-test-\(UUID().uuidString)")
        try FileManager.default.createDirectory(at: dataDir, withIntermediateDirectories: true)
        defer { try? FileManager.default.removeItem(at: dataDir) }

        let run = try Self.run(engine.path, ["version", "--data-dir", dataDir.path])
        #expect(run.status == 0, "\(run.stderr)")
        let firstLine = run.stdout.split(separator: "\n").first.map(String.init) ?? ""
        let versionLine = #"^koecode \S+ \(darwin/\w+, protocol \d+ \(min \d+\)\)$"#
        #expect(firstLine.range(of: versionLine, options: .regularExpression) != nil, "\(firstLine)")
    }

    @Test func launchAgentPlistPointsAtTheEmbeddedEngine() throws {
        let data = try Data(contentsOf: agentPlist)
        let plist = try #require(
            try PropertyListSerialization.propertyList(from: data, format: nil) as? [String: Any])
        #expect(plist["Label"] as? String == "ai.koecode.engine")
        #expect(plist["BundleProgram"] as? String == "Contents/Helpers/koecode")
        // No port forced: the engine's default address, only once the cut-over handed over the
        // identity and while the user's setting of the local network is on. The same arguments
        // as the child's.
        #expect(plist["ProgramArguments"] as? [String] == ["koecode", "serve", "--embedded"])
        let child = EngineServiceConfiguration(binary: engine, agent: AbsentEngineAgent())
        #expect(Array((plist["ProgramArguments"] as? [String] ?? []).dropFirst()) == child.childArguments)
        // Restarted only after an abnormal exit, so `engine.shutdown` leaves it stopped.
        #expect(plist["KeepAlive"] as? [String: Bool] == ["SuccessfulExit": false])
        #expect(plist["RunAtLoad"] as? Bool == true)
        // It runs the user's sessions.
        #expect(plist["ProcessType"] as? String == "Interactive")
        let associated = try #require(plist["AssociatedBundleIdentifiers"] as? [String])
        #expect(associated == [Bundle.main.bundleIdentifier].compactMap { $0 })

        let program = Bundle.main.bundleURL
            .appendingPathComponent(try #require(plist["BundleProgram"] as? String))
        #expect(FileManager.default.isExecutableFile(atPath: program.path))
    }

    @Test func launchAgentPlistIsNotAResource() throws {
        let resources = contents.appendingPathComponent("Resources")
        let names = FileManager.default.enumerator(atPath: resources.path)?
            .compactMap { ($0 as? String).map { ($0 as NSString).lastPathComponent } } ?? []
        #expect(!names.contains("ai.koecode.engine.plist"))
        #expect(Bundle.main.url(forResource: "ai.koecode.engine", withExtension: "plist") == nil)
    }

    @Test func appExecutableIsStillTheApp() throws {
        #expect(Bundle.main.object(forInfoDictionaryKey: "CFBundleExecutable") as? String == "KoeCode")
        let executable = try #require(Bundle.main.executableURL)
        #expect(executable.deletingLastPathComponent().lastPathComponent == "MacOS")
        // Exact-case listing: a "koecode" here would be the engine overwriting the app.
        let macOS = try FileManager.default.contentsOfDirectory(atPath: executable.deletingLastPathComponent().path)
        #expect(macOS.contains("KoeCode"))
        #expect(!macOS.contains("koecode"))
        #expect(try Data(contentsOf: executable) != Data(contentsOf: engine))
        // Go stamps its build info header into every binary it links: the engine has it, the app not.
        #expect(try Self.countGoBuildInfo(engine) > 0)
        #expect(try Self.countGoBuildInfo(executable) == 0)
    }

    private static func countGoBuildInfo(_ file: URL) throws -> Int {
        let run = try run("/usr/bin/grep", ["-c", "-a", "Go buildinf:", file.path])
        return Int(run.stdout.trimmingCharacters(in: .whitespacesAndNewlines)) ?? -1
    }

    private struct Run { let status: Int32; let stdout: String; let stderr: String }

    private static func run(_ tool: String, _ arguments: [String]) throws -> Run {
        let process = Process()
        process.executableURL = URL(fileURLWithPath: tool)
        process.arguments = arguments
        process.standardInput = FileHandle.nullDevice
        let out = Pipe(), err = Pipe()
        process.standardOutput = out
        process.standardError = err
        try process.run()
        let stdout = out.fileHandleForReading.readDataToEndOfFile()
        let stderr = err.fileHandleForReading.readDataToEndOfFile()
        process.waitUntilExit()
        return Run(status: process.terminationStatus,
                   stdout: String(decoding: stdout, as: UTF8.self),
                   stderr: String(decoding: stderr, as: UTF8.self))
    }
}
