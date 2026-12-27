// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import Foundation
import KoeWire
import XCTest
@testable import KoeCode

/// What the iPhone and iPad do on their own, without another client, against a real engine:
/// write to the agent from the chat's text field, create and delete a session, and commit.
extension IOSClientScenarios {
    /// The text field's send: its text trimmed at the ends by `ChatComposerRules`, line
    /// breaks inside kept, is one `session.send` without voice, and shows once.
    @MainActor
    func testTheChatFieldSendsItsTextWithItsLineBreaks() async throws {
        let rig = try await phoneRig()
        let s = rig.sessionIds[0]
        try await rig.show(s)

        let typed = "  primera línea\nsegunda línea \n\n"
        let text = try XCTUnwrap(ChatComposerRules.sendableText(typed))
        XCTAssertEqual(text, "primera línea\nsegunda línea")
        XCTAssertNil(ChatComposerRules.sendableText(" \n "), "a blank field sends nothing")

        let messageId = try XCTUnwrap(rig.connection.sendPrompt(text, isVoice: false), "nothing sent")
        let send = try await rig.rpcs.waitForRPCs(RPCMethods.SessionSend.name, count: 1, from: "the phone")[0]
        XCTAssertEqual(send.params["session_id"], .string(EngineID.wire(s)))
        XCTAssertEqual(send.params["text"], .string(text))
        XCTAssertNil(send.params["voice"], "a typed prompt carries no voice")
        try await waitUntil(15, "the agent's reply") {
            rig.messages(s, .assistant).contains { $0.text.hasPrefix("Received: primera línea") }
        }
        let prompts = rig.messages(s, .user).filter { $0.text == text }
        XCTAssertEqual(prompts.count, 1, "the prompt once: \(rig.messages(s, .user))")
        XCTAssertEqual(prompts.first?.id, messageId)
    }

    /// «New session» on iOS: `createSession` makes the session in the engine's project, with
    /// the name trimmed and the engine's default agent, and shows it; deleting it from the row
    /// menu removes it from the engine and goes back to the list.
    @MainActor
    func testTheIPhoneCreatesAndDeletesASession() async throws {
        let engine = try await startTCPEngine(try agentEngineOptions())
        let paired = try await pairTestClient(engine)
        let other = unixClient(engine, name: "other")
        try await connectOrFail(other, engine)
        let project = try await createProject("Crear", on: engine, with: other)
        let projectId = try XCTUnwrap(EngineID.app(project.id))

        let appState = AppState()
        let connection = try hostConnection(engine, paired, appState: appState)
        let state = await connection.connect()
        XCTAssertTrue(state.isConnected, "\(state)\n\(engine.logSinceStart())")
        try await waitUntil(5, "AppState has the project") { appState.projects.contains { $0.id == projectId } }

        let id = try await connection.createSession(projectId: projectId, name: "  nueva  ", agent: nil)
        XCTAssertEqual(appState.activeSessionId, id, "the new session is shown")
        let listed = try await other.call(RPCMethods.SessionList.self, .init(), timeout: .seconds(5)).sessions
        let created = try XCTUnwrap(listed.first { EngineID.app($0.id) == id }, "not in the engine")
        XCTAssertEqual(created.name, "nueva")
        XCTAssertEqual(created.projectID.flatMap { EngineID.app($0) }, projectId)
        try await waitUntil(5, "the session in AppState") { appState.sessions[id]?.name == "nueva" }
        XCTAssertEqual(appState.sessions[id]?.projectId, projectId)

        try await connection.deleteSessionConfirmed(id)
        XCTAssertNil(appState.activeSessionId, "back to the list")
        try await waitUntil(5, "the session gone from the engine and AppState") {
            let list = try await other.call(RPCMethods.SessionList.self, .init(), timeout: .seconds(5)).sessions
            return appState.sessions[id] == nil && !list.contains { EngineID.app($0.id) == id }
        }
    }

    /// «New project» from the iPhone's «New session» on an engine without projects: the folder
    /// written as a path and the picture come back to «New session», and «Create session» makes
    /// the project with that session as its main one in one `project.create` (`main_session`
    /// with the typed name and `start`), then sends the picture; no `session.create` and no
    /// `project.update`. The project has that one session, shown and started. A plain
    /// `createProject` still gets the engine's own main session.
    @MainActor
    func testTheIPhoneCreatesAProjectWithItsPictureAndSessionAsMain() async throws {
        let engine = try await startTCPEngine(try agentEngineOptions())
        let paired = try await pairTestClient(engine)
        let other = unixClient(engine, name: "other")
        try await connectOrFail(other, engine)

        let appState = AppState()
        let connection = try hostConnection(engine, paired, appState: appState)
        let rpcs = SessionRPCLog()
        await connection.client.setRPCObserver(rpcs.observer)
        let state = await connection.connect()
        XCTAssertTrue(state.isConnected, "\(state)\n\(engine.logSinceStart())")
        XCTAssertTrue(appState.projects.isEmpty, "the engine starts without projects")

        let folder = engine.root.appendingPathComponent("projects/desde-el-movil", isDirectory: true).path
        let draft = ProjectDraft(name: "Desde el móvil", rootDirectory: folder, picture: MacProjectsScenarios.png)
        let created = try await connection.createProject(draft, sessionName: " primera ", agent: nil)
        XCTAssertFalse(created.pictureRefused)
        XCTAssertEqual(appState.activeSessionId, created.session, "the main session is shown")
        let create = try await rpcs.waitForRPCs(RPCMethods.ProjectCreate.name, count: 1, from: "the phone")[0]
        guard case .map(let main)? = create.params["main_session"] else {
            return XCTFail("project.create without main_session: \(create.params)")
        }
        XCTAssertEqual(main["name"], .string("primera"))
        XCTAssertEqual(main["start"], .bool(true))
        XCTAssertNil(main["cwd"])
        XCTAssertEqual(rpcs.count(RPCMethods.ProjectSetImage.name), 1, "one project.set_image")
        XCTAssertEqual(rpcs.count(RPCMethods.SessionCreate.name), 0, "no session.create")
        XCTAssertEqual(rpcs.count(RPCMethods.ProjectUpdate.name), 0, "no project.update")
        XCTAssertTrue(FileManager.default.fileExists(atPath: folder), "the engine made the folder")

        let project = try await other.call(RPCMethods.ProjectList.self, .init(), timeout: .seconds(5)).projects
            .first { $0.name == "Desde el móvil" }
        let projectId = try XCTUnwrap(project.flatMap { EngineID.app($0.id) })
        XCTAssertEqual(project?.mainSessionID.flatMap { EngineID.app($0) }, created.session)
        XCTAssertNotNil(project?.image, "the engine keeps its picture")
        let sessions = try await other.call(RPCMethods.SessionList.self, .init(), timeout: .seconds(5)).sessions
            .filter { $0.projectID.flatMap { EngineID.app($0) } == projectId }
        XCTAssertEqual(sessions.map { EngineID.app($0.id) }, [created.session], "one session, the main one")
        XCTAssertEqual(sessions.first?.name, "primera")
        try await waitUntil(20, "the engine starts the main session") {
            let list = try await other.call(RPCMethods.SessionList.self, .init(), timeout: .seconds(5)).sessions
            return list.first { EngineID.app($0.id) == created.session }?.status == .running
        }
        try await waitUntil(5, "AppState has the project") { appState.projects.contains { $0.id == projectId } }

        let plainFolder = engine.root.appendingPathComponent("projects/sin-sesion", isDirectory: true).path
        let plain = try await connection.createProject(name: "Sin sesión", folder: plainFolder)
        XCTAssertEqual(rpcs.calls(RPCMethods.ProjectCreate.name).last?.params["main_session"],
                       KoeValue.map(["start": .bool(true)]), "«New project»'s main session, as the desktop's")
        let plainMain = try await other.call(RPCMethods.SessionList.self, .init(), timeout: .seconds(5)).sessions
            .first { EngineID.app($0.id) == plain.mainSession }
        XCTAssertEqual(plainMain?.projectID.flatMap { EngineID.app($0) }, plain.project,
                       "the engine makes the main session of a plain project")

        do {
            try await connection.setProjectImage(projectId, data: Data("no es una imagen".utf8))
            XCTFail("the engine took a file that is not a picture")
        } catch {}
    }

    /// The commit bar of the iPhone's Git screen and the iPad's diff view: the staged change is
    /// committed with the trimmed message through `git.commit`, and git's refusal (nothing
    /// staged) comes back as an error with git's text.
    @MainActor
    func testTheIPhoneCommitsThroughTheEngine() async throws {
        let engine = try await startTCPEngine(try agentEngineOptions())
        let paired = try await pairTestClient(engine)
        let other = unixClient(engine, name: "other")
        try await connectOrFail(other, engine)
        let project = try await createProject("Commit", on: engine, with: other)
        let session = try await createSession("git", in: project, with: other)
        let sessionId = try XCTUnwrap(EngineID.app(session.id))
        let root = URL(fileURLWithPath: session.fullPath, isDirectory: true)
        try runGit(["init", "-q", "-b", "main"], in: root)
        try runGit(["config", "user.email", "test@example.com"], in: root)
        try runGit(["config", "user.name", "Test"], in: root)
        try "uno\n".write(to: root.appendingPathComponent("leeme.txt"), atomically: true, encoding: .utf8)
        try runGit(["add", "."], in: root)
        try runGit(["commit", "-q", "-m", "primero"], in: root)

        let appState = AppState()
        let connection = try hostConnection(engine, paired, appState: appState)
        let state = await connection.connect()
        XCTAssertTrue(state.isConnected, "\(state)\n\(engine.logSinceStart())")
        let git = connection.gitDiffs.dataSource(for: sessionId)
        let repos = await git.repositories(workingDirectory: root)
        let repo = try XCTUnwrap(repos.first?.root, "no repository")

        try "uno\ndos\n".write(to: root.appendingPathComponent("leeme.txt"), atomically: true, encoding: .utf8)
        await git.perform(.stageFile(path: "leeme.txt"), repo: repo)
        let staged = try await git.loadAllChanges(repo: repo).staged
        XCTAssertEqual(staged.map(\.path), ["leeme.txt"])
        XCTAssertTrue(GitCommitRules.canCommit(stagedCount: staged.count, message: " Desde el iPhone \n"))
        let message = try XCTUnwrap(GitCommitRules.message(" Desde el iPhone \n"))

        let sha = try await git.commit(message: message, repo: repo)
        XCTAssertFalse(sha.isEmpty)
        XCTAssertEqual(try gitOutput(["log", "-1", "--format=%H %s"], in: root), "\(sha) Desde el iPhone")
        let after = try await git.loadAllChanges(repo: repo)
        XCTAssertTrue(after.staged.isEmpty && after.unstaged.isEmpty, "the change is committed")

        do {
            _ = try await git.commit(message: "vacío", repo: repo)
            XCTFail("git commits with nothing staged")
        } catch {
            XCTAssertFalse("\(error)".isEmpty, "git's refusal comes back with its text")
        }
    }

    private func gitOutput(_ arguments: [String], in directory: URL) throws -> String {
        let process = Process()
        let pipe = Pipe()
        process.executableURL = URL(fileURLWithPath: "/usr/bin/git")
        process.arguments = arguments
        process.currentDirectoryURL = directory
        process.standardOutput = pipe
        try process.run()
        process.waitUntilExit()
        let data = pipe.fileHandleForReading.readDataToEndOfFile()
        return String(decoding: data, as: UTF8.self).trimmingCharacters(in: .whitespacesAndNewlines)
    }
}
