// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import XCTest
@testable import KoeCode

/// `THIRD_PARTY_NOTICES` is what the Licenses screen shows and what a distribution must carry,
/// so it has to cover every pinned package, be the copy the app bundles, and name no GPL or LGPL
/// dependency (the owner could not keep shipping the app through the App Store with one).
final class ThirdPartyNoticesTests: XCTestCase {
    private static let appFolder = URL(fileURLWithPath: #filePath)
        .deletingLastPathComponent()
        .deletingLastPathComponent()

    private func repositoryNotices() throws -> String {
        try String(contentsOf: Self.appFolder.appendingPathComponent("THIRD_PARTY_NOTICES"), encoding: .utf8)
    }

    func testParsesFieldsAndText() {
        let rule = String(repeating: "=", count: 80)
        let dashes = String(repeating: "-", count: 80)
        let contents = """
        Preamble that is not an entry.

        \(rule)
        Name: Example
        Version: 1.0
        License: MIT
        Source: https://example.com/x
        Copyright: Copyright (c) Someone
        Use: Testing: with a colon
        \(dashes)
        Line one
        =================
        Line two

        \(rule)
        Name: Without text separator
        License: MIT
        """
        let notices = ThirdPartyNotices.parse(contents)
        XCTAssertEqual(notices.count, 1)
        XCTAssertEqual(notices.first?.name, "Example")
        XCTAssertEqual(notices.first?.license, "MIT")
        XCTAssertEqual(notices.first?.use, "Testing: with a colon")
        XCTAssertEqual(notices.first?.text, "Line one\n=================\nLine two")
    }

    func testBundledCopyIsTheRepositoryFile() throws {
        let url = try XCTUnwrap(Bundle.main.url(forResource: ThirdPartyNotices.resourceName, withExtension: nil))
        XCTAssertEqual(try String(contentsOf: url, encoding: .utf8), try repositoryNotices())
        XCTAssertFalse(ThirdPartyNotices.bundled().isEmpty)
    }

    func testEveryEntryHasLicenseAndText() throws {
        let notices = ThirdPartyNotices.parse(try repositoryNotices())
        XCTAssertGreaterThan(notices.count, 20)
        XCTAssertEqual(Set(notices.map(\.name)).count, notices.count, "duplicate names")
        for notice in notices {
            XCTAssertFalse(notice.license.isEmpty, notice.name)
            XCTAssertFalse(notice.copyright.isEmpty, notice.name)
            XCTAssertGreaterThan(notice.text.count, 100, notice.name)
        }
    }

    func testEveryPinnedPackageIsListed() throws {
        let resolved = Self.appFolder
            .appendingPathComponent("KoeCode.xcodeproj/project.xcworkspace/xcshareddata/swiftpm/Package.resolved")
        struct Resolved: Decodable {
            struct Pin: Decodable { let identity: String; let location: String }
            let pins: [Pin]
        }
        let pins = try JSONDecoder().decode(Resolved.self, from: Data(contentsOf: resolved)).pins
        XCTAssertFalse(pins.isEmpty)
        let sources = ThirdPartyNotices.parse(try repositoryNotices()).map { $0.source.lowercased() }
        for pin in pins {
            var location = pin.location.lowercased()
            if location.hasSuffix(".git") { location.removeLast(4) }
            XCTAssertTrue(sources.contains { $0.contains(location) }, "\(pin.identity) (\(pin.location)) is not in THIRD_PARTY_NOTICES")
        }
    }

    /// The iPhone links the Tailcat port and the Mac bundles an engine that links Tailcat's Go
    /// modules; neither shows up in Package.resolved, so the list above would not catch a gap.
    func testTailcatAndTheEnginesTailcatModulesAreListed() throws {
        let notices = ThirdPartyNotices.parse(try repositoryNotices())
        let expected = [
            "tailcat-swift": "BSD-3-Clause",
            "Tailcat": "BSD-3-Clause",
            "tailscale.com": "BSD-3-Clause",
            "wireguard-go": "MIT",
            "gVisor": "Apache-2.0",
        ]
        for (name, license) in expected {
            let notice = try XCTUnwrap(notices.first { $0.name == name }, "\(name) is not in THIRD_PARTY_NOTICES")
            XCTAssertEqual(notice.license, license, name)
        }
        let port = try XCTUnwrap(notices.first { $0.name == "tailcat-swift" })
        let license = try String(
            contentsOf: Self.appFolder.appendingPathComponent("third_party/tailcat-swift/LICENSE"), encoding: .utf8)
        XCTAssertEqual(port.text, license.trimmingCharacters(in: .whitespacesAndNewlines))
        XCTAssertTrue(port.text.contains("Tailscale Inc"), "the port must keep Tailscale's copyright notice")

        // The engine's versions must be the ones it is built with.
        let engineLicenses = try String(
            contentsOf: Self.appFolder.appendingPathComponent("../engine/THIRD_PARTY_LICENSES"), encoding: .utf8)
        for name in ["Tailcat", "tailscale.com", "gVisor"] {
            let notice = try XCTUnwrap(notices.first { $0.name == name })
            XCTAssertTrue(engineLicenses.contains(" \(notice.version) ("), "\(name) \(notice.version) is not the engine's")
        }
    }

    func testNoDependencyIsGPLOrLGPL() throws {
        for notice in ThirdPartyNotices.parse(try repositoryNotices()) {
            XCTAssertFalse(notice.license.uppercased().contains("GPL"), "\(notice.name) is \(notice.license)")
        }
    }

    func testMonacoVersionMatchesTheBundledFiles() throws {
        let monaco = try XCTUnwrap(ThirdPartyNotices.parse(try repositoryNotices()).first { $0.name == "Monaco Editor" })
        // Monaco's minified files carry a "Version: x.y.z(commit)" banner; most do not, so look at
        // the start of every top-level script and require that every banner found agrees.
        let folder = Self.appFolder.appendingPathComponent("Shared/Monaco/Resources/vs")
        let scripts = try FileManager.default.contentsOfDirectory(at: folder, includingPropertiesForKeys: nil)
            .filter { $0.pathExtension == "js" }
        var versions = Set<String>()
        let pattern = try NSRegularExpression(pattern: #"Version: ([0-9]+\.[0-9]+\.[0-9]+)\("#)
        for script in scripts {
            let handle = try FileHandle(forReadingFrom: script)
            defer { try? handle.close() }
            let head = String(decoding: try handle.read(upToCount: 1_024) ?? Data(), as: UTF8.self)
            let range = NSRange(head.startIndex..., in: head)
            for match in pattern.matches(in: head, range: range) {
                if let version = Range(match.range(at: 1), in: head) { versions.insert(String(head[version])) }
            }
        }
        XCTAssertEqual(versions, [monaco.version], "Monaco in Shared/Monaco/Resources/vs is not \(monaco.version)")
    }
}
