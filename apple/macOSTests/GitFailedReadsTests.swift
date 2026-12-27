// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import KoeWire
import SwiftUI
import XCTest
@testable import KoeCode

/// A repository git cannot read is not one without changes: what was loaded stays, and the first load
/// says why.
@MainActor
final class GitFailedReadsTests: XCTestCase {
    private let repo = URL(fileURLWithPath: "/recetas", isDirectory: true)
    private let source = DiffSource()

    func testTheEnginesRefusalIsAFailure() async throws {
        let fake = FakeEngine()
        fake.rpcResponder = { RPCResult(id: $0.id, error: RPCError(code: .internal, message: "git: index file corrupt")) }
        let client = EngineClient(configuration: fake.configuration())
        _ = await client.connect()
        addTeardownBlock { await client.disconnect() }
        let git = EngineGitDiffRegistry(), files = EngineFileExplorerRegistry()
        git.engine = { client }
        files.engine = { client }
        do {
            let changes = try await git.dataSource(for: UUID()).loadAllChanges(repo: repo)
            XCTFail("read as \(changes)")
        } catch {
            XCTAssertTrue(error.localizedDescription.contains("index file corrupt"), error.localizedDescription)
        }
        let statuses = await files.dataSource(for: UUID()).gitStatus(workingDirectory: repo, invalidate: false)
        XCTAssertNil(statuses)
    }

    /// Also when the repository comes back with the status an unreadable one has: none.
    func testTheViewerKeepsWhatItLoadedAndLoadsAgainOnceRepaired() async throws {
        source.show(unstaged: ["menu.txt"])
        let counts = try show()
        try await wait("the load") { counts.all == [1] }

        source.readFailure = "index file corrupt"
        source.show(unstaged: ["menu.txt"])
        try await Task.sleep(for: .milliseconds(500))
        XCTAssertEqual(counts.all, [1])

        source.readFailure = nil
        source.clean()
        try await wait("the reload") { counts.all == [1, 0] }
    }

    func testAFirstLoadThatFailsIsNoCleanRepository() async throws {
        source.readFailure = "index file corrupt"
        let counts = try show()
        try await Task.sleep(for: .milliseconds(500))
        XCTAssertEqual(counts.all, [])

        source.readFailure = nil
        source.clean()
        try await wait("the reload") { counts.all == [0] }
    }

    func testTheSessionsSummaryKeepsWhatItHad() async throws {
        var config = SessionSnapshot(id: UUID())
        config.fullPath = repo.path
        let session = MacPanelResources(info: config, agent: MacTerminal(
            client: EngineClient(configuration: FakeEngine().configuration()), engineSessionId: config.id.uuidString,
            slot: .agent))
        session.gitSource = source
        session.repos = [WorkspaceRepo(name: "recetas", root: repo)]
        source.unstaged = ["menu.txt"]
        await session.refreshGitChangesCount()
        XCTAssertEqual(session.gitChangesCount, 1)

        source.readFailure = "index file corrupt"
        await session.refreshGitChangesCount()
        XCTAssertEqual(session.gitChangesCount, 1)
    }

    // MARK: Helpers

    private final class Counts {
        var all: [Int] = []
    }

    /// The viewer in a window, and the totals it reports.
    private func show() throws -> Counts {
        let counts = Counts()
        let window = NSWindow(contentRect: CGRect(x: -30000, y: -30000, width: 1000, height: 500), styleMask: [.borderless],
                              backing: .buffered, defer: false)
        window.isReleasedWhenClosed = false
        window.contentView = NSHostingView(rootView: GitDiffSplitView(
            repositoryPath: repo, dataSource: source, sessionId: UUID(), onChangesCountUpdated: { counts.all.append($0) }))
        window.orderBack(nil)
        addTeardownBlock { @MainActor in
            window.contentView = nil
            window.orderOut(nil)
        }
        return counts
    }

    private func wait(_ what: String, _ condition: () -> Bool) async throws {
        let deadline = Date().addingTimeInterval(10)
        while !condition() {
            guard Date() < deadline else { return XCTFail("timed out waiting for \(what)") }
            try await Task.sleep(for: .milliseconds(20))
        }
    }
}
