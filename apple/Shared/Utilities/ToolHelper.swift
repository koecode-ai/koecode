// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.
//
// Utilities for the agents' tools, shared between iOS and macOS

import Foundation

/// Names, details and icons of the agents' tools.
public struct ToolHelper {

    /// What a tool call is about, from its input as a JSON string.
    /// - Parameters:
    ///   - inputString: The tool's input as JSON; nil gives an empty detail.
    ///   - tool: The tool's name.
    ///   - maxLength: The longest text shown before it is cut.
    /// - Returns: The detail, ready to follow the tool's name (": main.swift").
    public static func extractDetail(
        fromInputString inputString: String?,
        tool: String,
        maxLength: Int = 40
    ) -> String {
        guard let inputString = inputString,
              let data = inputString.data(using: .utf8),
              let input = try? JSONSerialization.jsonObject(with: data) as? [String: Any] else {
            return ""
        }
        return extractDetail(from: input, tool: tool, maxLength: maxLength)
    }

    /// What a tool call is about, from its input.
    /// - Parameters:
    ///   - input: The tool's input.
    ///   - tool: The tool's name.
    ///   - maxLength: The longest text shown before it is cut.
    /// - Returns: The detail, ready to follow the tool's name (": main.swift").
    public static func extractDetail(
        from input: [String: Any]?,
        tool: String,
        maxLength: Int = 40
    ) -> String {
        guard let input = input else { return "" }

        if isSubagentLauncher(tool), let description = input["description"] as? String {
            return ": \(description)"
        }
        if let filePath = input["file_path"] as? String {
            return ": \((filePath as NSString).lastPathComponent)"
        } else if let command = input["command"] as? String {
            let truncated = String(command.prefix(maxLength))
            return ": \(truncated)\(command.count > maxLength ? "..." : "")"
        } else if let pattern = input["pattern"] as? String {
            let truncated = String(pattern.prefix(maxLength))
            return ": \(truncated)\(pattern.count > maxLength ? "..." : "")"
        } else if let query = input["query"] as? String {
            let truncated = String(query.prefix(maxLength))
            return ": \(truncated)\(query.count > maxLength ? "..." : "")"
        } else if let url = input["url"] as? String {
            if let urlObj = URL(string: url), let host = urlObj.host {
                return ": \(host)"
            }
            return ": \(String(url.prefix(maxLength)))"
        }

        return ""
    }

    /// Whether the tool launches a subagent ("Task" in older versions of the CLI).
    public static func isSubagentLauncher(_ name: String) -> Bool {
        name == "Agent" || name == "Task"
    }

    /// Whether the name comes from an MCP server (`mcp__server__tool`).
    public static func isMCPTool(_ name: String) -> Bool {
        name.hasPrefix("mcp__")
    }

    /// The name to show: an MCP tool loses its prefix and reads "server · tool"
    /// (mcp__koecode__list_tasks → "koecode · list_tasks"); any other stays as it is.
    public static func displayName(_ name: String) -> String {
        guard isMCPTool(name) else { return name }
        let parts = name.components(separatedBy: "__")
        guard parts.count >= 3 else { return name }
        let server = parts[1]
        let tool = parts.dropFirst(2).joined(separator: "__")
        return "\(server) · \(tool)"
    }

    /// The tool's SF Symbol.
    public static func iconForTool(_ name: String) -> String {
        // A plug stands for external servers.
        if isMCPTool(name) {
            return "powerplug"
        }
        switch name.lowercased() {
        case "read":
            return "doc.text"
        case "write":
            return "doc.badge.plus"
        case "edit":
            return "pencil"
        case "bash":
            return "terminal"
        case "glob":
            return "magnifyingglass"
        case "grep":
            return "text.magnifyingglass"
        case "task", "agent":
            return "person.2"
        case "webfetch":
            return "globe"
        case "websearch":
            return "magnifyingglass.circle"
        case "lsp":
            return "chevron.left.forwardslash.chevron.right"
        case "notebookedit":
            return "book"
        case "todoread", "todowrite":
            return "checklist"
        default:
            return "wrench"
        }
    }
}
