// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import AppKit
import Combine
import Foundation
import os

/// The two Stripe pages the Mac opens, and the only hosts it opens them on: Checkout on
/// `checkout.stripe.com` and the customer portal on `billing.stripe.com`, both over https. A URL from the
/// service that is anything else (another scheme, host, port, a look-alike such as
/// `checkout.stripe.com.evil.io`, or a user name hiding the real host) is refused, never opened.
nonisolated enum ProStripePage: Sendable {
    case checkout
    case portal

    var host: String {
        switch self {
        case .checkout: "checkout.stripe.com"
        case .portal: "billing.stripe.com"
        }
    }

    /// `text` as a URL to open, only when it is this page's.
    func url(_ text: String) -> URL? {
        guard let components = URLComponents(string: text), let url = components.url,
              components.scheme?.lowercased() == "https",
              components.host?.lowercased() == host,
              components.user == nil, components.password == nil,
              components.port == nil || components.port == 443,
              url.host?.lowercased() == host else { return nil }
        return url
    }
}

nonisolated struct ProAmount: Codable, Equatable, Sendable {
    let amount: Int
    let currency: String

    init?(_ raw: Any?) {
        guard let item = raw as? [String: Any], let amount = item["amount"] as? Int, amount >= 0,
              let currency = item["currency"] as? String, currency.count == 3,
              currency.allSatisfy({ $0.isASCII && $0.isLetter }) else { return nil }
        self.amount = amount
        self.currency = currency.uppercased()
    }

    var text: String {
        let format = NumberFormatter()
        format.numberStyle = .currency
        format.currencyCode = currency
        let value = NSDecimalNumber(value: amount).multiplying(byPowerOf10: -Int16(format.maximumFractionDigits))
        return format.string(from: value) ?? value.stringValue + " " + currency
    }
}

nonisolated struct ProPrices: Sendable {
    let monthly: ProAmount
    let yearly: ProAmount
    let exclusive: Bool

    init?(_ object: [String: Any]) {
        guard let option = (object["options"] as? [[String: Any]])?.first,
              let plans = option["plans"] as? [[String: Any]],
              let currency = option["currency"] as? String,
              let tax = option["tax"] as? String, ["exclusive", "inclusive"].contains(tax) else { return nil }
        func price(_ key: String, _ interval: String) -> ProAmount? {
            guard var item = plans.first(where: { $0["key"] as? String == key && $0["interval"] as? String == interval }) else { return nil }
            item["currency"] = currency
            return ProAmount(item)
        }
        guard let monthly = price("monthly", "month"), let yearly = price("yearly", "year") else { return nil }
        self.monthly = monthly
        self.yearly = yearly
        exclusive = tax == "exclusive"
    }
}

nonisolated enum ProPlan: String, CaseIterable, Identifiable, Sendable {
    case monthly
    case yearly

    var id: String { rawValue }
}

/// The routes only the Mac calls, on the account's one signed client (`ProServiceClient`). The phones
/// never call them: the service refuses them to a mobile installation, and their code has none.
extension ProServiceClient {
    func prices() async throws -> ProPrices {
        guard let result = ProPrices(try await call("/v1/app/prices", body: nil)) else {
            throw ProServiceError.refused("bad_answer")
        }
        return result
    }

    /// A Checkout session for `plan` on the signed-in account: its page, and when the session expires.
    func checkout(plan: ProPlan, locale: String?) async throws -> (url: URL, expiresAt: Date) {
        var body: [String: Any] = ["plan": plan.rawValue]
        if let locale { body["locale"] = locale }
        let object = try await call("/v1/app/checkout", body: body)
        guard let expiresAt = (object["expires_at"] as? NSNumber)?.doubleValue else {
            throw ProServiceError.refused("bad_answer")
        }
        return (try Self.page(.checkout, from: object), Date(timeIntervalSince1970: expiresAt))
    }

    /// The Stripe customer portal of the signed-in account.
    func portal() async throws -> URL {
        try Self.page(.portal, from: try await call("/v1/app/portal", body: nil))
    }

    private static func page(_ page: ProStripePage, from object: [String: Any]) throws -> URL {
        guard let text = object["url"] as? String, let url = page.url(text) else {
            throw ProServiceError.refused(ProBuying.untrustedPage)
        }
        return url
    }
}

/// «Get Pro» and «Manage subscription» on the Mac, for a signed-in account (a new address gets its account
/// at the sign-in, before buying): asks the service for the Stripe page, opens it in the browser, and after
/// Checkout asks the service until the account has Pro or the session expires. It holds only where this
/// flow is; the account and its Pro stay in `ProAccount`, which it updates, so Pro arrives without a restart
/// and the engines follow through the registry.
@MainActor
final class ProBuying: ObservableObject {
    enum Failure: Equatable {
        case notOffered
        case alreadyEntitled
        case unknownPlan
        case stripeUnavailable
        case untrustedPage
        case unreachable
        case clockWrong
        /// Checkout was opened and no payment reached the service before the session expired.
        case noPayment
        case other
    }

    enum Phase: Equatable {
        case idle
        /// Asking the service for a page.
        case opening
        /// Checkout is open; asking the service until the payment gives the account Pro.
        case waiting
        case failed(Failure)
    }

    /// How often the Mac asks the service while Checkout is open: soon at first, then less and less, so
    /// the whole wait stays well within the installation's hourly limit of calls (`identity`) and leaves
    /// room for its other calls.
    struct Schedule: Sendable, Equatable {
        var first: Duration
        var factor: Double
        var longest: Duration

        static let checkout = Schedule(first: .seconds(3), factor: 1.5, longest: .seconds(60))

        /// The wait after `previous` (nil: the first).
        func delay(after previous: Duration?) -> Duration {
            guard let previous else { return first }
            return min(previous * factor, longest)
        }

        /// How many times the service is asked during `span`.
        func asks(within span: Duration) -> Int {
            var elapsed: Duration = .zero
            var delay: Duration?
            var count = 0
            while true {
                let next = self.delay(after: delay)
                guard elapsed + next <= span else { return count }
                elapsed += next
                delay = next
                count += 1
            }
        }
    }

    @Published private(set) var phase: Phase = .idle

    static let shared = ProBuying(account: .shared)

    /// The refusal code of a page that is not Stripe's.
    nonisolated static let untrustedPage = "untrusted_page"

    private let account: ProAccount
    private let open: @MainActor (URL) -> Void
    private let schedule: Schedule
    private var page: URL?
    func reopen() {
        if phase == .waiting, let page { open(page) }
    }

    private var waiting: Task<Void, Never>?

    init(account: ProAccount, schedule: Schedule = .checkout,
         open: @escaping @MainActor (URL) -> Void = { NSWorkspace.shared.open($0) }) {
        self.account = account
        self.schedule = schedule
        self.open = open
    }

    #if DEBUG
    /// A phase for the view captures (macOSTests/ViewCaptureTests.swift), with nothing opened or asked.
    private(set) var sample: ProPrices?
    func showForDemo(_ phase: Phase) {
        sample = ProPrices(["options": [["currency": "eur", "tax": "inclusive", "plans": [
            ["key": "monthly", "interval": "month", "amount": 399],
            ["key": "yearly", "interval": "year", "amount": 3499]
        ]]]])
        self.phase = phase
    }
    #endif

    /// Opens Checkout for `plan` on the signed-in account, then waits for the payment.
    func getPro(_ plan: ProPlan) async {
        guard account.signedIn, let client = account.serviceClient else { return phase = .failed(.other) }
        cancel()
        phase = .opening
        do {
            let session = try await client.checkout(plan: plan, locale: Locale.preferredLanguages.first)
            page = session.url
            open(session.url)
            phase = .waiting
            waiting = Task { [weak self] in await self?.waitForPayment(until: session.expiresAt) }
        } catch {
            phase = .failed(Self.failure(error))
            if phase == .failed(.alreadyEntitled) { await account.refresh() }
        }
    }

    /// Opens the Stripe customer portal of the signed-in account.
    func manage() async {
        guard let client = account.serviceClient else { return phase = .failed(.other) }
        cancel()
        phase = .opening
        do {
            open(try await client.portal())
            phase = .idle
        } catch {
            phase = .failed(Self.failure(error))
        }
    }

    /// Stops waiting; a payment made later still arrives with the next refresh.
    func cancel() {
        page = nil
        waiting?.cancel()
        waiting = nil
        if phase != .idle { phase = .idle }
    }

    /// Asks the service on `schedule` until the account has Pro or the Checkout session expires. Over the
    /// rate limit it waits the window out; a refusal that is not transient ends the wait.
    private func waitForPayment(until expiresAt: Date) async {
        var delay: Duration?
        while !Task.isCancelled {
            var next = schedule.delay(after: delay)
            delay = next
            do {
                try await account.check()
                if account.state == .pro {
                    Logger.account.notice("Account: Pro arrived after Checkout")
                    return finish(.idle)
                }
            } catch let error as ProServiceError where error.isTransient {
                if case .rateLimited(let retryAfter?) = error { next = max(next, .seconds(retryAfter)) }
            } catch {
                return finish(.failed(Self.failure(error)))
            }
            guard Date().addingTimeInterval(TimeInterval(next.components.seconds)) < expiresAt else { break }
            try? await Task.sleep(for: next)
        }
        guard !Task.isCancelled else { return }
        finish(.failed(.noPayment))
    }

    private func finish(_ phase: Phase) {
        page = nil
        self.phase = phase
        waiting = nil
    }

    static func failure(_ error: Error) -> Failure {
        switch error as? ProServiceError {
        case .refused("not_offered"): .notOffered
        case .refused("already_entitled"): .alreadyEntitled
        case .refused("unknown_plan"): .unknownPlan
        case .refused("stripe_unavailable"): .stripeUnavailable
        case .refused(Self.untrustedPage): .untrustedPage
        case .unreachable, .rateLimited: .unreachable
        case .clockSkew: .clockWrong
        default: .other
        }
    }

    static func text(_ failure: Failure) -> String {
        switch failure {
        case .notOffered: L10n.buyingErrorNotOffered
        case .alreadyEntitled: L10n.buyingErrorAlreadyEntitled
        case .unknownPlan: L10n.buyingErrorUnknownPlan
        case .stripeUnavailable: L10n.buyingErrorStripeUnavailable
        case .untrustedPage: L10n.buyingErrorUntrustedPage
        case .unreachable: L10n.accountErrorUnreachable
        case .clockWrong: L10n.accountErrorClock
        case .noPayment: L10n.buyingErrorNoPayment
        case .other: L10n.accountErrorOther
        }
    }
}
