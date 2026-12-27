// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.
//
// Compact view that shows tool details (Read, Grep, Glob)
// Style similar to DiffView: monospace, compact, technical
//
// Note: ToolDetailData is defined in Shared/Models/ToolDetailData.swift

import SwiftUI

// MARK: - Tool Detail View

/// Compact view of a tool's result.
struct ToolDetailView: View {
    let data: ToolDetailData

    var body: some View {
        VStack(alignment: .leading, spacing: 0) {
            HStack(spacing: 6) {
                Image(systemName: toolIcon)
                    .font(.caption)
                    .foregroundColor(toolColor)

                Text(data.toolName)
                    .font(.system(size: 11, weight: .semibold, design: .monospaced))
                    .foregroundColor(.secondary)

                Text("·")
                    .foregroundColor(.secondary)

                Text(data.resultInfo)
                    .font(.system(size: 11, weight: .medium, design: .monospaced))
                    .foregroundColor(toolColor)

                Spacer(minLength: 0)
            }
            .padding(.horizontal, 10)
            .padding(.vertical, 6)
            .background(Color.systemGray5)

            VStack(alignment: .leading, spacing: 2) {
                Text(data.primaryInfo)
                    .font(.system(size: 12, design: .monospaced))
                    .foregroundColor(.primary)
                    .lineLimit(1)
                    .truncationMode(.middle)

                if let secondary = data.secondaryInfo {
                    Text(secondary)
                        .font(.system(size: 10, design: .monospaced))
                        .foregroundColor(.secondary)
                }
            }
            .padding(.horizontal, 10)
            .padding(.vertical, 8)
        }
        .background(Color.systemGray6)
        .cornerRadius(8)
        .overlay(
            RoundedRectangle(cornerRadius: 8)
                .stroke(Color.systemGray4, lineWidth: 0.5)
        )
    }

    private var toolIcon: String {
        switch data.toolName {
        case "Read": return "doc.text"
        case "Search": return "magnifyingglass"
        case "Glob": return "folder"
        case "Web": return "globe"
        case "Fetch": return "arrow.down.doc"
        default: return "wrench"
        }
    }

    private var toolColor: Color {
        switch data.toolName {
        case "Read": return .blue
        case "Search": return .orange
        case "Glob": return .purple
        case "Web": return .cyan
        case "Fetch": return .teal
        default: return .gray
        }
    }
}

// MARK: - Preview

#Preview {
    VStack(spacing: 12) {
        ToolDetailView(data: .fromRead(
            filePath: "/Users/dev/Project/Sources/ContentView.swift",
            numLines: 15,
            totalLines: 140,
            startLine: 1
        ))

        ToolDetailView(data: .fromRead(
            filePath: "/Users/dev/Project/Sources/VeryLongFileName.swift",
            numLines: 50,
            totalLines: 200,
            startLine: 100
        ))

        ToolDetailView(data: .fromGrep(
            pattern: "glassEffect",
            path: "/Users/dev/Project/iOS",
            numFiles: 3
        ))

        ToolDetailView(data: .fromGlob(
            pattern: "**/*.swift",
            path: "/Users/dev/Project/iOS/Views",
            numFiles: 6,
            truncated: false
        ))

        ToolDetailView(data: .fromGlob(
            pattern: "**/*",
            path: nil,
            numFiles: 100,
            truncated: true
        ))
    }
    .padding()
}
