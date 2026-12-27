// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import Foundation
import XCTest
@testable import KoeCode

/// The rules of version negotiation: which side is older when the
/// protocol ranges do not overlap, when the running engine is older than the bundle's binary,
/// and how `koecode version` is read. The end to end cases are in `EngineScenarios`.
final class EngineVersionsTests: XCTestCase {
    func testRangesThatDoNotOverlapTellWhichSideIsOlder() {
        let engine = EngineProtocolRange(min: 4, max: 4)
        XCTAssertEqual(EngineVersions.incompatibility(app: .init(min: 5, max: 5), engine: engine), .engineOlder)
        XCTAssertEqual(EngineVersions.incompatibility(app: .init(min: 3, max: 3), engine: engine), .appOlder)
        // A refusal with ranges that overlap, or unknown ranges: replace the engine.
        XCTAssertEqual(EngineVersions.incompatibility(app: .init(min: 4, max: 4), engine: engine), .engineOlder)
        XCTAssertEqual(EngineVersions.incompatibility(app: .init(min: 4, max: 4), engine: .init(min: 0, max: 0)),
                       .engineOlder)
    }

    func testOrderedVersionsCompareByTheirNumbers() {
        XCTAssertTrue(EngineVersions.isEngine("2.3.0", olderThan: "2.4.0"))
        XCTAssertTrue(EngineVersions.isEngine("2.3", olderThan: "2.3.1"))
        XCTAssertTrue(EngineVersions.isEngine("v2.9.0", olderThan: "2.10.0"))
        XCTAssertFalse(EngineVersions.isEngine("2.4.0", olderThan: "2.3.9"), "a newer engine is left alone")
        XCTAssertFalse(EngineVersions.isEngine("2.3.0", olderThan: "2.3"), "the same version")
    }

    func testTheSameVersionIsNeverOlder() {
        XCTAssertFalse(EngineVersions.isEngine("dev", olderThan: "dev"))
        XCTAssertFalse(EngineVersions.isEngine("2.3.0-4-gabc123", olderThan: "2.3.0-4-gabc123"))
        XCTAssertFalse(EngineVersions.isEngine("2.3.0", olderThan: " 2.3.0 "))
    }

    /// `dev` or a `git describe` suffix does not order: if it differs it counts as older,
    /// since launchd always runs the bundle's binary.
    func testVersionsThatDoNotOrderCountAsOlderWhenTheyDiffer() {
        XCTAssertTrue(EngineVersions.isEngine("dev", olderThan: "2.3.0"))
        XCTAssertTrue(EngineVersions.isEngine("2.4.0", olderThan: "dev"))
        XCTAssertTrue(EngineVersions.isEngine("2.3.0-4-gabc123", olderThan: "2.3.0"))
        XCTAssertTrue(EngineVersions.isEngine("2.3.0", olderThan: "2.3.0-dirty"))
    }

    func testTheFirstLineOfKoecodeVersionGivesTheVersion() {
        XCTAssertEqual(EngineVersions.parseVersionOutput("koecode dev (darwin/arm64, protocol 5 (min 5))\nengine_id: none\n"),
                       "dev")
        XCTAssertEqual(EngineVersions.parseVersionOutput("koecode 2.3.0-4-gabc123 (darwin/arm64)"), "2.3.0-4-gabc123")
        XCTAssertNil(EngineVersions.parseVersionOutput(""))
        XCTAssertNil(EngineVersions.parseVersionOutput("usage: koecode …"))
        XCTAssertNil(EngineVersions.parseVersionOutput("koecode"))
    }

    func testProbingABinaryThatIsNotThereGivesNothing() {
        let environment = ["PATH": "/usr/bin:/bin"]
        XCTAssertNil(EngineVersions.probeBundleVersion(binary: URL(fileURLWithPath: "/nonexistent/koecode"),
                                                       environment: environment))
        // A binary that answers without a `koecode` line.
        XCTAssertNil(EngineVersions.probeBundleVersion(binary: URL(fileURLWithPath: "/usr/bin/true"),
                                                       environment: environment))
    }

    func testAFixedBundleVersionIsUsedAsIs() async {
        let service = await MainActor.run {
            EngineService(configuration: EngineServiceConfiguration(
                binary: URL(fileURLWithPath: "/nonexistent/koecode"), bundleVersion: .fixed("9.9.9"),
                agent: EngineAgentDouble()))
        }
        let version = await service.bundleEngineVersion()
        XCTAssertEqual(version, "9.9.9")
    }
}
