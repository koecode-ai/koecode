// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import Foundation
import XCTest
@testable import KoeCode

/// Account and push fixtures share a loopback process and the public test key.
final class BillingLocal {
    private let service: LocalService
    let keys: [String]

    init() throws {
        service = try LocalService()
        let keys = try XCTUnwrap(service.ready["keys"] as? [[String: Any]], "appsim names its keys")
        self.keys = keys.compactMap { $0["public_key"] as? String }
    }

    var baseURL: URL { service.baseURL }
    var audience: String { service.audience }

    /// Stops the service: the app then cannot reach it.
    func stop() { service.stop() }

    var config: ProServiceConfig {
        get throws {
            try XCTUnwrap(ProServiceConfig.local(baseURL: baseURL, audience: audience, keys: keys),
                          "a test build allows another service")
        }
    }

    /// An account with a paid subscription for `email`; its id.
    @discardableResult
    func checkout(email: String) async throws -> String {
        let answer = try await service.control("/_local/checkout", ["plan": "monthly", "email": email])
        guard let id = answer["account_id"] as? String, !id.isEmpty else {
            throw LocalService.Failure.setup("checkout gave no account")
        }
        return id
    }

    /// Simulate the account update after returning from checkout.
    func completeCheckout(url: URL, email: String) async throws {
        _ = try await service.control("/_local/checkout/complete", ["url": url.absoluteString, "email": email])
    }

    /// Sets the account's subscription to a Stripe status.
    func setSubscription(_ accountID: String, status: String) async throws {
        _ = try await service.control("/_local/subscription", ["account_id": accountID, "status": status])
    }

    func code(for email: String, notAgain previous: String? = nil) async throws -> String {
        let response = try await service.control("/_local/email/last", ["email": email])
        let code = try XCTUnwrap(response["code"] as? String)
        XCTAssertFalse(code.isEmpty)
        XCTAssertNotEqual(code, previous)
        return code
    }

    func refuseRegistrations() async throws {
        _ = try await service.control("/_local/busy", [:])
    }

    var relayConfig: PushRelayConfig {
        get throws {
            let push = try XCTUnwrap(service.ready["push_audience"] as? String)
            return try XCTUnwrap(PushRelayConfig.local(baseURL: baseURL, audience: push))
        }
    }

    /// How many registrations reached the relay, answered or refused.
    func registrations() async throws -> Int {
        let calls = try await service.control("/_local/calls", [:])
        return try XCTUnwrap(calls["register"] as? NSNumber).intValue
    }
}
