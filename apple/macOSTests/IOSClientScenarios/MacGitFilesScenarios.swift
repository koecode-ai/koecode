// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import Foundation
import KoeWire
import XCTest
@testable import KoeCode

/// The Mac's Git tab, file explorer and Git summary over its engine: the
/// registries `EngineGitFiles` feeds, against a real engine and a real repository in the
/// session's folder.
extension IOSClientScenarios {
    /// On the Mac, the repository, branch, changes, diff contents and
    /// summary are git's; a change refreshes the Git watcher and the explorer's; the tree and
    /// an opened file are the folder's.
    @MainActor
    func testMacGitAndFilesGoThroughTheEngine() async throws {
        let engine = try await startTCPEngine(try agentEngineOptions())
        let mac = unixClient(engine, name: "P17-05 Mac")
        try await connectOrFail(mac, engine)
        let project = try await createProject("GitFicheros", on: engine, with: mac)
        let session = try await createSession("git", in: project, with: mac)
        let sessionID = try XCTUnwrap(EngineID.app(session.id))
        let root = URL(fileURLWithPath: session.fullPath, isDirectory: true)
        try runGit(["init", "-q", "-b", "main"], in: root)
        try runGit(["config", "user.email", "test@example.com"], in: root)
        try runGit(["config", "user.name", "Test"], in: root)
        let tracked = root.appendingPathComponent("leeme.txt")
        try "uno\ndos\n".write(to: tracked, atomically: true, encoding: .utf8)
        try runGit(["add", "."], in: root)
        try runGit(["commit", "-q", "-m", "primero"], in: root)
        try "uno\ndos\ntres\n".write(to: tracked, atomically: true, encoding: .utf8)
        try "nuevo\n".write(to: root.appendingPathComponent("nuevo.txt"), atomically: true, encoding: .utf8)

        let gitFiles = EngineGitFiles { mac }
        let git = gitFiles.gitDiffs.dataSource(for: sessionID)

        let repos = await git.repositories(workingDirectory: root)
        XCTAssertEqual(repos.map { $0.root.resolvingSymlinksInPath().path }, [root.resolvingSymlinksInPath().path])
        let repo = try XCTUnwrap(repos.first?.root)
        let branch = await git.currentBranch(repo: repo)
        XCTAssertEqual(branch, "main")
        let changes = try await git.loadAllChanges(repo: repo)
        XCTAssertEqual(changes.unstaged.map(\.path), ["leeme.txt"])
        XCTAssertEqual(changes.untracked.map(\.path), ["nuevo.txt"])
        XCTAssertEqual(GitStatusSummary(branch: branch, changes: changes),
                       GitStatusSummary(branch: "main", filesChanged: 2, additions: 1, deletions: 0))
        let head = await git.fileContent(.head, path: "leeme.txt", repo: repo)
        let working = await git.fileContent(.working, path: "leeme.txt", repo: repo)
        XCTAssertEqual(head.text, "uno\ndos\n")
        XCTAssertEqual(working.text, "uno\ndos\ntres\n")

        // A save of the diff goes only over the text it was typed over.
        let version = try XCTUnwrap(working.version)
        try "agente\n".write(to: tracked, atomically: true, encoding: .utf8)
        let refused = await git.saveFileContent(path: "leeme.txt", repo: repo, content: "mío\n", replacing: version)
        XCTAssertEqual(refused, .changed)
        XCTAssertEqual(try String(contentsOf: tracked, encoding: .utf8), "agente\n")
        let now = await git.fileContent(.working, path: "leeme.txt", repo: repo)
        let saved = await git.saveFileContent(path: "leeme.txt", repo: repo, content: "mío\n", replacing: now.version)
        XCTAssertTrue(saved.isSaved)
        XCTAssertEqual(try String(contentsOf: tracked, encoding: .utf8), "mío\n")

        // A change in the folder reaches the Git tab's watcher (`git.changed`).
        let gitChanged = expectation(description: "git.changed reaches the Git tab")
        gitChanged.assertForOverFulfill = false
        let gitToken = git.watchChanges(repo: repo) { gitChanged.fulfill() }
        let gitTouch = keepTouching(root.appendingPathComponent("leeme.txt"))
        await fulfillment(of: [gitChanged], timeout: 15)
        gitTouch.cancel()
        gitToken?.stop()

        // The explorer: the tree and an opened file are the folder's, and a new file refreshes it.
        let files = gitFiles.fileExplorers.dataSource(for: sessionID)
        let listed = await files.children(of: root, depth: 0)
        let onDisk = try FileManager.default.contentsOfDirectory(atPath: root.path).filter { !$0.hasPrefix(".") }
        XCTAssertEqual(Set(listed.map { $0.url.lastPathComponent }), Set(onDisk))
        XCTAssertTrue(Set(onDisk).isSuperset(of: ["leeme.txt", "nuevo.txt"]))
        let read = await files.readFile(at: tracked)
        XCTAssertEqual(read.text, try String(contentsOf: tracked, encoding: .utf8))
        let statuses = await files.gitStatus(workingDirectory: root, invalidate: false)
        XCTAssertEqual(Set(try XCTUnwrap(statuses).keys.map(\.lastPathComponent)), ["leeme.txt", "nuevo.txt"])

        // A repository git cannot read is a failure with git's reason, not one without changes.
        let index = root.appendingPathComponent(".git/index")
        let good = try Data(contentsOf: index)
        try Data("damaged".utf8).write(to: index)
        do {
            let read = try await git.loadAllChanges(repo: repo)
            XCTFail("a damaged index read as \(read)")
        } catch {
            XCTAssertTrue(error.localizedDescription.contains("index"), error.localizedDescription)
        }
        let unread = await files.gitStatus(workingDirectory: root, invalidate: false)
        XCTAssertNil(unread)
        try good.write(to: index)

        let treeChanged = expectation(description: "the explorer hears of the change")
        treeChanged.assertForOverFulfill = false
        let treeToken = files.watchChanges(workingDirectory: root) { urls in
            XCTAssertTrue(urls.isEmpty, "a git.changed names no files")
            treeChanged.fulfill()
        }
        let treeTouch = keepTouching(root.appendingPathComponent("tercero.txt"))
        await fulfillment(of: [treeChanged], timeout: 15)
        treeTouch.cancel()
        treeToken?.stop()
        let relisted = await files.children(of: root, depth: 0)
        XCTAssertTrue(relisted.contains { $0.url.lastPathComponent == "tercero.txt" })
    }

    /// An open file is followed without a repository, however it is saved, and a save over
    /// another program's version is refused with the file left as it is.
    @MainActor
    func testAnOpenFileIsFollowedWithoutARepository() async throws {
        let engine = try await startTCPEngine(try agentEngineOptions())
        let mac = unixClient(engine, name: "open file")
        try await connectOrFail(mac, engine)
        let project = try await createProject("SinGit", on: engine, with: mac)
        let session = try await createSession("archivo", in: project, with: mac)
        let sessionID = try XCTUnwrap(EngineID.app(session.id))
        let file = URL(fileURLWithPath: session.fullPath, isDirectory: true).appendingPathComponent("notas.md")
        try "uno\n".write(to: file, atomically: true, encoding: .utf8)

        let gitFiles = EngineGitFiles { mac }
        let files = gitFiles.fileExplorers.dataSource(for: sessionID)
        var told = 0
        let token = await files.watchFile(file) { told += 1 }
        let read = await files.readFile(at: file)
        XCTAssertNotNil(read.version)

        // In place, and through a temporary file that takes its place.
        for (text, atomically) in [("dos\n", false), ("tres\n", true)] {
            let before = told
            try text.write(to: file, atomically: atomically, encoding: .utf8)
            try await waitUntil(15, "files.changed of \(text)") { told > before }
        }

        let refused = await files.writeFile(at: file, content: "mío\n", replacing: read.version)
        XCTAssertEqual(refused, .changed)
        XCTAssertEqual(try String(contentsOf: file, encoding: .utf8), "tres\n")
        let now = await files.readFile(at: file)
        let saved = await files.writeFile(at: file, content: "mío\n", replacing: now.version)
        XCTAssertTrue(saved.isSaved)
        try FileManager.default.removeItem(at: file)
        guard case .saved(let version) = saved else { return }
        let gone = await files.writeFile(at: file, content: "otra\n", replacing: version)
        XCTAssertEqual(gone, .changed)
        XCTAssertFalse(FileManager.default.fileExists(atPath: file.path))
        token?.stop()
    }

    /// The engine drops the watch of a link that leads outside the folder: the app notices, and
    /// follows the file again once it can read it.
    @MainActor
    func testAWatchTheEngineDroppedIsAskedForAgain() async throws {
        let engine = try await startTCPEngine(try agentEngineOptions())
        let mac = unixClient(engine, name: "dropped watch")
        try await connectOrFail(mac, engine)
        let project = try await createProject("Enlace", on: engine, with: mac)
        let session = try await createSession("enlace", in: project, with: mac)
        let sessionID = try XCTUnwrap(EngineID.app(session.id))
        let folder = URL(fileURLWithPath: session.fullPath, isDirectory: true)
        let file = folder.appendingPathComponent("notas.md"), link = folder.appendingPathComponent("enlace.md")
        let outside = folder.deletingLastPathComponent().appendingPathComponent("fuera-\(UUID().uuidString).md")
        defer { try? FileManager.default.removeItem(at: outside) }
        try "uno\n".write(to: file, atomically: true, encoding: .utf8)
        try "fuera\n".write(to: outside, atomically: true, encoding: .utf8)
        func point(to target: URL) throws {
            try? FileManager.default.removeItem(at: link)
            try FileManager.default.createSymbolicLink(at: link, withDestinationURL: target)
        }
        try point(to: file)

        let gitFiles = EngineGitFiles { mac }
        let watches = gitFiles.fileExplorers.watches
        let files = gitFiles.fileExplorers.dataSource(for: sessionID)
        var told = 0
        let token = await files.watchFile(link) { told += 1 }
        var isWatched: Bool { watches.all.values.contains { $0.connection != nil && !$0.isAsking } }
        XCTAssertTrue(isWatched)

        try point(to: outside)
        try await waitUntil(15, "the end of the watch") { told > 0 && !isWatched }
        let refused = await files.readFile(at: link)
        XCTAssertEqual(refused, .unreadable)
        XCTAssertFalse(isWatched)

        try point(to: file)
        let before = told
        _ = await files.readFile(at: link)
        try await waitUntil(15, "the watch again") { isWatched && told > before }
        let again = told
        try "dos\n".write(to: file, atomically: true, encoding: .utf8)
        try await waitUntil(15, "files.changed after it") { told > again }
        token?.stop()
    }

    // MARK: Helpers

    func runGit(_ arguments: [String], in directory: URL) throws {
        let process = Process()
        process.executableURL = URL(fileURLWithPath: "/usr/bin/git")
        process.arguments = arguments
        process.currentDirectoryURL = directory
        try process.run()
        process.waitUntilExit()
        XCTAssertEqual(process.terminationStatus, 0, "git \(arguments.joined(separator: " "))")
    }

    /// Writes `file` every half second until cancelled: the engine's watch is registered
    /// asynchronously, so a single change could come before it.
    func keepTouching(_ file: URL) -> Task<Void, Never> {
        Task.detached {
            var count = 0
            while !Task.isCancelled {
                count += 1
                try? "cambio \(count)\n".write(to: file, atomically: true, encoding: .utf8)
                try? await Task.sleep(for: .milliseconds(500))
            }
        }
    }
}
