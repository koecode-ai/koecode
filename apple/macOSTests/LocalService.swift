// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import Foundation
import XCTest

/// Build the shared app simulator once per test run and start a fresh process for each test.
final class LocalService {
    let folder: URL
    /// What the service wrote in its ready file.
    let ready: [String: Any]
    private let process: Process
    private let logURL: URL

    enum Failure: Error, CustomStringConvertible {
        case setup(String)
        var description: String {
            switch self {
            case .setup(let text): return text
            }
        }
    }

    private static let source = URL(fileURLWithPath: #filePath)
        .deletingLastPathComponent().deletingLastPathComponent().deletingLastPathComponent()
        .appendingPathComponent("engine")

    private static let command = "appsim"
    private static var built: URL?

    /// The derived-data folder the test bundle runs from (`…/Build/Products/Debug/…`): the build folder.
    private static var buildFolder: URL {
        var url = Bundle(for: LocalService.self).bundleURL
        while url.pathComponents.count > 1 {
            if url.lastPathComponent == "Build" { return url.deletingLastPathComponent() }
            url.deleteLastPathComponent()
        }
        return FileManager.default.temporaryDirectory
    }

    private static func goBinary() throws -> String {
        let env = ProcessInfo.processInfo.environment
        var candidates = [env["KOE_GO"]].compactMap { $0 }
        candidates += (env["PATH"] ?? "").split(separator: ":").map { "\($0)/go" }
        candidates += ["/opt/homebrew/bin/go", "/usr/local/go/bin/go", "/usr/local/bin/go"]
        guard let go = candidates.first(where: { FileManager.default.isExecutableFile(atPath: $0) }) else {
            throw Failure.setup("Go not found: the local services cannot be built here")
        }
        return go
    }

    private static func binary() throws -> URL {
        if let built { return built }
        let out = buildFolder.appendingPathComponent("\(command)/\(command)")
        let go = Process()
        go.executableURL = URL(fileURLWithPath: try goBinary())
        go.arguments = ["build", "-o", out.path, "./tools/\(command)"]
        go.currentDirectoryURL = source
        var env = ProcessInfo.processInfo.environment
        env["PATH"] = URL(fileURLWithPath: go.executableURL!.path).deletingLastPathComponent().path + ":/usr/bin:/bin"
        go.environment = env
        let log = Pipe()
        go.standardOutput = log
        go.standardError = log
        try go.run()
        let text = String(decoding: log.fileHandleForReading.readDataToEndOfFile(), as: UTF8.self)
        go.waitUntilExit()
        guard go.terminationStatus == 0 else { throw Failure.setup("go build of \(command) failed: \(text)") }
        built = out
        return out
    }

    init() throws {
        let command = Self.command
        folder = FileManager.default.temporaryDirectory.appendingPathComponent("\(command)-\(UUID().uuidString)")
        try FileManager.default.createDirectory(at: folder, withIntermediateDirectories: true)
        let readyURL = folder.appendingPathComponent("ready.json")
        process = Process()
        process.executableURL = try Self.binary()
        process.currentDirectoryURL = Self.source
        process.arguments = ["-ready", readyURL.path]
        // Its log goes to a file, never a pipe nobody drains.
        logURL = folder.appendingPathComponent("\(command).log")
        FileManager.default.createFile(atPath: logURL.path, contents: nil)
        process.standardOutput = FileHandle.nullDevice
        process.standardError = try FileHandle(forWritingTo: logURL)
        try process.run()
        let deadline = Date().addingTimeInterval(20)
        var object: [String: Any]?
        while Date() < deadline {
            if let data = try? Data(contentsOf: readyURL),
               let parsed = try? JSONSerialization.jsonObject(with: data) as? [String: Any] {
                object = parsed
                break
            }
            Thread.sleep(forTimeInterval: 0.05)
        }
        guard let object, let base = object["base_url"] as? String, URL(string: base)?.host == "127.0.0.1" else {
            process.terminate()
            let said = (try? String(contentsOf: logURL, encoding: .utf8)) ?? ""
            throw Failure.setup("\(command) did not get ready: \(said)")
        }
        ready = object
    }

    deinit { stop() }

    var baseURL: URL { URL(string: ready["base_url"] as! String)! }
    var audience: String { ready["audience"] as? String ?? "" }

    /// Stops the service: the app then cannot reach it.
    func stop() {
        if process.isRunning {
            process.terminate()
            process.waitUntilExit()
        }
        try? FileManager.default.removeItem(at: folder)
    }

    /// A control call under `/_local/`: POST, JSON in and out.
    func control(_ path: String, _ body: [String: Any]) async throws -> [String: Any] {
        var request = URLRequest(url: baseURL.appendingPathComponent(path))
        request.httpMethod = "POST"
        request.setValue("application/json", forHTTPHeaderField: "Content-Type")
        request.httpBody = try JSONSerialization.data(withJSONObject: body)
        let (data, response) = try await URLSession(configuration: .ephemeral).data(for: request)
        guard (response as? HTTPURLResponse)?.statusCode == 200,
              let object = try JSONSerialization.jsonObject(with: data) as? [String: Any] else {
            throw Failure.setup("\(path) refused: \(String(decoding: data, as: UTF8.self))")
        }
        return object
    }
}
