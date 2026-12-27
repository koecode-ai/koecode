// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import Foundation
import KoeWire
import WebKit
import XCTest
@testable import KoeCode

/// The iPhone's web preview of the engine's localhost, against a harness engine and the engine's
/// development server (`internal/testutil/devserver`), which listens only on `[::1]` as Vite
/// does. The phone's port mirror listens on `127.0.0.1` alone here: the server holds `[::1]` on
/// the same Mac, and the engine dials `::1` first, so every byte the page gets has gone through
/// a tunnel of the engine. The page is a real `WKWebView` of the test host, loading the URL the
/// preview loads.
extension IOSClientScenarios {
    /// The agent opens `http://127.0.0.1:<p>/`: the phone loads that URL as it is and the engine
    /// keeps it; the page loads through the mirror with its own `Host`, reaches the API on
    /// another port and the WebSocket echo, and the phone announced `localhost_tunnel`.
    @MainActor
    func testLoopbackPreview_loadsThroughTheMirror() async throws {
        let server = try startDevServer()
        let agentURL = "http://127.0.0.1:\(server.pagePort)/"
        let url = try XCTUnwrap(URL(string: agentURL))
        let rig = try await deviceRig(
            turns: ["abrir-local": [DeviceAgentScript.call("open_webview", ["url": agentURL, "title": "Dev"])]],
            mirrorFamilies: [.ipv4])

        // The phone announces the tunnel, and the engine offers it.
        let hello = try XCTUnwrap(rig.hello(), "the phone's hello")
        XCTAssertTrue(hello.capabilities?.contains(.localhostTunnel) == true, "\(String(describing: hello.capabilities))")
        XCTAssertTrue(rig.connection.offersLoopbackTunnel, "the engine's welcome carries localhost_tunnel")

        // The agent's URL, unchanged, in the sinks, in the rpc's result and in the engine.
        let setsBefore = rig.rpcs.count(RPCMethods.SessionSetWebView.name)
        let open = try await rig.run("abrir-local", expecting: 1)
        XCTAssertFalse(open[0].isError, "\(open[0])")
        XCTAssertEqual(rig.sinks.presented.last?.url, url)
        XCTAssertTrue(rig.results().contains { $0.result?["url"] == .string(agentURL) },
                      "webview.open answers the URL it loads, the agent's: \(rig.results().map(\.result))")
        try await waitUntil(5, "session.set_web_view with the agent's URL") {
            rig.rpcs.calls(RPCMethods.SessionSetWebView.name).dropFirst(setsBefore).contains { call in
                guard case .map(let view)? = call.params["web_view"] else { return false }
                return view["url"] == .string(agentURL)
            }
        }
        let kept = try await rig.engineWebView()
        XCTAssertEqual(kept?.url, agentURL)
        XCTAssertEqual(rig.connection.deviceEffects.loadedURL(url), url, "the preview loads it as it is")

        // Nothing else listens on 127.0.0.1 for these ports: what answers there is the mirror.
        XCTAssertFalse(EngineHarness.connects(loopbackPort: server.pagePort))
        XCTAssertFalse(EngineHarness.connects(loopbackPort: server.apiPort))

        let preview = try await showDevServerPage(rig.connection, url: url, server: server, engine: rig.engine)
        try await checkDevServerPage(preview.page, server: server, engine: rig.engine)
        let snapshot = rig.connection.loopbackMirror.snapshot
        XCTAssertGreaterThanOrEqual(snapshot.tunnelsOpened, 3, "the page, the API and the WebSocket went by tunnels")

        // Off screen: no listener is left, and every tunnel ends at the server on ::1.
        rig.connection.hideLoopbackPreview(preview.id)
        try await waitUntil(5, "the mirror closes") { rig.connection.loopbackMirror.snapshot.listeningPorts.isEmpty }
        XCTAssertFalse(EngineHarness.connects(loopbackPort: server.pagePort))
        let opened = rig.connection.loopbackMirror.snapshot.tunnelsOpened
        try await waitUntil(15, "the engine ends the \(opened) tunnels") { Self.engineTunnelsEnded(rig.engine) >= opened }
        let families = Self.engineTunnelFamilies(rig.engine)
        XCTAssertEqual(Set(families), ["v6"], "the engine reached the server on ::1: \(families)")
    }

    /// A server that starts after the page is open is reachable from the page, without a reload,
    /// within 2 s of the `loopback.ports_changed` that brings its port; then the engine revokes
    /// the phone with tunnels open: the local connections end, the listeners close and no
    /// tunnel is tried again.
    @MainActor
    func testLoopbackPreview_aPortThatAppearsLaterAndTheRevocation() async throws {
        let server = try startDevServer()
        let engine = try await startTCPEngine()
        let paired = try await pairTestClient(engine)
        let connection = loopbackHostConnection(try endpoint(engine), paired)
        let changes = PortsChangedClock()
        let events = await connection.client.events([.loopbackPortsChanged])
        let follow = Task {
            for await event in events {
                if case .loopbackPortsChanged(let changed) = event.message { changes.record(changed.ports.map(\.port)) }
            }
        }
        defer { follow.cancel() }
        let state = await connection.connect()
        guard state.isConnected else { throw IOSClientSetupError("not connected: \(state)\n\(engine.logSinceStart())") }
        try await waitUntil(5, "the welcome offers localhost_tunnel") { connection.offersLoopbackTunnel }

        let url = try XCTUnwrap(URL(string: "http://127.0.0.1:\(server.pagePort)/"))
        let preview = try await showDevServerPage(connection, url: url, server: server, engine: engine)

        // A port nothing listens on yet.
        let later = try Self.freeLoopbackPort()
        XCTAssertFalse(connection.loopbackMirror.snapshot.admittedPorts?.contains(UInt16(later)) == true)
        let laterAPI = "http://127.0.0.1:\(later)/api"
        let before = try await preview.page.fetchStatus(laterAPI)
        XCTAssertNotEqual(before, "ok", "nothing answers on \(later) yet")

        let second = try startDevServer(apiPort: later)
        XCTAssertEqual(second.apiPort, later)
        try await waitUntil(20, "loopback.ports_changed brings \(later)") { changes.firstArrival(of: later) != nil }
        let arrival = try XCTUnwrap(changes.firstArrival(of: later))
        var answer = ""
        while Date().timeIntervalSince(arrival) < 5 {
            answer = try await preview.page.fetchStatus(laterAPI)
            if answer == "ok" { break }
            try await Task.sleep(for: .milliseconds(20))
        }
        let reachedAfter = Date().timeIntervalSince(arrival)
        XCTAssertEqual(answer, "ok", "the page reaches \(later)\n  mirror: \(connection.loopbackMirror.snapshot)\n\(engine.logSinceStart())")
        XCTAssertLessThan(reachedAfter, 2, "reachable \(reachedAfter) s after loopback.ports_changed")
        print("loopback preview: \(later) reachable \(String(format: "%.3f", reachedAfter)) s after loopback.ports_changed")

        // Tunnels open: a WebSocket of the page and a kept-alive connection of another client.
        let held = try await preview.page.evaluate("""
            window.held = new WebSocket("ws://" + location.host + "/echo");
            return await new Promise((resolve) => {
              window.held.onopen = () => resolve("open");
              window.held.onerror = () => resolve("error");
              setTimeout(() => resolve("timeout"), 8000);
            });
            """)
        XCTAssertEqual(held as? String, "open")
        let raw = try XCTUnwrap(LoopbackRawConnection(port: server.pagePort), "a connection to the mirror")
        defer { raw.close() }
        let status = await raw.request("GET / HTTP/1.1\r\nHost: localhost:\(server.pagePort)\r\n\r\n")
        XCTAssertTrue(status?.hasPrefix("HTTP/1.1 200") == true, "\(String(describing: status))")
        XCTAssertGreaterThanOrEqual(connection.loopbackMirror.snapshot.connections, 2)

        let unix = unixClient(engine, name: "devices")
        try await connectOrFail(unix, engine)
        let devices = try await unix.call(RPCMethods.DeviceList.self, .init(), timeout: .seconds(10)).devices
        let device = try XCTUnwrap(devices.first { $0.deviceID == paired.deviceID })
        _ = try await unix.call(RPCMethods.DeviceRevoke.self, .init(deviceID: device.deviceID), timeout: .seconds(10))

        try await waitUntil(10, "the phone is revoked") { connection.status == .revoked }
        let ended = await raw.waitForEnd(seconds: 5)
        XCTAssertTrue(ended, "the kept-alive local connection ends")
        try await waitUntil(5, "the page's WebSocket is closed") {
            (try? await preview.page.evaluate("return window.held.readyState;")) as? Int == 3
        }
        try await waitUntil(5, "the listeners close") {
            let snapshot = connection.loopbackMirror.snapshot
            return !snapshot.isActive && snapshot.listeningPorts.isEmpty && snapshot.connections == 0
        }
        let opened = connection.loopbackMirror.snapshot.tunnelsOpened
        XCTAssertFalse(EngineHarness.connects(loopbackPort: server.pagePort), "no listener on the page's port")
        XCTAssertFalse(EngineHarness.connects(loopbackPort: later), "nor on the later one")
        _ = try await preview.page.fetchStatus(laterAPI)
        try await Task.sleep(for: .seconds(1))
        XCTAssertEqual(connection.loopbackMirror.snapshot.tunnelsOpened, opened, "no tunnel after the revocation")
    }

    // MARK: Helpers

    /// The engine's development server on `[::1]`, on ports of `freeLoopbackPort`, stopped by
    /// the teardown. Another process may take a port between the check and the server's bind,
    /// so a server that does not start is tried again on other ports.
    func startDevServer(apiPort: Int? = nil) throws -> LoopbackDevServer {
        guard let binary = LoopbackDevServer.binary() else {
            throw IOSClientSetupError("no development server (KOE_DEVSERVER_BIN): run scripts/engine-scenarios.sh")
        }
        var attempt = 0
        while true {
            attempt += 1
            let page = try Self.freeLoopbackPort(excluding: apiPort.map { [$0] } ?? [])
            let api = try apiPort ?? Self.freeLoopbackPort(excluding: [page])
            do {
                return try LoopbackDevServer(binary: binary, pagePort: page, apiPort: api, for: self)
            } catch where attempt < 3 {
                continue
            }
        }
    }

    /// A port nobody listens on now, free to bind on `[::1]` and `127.0.0.1`, from a band well
    /// below the system's ephemeral ports. The engine admits every loopback port of the user
    /// and the mirror keeps the lowest `maximumPorts` of them: on a Mac with many local servers
    /// (other engines, agents, tools) a port the system picks, near the top of the range, may
    /// be admitted and still not mirrored. The band starts at a random point so that two test
    /// runs at once seldom try the same port.
    static func freeLoopbackPort(excluding taken: [Int] = []) throws -> Int {
        let band = 10_000..<20_000
        let start = Int.random(in: band)
        for offset in 0..<500 {
            let port = band.lowerBound + (start - band.lowerBound + offset) % band.count
            guard !taken.contains(port), LoopbackRawConnection.canBind(port: port),
                  !EngineHarness.connects(loopbackPort: port) else { continue }
            return port
        }
        throw IOSClientSetupError("no free port of loopback")
    }

    /// The phone's `HostConnection` to `endpoint`, mirroring on IPv4 alone.
    @MainActor
    func loopbackHostConnection(_ endpoint: EngineTCPEndpoint, _ paired: IOSTestClient) -> HostConnection {
        var configuration = HostConnection.Configuration(primary: endpoint, identity: paired.device,
                                                         trust: .pinned(paired.engineCertificate),
                                                         client: Self.phoneInfo())
        configuration.loopbackMirrorFamilies = [.ipv4]
        let connection = HostConnection(configuration: configuration, appState: nil)
        addTeardownBlock { await connection.stop() }
        return connection
    }

    /// Shows the engine's preview of `url` as the views do (on screen, in the foreground, the
    /// main frame on loopback), waits for the mirror to listen on the server's two ports, and
    /// loads the page in a web view until its script says the API and the WebSocket work.
    @MainActor
    func showDevServerPage(_ connection: HostConnection, url: URL, server: LoopbackDevServer,
                           engine: EngineHarness) async throws -> (id: UUID, page: LoopbackPreviewPage) {
        let id = UUID()
        connection.showLoopbackPreview(id, mainFrame: url, foreground: true)
        addTeardownBlock { @MainActor in connection.hideLoopbackPreview(id) }
        let ports = [server.pagePort, server.apiPort].map { UInt16($0) }
        do {
            try await waitUntil(15, "the mirror listens on \(ports)") {
                let snapshot = connection.loopbackMirror.snapshot
                return ports.allSatisfy(snapshot.listeningPorts.contains)
            }
        } catch {
            throw IOSClientSetupError("\(error)\n  mirror: \(connection.loopbackMirror.snapshot)\n\(engine.logSinceStart())")
        }
        XCTAssertEqual(connection.loopbackMirror.snapshot.mainFrameStatus, .mirrored(ports[0]))
        let page = LoopbackPreviewPage()
        page.load(connection.deviceEffects.loadedURL(url))
        do {
            try await waitUntil(20, "the page's script reaches the API and the WebSocket") {
                page.webView.title == "devserver ok"
            }
        } catch {
            let body = try? await page.evaluate("return document.body ? document.body.innerText : '';")
            throw IOSClientSetupError("\(error)\n  title: \(page.webView.title ?? "-"), body: \(String(describing: body))\n"
                                      + "  mirror: \(connection.loopbackMirror.snapshot)\n\(engine.logSinceStart())")
        }
        return (id, page)
    }

    /// What the page got: its own `Host` accepted, a `fetch` to the API's port and a message
    /// echoed by the WebSocket, from the page's script.
    @MainActor
    func checkDevServerPage(_ page: LoopbackPreviewPage, server: LoopbackDevServer, engine: EngineHarness) async throws {
        let marks = try await page.evaluate("""
            return document.getElementById("api").textContent + " " + document.getElementById("ws").textContent;
            """)
        XCTAssertEqual(marks as? String, "ok ok")
        let host = try await page.evaluate("""
            const r = await fetch(location.href, {cache: "no-store"});
            return r.status + " " + r.headers.get("X-Devserver-Host");
            """)
        XCTAssertEqual(host as? String, "200 \(page.webView.url?.host ?? "?"):\(server.pagePort)",
                       "the server accepted the page's own Host")
        let api = try await page.evaluate("""
            const r = await fetch(location.protocol + "//" + location.hostname + ":" + port + "/api", {cache: "no-store"});
            const j = await r.json();
            return r.status + " " + j.ok + " " + j.port;
            """, ["port": server.apiPort])
        XCTAssertEqual(api as? String, "200 true \(server.apiPort)", "fetch to the API's port")
        let message = "eco \(UUID().uuidString.prefix(8))"
        let echoed = try await page.evaluate("""
            return await new Promise((resolve) => {
              const ws = new WebSocket("ws://" + location.host + "/echo");
              ws.onopen = () => ws.send(message);
              ws.onmessage = (m) => { resolve(String(m.data)); ws.close(); };
              ws.onerror = () => resolve("error");
              setTimeout(() => resolve("timeout"), 8000);
            });
            """, ["message": message])
        XCTAssertEqual(echoed as? String, message, "the WebSocket echo\n\(engine.logSinceStart())")
    }

    /// How many tunnels the engine has ended (closed, or refused with an answer).
    static func engineTunnelsEnded(_ engine: EngineHarness) -> Int {
        engineLogLines(engine) { $0.contains("loopback tunnel closed") || $0.contains("loopback tunnel refused") }.count
    }

    /// The family (`v4`, `v6`) each closed tunnel of the engine dialled.
    static func engineTunnelFamilies(_ engine: EngineHarness) -> [String] {
        engineLogLines(engine) { $0.contains("loopback tunnel closed") }.compactMap { line in
            for marker in ["family=", "\"family\":\""] {
                guard let range = line.range(of: marker) else { continue }
                return String(line[range.upperBound...].prefix { $0.isLetter || $0.isNumber })
            }
            return nil
        }
    }

    /// The engine's own log (JSON lines), where it logs each tunnel; the harness's
    /// `logSinceStart` has only what the engine writes to its standard output.
    static func engineLog(_ engine: EngineHarness) -> String {
        (try? String(contentsOf: engine.dataDir.appendingPathComponent("logs/engine.log"), encoding: .utf8)) ?? ""
    }

    /// The engine's log lines about tunnels, for a failure's message.
    static func engineTunnelLog(_ engine: EngineHarness) -> String {
        engineLogLines(engine) { $0.contains("tunnel") || $0.contains("tailcat") || $0.contains("loopback") }
            .joined(separator: "\n")
    }

    private static func engineLogLines(_ engine: EngineHarness, _ matching: (Substring) -> Bool) -> [Substring] {
        engineLog(engine).split(separator: "\n").filter(matching)
    }
}

/// The engine's development server (`KOE_DEVSERVER_BIN`, built by `scripts/engine-scenarios.sh`)
/// on `[::1]`, on the two ports the test names. Stopped by the teardown; closing its stdin also
/// ends it if the test host dies.
final class LoopbackDevServer {
    let pagePort: Int
    let apiPort: Int

    static func binary() -> URL? {
        let env = ProcessInfo.processInfo.environment
        guard let path = env["KOE_DEVSERVER_BIN"] ?? env["TEST_RUNNER_KOE_DEVSERVER_BIN"], !path.isEmpty,
              FileManager.default.isExecutableFile(atPath: path) else { return nil }
        return URL(fileURLWithPath: path)
    }

    private struct Ports: Decodable {
        let page: Int
        let api: Int
        enum CodingKeys: String, CodingKey {
            case page = "page_port"
            case api = "api_port"
        }
    }

    init(binary: URL, pagePort: Int, apiPort: Int, for testCase: XCTestCase) throws {
        let process = Process()
        process.executableURL = binary
        process.arguments = ["-bind", "::1", "-page-port", String(pagePort), "-api-port", String(apiPort)]
        if let run = EngineHarness.Configuration.current.oracleRun {
            process.environment = ProcessInfo.processInfo.environment.merging(["KOE_ORACLE_RUN": run]) { $1 }
        }
        let stdin = Pipe(), stdout = Pipe(), stderr = Pipe()
        process.standardInput = stdin
        process.standardOutput = stdout
        process.standardError = stderr
        try process.run()
        testCase.addTeardownBlock { [process, stdin] in
            try? stdin.fileHandleForWriting.close()
            process.terminate()
            process.waitUntilExit()
        }
        // Its first line: {"page_port":P,"api_port":Q}, once both listen.
        var line = Data()
        while !line.contains(UInt8(ascii: "\n")) {
            let chunk = stdout.fileHandleForReading.availableData
            guard !chunk.isEmpty else { break }
            line.append(chunk)
        }
        guard let ports = try? JSONDecoder().decode(Ports.self, from: line.prefix { $0 != UInt8(ascii: "\n") }) else {
            let errors = String(decoding: stderr.fileHandleForReading.availableData, as: UTF8.self)
            throw IOSClientSetupError("the development server did not start: \(String(decoding: line, as: UTF8.self)) \(errors)")
        }
        self.pagePort = ports.page
        self.apiPort = ports.api
    }
}

/// A web view of the test host with a data store of its own in memory, as the preview's.
@MainActor
final class LoopbackPreviewPage {
    let webView: WKWebView

    init() {
        let configuration = WKWebViewConfiguration()
        configuration.websiteDataStore = .nonPersistent()
        webView = WKWebView(frame: CGRect(x: 0, y: 0, width: 800, height: 600), configuration: configuration)
    }

    /// Another page's web view (the Mac's Web tab), for the same checks.
    init(webView: WKWebView) {
        self.webView = webView
    }

    func load(_ url: URL) {
        webView.load(URLRequest(url: url))
    }

    /// Runs `body` as an async function of the page, with `arguments` as its parameters.
    func evaluate(_ body: String, _ arguments: [String: Any] = [:]) async throws -> Any? {
        try await webView.callAsyncJavaScript(body, arguments: arguments, contentWorld: .page)
    }

    /// "ok" when the page's `fetch` of an API answers `{"ok": true}`, else what went wrong.
    func fetchStatus(_ url: String) async throws -> String {
        let answer = try await evaluate("""
            try {
              const r = await fetch(url, {cache: "no-store"});
              const j = await r.json();
              return j.ok === true ? "ok" : "status " + r.status;
            } catch (e) {
              return "error " + e;
            }
            """, ["url": url])
        return answer as? String ?? "?"
    }
}

/// When each `loopback.ports_changed` arrived, with its ports.
final class PortsChangedClock: @unchecked Sendable {
    private let lock = NSLock()
    private var arrivals: [(Date, [Int64])] = []

    func record(_ ports: [Int64]) { lock.withLock { arrivals.append((Date(), ports)) } }

    func firstArrival(of port: Int) -> Date? {
        lock.withLock { arrivals.first { $0.1.contains(Int64(port)) }?.0 }
    }
}

/// A plain TCP connection to `127.0.0.1:<port>`, as another client of the device: blocking
/// BSD calls, run off the main actor.
final class LoopbackRawConnection: @unchecked Sendable {
    private let fd: Int32

    init?(port: Int) {
        let fd = socket(AF_INET, SOCK_STREAM, IPPROTO_TCP)
        guard fd >= 0 else { return nil }
        var address = sockaddr_in()
        address.sin_len = UInt8(MemoryLayout<sockaddr_in>.size)
        address.sin_family = sa_family_t(AF_INET)
        address.sin_port = in_port_t(UInt16(port).bigEndian)
        address.sin_addr = in_addr(s_addr: inet_addr("127.0.0.1"))
        let connected = withUnsafePointer(to: &address) {
            $0.withMemoryRebound(to: sockaddr.self, capacity: 1) {
                connect(fd, $0, socklen_t(MemoryLayout<sockaddr_in>.size)) == 0
            }
        }
        guard connected else {
            Darwin.close(fd)
            return nil
        }
        var timeout = timeval(tv_sec: 1, tv_usec: 0)
        setsockopt(fd, SOL_SOCKET, SO_RCVTIMEO, &timeout, socklen_t(MemoryLayout<timeval>.size))
        var noSigPipe: Int32 = 1
        setsockopt(fd, SOL_SOCKET, SO_NOSIGPIPE, &noSigPipe, socklen_t(MemoryLayout<Int32>.size))
        self.fd = fd
    }

    /// Sends `text` and reads the answer's head: its status line, or nil when none came in 10 s.
    func request(_ text: String) async -> String? {
        let fd = fd
        return await Task.detached {
            let bytes = Array(text.utf8)
            guard bytes.withUnsafeBytes({ send(fd, $0.baseAddress, $0.count, 0) }) == bytes.count else { return nil }
            var head = Data()
            let deadline = Date().addingTimeInterval(10)
            var buffer = [UInt8](repeating: 0, count: 4096)
            while Date() < deadline, head.range(of: Data("\r\n\r\n".utf8)) == nil {
                let n = recv(fd, &buffer, buffer.count, 0)
                if n > 0 { head.append(contentsOf: buffer[0..<n]) } else if n == 0 { break }
            }
            let text = String(decoding: head, as: UTF8.self)
            return text.isEmpty ? nil : String(text.prefix { $0 != "\r" })
        }.value
    }

    /// Whether the other end closes the connection within `seconds`.
    func waitForEnd(seconds: TimeInterval) async -> Bool {
        let fd = fd
        return await Task.detached {
            let deadline = Date().addingTimeInterval(seconds)
            var buffer = [UInt8](repeating: 0, count: 4096)
            while Date() < deadline {
                let n = recv(fd, &buffer, buffer.count, 0)
                if n == 0 { return true }
                if n < 0, errno != EAGAIN, errno != EWOULDBLOCK, errno != EINTR { return true }
            }
            return false
        }.value
    }

    func close() { Darwin.close(fd) }

    /// Whether `port` can be bound now on both `[::1]` and `127.0.0.1`; the sockets close at once.
    static func canBind(port: Int) -> Bool {
        let v6 = socket(AF_INET6, SOCK_STREAM, IPPROTO_TCP)
        let v4 = socket(AF_INET, SOCK_STREAM, IPPROTO_TCP)
        defer {
            if v6 >= 0 { Darwin.close(v6) }
            if v4 >= 0 { Darwin.close(v4) }
        }
        guard v6 >= 0, v4 >= 0 else { return false }
        var only: Int32 = 1
        setsockopt(v6, IPPROTO_IPV6, IPV6_V6ONLY, &only, socklen_t(MemoryLayout<Int32>.size))
        var address6 = sockaddr_in6()
        address6.sin6_len = UInt8(MemoryLayout<sockaddr_in6>.size)
        address6.sin6_family = sa_family_t(AF_INET6)
        address6.sin6_addr = in6addr_loopback
        address6.sin6_port = in_port_t(UInt16(port).bigEndian)
        var address4 = sockaddr_in()
        address4.sin_len = UInt8(MemoryLayout<sockaddr_in>.size)
        address4.sin_family = sa_family_t(AF_INET)
        address4.sin_addr = in_addr(s_addr: inet_addr("127.0.0.1"))
        address4.sin_port = in_port_t(UInt16(port).bigEndian)
        let bound6 = withUnsafePointer(to: &address6) {
            $0.withMemoryRebound(to: sockaddr.self, capacity: 1) {
                bind(v6, $0, socklen_t(MemoryLayout<sockaddr_in6>.size)) == 0
            }
        }
        let bound4 = withUnsafePointer(to: &address4) {
            $0.withMemoryRebound(to: sockaddr.self, capacity: 1) {
                bind(v4, $0, socklen_t(MemoryLayout<sockaddr_in>.size)) == 0
            }
        }
        return bound6 && bound4
    }
}

/// The page through Tailcat: the phone reaches its engine only through the tunnel (the LAN host
/// a black hole), and the preview works as at home; then 32 connections at once, the engine's
/// cap per device, all go through the local bridge with KoeWire still up.
extension TailcatClientScenarios {
    @MainActor
    func testTailcat_thePreviewGoesThroughTheTunnel() async throws {
        let server = try startDevServer()
        let (engine, _) = try await startTailcatEngine()
        let sandbox = try makeSandbox(engine)
        let identity = try IOSTestIdentity.make(commonName: "Test iPhone", in: engine.root)
        let (mac, _) = try await pairByLAN(engine, sandbox: sandbox, identity: identity)
        try await closePairingWindow(engine)
        try await registerOverLAN(engine, sandbox: sandbox, mac: mac, identity: identity)
        let (connection, _, _) = try await connectThroughTheTunnel(engine, sandbox: sandbox, mac: mac,
                                                                   identity: identity, mirrorFamilies: [.ipv4])
        XCTAssertTrue(connection.isConnected, "\(engine.logSinceStart())")
        XCTAssertEqual(connection.connectionPath?.isTailcat, true, "\(String(describing: connection.connectionPath))")
        let offers = try await waitUntil(5) { connection.offersLoopbackTunnel }
        XCTAssertTrue(offers, "the welcome offers localhost_tunnel")

        let url = try XCTUnwrap(URL(string: "http://127.0.0.1:\(server.pagePort)/"))
        let preview = try await showDevServerPage(connection, url: url, server: server, engine: engine)
        try await checkDevServerPage(preview.page, server: server, engine: engine)

        // The page's connections end (the mirror closes with the preview off screen) and the
        // engine sees them all end, so the 32 below are all the tunnels it counts for the phone.
        connection.hideLoopbackPreview(preview.id)
        let closed = try await waitUntil(5) {
            let snapshot = connection.loopbackMirror.snapshot
            return snapshot.listeningPorts.isEmpty && snapshot.connections == 0
        }
        XCTAssertTrue(closed, "\(connection.loopbackMirror.snapshot)")
        let opened = connection.loopbackMirror.snapshot.tunnelsOpened
        let ended = try await waitUntil(15) { Self.engineTunnelsEnded(engine) >= opened }
        XCTAssertTrue(ended, "the engine ended the page's \(opened) tunnels\n\(Self.engineTunnelLog(engine))")
        connection.showLoopbackPreview(preview.id, mainFrame: url, foreground: true)
        let listening = try await waitUntil(10) {
            connection.loopbackMirror.snapshot.listeningPorts.contains(UInt16(server.apiPort))
        }
        XCTAssertTrue(listening, "\(connection.loopbackMirror.snapshot)")

        // 32 open at once, the engine's cap per device, each answered and kept open. They are
        // opened four at a time: the engine resets a node key's fifth connection still in its
        // TLS handshake or CONNECT (`MaxTunnelPendingPerKey` of its transport), which a burst of
        // 32 over the test's DERP relay always reaches; that cap is the engine's, not the bridge's.
        let count = 32, wave = 4
        var connections: [LoopbackRawConnection] = []
        defer { connections.forEach { $0.close() } }
        let request = "GET /api HTTP/1.1\r\nHost: localhost:\(server.apiPort)\r\n\r\n"
        var statuses: [String?] = []
        while connections.count < count {
            var opened: [LoopbackRawConnection] = []
            for index in connections.count..<min(count, connections.count + wave) {
                opened.append(try XCTUnwrap(LoopbackRawConnection(port: server.apiPort), "connection \(index)"))
            }
            connections += opened
            statuses += await withTaskGroup(of: String?.self) { group in
                for raw in opened { group.addTask { await raw.request(request) } }
                var answers: [String?] = []
                for await answer in group { answers.append(answer) }
                return answers
            }
        }
        let answered = statuses.filter { $0?.hasPrefix("HTTP/1.1 200") == true }.count
        XCTAssertEqual(answered, count, "\(statuses)\n\(Self.engineTunnelLog(engine))")
        XCTAssertEqual(connection.loopbackMirror.snapshot.connections, count, "all of them open at once")

        // KoeWire is still up, through the tunnel, and answers.
        XCTAssertTrue(connection.isConnected)
        XCTAssertEqual(connection.connectionPath?.isTailcat, true)
        _ = try await connection.client.call(RPCMethods.SessionList.self, .init(), timeout: .seconds(5))
    }
}
