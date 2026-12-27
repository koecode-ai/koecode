// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import Foundation
import XCTest
@testable import KoeCode

extension EngineHarness {
    /// `serve --embedded` on the harness's folders through a shell that exits at once, so
    /// launchd becomes the engine's parent, as with the child of an app that was killed. The
    /// engine is killed when `testCase` ends.
    @MainActor
    func launchLeftBehind(for testCase: XCTestCase) async throws -> pid_t {
        let pidFile = root.appendingPathComponent("left-behind.pid")
        let shell = Process()
        shell.executableURL = URL(fileURLWithPath: "/bin/sh")
        shell.arguments = ["-c", "\"$0\" serve --embedded --data-dir \"$1\" --socket \"$2\" --listen none"
                           + " </dev/null >>\"$3\" 2>&1 & echo $! >\"$4\"",
                           binary.path, dataDir.path, socketPath, logURL.path, pidFile.path]
        shell.environment = environment
        try shell.run()
        shell.waitUntilExit()
        let text = try String(contentsOf: pidFile, encoding: .utf8)
        guard let pid = pid_t(text.trimmingCharacters(in: .whitespacesAndNewlines)) else {
            throw HarnessError.setup("no pid for the left-behind engine")
        }
        testCase.addTeardownBlock { Darwin.kill(pid, SIGKILL) }
        let socketPath = socketPath
        try await waitUntil(15, "the left-behind engine's socket") {
            EngineSocketProbe.accepts(socketPath) && EngineLeftBehind.parentPID(of: pid) == 1
        }
        return pid
    }
}
