// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import Foundation
import XCTest
@testable import KoeCode

/// The common table of loopback URL cases (`../assets/loopback/url-cases.json`, read where it
/// is, never copied), against both Apple families: the port mirror of the iPhone and the iPad
/// (`LoopbackHost.mirrorable`, the mirror's ports) and the Mac with another engine (its alias
/// and its proxy's rules). For each URL: the classifier's verdict, the URL the web view loads,
/// and the `CONNECT` the device sends the engine, always `localhost:<port>`, or none.
final class LoopbackURLCasesTests: XCTestCase {
    private static let engineID = "6F1C2B9A-0D3E-8F5A-9B7C-1E2D3C4B5A69"
    private static let alias = LoopbackProxyRules.alias(engineID: engineID)

    /// How many rows of each kind the table has: removing a row fails here, and adding one is
    /// a change every app's test takes in the same commit.
    private static let counts = ["loopback": 19, "rebinding": 6, "port": 3, "outside": 10]

    private struct Row {
        let kind: String
        let url: String
        let loopback: Bool
        /// The port of `connect` (`localhost:<port>`); nil: no `CONNECT` ever.
        let connectPort: UInt16?
        /// nil: not compared. Missing in the table: every family loads `url` as it is.
        let loads: [String: String?]?
    }

    private static func table() throws -> [Row] {
        let file = URL(fileURLWithPath: #filePath)
            .deletingLastPathComponent()
            .deletingLastPathComponent()
            .deletingLastPathComponent()
            .appendingPathComponent("assets/loopback/url-cases.json")
        let json = try XCTUnwrap(JSONSerialization.jsonObject(with: Data(contentsOf: file)) as? [String: Any])
        let cases = try XCTUnwrap(json["cases"] as? [[String: Any]])
        return try cases.map { item in
            let url = try XCTUnwrap(item["url"] as? String).replacingOccurrences(of: "{alias}", with: alias)
            var connectPort: UInt16?
            if let connect = item["connect"] as? String {
                XCTAssertTrue(connect.hasPrefix("localhost:"), "\(url): \(connect)")
                connectPort = try XCTUnwrap(UInt16(connect.dropFirst("localhost:".count)), connect)
            }
            var loads: [String: String?]?
            switch item["loads"] {
            case nil:
                loads = ["mirror": url, "proxy": url, "alias": url]
            case let families as [String: Any]:
                loads = families.mapValues { ($0 as? String)?.replacingOccurrences(of: "{alias}", with: alias) }
            default:
                loads = nil
            }
            return Row(kind: try XCTUnwrap(item["kind"] as? String), url: url,
                       loopback: try XCTUnwrap(item["loopback"] as? Bool), connectPort: connectPort, loads: loads)
        }
    }

    func testTheTableHasEveryRowItHad() throws {
        let rows = try Self.table()
        XCTAssertEqual(Dictionary(grouping: rows, by: \.kind).mapValues(\.count), Self.counts)
        XCTAssertEqual(Set(rows.map(\.url)).count, rows.count, "a URL twice")
    }

    func testTheClassifierGivesEveryRowsVerdict() throws {
        for row in try Self.table() {
            guard let url = URL(string: row.url) else {
                XCTAssertEqual(row.kind, "port", "\(row.url) does not parse")
                continue
            }
            XCTAssertEqual(LoopbackHost.isLoopback(url.host ?? ""), row.loopback, row.url)
        }
    }

    // MARK: iPhone and iPad: the port mirror

    func testTheMirrorLoadsEachRowsURLAndTunnelsItsPortAsLocalhost() throws {
        for row in try Self.table() {
            guard let url = URL(string: row.url) else { continue }
            let loaded = LoopbackHost.mirrorable(url)
            if let expected = row.loads?["mirror"] {
                XCTAssertEqual(loaded.absoluteString, expected, row.url)
            }
            let port = Self.port(of: loaded)
            if let connect = row.connectPort {
                // The page asks the mirror on the device's loopback for this port, and the mirror
                // opens the engine's tunnel to it (when the port is one it may listen on at all).
                XCTAssertEqual(port, Int(connect), row.url)
                XCTAssertEqual(String(decoding: EngineTunnelDialer.request(port: connect), as: UTF8.self),
                               "CONNECT localhost:\(connect) HTTP/1.1\r\nHost: localhost:\(connect)\r\n\r\n", row.url)
            } else if row.loopback {
                XCTAssertFalse(port.map { EngineLoopbackMirror.validPorts.contains(Int64($0)) } ?? false,
                               "\(row.url): the mirror never listens on that port")
            } else {
                XCTAssertEqual(loaded, url, "\(row.url): not loopback, loaded as it is and never by the mirror")
            }
        }
    }

    // MARK: The Mac with another engine: the alias and the proxy

    func testTheMacLoadsEachRowUnderTheAliasAndItsProxyTunnelsOnlyThat() throws {
        for row in try Self.table() {
            guard let url = URL(string: row.url) else { continue }
            let load = RemotePreviewURL.load(url, engineID: Self.engineID)
            if let loads = row.loads, let expected = loads["alias"] {
                switch (expected, row.loopback) {
                case (nil, _): XCTAssertEqual(load, .httpsLoopback, row.url)
                case (let aliased?, true): XCTAssertEqual(load, .tunnel(try XCTUnwrap(URL(string: aliased))), row.url)
                case (let direct?, false): XCTAssertEqual(load, .direct(try XCTUnwrap(URL(string: direct))), row.url)
                }
            }
            // What WebKit asks the proxy for: the alias for the engine's loopback, the host as
            // it is for the rest.
            let asked: String
            if case .tunnel(let aliased) = load, let port = Self.port(of: aliased) {
                asked = "\(try XCTUnwrap(aliased.host)):\(port)"
            } else {
                asked = "\(LoopbackHost.urlHost(url.host ?? "")):\(Self.port(of: url) ?? 0)"
            }
            let head = Data("CONNECT \(asked) HTTP/1.1\r\nHost: \(asked)\r\n\r\n".utf8)
            guard case .request(let request, _) = LoopbackProxyRules.parseHead(head) else {
                XCTAssertNil(row.connectPort, "\(row.url): the proxy refuses CONNECT \(asked)")
                continue
            }
            let target = LoopbackProxyRules.target(of: request, alias: Self.alias)
            if let connect = row.connectPort, case .tunnel = load {
                XCTAssertEqual(target, .tunnel(connect), row.url)
            } else if case .tunnel = target {
                XCTFail("\(row.url): tunnelled as \(asked)")
            } else if !row.loopback {
                XCTAssertEqual(target, .direct(host: LoopbackHost.bare(request.host), port: request.port), row.url)
            }
        }
    }

    /// The port a URL means: its own, or its scheme's.
    private static func port(of url: URL) -> Int? {
        if let port = url.port { return port }
        switch url.scheme?.lowercased() {
        case "http": return 80
        case "https": return 443
        default: return nil
        }
    }
}
