// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import XCTest

/// The engine's acceptance scenarios, run only under the oracle (`KOE_ORACLE=1`, see
/// `EngineHarness`) against a child engine of the harness each.
///
/// Each feature adds its scenarios in a file of its own in this folder, as an extension:
///
///     extension EngineScenarios {
///         func testSessionsComeBack() throws {
///             let engine = try startEngine()
///             …
///         }
///     }
///
/// Outside the oracle the whole class is skipped; the harness's own tests are `EngineHarnessTests`.
class EngineScenarios: XCTestCase {
    static let skipReason = "only with KOE_ORACLE=1"

    var configuration: EngineHarness.Configuration { .current }

    override func setUpWithError() throws {
        try super.setUpWithError()
        guard configuration.isOracle else { throw XCTSkip(Self.skipReason) }
        try TestHostIsolation.require()
    }

    /// A child engine for this test, shut down by its teardown (see `EngineHarness`).
    func startEngine(_ options: EngineHarness.Options = EngineHarness.Options()) throws -> EngineHarness {
        try EngineHarness.start(options, for: self, configuration: configuration)
    }
}
