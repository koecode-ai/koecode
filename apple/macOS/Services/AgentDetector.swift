// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.
//
// Finds Claude Code's executable on this Mac, for its MCP configuration (MCPServersService).
// Which agents are installed is the engine's to say (its catalogue, `agents.list`): the welcome
// and «New session» read it there.

import Foundation
import os

struct DetectedAgent: Identifiable {
    let id: AgentProviderType
    let type: AgentProviderType
    let path: String
    let version: String?

    var displayName: String { type.displayName }
    var icon: String { type.icon }
}

@MainActor
@Observable
class AgentDetector {

    private(set) var installedAgents: [DetectedAgent] = []
    private(set) var isDetecting: Bool = false

    init() {
        // MacOSServices calls detect().
    }

    func detect() async {
        isDetecting = true
        installedAgents = []
        defer { isDetecting = false }

        var agents: [DetectedAgent] = []

        if let claudePath = await findExecutable("claude") {
            let version = await getVersion(claudePath, args: ["--version"])
            agents.append(DetectedAgent(
                id: .claudeCode,
                type: .claudeCode,
                path: claudePath,
                version: version
            ))
        }

        installedAgents = agents
        let agentNames = agents.map { $0.displayName }.joined(separator: ", ")
        Logger.agentDetector.info("Detectados: \(agentNames, privacy: .public)")
    }

    /// Looks in the common locations, then in the app's own PATH.
    private func findExecutable(_ name: String) async -> String? {
        if let path = Self.locateExecutableSync(name: name) {
            return path
        }
        // The PATH is the app's, which does not read `~/.zshrc`.
        return await runProcess("/usr/bin/which", arguments: [name])
    }

    /// The common locations alone, without running a process.
    static func locateExecutableSync(name: String) -> String? {
        let home = NSHomeDirectory()
        let candidates = [
            "\(home)/.local/bin/\(name)",
            "\(home)/.nvm/versions/node/v22.12.0/bin/\(name)",
            "/usr/local/bin/\(name)",
            "/opt/homebrew/bin/\(name)",
            "/usr/bin/\(name)",
        ]
        for path in candidates where FileManager.default.isExecutableFile(atPath: path) {
            return path
        }
        return nil
    }

    private func getVersion(_ path: String, args: [String]) async -> String? {
        return await runProcess(path, arguments: args)
    }

    /// Off the main actor, as it waits for the process to end.
    private func runProcess(_ executablePath: String, arguments: [String]) async -> String? {
        return await withCheckedContinuation { continuation in
            DispatchQueue.global(qos: .userInitiated).async {
                let process = Process()
                process.executableURL = URL(fileURLWithPath: executablePath)
                process.arguments = arguments

                let pipe = Pipe()
                process.standardOutput = pipe
                process.standardError = FileHandle.nullDevice

                do {
                    try process.run()
                    process.waitUntilExit()

                    if process.terminationStatus == 0 {
                        let data = pipe.fileHandleForReading.readDataToEndOfFile()
                        if let output = String(data: data, encoding: .utf8)?.trimmingCharacters(in: .whitespacesAndNewlines),
                           !output.isEmpty {
                            let firstLine = output.components(separatedBy: .newlines).first ?? output
                            continuation.resume(returning: firstLine)
                            return
                        }
                    }
                } catch {
                    // Not installed or not runnable: no output.
                }

                continuation.resume(returning: nil)
            }
        }
    }

}
