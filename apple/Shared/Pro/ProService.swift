// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import CryptoKit
import Foundation

/// Which accounts service the app talks to and whose keys it trusts: in a release build the one of
/// `ProServices` (its URL, audience and published keys; the app holds only public keys). The test-only
/// key (its seed is public) is trusted only in debug and test builds, and only a debug or test build may
/// point at another service (`appsim` in the tests).
nonisolated struct ProServiceConfig: Sendable {
    let baseURL: URL
    /// The canonical host name the service checks in every signed request.
    let audience: String
    let keys: [ProProof.PinnedKey]
    let allowTestKey: Bool

    #if DEBUG
    static let isDebugBuild = true
    #else
    static let isDebugBuild = false
    #endif

    static let release: ProServiceConfig = {
        let service = ProServices.bundled.releaseAccountsService
        return ProServiceConfig(baseURL: service.baseURL, audience: service.audience,
                                keys: service.keys.compactMap(ProProof.PinnedKey.init), allowTestKey: isDebugBuild)
    }()

    /// Another service with its keys; only in a debug or test build, where the test-only key counts.
    static func local(baseURL: URL, audience: String, keys: [String]) -> ProServiceConfig? {
        guard isDebugBuild else { return nil }
        return ProServiceConfig(baseURL: baseURL, audience: audience,
                                keys: keys.compactMap(ProProof.PinnedKey.init), allowTestKey: true)
    }
}

/// KoeCode's push relay, where an installation with Pro registers its push destination for its engines
/// (account mode): in a release build the one of `ProServices`, the
/// engine's too; a debug or test build may point at another (`appsim` in the tests).
nonisolated struct PushRelayConfig: Sendable, Equatable {
    let baseURL: URL
    /// The relay's canonical host name, checked in every signed request.
    let audience: String
    /// The most engines one registration names.
    let maxEngines: Int

    static let release: PushRelayConfig = {
        let relay = ProServices.bundled.releasePushRelay
        return PushRelayConfig(baseURL: relay.baseURL, audience: relay.audience, maxEngines: relay.maxItems)
    }()

    /// Another relay; only in a debug or test build. It takes the release relay's cap on engines.
    static func local(baseURL: URL, audience: String) -> PushRelayConfig? {
        guard ProServiceConfig.isDebugBuild else { return nil }
        return PushRelayConfig(baseURL: baseURL, audience: audience,
                               maxEngines: ProServices.bundled.releasePushRelay.maxItems)
    }
}

/// The canonical string an installation's key signs for each call, as `assets/pro/request-cases.json`
/// gives it: prefix, audience, method, path and query, the body's SHA-256, timestamp, nonce and the
/// installation's fingerprint, one per line.
nonisolated enum ProSignedRequest {
    static func stringToSign(audience: String, method: String, pathQuery: String, body: Data,
                             timestamp: Int64, nonce: String, fingerprint: String) -> Data {
        let bodySum = SHA256.hash(data: body).map { String(format: "%02x", $0) }.joined()
        let lines = ["KoeCode signed request v1", audience, method.uppercased(), pathQuery, bodySum,
                     String(timestamp), nonce, fingerprint]
        return Data(lines.joined(separator: "\n").utf8)
    }

    /// 128 random bits, base64url without padding (22 characters).
    static func nonce() -> String {
        var bytes = [UInt8](repeating: 0, count: 16)
        _ = SecRandomCopyBytes(kSecRandomDefault, bytes.count, &bytes)
        return Data(bytes).base64EncodedString()
            .replacingOccurrences(of: "+", with: "-").replacingOccurrences(of: "/", with: "_")
            .replacingOccurrences(of: "=", with: "")
    }

    /// The four headers of a signed request.
    static func headers(key: ProInstallationKey, audience: String, method: String, pathQuery: String,
                        body: Data, timestamp: Int64, nonce: String = nonce()) throws -> [String: String] {
        let message = stringToSign(audience: audience, method: method, pathQuery: pathQuery, body: body,
                                   timestamp: timestamp, nonce: nonce, fingerprint: key.fingerprint)
        return [
            "KoeCode-Identity": key.spki.base64EncodedString(),
            "KoeCode-Timestamp": String(timestamp),
            "KoeCode-Nonce": nonce,
            "KoeCode-Signature": try key.sign(message).base64EncodedString(),
        ]
    }
}

// MARK: - Answers

/// One app installation of the account, as the service lists it.
nonisolated struct ProDevice: Codable, Equatable, Sendable, Identifiable {
    let id: String
    let platform: String
    let label: String?
    let lastActive: Int64?
    let this: Bool?

    enum CodingKeys: String, CodingKey {
        case id, platform, label, this
        case lastActive = "last_active"
    }

    /// The installations of a JSON list (the account answer's `devices`, `installation_limit`'s), skipping
    /// any it cannot read.
    static func list(_ value: Any?) -> [ProDevice] {
        (value as? [[String: Any]] ?? []).compactMap { item in
            guard let data = try? JSONSerialization.data(withJSONObject: item) else { return nil }
            return try? JSONDecoder().decode(ProDevice.self, from: data)
        }
    }
}

/// The service's account answer. `pro` and the dates are for showing; the app's Pro comes only from
/// verifying `proof`.
nonisolated struct ProAccountAnswer: Codable, Equatable, Sendable {
    let email: String
    let pro: Bool
    let renewsAt: Int64?
    let endsAt: Int64?
    /// The proof's envelope as JSON text, written again from the answer: its signature covers the payload
    /// inside it, which goes unchanged, so the verdict and the relay's check are the same.
    let proof: String?
    let devices: [ProDevice]
    let serverTime: Int64
    var subscription: String?
    var trialEndsAt: Int64?
    var endedAt: Int64?
    #if os(macOS)
    var trialAvailable: Bool?
    var nextCharge: ProAmount?
    #endif

    enum CodingKeys: String, CodingKey {
        case email, pro, proof, devices, subscription, trialEndsAt, endedAt
        #if os(macOS)
        case trialAvailable, nextCharge
        #endif
        case renewsAt = "renews_at"
        case endsAt = "ends_at"
        case serverTime = "server_time"
    }

    init(email: String, pro: Bool, renewsAt: Int64?, endsAt: Int64?, proof: String?, devices: [ProDevice],
         serverTime: Int64) {
        self.email = email
        self.pro = pro
        self.renewsAt = renewsAt
        self.endsAt = endsAt
        self.proof = proof
        self.devices = devices
        self.serverTime = serverTime
    }

    /// From the service's JSON.
    static func parse(_ object: [String: Any]) -> ProAccountAnswer? {
        guard let serverTime = (object["server_time"] as? NSNumber)?.int64Value else { return nil }
        var result = ProAccountAnswer(email: object["email"] as? String ?? "", pro: object["pro"] as? Bool ?? false,
                                renewsAt: (object["renews_at"] as? NSNumber)?.int64Value,
                                endsAt: (object["ends_at"] as? NSNumber)?.int64Value,
                                proof: ProServiceClient.jsonText(object["proof"]),
                                devices: ProDevice.list(object["devices"]), serverTime: serverTime)
        result.subscription = object["subscription_state"] as? String
        result.trialEndsAt = object["trial_ends_at"] as? Int64
        result.endedAt = object["ended_at"] as? Int64
        #if os(macOS)
        result.trialAvailable = object["trial_available"] as? Bool
        result.nextCharge = ProAmount(object["next_charge"])
        #endif
        return result
    }
}

/// What a call to the accounts service gave.
nonisolated enum ProServiceError: Error, Equatable, Sendable {
    /// No answer from the service (network, timeout, not an answer of the service).
    case unreachable
    /// The code is wrong or expired: the single error for both.
    case wrongCode
    /// The account holds its limit of installations; on the Mac the list lets one be removed.
    case installationLimit(limit: Int, devices: [ProDevice])
    /// The installation is on no account (signed out, removed or freed).
    case notSignedIn
    /// The device's clock is too far from the service's.
    case clockSkew
    /// Over a rate limit; `retryAfter` is when the window ends, in seconds.
    case rateLimited(retryAfter: Int?)
    /// Any other refusal, by its code.
    case refused(String)

    /// Worth asking again later: the request itself was not refused.
    var isTransient: Bool {
        switch self {
        case .unreachable, .clockSkew, .rateLimited: true
        default: false
        }
    }

    init(refusal: ProServiceClient.Refusal) {
        switch refusal.code {
        case "code_wrong_or_expired": self = .wrongCode
        case "not_signed_in": self = .notSignedIn
        case "rate_limited": self = .rateLimited(retryAfter: refusal.retryAfter)
        case "clock_skew": self = .clockSkew
        case "installation_limit":
            let devices = ProDevice.list(refusal.body["devices"])
            self = .installationLimit(limit: (refusal.body["limit"] as? Int) ?? devices.count, devices: devices)
        default: self = .refused(refusal.code)
        }
    }
}

/// What a registration with the push relay gave when it did not succeed, read as its contract says: by the HTTP status, never by the accounts
/// service's codes.
nonisolated enum PushRelayError: Error, Equatable, Sendable {
    /// Not reached, or the relay busy or failing (429, 5xx): the same request is asked again at a later
    /// occasion, not before `retryAfter` seconds when the relay gave them.
    case transient(retryAfter: Int?)
    /// Refused (`not_entitled`, a bad request…): not asked again until the request changes.
    case refused(String)

    init(refusal: ProServiceClient.Refusal) {
        if refusal.status == 429 || refusal.status >= 500 {
            self = .transient(retryAfter: refusal.retryAfter)
        } else {
            self = .refused(refusal.code)
        }
    }
}

/// The signed-request client of `/v1/app/*`, and of the push relay's registration. Every call is signed by
/// the installation key; no bearer token exists.
nonisolated final class ProServiceClient: @unchecked Sendable {
    let config: ProServiceConfig
    let key: ProInstallationKey
    private let session: URLSession
    private let clock: @Sendable () -> Date

    /// A service's answer that is not a success, in the error shape both services share
    /// (`{"error":{"code":…, extra fields}}`).
    struct Refusal: Error, @unchecked Sendable {
        let status: Int
        let code: String
        /// The error object, with its extra fields.
        let body: [String: Any]
        /// `retry_after` (or the `Retry-After` header), in seconds.
        let retryAfter: Int?
    }

    init(config: ProServiceConfig, key: ProInstallationKey, session: URLSession? = nil,
         clock: @escaping @Sendable () -> Date = { Date() }) {
        self.config = config
        self.key = key
        self.clock = clock
        if let session {
            self.session = session
        } else {
            let configuration = URLSessionConfiguration.ephemeral
            configuration.timeoutIntervalForRequest = 15
            configuration.urlCache = nil
            configuration.httpCookieStorage = nil
            self.session = URLSession(configuration: configuration)
        }
    }

    /// Asks for a code to `email`. The answer is the same for every address.
    func startSignIn(email: String, platform: String, label: String?, locale: String?) async throws {
        var body: [String: Any] = ["email": email, "platform": platform]
        if let label, !label.isEmpty { body["label"] = String(label.prefix(64)) }
        if let locale { body["locale"] = locale }
        _ = try await call("/v1/app/login/start", body: body)
    }

    /// Finishes the sign-in with the mailed code: the account answer. A computer names the address it
    /// signed in with (`email`), which opens the account of an address that has none; the service picks
    /// the account when the address has several.
    func finishSignIn(code: String, email: String?, replacing: String? = nil) async throws -> ProAccountAnswer {
        var body: [String: Any] = ["code": code]
        if let email { body["email"] = email }
        if let replacing { body["replace_device_id"] = replacing }
        let object = try await call("/v1/app/login/finish", body: body)
        guard let account = object["account"] as? [String: Any], let answer = ProAccountAnswer.parse(account) else {
            throw ProServiceError.refused("bad_answer")
        }
        return answer
    }

    func account() async throws -> ProAccountAnswer {
        guard let answer = ProAccountAnswer.parse(try await call("/v1/app/account", body: nil)) else {
            throw ProServiceError.refused("bad_answer")
        }
        return answer
    }

    func removeDevice(_ id: String) async throws {
        _ = try await call("/v1/app/devices/remove", body: ["device_id": id])
    }

    func signOut() async throws { _ = try await call("/v1/app/logout", body: nil) }
    func signOutEverywhere() async throws { _ = try await call("/v1/app/logout/all", body: nil) }

    /// One permit of the relay for one engine: its envelope as JSON text, and when it expires (the relay's
    /// clock, Unix seconds).
    struct RelayPermit: Equatable, Sendable {
        let permit: String
        let expiresAt: Int64
    }

    /// Registers this device's push destination with the relay in account mode, with the account's
    /// proof, for the engines `engines` (SPKI fingerprints, lower-case hex): each engine's permit, by
    /// fingerprint. Signed by the same installation key, for the relay's audience. More engines than the
    /// relay takes in one request go in several, with the same proof and destination. Its failures are
    /// `PushRelayError`s.
    func registerPush(relay: PushRelayConfig, proof: String, platform: String, environment: String?,
                      token: String, engines: [String]) async throws -> [String: RelayPermit] {
        guard let entitlement = try? JSONSerialization.jsonObject(with: Data(proof.utf8)) else {
            throw PushRelayError.refused("bad_proof")
        }
        var permits: [String: RelayPermit] = [:]
        for start in stride(from: 0, to: engines.count, by: max(1, relay.maxEngines)) {
            let chunk = Array(engines[start..<min(engines.count, start + max(1, relay.maxEngines))])
            var body: [String: Any] = ["entitlement": entitlement, "platform": platform, "token": token,
                                       "engines": chunk]
            if let environment { body["environment"] = environment }
            let object: [String: Any]
            do {
                object = try await send("/v1/register", body: body, base: relay.baseURL, audience: relay.audience)
            } catch let refusal as Refusal {
                throw PushRelayError(refusal: refusal)
            } catch {
                throw PushRelayError.transient(retryAfter: nil)
            }
            for item in object["permits"] as? [[String: Any]] ?? [] {
                guard let engine = item["engine"] as? String, chunk.contains(engine),
                      let permit = Self.jsonText(item["permit"]),
                      let expiresAt = (item["expires_at"] as? NSNumber)?.int64Value else { continue }
                permits[engine] = RelayPermit(permit: permit, expiresAt: expiresAt)
            }
        }
        return permits
    }

    /// One signed POST to the accounts service; its refusals are `ProServiceError`s. Not private: an app
    /// adds the routes only it uses in an extension of its own target, on this same client.
    func call(_ path: String, body: [String: Any]?) async throws -> [String: Any] {
        do {
            return try await send(path, body: body, base: config.baseURL, audience: config.audience)
        } catch let refusal as Refusal {
            throw ProServiceError(refusal: refusal)
        }
    }

    /// One signed POST to `base`, for `audience`. As both services' contracts say, it is sent once more
    /// on `clock_skew` with the service's time and on `replayed` with a fresh nonce. Throws
    /// `ProServiceError.unreachable` when no answer of the service came, else a `Refusal`.
    private func send(_ path: String, body: [String: Any]?, base: URL, audience: String,
                      offset: Int64 = 0, again: Bool = true) async throws -> [String: Any] {
        let data = try body.map { try JSONSerialization.data(withJSONObject: $0) } ?? Data()
        var request = URLRequest(url: base.appendingPathComponent(path))
        request.httpMethod = "POST"
        request.httpBody = data
        if body != nil { request.setValue("application/json", forHTTPHeaderField: "Content-Type") }
        let timestamp = Int64(clock().timeIntervalSince1970) + offset
        for (name, value) in try ProSignedRequest.headers(key: key, audience: audience, method: "POST",
                                                           pathQuery: path, body: data, timestamp: timestamp) {
            request.setValue(value, forHTTPHeaderField: name)
        }
        let answer: Data
        let response: URLResponse
        do {
            (answer, response) = try await session.data(for: request)
        } catch {
            throw ProServiceError.unreachable
        }
        guard let http = response as? HTTPURLResponse else { throw ProServiceError.unreachable }
        let object = (try? JSONSerialization.jsonObject(with: answer) as? [String: Any]) ?? [:]
        if (200..<300).contains(http.statusCode) { return object }
        // Anything but the error shape is not the service's answer.
        guard let error = object["error"] as? [String: Any], let code = error["code"] as? String else {
            throw ProServiceError.unreachable
        }
        if again, code == "clock_skew", let serverTime = (error["server_time"] as? NSNumber)?.int64Value {
            return try await send(path, body: body, base: base, audience: audience,
                                  offset: serverTime - Int64(clock().timeIntervalSince1970), again: false)
        }
        if again, code == "replayed" {
            return try await send(path, body: body, base: base, audience: audience, offset: offset, again: false)
        }
        let retryAfter = (error["retry_after"] as? NSNumber)?.intValue
            ?? http.value(forHTTPHeaderField: "Retry-After").flatMap { Int($0) }
        throw Refusal(status: http.statusCode, code: code, body: error, retryAfter: retryAfter)
    }

    /// A signed object of an answer (a proof, a permit) as JSON text; nil for none. Its fields go unchanged,
    /// and its signature covers its payload, so writing the envelope again changes nothing a check reads.
    static func jsonText(_ value: Any?) -> String? {
        guard let value, !(value is NSNull),
              let data = try? JSONSerialization.data(withJSONObject: value, options: [.sortedKeys]) else { return nil }
        return String(data: data, encoding: .utf8)
    }
}
