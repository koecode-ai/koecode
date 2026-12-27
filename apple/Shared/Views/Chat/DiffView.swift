// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.
//
// View that shows code diffs in the chat
// Shows added (green), removed (red) and context (gray) lines

import SwiftUI

// MARK: - Line Presentation

private extension ChatDiffLine.LineType {
    var prefix: String {
        switch self {
        case .addition: return "+"
        case .deletion: return "-"
        case .context: return " "
        }
    }

    var backgroundColor: Color {
        switch self {
        case .addition: return Color.green.opacity(0.15)
        case .deletion: return Color.red.opacity(0.15)
        case .context: return Color.clear
        }
    }
}

// MARK: - Diff View

/// What the work thread puts over an edit's diff: the file's path as the
/// engine gave it, the notice of a cut diff and «Abrir en Archivos» when the file is inside the
/// project.
struct DiffThreadHeader {
    let path: String
    var truncatedNotice: String?
    var openInFiles: (() -> Void)?
}

/// A whole diff, folded when it is long.
struct DiffView: View {
    @Environment(\.threadDetail) private var colors
    private let model: ChatDiffModel
    private let thread: DiffThreadHeader?

    @Environment(\.chatDisclosure) private var chatDisclosure
    @State private var isExpanded = false

    init(diff: AgentDiffData, thread: DiffThreadHeader? = nil) {
        self.model = ChatDiffModel(diff)
        self.thread = thread
    }

    var body: some View {
        VStack(alignment: .leading, spacing: 0) {
            if let thread {
                threadHeader(thread)
            } else {
                fileHeader
            }

            if isExpanded || !model.isLong {
                diffContent
            } else {
                collapsedPreview
            }
        }
        .background(colors?.background ?? Color.systemGray6)
        .cornerRadius(8)
        .overlay(
            RoundedRectangle(cornerRadius: 8)
                .stroke(Color.systemGray4, lineWidth: 0.5)
        )
    }

    // MARK: - Subviews

    private var fileHeader: some View {
        HStack(spacing: 6) {
            Image(systemName: model.isNewFile ? "doc.badge.plus" : "doc.badge.ellipsis")
                .font(.caption)
                .foregroundColor(model.isNewFile ? .green : .blue)

            Text(model.fileName)
                .font(.caption)
                .fontWeight(.medium)
                .foregroundColor(.primary)
                .lineLimit(1)
                .truncationMode(.middle)

            Spacer()

            changesSummary

            if model.isLong {
                Button {
                    withAnimation(.easeInOut(duration: 0.2)) {
                        chatDisclosure { isExpanded.toggle() }
                    }
                } label: {
                    Image(systemName: isExpanded ? "chevron.up" : "chevron.down")
                        .font(.caption2)
                        .foregroundColor(.secondary)
                }
                #if os(macOS)
                .buttonStyle(.plain)
                #endif
            }
        }
        .padding(.horizontal, 10)
        .padding(.vertical, 8)
        .background(Color.systemGray5)
    }

    /// The thread's header: the path in monospace, then «Abrir en Archivos»; the cut notice under
    /// it. The +/− counts are on the step's line already.
    private func threadHeader(_ thread: DiffThreadHeader) -> some View {
        VStack(alignment: .leading, spacing: 4) {
            HStack(spacing: 8) {
                ThreadFileName(name: thread.path, open: thread.openInFiles)
                    .font(.system(.caption, design: .monospaced))
                    .foregroundColor(colors?.secondary ?? .secondary)
                Spacer(minLength: 8)
                if model.isLong {
                    expandButton
                }
            }
            if let notice = thread.truncatedNotice {
                Label(notice, systemImage: "scissors")
                    .labelStyle(.titleAndIcon)
                    .font(.caption2)
                    .foregroundColor(colors?.secondary ?? .secondary)
            }
        }
        .padding(.horizontal, 10)
        .padding(.vertical, 6)
    }

    private var expandButton: some View {
        Button {
            withAnimation(.easeInOut(duration: 0.2)) {
                chatDisclosure { isExpanded.toggle() }
            }
        } label: {
            Image(systemName: isExpanded ? "chevron.up" : "chevron.down")
                .font(.caption2)
                .foregroundColor(colors?.secondary ?? .secondary)
                .frame(minWidth: ThreadFileName.target, minHeight: ThreadFileName.target)
                .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .accessibilityLabel(Text(ThreadFormat.disclosureLabel(isOpen: isExpanded)))
        .accessibilityValue(Text(isExpanded ? L10n.expanded : L10n.collapsed))
    }

    private var changesSummary: some View {
        HStack(spacing: 4) {
            if model.additions > 0 {
                Text("+\(model.additions)")
                    .font(.caption2)
                    .fontWeight(.medium)
                    .foregroundColor(.green)
            }
            if model.deletions > 0 {
                Text("-\(model.deletions)")
                    .font(.caption2)
                    .fontWeight(.medium)
                    .foregroundColor(.red)
            }
        }
    }

    private var diffContent: some View {
        ChatDiffLinesView(lines: model.lines)
    }

    private var collapsedPreview: some View {
        VStack(alignment: .leading, spacing: 0) {
            ChatDiffLinesView(lines: Array(model.previewLines))

            HStack {
                Spacer()
                Text(L10n.linesMore(count: model.hiddenLineCount))
                    .font(.caption2)
                    .foregroundColor(colors?.secondary ?? .secondary)
                Spacer()
            }
            .padding(.vertical, 6)
            .background(Color.systemGray5.opacity(0.5))
        }
    }
}

// MARK: - Chat Diff Lines

/// The diff's lines, scrolled sideways when one is longer than the box. Every row is as wide as
/// the box at least, so an added or removed line's colour fills its row and not only its text.
struct ChatDiffLinesView: View {
    let lines: [ChatDiffLine]
    @State private var width: CGFloat = 0

    var body: some View {
        ScrollView(.horizontal, showsIndicators: false) {
            VStack(alignment: .leading, spacing: 0) {
                ForEach(lines) { line in
                    ChatDiffLineView(line: line)
                }
            }
            .frame(minWidth: width, alignment: .leading)
        }
        .onScrollGeometryChange(for: CGFloat.self) { $0.containerSize.width } action: { _, new in
            width = new
        }
    }
}

// MARK: - Chat Diff Line View

struct ChatDiffLineView: View {
    @Environment(\.threadDetail) private var colors
    let line: ChatDiffLine

    var body: some View {
        HStack(spacing: 0) {
            Text("\(line.lineNumber)")
                .font(.system(size: 10, design: .monospaced))
                .foregroundColor(colors?.secondary ?? .secondary)
                .frame(width: 28, alignment: .trailing)
                .padding(.trailing, 4)

            Text(line.type.prefix)
                .font(.system(size: 11, design: .monospaced))
                .foregroundColor(lineColor)
                .frame(width: 12)

            Text(line.content.isEmpty ? " " : line.content)
                .font(.system(size: 11, design: .monospaced))
                .foregroundColor(lineColor)
                .fixedSize(horizontal: true, vertical: false)
        }
        .padding(.horizontal, 6)
        .padding(.vertical, 1)
        .frame(maxWidth: .infinity, alignment: .leading)
        .background(line.type.backgroundColor)
    }

    private var lineColor: Color {
        switch line.type {
        case .addition: return colors?.added ?? Color(red: 0.2, green: 0.6, blue: 0.2)
        case .deletion: return colors?.removed ?? Color(red: 0.7, green: 0.2, blue: 0.2)
        case .context: return colors?.secondary ?? .secondary
        }
    }
}

// MARK: - Preview

#Preview {
    VStack(spacing: 16) {
        DiffView(diff: AgentDiffData(
            filePath: "ContentView.swift",
            hunks: [
                AgentDiffHunk(oldStart: 1, oldLines: 5, newStart: 1, newLines: 8, lines: [
                    AgentDiffLine(type: .context, content: "import SwiftUI"),
                    AgentDiffLine(type: .context, content: ""),
                    AgentDiffLine(type: .deletion, content: "struct OldView: View {"),
                    AgentDiffLine(type: .addition, content: "struct NewView: View {"),
                    AgentDiffLine(type: .addition, content: "    @State private var count = 0"),
                    AgentDiffLine(type: .context, content: ""),
                    AgentDiffLine(type: .context, content: "    var body: some View {"),
                    AgentDiffLine(type: .deletion, content: "        Text(\"Hello\")"),
                    AgentDiffLine(type: .addition, content: "        VStack {"),
                    AgentDiffLine(type: .addition, content: "            Text(\"Count: \\(count)\")"),
                    AgentDiffLine(type: .addition, content: "            Button(\"Increment\") { count += 1 }"),
                    AgentDiffLine(type: .addition, content: "        }"),
                    AgentDiffLine(type: .context, content: "    }"),
                    AgentDiffLine(type: .context, content: "}")
                ])
            ]
        ))

        DiffView(diff: AgentDiffData(
            filePath: "NewFile.swift",
            isNewFile: true,
            hunks: [
                AgentDiffHunk(oldStart: 0, oldLines: 0, newStart: 1, newLines: 3, lines: [
                    AgentDiffLine(type: .addition, content: "import Foundation"),
                    AgentDiffLine(type: .addition, content: ""),
                    AgentDiffLine(type: .addition, content: "let greeting = \"Hello\"")
                ])
            ]
        ))
    }
    .padding()
}


struct ThreadFileName: View {
    let name: String
    let open: (() -> Void)?

    #if os(iOS)
    static let target: CGFloat = 44
    #else
    static let target: CGFloat = 0
    #endif

    var body: some View {
        if let open {
            Button(action: open) {
                text.underline(color: .secondary.opacity(0.45))
                    .frame(minWidth: Self.target, minHeight: Self.target)
                    .contentShape(Rectangle())
            }
            .buttonStyle(.plain)
            .accessibilityHint(Text(L10n.threadOpenInFiles))
        } else {
            text.macTextSelection()
        }
    }

    private var text: some View {
        Text(verbatim: name).lineLimit(1).truncationMode(.middle)
    }
}
