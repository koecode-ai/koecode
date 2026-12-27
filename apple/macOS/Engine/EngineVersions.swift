// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import Darwin
import Foundation
import KoeWire
import os

/// Version negotiation between the app and its engine. The protocol range only
/// decides whether the app can talk to the engine; «older» is decided by the binary's version:
/// the running engine (`auth_status.app_version`) against the bundle's `koecode version`.
nonisolated enum EngineVersions {
    /// Which side is behind when the protocol ranges do not overlap.
    enum Incompatibility: Sendable, Equatable {
        /// The engine is behind: the bundle's binary replaces it («Actualizando el motor…»).
        case engineOlder
        /// The engine is ahead: only updating the app helps («Actualiza KoeCode…»).
        case appOlder
    }

    /// An engine whose newest line is below the app's oldest is the old one; one whose oldest
    /// is above the app's newest is the new one. Anything else (ranges that overlap yet the
    /// engine closed with `protocol_incompatible`, an unknown range) counts as an old engine:
    /// the bundle's binary is the one launchd runs, so replacing it is always the way forward.
    static func incompatibility(app: EngineProtocolRange, engine: EngineProtocolRange) -> Incompatibility {
        app.max < engine.min ? .appOlder : .engineOlder
    }

    /// Whether the running engine should restart into the bundle's binary. Equal versions:
    /// no. Two plain dotted versions (`2.3.0`, `v2.3.1`): by their numbers. Anything that does
    /// not order (`dev`, a `git describe` suffix) and differs: yes, since what launchd runs is
    /// always the bundle's binary.
    static func isEngine(_ engine: String, olderThan bundle: String) -> Bool {
        let engine = engine.trimmingCharacters(in: .whitespaces)
        let bundle = bundle.trimmingCharacters(in: .whitespaces)
        guard engine != bundle else { return false }
        guard let e = numbers(engine), let b = numbers(bundle) else { return true }
        for index in 0..<max(e.count, b.count) {
            let x = index < e.count ? e[index] : 0
            let y = index < b.count ? b[index] : 0
            if x != y { return x < y }
        }
        return false
    }

    /// `2.3.0` or `v2.3.0` as its numbers; nil for anything else.
    private static func numbers(_ version: String) -> [Int]? {
        var text = Substring(version)
        if text.first == "v" { text = text.dropFirst() }
        let parts = text.split(separator: ".", omittingEmptySubsequences: false)
        guard !parts.isEmpty else { return nil }
        var numbers: [Int] = []
        for part in parts {
            guard !part.isEmpty, part.allSatisfy(\.isASCII), let number = Int(part) else { return nil }
            numbers.append(number)
        }
        return numbers
    }

    /// The version in the first line of `koecode version`: `koecode <version> (…)`.
    static func parseVersionOutput(_ output: String) -> String? {
        guard let line = output.split(whereSeparator: \.isNewline).first else { return nil }
        let words = line.split(separator: " ", omittingEmptySubsequences: true)
        guard words.count >= 2, words[0] == "koecode" else { return nil }
        return String(words[1])
    }

    /// Runs `<binary> version` with the child's environment and reads its version; nil when
    /// it cannot run or does not say. The first line comes before anything that can fail
    /// (`engine_id` needs `$HOME`), so it is read whatever the exit status. Blocking: call it
    /// off the main actor.
    static func probeBundleVersion(binary: URL, environment: [String: String]) -> String? {
        let process = Process()
        process.executableURL = binary
        process.arguments = ["version"]
        process.environment = environment
        let output = Pipe()
        process.standardOutput = output
        process.standardError = FileHandle.nullDevice
        process.standardInput = FileHandle.nullDevice
        do {
            try process.run()
        } catch {
            Logger.engine.error("Could not run \(binary.path, privacy: .public) version: \(String(describing: error), privacy: .public)")
            return nil
        }
        let data = output.fileHandleForReading.readDataToEndOfFile()
        process.waitUntilExit()
        return parseVersionOutput(String(decoding: data, as: UTF8.self))
    }

    @concurrent
    static func probeBundleVersionOffMain(binary: URL, environment: [String: String]) async -> String? {
        probeBundleVersion(binary: binary, environment: environment)
    }

    /// The first frame an engine sends on a new connection (`auth_status`), read on a
    /// connection of its own that never says `hello`. For an engine that closed with
    /// `protocol_incompatible`, where the core keeps no ranges.
    static func probeAuthStatus(socketPath: String, timeout: Duration = .seconds(3)) async -> AuthStatus? {
        let transport = EngineUnixTransport.factory(socketPath: socketPath)()
        do {
            try await transport.open()
        } catch {
            return nil
        }
        let deadline = Task {
            try? await Task.sleep(for: timeout)
            transport.close()
        }
        defer {
            deadline.cancel()
            transport.close()
        }
        for await event in transport.incoming {
            guard case .message(let message) = event else { return nil }
            guard let frame = try? Frame.decode(message.data), case .authStatus(let status) = frame.message else {
                return nil
            }
            return status
        }
        return nil
    }
}

nonisolated extension EngineSocketProbe {
    /// The pid of the process listening on the socket (`LOCAL_PEERPID`): the engine to stop
    /// when one the app did not launch has to be replaced. Blocking: call it off the main actor.
    static func peerPID(_ path: String) -> pid_t? {
        guard let fd = connectedSocket(path) else { return nil }
        defer { close(fd) }
        var pid: pid_t = 0
        var length = socklen_t(MemoryLayout<pid_t>.size)
        guard getsockopt(fd, SOL_LOCAL, LOCAL_PEERPID, &pid, &length) == 0, pid > 0 else { return nil }
        return pid
    }

    @concurrent
    static func peerPIDOffMain(_ path: String) async -> pid_t? {
        peerPID(path)
    }
}
