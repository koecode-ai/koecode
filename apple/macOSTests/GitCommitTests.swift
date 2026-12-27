// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import Foundation
import KoeWire
import XCTest
@testable import KoeCode

/// Commit from the Git viewer of the iPhone and the iPad: one `git.commit` for the session's
/// repository with the trimmed message, the new sha back, and the engine's reason when git
/// refuses. A `HostConnection` over the in-memory engine; the button's rule is plain logic.
@MainActor
final class GitCommitTests: XCTestCase {
    private let sessionId = UUID()
    private let repo = URL(fileURLWithPath: "/tmp/repo", isDirectory: true)
    private var engine: FakeEngine!
    private var script: Script!
    private var connection: HostConnection!
    private var identityRoot: URL?

    private final class Script: @unchecked Sendable {
        private let lock = NSLock()
        private var _failure: RPCError?

        /// What `git.commit` answers instead of a new commit.
        var failure: RPCError? {
            get { lock.withLock { _failure } }
            set { lock.withLock { _failure = newValue } }
        }

        func answer(_ rpc: RPC) -> RPCResult? {
            switch rpc.method {
            case RPCMethods.GitCommit.name:
                if let failure { return RPCResult(id: rpc.id, error: failure) }
                return RPCResult(id: rpc.id, RPCMethods.GitCommit.self, result: GitCommitResult(sha: "abc123"))
            case RPCMethods.SessionList.name:
                return RPCResult(id: rpc.id, RPCMethods.SessionList.self, result: SessionListResult(sessions: []))
            default:
                return RPCResult(id: rpc.id, result: [:])
            }
        }
    }

    override func setUp() async throws {
        try await super.setUp()
        engine = FakeEngine()
        let script = Script()
        self.script = script
        engine.rpcResponder = { script.answer($0) }
    }

    override func tearDown() async throws {
        await connection?.stop()
        connection = nil
        engine = nil
        if let identityRoot { try? FileManager.default.removeItem(at: identityRoot) }
        identityRoot = nil
        try await super.tearDown()
    }

    private func connect() async throws {
        let root = FileManager.default.temporaryDirectory
            .appendingPathComponent("koe-git-commit-\(UUID().uuidString.prefix(8))", isDirectory: true)
        try FileManager.default.createDirectory(at: root, withIntermediateDirectories: true)
        identityRoot = root
        let identity = try IOSTestIdentity.make(commonName: "Test iPhone", in: root)
        var configuration = HostConnection.Configuration(
            primary: EngineTCPEndpoint(host: "mac.local", port: 1), fallback: nil, identity: identity.device,
            trust: .pinned(identity.certificateDER), client: IOSClientScenarios.phoneInfo())
        configuration.timing.handshakeTimeout = .seconds(2)
        let factory = engine.factory
        configuration.wrapTransport = { _ in factory() }
        connection = HostConnection(configuration: configuration, appState: AppState())
        let connected = await connection.connect()
        XCTAssertTrue(connected.isConnected, "\(connected)")
    }

    private func sentCommits() -> [RPC] {
        engine.transports.flatMap(\.sentFrames).compactMap { frame in
            if case .rpc(let rpc) = frame.message, rpc.method == RPCMethods.GitCommit.name { return rpc }
            return nil
        }
    }

    func testCommitSendsTheSessionRepositoryAndMessageAndReturnsTheSha() async throws {
        try await connect()

        let sha = try await connection.gitDiffs.dataSource(for: sessionId).commit(message: "Fix the parser", repo: repo)

        XCTAssertEqual(sha, "abc123")
        let commit = try XCTUnwrap(sentCommits().first)
        XCTAssertEqual(commit.params?["session_id"], .string(EngineID.wire(sessionId)))
        XCTAssertEqual(commit.params?["repo_root"], .string("/tmp/repo"))
        XCTAssertEqual(commit.params?["message"], .string("Fix the parser"))
    }

    /// A hook that refuses: the engine's text reaches the user, not a generic failure.
    func testARefusedCommitThrowsTheEnginesReason() async throws {
        try await connect()
        script.failure = RPCError(code: .conflict, message: "pre-commit hook failed: lint")

        do {
            _ = try await connection.gitDiffs.dataSource(for: sessionId).commit(message: "WIP", repo: repo)
            XCTFail("the commit should have failed")
        } catch {
            XCTAssertEqual(error.localizedDescription, "pre-commit hook failed: lint")
        }
    }

    func testCommitWithoutAConnectionThrowsAndSendsNothing() async throws {
        try await connect()
        await connection.stop()

        do {
            _ = try await connection.gitDiffs.dataSource(for: sessionId).commit(message: "WIP", repo: repo)
            XCTFail("the commit should have failed")
        } catch {
            XCTAssertFalse(error.localizedDescription.isEmpty)
        }
        XCTAssertTrue(sentCommits().isEmpty)
    }

    func testTheButtonNeedsSomethingStagedAndAMessage() {
        XCTAssertFalse(GitCommitRules.canCommit(stagedCount: 0, message: "Fix"))
        XCTAssertFalse(GitCommitRules.canCommit(stagedCount: 2, message: ""))
        XCTAssertFalse(GitCommitRules.canCommit(stagedCount: 2, message: "  \n "))
        XCTAssertFalse(GitCommitRules.canCommit(stagedCount: 2, message: "Fix", isCommitting: true))
        XCTAssertTrue(GitCommitRules.canCommit(stagedCount: 1, message: "Fix"))
        XCTAssertEqual(GitCommitRules.message("  Fix the parser\n"), "Fix the parser")
        XCTAssertNil(GitCommitRules.message(" \n"))
    }
}
