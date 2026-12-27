// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import Foundation
import KoeWire
import XCTest
@testable import KoeCode

/// The engine's folder browser over the in-memory engine: where it opens, moving around, the
/// folders that are already a project's, new folders, and what it says when one does not open.
@MainActor
final class FolderBrowserTests: XCTestCase {
    private let shop = UUID()
    private var fake: FakeEngine!
    private var client: EngineClient!
    private var folders: Folders!

    /// The engine's folders by path; one it does not have answers as the engine does.
    private final class Folders: @unchecked Sendable {
        private let lock = NSLock()
        private var _lists: [String: FoldersListResult] = [:]
        private var _errors: [String: RPCError] = [:]
        private var _held: Set<String> = []
        private var _asked: [String] = []
        private var _waiting: [String: String] = [:]

        var lists: [String: FoldersListResult] {
            get { lock.withLock { _lists } }
            set { lock.withLock { _lists = newValue } }
        }
        var errors: [String: RPCError] {
            get { lock.withLock { _errors } }
            set { lock.withLock { _errors = newValue } }
        }
        /// Paths whose answer waits for the test.
        var held: Set<String> {
            get { lock.withLock { _held } }
            set { lock.withLock { _held = newValue } }
        }
        var asked: [String] { lock.withLock { _asked } }
        func waiting(_ path: String) -> String? { lock.withLock { _waiting[path] } }

        func answer(_ rpc: RPC) -> RPCResult? {
            guard rpc.method == RPCMethods.FoldersList.name else { return nil }
            var path = ""
            if case .string(let asked)? = rpc.params?["path"] { path = asked }
            let hold = lock.withLock {
                _asked.append(path)
                _waiting[path] = rpc.id
                return _held.contains(path)
            }
            return hold ? nil : answer(path, id: rpc.id)
        }

        func answer(_ path: String, id: String) -> RPCResult {
            if let error = errors[path] { return RPCResult(id: id, error: error) }
            guard let list = lists[path] else {
                return RPCResult(id: id, error: RPCError(code: .notFound, message: "no folder \(path)"))
            }
            return RPCResult(id: id, RPCMethods.FoldersList.self, result: list)
        }
    }

    override func setUp() async throws {
        try await super.setUp()
        folders = Folders()
        let shopId = EngineID.wire(shop)
        let home = FoldersListResult(path: "/home/ana", parent: "/home", folders: [
            FolderEntry(name: "Proyectos"), FolderEntry(name: "build"), FolderEntry(name: "Apuntes"),
        ])
        folders.lists = [
            "": home,
            "/home/ana": home,
            "/home": FoldersListResult(path: "/home", parent: "/", folders: [FolderEntry(name: "ana")]),
            "/": FoldersListResult(path: "/", folders: [FolderEntry(name: "home")]),
            "/home/ana/Proyectos": FoldersListResult(
                path: "/home/ana/Proyectos", parent: "/home/ana",
                folders: [FolderEntry(name: "tienda", projectID: shopId), FolderEntry(name: "otra", projectID: UUID().uuidString.lowercased()),
                          FolderEntry(name: "web")], truncated: true),
            "/home/ana/Proyectos/tienda": FoldersListResult(
                path: "/home/ana/Proyectos/tienda", parent: "/home/ana/Proyectos", projectID: shopId, folders: []),
        ]
        fake = FakeEngine()
        let folders = folders!
        fake.rpcResponder = { folders.answer($0) }
        client = EngineClient(configuration: fake.configuration())
        _ = await client.connect()
    }

    override func tearDown() async throws {
        await client.disconnect()
        client = nil
        fake = nil
        try await super.tearDown()
    }

    private func browser() -> FolderBrowser {
        let client = client!
        return FolderBrowser(engine: { client }, projectName: { [shop] in $0 == shop ? "Tienda online" : nil })
    }

    // MARK: Moving around

    func testItStartsAtTheHomeAndShowsTheEnginesListAsItComes() async {
        let browser = browser()
        XCTAssertFalse(browser.canUse)
        await browser.open(nil)
        XCTAssertEqual(folders.asked, [""], "the engine says which folder the home is")
        XCTAssertEqual(browser.listing?.path, "/home/ana")
        XCTAssertEqual(browser.listing?.folders.map(\.name), ["Proyectos", "build", "Apuntes"], "its order, and every one")
        XCTAssertEqual(browser.crumbs, [.init(name: "ana", path: "/home/ana", isHome: true)])
        XCTAssertTrue(browser.canUse)
    }

    func testItEntersAFolderAndGoesUpToTheRoot() async throws {
        let browser = browser()
        await browser.open(nil)
        await browser.enter(try XCTUnwrap(browser.listing?.folders.first))
        XCTAssertEqual(browser.listing?.path, "/home/ana/Proyectos")
        XCTAssertEqual(browser.crumbs.map(\.name), ["ana", "Proyectos"])
        XCTAssertEqual(browser.shown("/home/ana/Proyectos"), "~/Proyectos")
        XCTAssertEqual(browser.listing?.isTruncated, true)
        for path in ["/home/ana", "/home", "/"] {
            await browser.goUp()
            XCTAssertEqual(browser.listing?.path, path)
            XCTAssertEqual(browser.listing?.isTruncated, false)
        }
        XCTAssertNil(browser.listing?.parent)
        XCTAssertEqual(browser.crumbs, [.init(name: "/", path: "/", isHome: false)])
        let asked = folders.asked.count
        await browser.goUp()
        XCTAssertEqual(folders.asked.count, asked, "there is nothing above the root")
        await browser.enter(try XCTUnwrap(browser.listing?.folders.first))
        XCTAssertEqual(browser.listing?.path, "/home", "no double slash at the root")
    }

    // MARK: A project's folders

    func testAProjectsFolderIsNeitherEnteredNorChosen() async throws {
        let browser = browser()
        await browser.open("/home/ana/Proyectos")
        let listed = try XCTUnwrap(browser.listing?.folders)
        XCTAssertEqual(listed.map(\.project), ["Tienda online", "otra", nil], "its name, or the folder's while it is not known")
        await browser.enter(listed[0])
        XCTAssertEqual(browser.listing?.path, "/home/ana/Proyectos")
        XCTAssertTrue(browser.canUse)

        await browser.open("/home/ana/Proyectos/tienda")
        XCTAssertEqual(browser.listing?.project, "Tienda online")
        XCTAssertEqual(browser.listing?.folders, [])
        XCTAssertFalse(browser.canUse, "the open folder is a project's")
    }

    func testANewFolderIsAPathAndNothingIsCreated() async {
        let browser = browser()
        XCTAssertEqual(browser.newFolder(named: "nueva"), .refused(L10n.folderNameInvalid), "nowhere yet")
        await browser.open("/home/ana/Proyectos")
        let asked = folders.asked.count
        XCTAssertEqual(browser.newFolder(named: "  bitácora "), .path("/home/ana/Proyectos/bitácora"))
        XCTAssertEqual(browser.newFolder(named: "web"), .path("/home/ana/Proyectos/web"), "one that is there")
        XCTAssertEqual(browser.newFolder(named: "Tienda"), .refused(L10n.newProjectFolderTaken(project: "Tienda online")))
        for name in ["", "   ", ".", "..", "a/b", "a\u{0}b"] {
            XCTAssertEqual(browser.newFolder(named: name), .refused(L10n.folderNameInvalid), name)
        }
        XCTAssertTrue(FolderBrowser.isFolderName("a:b", windows: false))
        XCTAssertFalse(FolderBrowser.isFolderName("a:b", windows: true))
        XCTAssertEqual(folders.asked.count, asked)
        XCTAssertTrue(fake.transports.flatMap(\.sentFrames).allSatisfy {
            if case .rpc(let rpc) = $0.message { return rpc.method == RPCMethods.FoldersList.name }
            return true
        })
    }

    // MARK: What does not open

    func testAFolderThatDoesNotOpenSaysWhyAndThereIsAWayBack() async throws {
        let browser = browser()
        await browser.open(nil)
        let errors: [(code: RPCErrorCode, text: String)] = [
            (.notFound, "gone"), (.invalidParams, "not a folder"), (.unavailable, "no permission"),
        ]
        for error in errors {
            folders.errors["/home/ana/build"] = RPCError(code: error.code, message: error.text)
            await browser.enter(try XCTUnwrap(browser.listing?.folders[1]))
            XCTAssertEqual(browser.failure, .init(path: "/home/ana/build", reason: error.text))
            XCTAssertFalse(browser.canUse, error.text)
            XCTAssertFalse(browser.isLoading)
            await browser.goBack()
            XCTAssertNil(browser.failure)
            XCTAssertEqual(browser.listing?.path, "/home/ana")
            XCTAssertTrue(browser.canUse)
        }
        await browser.enter(try XCTUnwrap(browser.listing?.folders[1]))
        folders.errors = [:]
        folders.lists["/home/ana/build"] = FoldersListResult(path: "/home/ana/build", parent: "/home/ana", folders: [])
        await browser.retry()
        XCTAssertEqual(browser.listing?.path, "/home/ana/build")
    }

    func testTheFirstFolderFailingGoesBackToTheHome() async {
        let browser = browser()
        await browser.open("/gone")
        XCTAssertNil(browser.listing)
        XCTAssertEqual(browser.failure?.path, "/gone")
        await browser.goBack()
        XCTAssertEqual(browser.listing?.path, "/home/ana")
    }

    func testALateAnswerDoesNotReplaceTheFolderOpenNow() async throws {
        let browser = browser()
        await browser.open(nil)
        folders.held = ["/home/ana/Proyectos"]
        let slow = Task { await browser.open("/home/ana/Proyectos") }
        try await waitUntil(2, "the slow folder is asked") { folders.waiting("/home/ana/Proyectos") != nil }
        XCTAssertTrue(browser.isLoading)
        XCTAssertFalse(browser.canUse)
        await browser.open("/home")
        XCTAssertEqual(browser.listing?.path, "/home")
        let id = try XCTUnwrap(folders.waiting("/home/ana/Proyectos"))
        fake.current?.deliver(Frame(folders.answer("/home/ana/Proyectos", id: id)))
        await slow.value
        XCTAssertEqual(browser.listing?.path, "/home")
        XCTAssertFalse(browser.isLoading)
        XCTAssertNil(browser.failure)
    }

    func testLosingTheConnectionSaysSoAndKeepsThePlace() async throws {
        let browser = browser()
        await browser.open(nil)
        await client.disconnect()
        await browser.enter(try XCTUnwrap(browser.listing?.folders.first))
        XCTAssertEqual(browser.failure, .init(path: "/home/ana/Proyectos", reason: L10n.engineDataOffline))
        XCTAssertEqual(browser.listing?.path, "/home/ana")
        _ = await client.connect()
        await browser.retry()
        XCTAssertEqual(browser.listing?.path, "/home/ana/Proyectos")
        XCTAssertTrue(browser.canUse)
    }

    // MARK: Paths

    func testPathsOfEverySystem() {
        let cases: [(path: String, root: String, names: [String])] = [
            ("/", "/", []), ("/home/ana", "/", ["home", "ana"]), ("/a\\b/c", "/", ["a\\b", "c"]),
            ("C:\\", "C:\\", []), ("C:\\Users\\ana", "C:\\", ["Users", "ana"]), ("C:/home/ana", "C:\\", ["home", "ana"]),
            ("\\\\nas\\datos\\web", "\\\\nas\\datos\\", ["web"]),
        ]
        for c in cases {
            let path = EngineFolderPath(c.path)
            XCTAssertEqual(path.root, c.root, c.path)
            XCTAssertEqual(path.names, c.names, c.path)
        }
        XCTAssertEqual(EngineFolderPath("C:\\Users\\ana").ancestry.map(\.path), ["C:\\", "C:\\Users", "C:\\Users\\ana"])
        XCTAssertEqual(EngineFolderPath.child("ana", of: "C:\\Users"), "C:\\Users/ana")
        XCTAssertEqual(EngineFolderPath.child("Users", of: "C:\\"), "C:\\Users")
        XCTAssertEqual(EngineFolderPath("C:\\Users\\ana\\web").abbreviated(home: EngineFolderPath("C:\\Users\\ana")), "~\\web")
        XCTAssertEqual(EngineFolderPath("/opt/web").abbreviated(home: EngineFolderPath("/home/ana")), "/opt/web")
        XCTAssertEqual(EngineFolderPath("/home/ana").abbreviated(home: EngineFolderPath("/home/ana")), "~")
        let web = URL(enginePath: "C:\\Users\\ana\\web", isDirectory: true)
        XCTAssertEqual(web.resolvingEnginePath("C:\\Users\\ana\\web\\src\\a.ts"),
                       web.engineChild("src", isDirectory: true).engineChild("a.ts"), "as the tree names it")
        XCTAssertEqual(web.resolvingEnginePath("D:\\notas\\b.md").path, "D:\\notas/b.md")
        XCTAssertEqual(web.resolvingEnginePath("D:\\notas\\b.md").lastPathComponent, "b.md")
    }
}
