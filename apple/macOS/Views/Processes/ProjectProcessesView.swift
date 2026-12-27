// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.
//
// Processes panel docked in a session on macOS: the shared panel over the
// engine's processes of the project.

import SwiftUI
import AppKit

struct ProjectProcessesView: View {
    let project: ProjectSummary
    @Binding var selection: UUID?
    @Binding var isExpanded: Bool
    @Binding var height: Double

    @Environment(MacOSServices.self) private var services
    @State private var actionError: String?

    var body: some View {
        let engine = services.processService.engineSource(for: project.id)
        VStack(spacing: 0) {
            EngineDataStatusBanner(status: engine.status)
            ProjectProcessesPanel(
                processes: services.processSummaries(for: project),
                selection: $selection,
                actionError: $actionError,
                actions: actions,
                isExpanded: $isExpanded,
                height: $height
            ) { process in
                EngineProcessOutputView(source: engine, processId: process.id)
            }
        }
    }

    private var actions: ProjectProcessActions {
        let projectId = project.id
        let service = services.processService
        return ProjectProcessActions(
            start: { id in Task { report(await service.start(id, in: projectId)) } },
            stop: { id in Task { report(await service.stop(id, in: projectId)) } },
            restart: { id in Task { report(await service.restart(id, in: projectId)) } },
            remove: { id in Task { report(await service.remove(id, from: projectId)) } },
            save: { process in
                // The engine answers later: its errors show as the panel's action error.
                Task { report(await service.save(process, in: projectId)) }
                return nil
            },
            openURL: { url in
                if let url = URL(string: url) { NSWorkspace.shared.open(url) }
            }
        )
    }

    private func report<Success>(_ result: Result<Success, ProjectProcessError>) {
        if case .failure(let error) = result {
            actionError = error.localizedMessage
        }
    }

    private func report(_ error: ProjectProcessError?) {
        if let error { actionError = error.localizedMessage }
    }
}

/// The output of a process run by the engine, as plain text (`process.output`): the live
/// terminal of an engine process comes with `MacTerminal`. It is
/// read again while shown, and at once when the process changes.
private struct EngineProcessOutputView: View {
    let source: EngineProcessSource
    let processId: UUID

    @State private var lines: [String] = []
    @State private var error: String?

    private static let refresh: Duration = .seconds(2)
    private static let lineCount = 1_000

    var body: some View {
        ScrollViewReader { proxy in
            ScrollView {
                VStack(alignment: .leading, spacing: 0) {
                    if let error {
                        Text(error)
                            .foregroundStyle(.orange)
                            .padding(.bottom, 4)
                    }
                    Text(lines.joined(separator: "\n"))
                        .foregroundStyle(Color(white: 0.9))
                        .textSelection(.enabled)
                        .frame(maxWidth: .infinity, alignment: .leading)
                    Color.clear.frame(height: 1).id(Self.bottom)
                }
                .font(.system(size: 12, design: .monospaced))
                .padding(.vertical, 6)
            }
            .onChange(of: lines) { proxy.scrollTo(Self.bottom, anchor: .bottom) }
        }
        .task(id: TaskKey(processId: processId, rev: source.revision(of: processId))) {
            while !Task.isCancelled {
                await load()
                try? await Task.sleep(for: Self.refresh)
            }
        }
    }

    private static let bottom = "bottom"

    private struct TaskKey: Equatable {
        let processId: UUID
        let rev: Int64?
    }

    private func load() async {
        do {
            let fresh = try await source.outputLines(processId, lines: Self.lineCount)
            if fresh != lines { lines = fresh }
            error = nil
        } catch {
            self.error = EngineProcessWire.error(error).localizedMessage
        }
    }
}
