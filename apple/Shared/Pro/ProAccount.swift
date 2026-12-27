// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import Combine
import Foundation
import os
#if os(iOS)
import UIKit
#elseif os(macOS)
import AppKit
#endif

/// The app's KoeCode account: sign-in by address and code, the Pro state and signing out. The one holder
/// of the account in the app; every Pro lock reads `state == .pro` here and nothing else.
///
/// It asks the service at start, when the app comes to the foreground, every 12 hours while it runs and
/// after signing in. The free engine never waits for it. With the service unreachable a valid stored proof
/// keeps Pro until it expires; then the state is `unreachable`, never `noPro`.
@MainActor
final class ProAccount: ObservableObject {
    /// Where the sign-in is.
    enum SignInStep: Equatable {
        case address
        /// A code was asked for this address.
        case code(String)
    }

    enum Failure: Equatable {
        case wrongCode
        case unreachable
        case clockWrong
        case rateLimited
        case other
        /// The account holds its limit of installations: retry with a selected installation.
        case installationLimit(limit: Int, devices: [ProDevice])
    }

    @Published private(set) var state: ProState = .signedOut
    @Published private(set) var answer: ProAccountAnswer?
    /// Whether the stored proof is valid for push alerts (`ProProof.push`), the Pro feature of alerts
    /// outside the app; a plan may grant it apart from several engines.
    @Published private(set) var hasPush = false
    @Published private(set) var step: SignInStep = .address
    @Published private(set) var failure: Failure?
    @Published private(set) var busy = false
    /// When the stored proof stops counting (its `exp` plus the skew); nil without a valid one. The account
    /// asks the service again then, so Pro never outlives its proof.
    private(set) var proofExpiresAt: Date?

    static let refreshInterval: TimeInterval = 12 * 60 * 60
    /// A sign-in code: exactly this many digits (the contract's `code`).
    static let codeDigits = 6

    /// The account's keychain items (the installation's key and the last answer), of the service
    /// `ai.koecode.account`: nothing of the account goes to `UserDefaults`, a file or a log.
    nonisolated static func keychain() -> KeychainItems {
        KeychainItems(service: "ai.koecode.account", log: .account)
    }

    private let config: ProServiceConfig
    private let store: SecureItemStore
    private let clock: @Sendable () -> Date
    private let platform: String
    private let label: String?
    private var session: URLSession?
    private var client: ProServiceClient?
    private var reached = false
    private var timer: AnyCancellable?
    private var expiry: Task<Void, Never>?

    private static let item = "account"

    /// What the Keychain keeps of the account: the last answer and whether the last call reached the
    /// service.
    private struct Stored: Codable {
        var version = 1
        var answer: ProAccountAnswer
        var reached: Bool
    }

    init(config: ProServiceConfig = .release, store: SecureItemStore = ProAccount.keychain(),
         platform: String? = nil, label: String? = nil,
         session: URLSession? = nil, clock: @escaping @Sendable () -> Date = { Date() }) {
        self.config = config
        self.store = store
        self.platform = platform ?? Self.currentPlatform
        self.label = label ?? Self.currentLabel
        self.session = session
        self.clock = clock
        if let data = store.read(Self.item), let stored = try? JSONDecoder().decode(Stored.self, from: data),
           stored.version == 1 {
            answer = stored.answer
            reached = stored.reached
        }
        recompute()
    }

    var signedIn: Bool { answer != nil }

    /// A Mac's or desktop app's installation: it opens an account at its sign-in, buys and frees others.
    var isComputer: Bool { ProServices.bundled.platform(platform)?.computer == true }

    /// The installation's id at the service, to mark this device in the list.
    var installationID: String? { installationClient()?.key.fingerprint }

    /// The app's account, against the service of the build.
    static let shared = ProAccount()
    #if DEBUG
    private(set) var demo: Demo?
    #endif

    func refreshForSettings() async {
        #if DEBUG
        if demo != nil { return }
        #endif
        guard !busy else { return }
        await refresh()
    }

    /// Asks the service now, every 12 hours while the app runs and each time it comes to the foreground.
    /// Called once by each app at launch; nothing waits for it.
    func startRefreshing() {
        guard timer == nil else { return }
        #if os(macOS)
        let foreground = NotificationCenter.default.publisher(for: NSApplication.didBecomeActiveNotification)
        #elseif os(iOS)
        let foreground = NotificationCenter.default.publisher(for: UIApplication.willEnterForegroundNotification)
        #endif
        timer = Timer.publish(every: Self.refreshInterval, on: .main, in: .common).autoconnect()
            .map { _ in () }
            .merge(with: foreground.map { _ in () })
            .sink { [weak self] _ in Task { await self?.refresh() } }
        Task { await refresh() }
    }

    // MARK: Sign-in

    func startSignIn(email: String) async {
        let address = Self.trimmedAddress(email)
        guard Self.looksLikeAnAddress(address), let client = installationClient() else {
            failure = .other
            return
        }
        await run {
            try await client.startSignIn(email: address, platform: self.platform, label: self.label,
                                         locale: Locale.preferredLanguages.first)
            self.step = .code(address)
        }
    }

    /// A legacy service consumes the code on the first refusal. Check the same attempt
    /// without removing anyone before showing replacement choices.
    static func finishAttempt(replacing: String?, send: (String?) async throws -> ProAccountAnswer) async throws -> ProAccountAnswer {
        do {
            return try await send(replacing)
        } catch ProServiceError.installationLimit(let limit, _) where replacing == nil {
            do {
                return try await send(nil)
            } catch ProServiceError.wrongCode {
                throw ProServiceError.installationLimit(limit: limit, devices: [])
            }
        }
    }

    /// Finishes the sign-in with the code mailed to the address of `step`. A computer names that address,
    /// so that the service opens its account when it has none.
    func finishSignIn(code: String, replacing: String? = nil) async {
        guard !busy, Self.isCode(code) else { return }
        guard case .code(let address) = step, let client = installationClient() else { return }
        let code = Self.normalizedCode(code)
        await run {
            let answer = try await Self.finishAttempt(replacing: replacing) { device in
                try await client.finishSignIn(code: code, email: self.isComputer ? address : nil, replacing: device)
            }
            self.reached = true
            self.save(answer)
            self.step = .address
        }
    }

    /// Back to the address, after a refusal or to use another address.
    func restartSignIn() {
        step = .address
        failure = nil
    }

    // MARK: The account

    /// Asks the service for the account, when signed in; a failure leaves the state as `check()` leaves it.
    func refresh() async {
        guard signedIn else { return }
        try? await check()
    }

    /// Asks the service for the account and keeps its answer. `not_signed_in` drops the stored account
    /// (signed out elsewhere, removed or freed); any other failure keeps the stored proof and marks the
    /// service unreached. Failures are thrown, for a caller that waits on the answer (the Mac after
    /// Checkout).
    func check() async throws {
        guard let client = installationClient() else { throw ProServiceError.unreachable }
        do {
            let answer = try await client.account()
            reached = true
            save(answer)
        } catch ProServiceError.notSignedIn {
            clearLocally()
            throw ProServiceError.notSignedIn
        } catch {
            reached = false
            persist()
            recompute()
            throw error
        }
    }

    /// The installation's signed client, for the routes an app adds of its own (the Mac's); the same
    /// client and key every call of this account uses.
    var serviceClient: ProServiceClient? { installationClient() }

    /// Older services only allow computers to remove installations.
    func canRemove(_ device: ProDevice) -> Bool {
        device.this != true && (isComputer || answer?.subscription != nil)
    }
    func removeDevice(_ id: String) async {
        guard let device = answer?.devices.first(where: { $0.id == id }), canRemove(device),
              let client = installationClient() else { return }
        await run {
            try await client.removeDevice(id)
            if id == client.key.fingerprint {
                self.clearLocally()
            } else if self.signedIn {
                await self.refresh()
            }
        }
    }

    /// Ask for another code without changing the address.
    func retrySignIn() async {
        guard case .code(let address) = step else { return }
        await startSignIn(email: address)
    }

    /// Signs this installation out. The local state goes even when the service cannot be reached.
    func signOut() async {
        guard let client = installationClient() else { return clearLocally() }
        busy = true
        try? await client.signOut()
        busy = false
        clearLocally()
    }

    /// Signs out every installation and web session of the person.
    func signOutEverywhere() async {
        guard let client = installationClient() else { return }
        await run {
            try await client.signOutEverywhere()
            self.clearLocally()
        }
    }

    // MARK: Push relay

    /// The proof the push relay takes, only while it is valid for push: nil otherwise, and then nothing
    /// is registered with the relay.
    var pushProof: String? { hasPush ? answer?.proof : nil }

    /// Registers this device's push destination with the relay, with the proof the push registrar holds
    /// in `ask` (`pushProof` when it asked): each engine's permit, by fingerprint. The relay judges that
    /// proof by its own clock, so a proof renewed meanwhile changes nothing here; the registrar asks
    /// again with the new one when the account gives it.
    func registerPush(_ ask: PushRegistrar.RelayAsk) async throws -> [String: ProServiceClient.RelayPermit] {
        guard let client = installationClient() else { throw PushRelayError.refused("no_installation_key") }
        return try await client.registerPush(relay: ask.relay, proof: ask.proof, platform: "apns",
                                             environment: ask.environment, token: ask.token,
                                             engines: ask.engines)
    }

    // MARK: State

    private func run(_ work: @escaping () async throws -> Void) async {
        busy = true
        failure = nil
        defer { busy = false }
        do {
            try await work()
        } catch let error as ProServiceError {
            switch error {
            case .wrongCode: failure = .wrongCode
            case .unreachable: failure = .unreachable
            case .clockSkew: failure = .clockWrong
            case .rateLimited: failure = .rateLimited
            case .installationLimit(let limit, let devices): failure = .installationLimit(limit: limit, devices: devices)
            case .notSignedIn: clearLocally()
            case .refused: failure = .other
            }
        } catch {
            failure = .other
        }
    }

    private func save(_ answer: ProAccountAnswer) {
        self.answer = answer
        persist()
        recompute()
    }

    private func persist() {
        guard let answer, let data = try? JSONEncoder().encode(Stored(answer: answer, reached: reached)) else { return }
        store.write(data, item: Self.item)
    }

    private func clearLocally() {
        answer = nil
        reached = false
        store.delete(Self.item)
        recompute()
    }

    /// The state from the stored answer, by the shared rule, and the proof for push by the same rule for
    /// that feature. While the proof is valid, the account asks the service again when it stops counting.
    func recompute() {
        let now = Int64(clock().timeIntervalSince1970)
        var engines: ProProof.Checked?
        var push: ProProof.Checked?
        if let proof = answer?.proof, let fingerprint = installationClient()?.key.fingerprint {
            func checked(_ feature: String) -> ProProof.Checked {
                ProProof.check(Data(proof.utf8), installation: fingerprint, keys: config.keys,
                               allowTestKey: config.allowTestKey, now: now, feature: feature)
            }
            engines = checked(ProProof.multiEngine)
            push = checked(ProProof.push)
        }
        let next = ProState.of(.init(signedIn: answer != nil, proof: engines?.verdict, reached: reached,
                                     serverTime: answer?.serverTime ?? 0, now: now))
        if next != state { Logger.account.notice("Account: state \(next.rawValue, privacy: .public)") }
        state = next
        let nextHasPush = push?.verdict == .valid
        if nextHasPush != hasPush { hasPush = nextHasPush }

        let counted = [engines, push].compactMap { $0 }.filter { $0.verdict == .valid }.compactMap(\.expiresAt).max()
        proofExpiresAt = counted.map { Date(timeIntervalSince1970: TimeInterval($0 + ProProof.skew)) }
        scheduleExpiry()
    }

    /// Asks the service again when the stored proof stops counting: with an answer the state follows it,
    /// and without one it is `unreachable`, never Pro kept past the proof.
    private func scheduleExpiry() {
        expiry?.cancel()
        expiry = nil
        guard let proofExpiresAt else { return }
        let wait = max(0, proofExpiresAt.timeIntervalSince(clock()))
        expiry = Task { [weak self] in
            try? await Task.sleep(for: .seconds(wait))
            guard !Task.isCancelled, let self else { return }
            self.expiry = nil
            await self.refresh()
        }
    }

    private func installationClient() -> ProServiceClient? {
        if let client { return client }
        guard let key = ProInstallationKey.load(from: store) else {
            Logger.account.error("Account: no installation key can be kept on this device")
            return nil
        }
        let made = ProServiceClient(config: config, key: key, session: session, clock: clock)
        client = made
        return made
    }

    // MARK: Input and device

    static func trimmedAddress(_ text: String) -> String {
        text.trimmingCharacters(in: .whitespacesAndNewlines)
    }

    /// A light check before asking for a code: something@something.something, no spaces.
    static func looksLikeAnAddress(_ text: String) -> Bool {
        let parts = text.split(separator: "@", omittingEmptySubsequences: false)
        guard parts.count == 2, !parts[0].isEmpty, text.count <= 254,
              !text.contains(where: \.isWhitespace) else { return false }
        let domain = parts[1].split(separator: ".", omittingEmptySubsequences: false)
        return domain.count >= 2 && domain.allSatisfy { !$0.isEmpty }
    }

    /// The code as typed, without spaces or dashes: its ASCII digits.
    static func normalizedCode(_ text: String) -> String {
        text.filter { $0.isASCII && $0.isNumber }
    }

    /// Exactly `codeDigits` digits, once spaces and dashes are gone.
    static func isCode(_ text: String) -> Bool {
        let digits = text.filter { !$0.isWhitespace && $0 != "-" }
        return digits.count == codeDigits && digits.allSatisfy { $0.isASCII && $0.isNumber }
    }

    static var currentPlatform: String {
        #if os(macOS)
        return "macos"
        #elseif os(iOS)
        return UIDevice.current.userInterfaceIdiom == .pad ? "ipados" : "ios"
        #else
        return "ios"
        #endif
    }

    static var currentLabel: String? {
        #if os(macOS)
        return Host.current().localizedName
        #elseif os(iOS)
        return UIDevice.current.userInterfaceIdiom == .pad ? "iPad" : "iPhone"
        #else
        return nil
        #endif
    }
}

#if DEBUG
// MARK: - View captures

/// Made-up account states for the view captures (macOSTests/ViewCaptureTests.swift and the iOS demo
/// scenes of iOS/Services/ScreenshotDemo.swift): the screen as the service's answer would leave it,
/// with no account, key or network involved. Nothing is kept in the store.
extension ProAccount {
    enum Demo: String, CaseIterable {
        /// No account: the address field.
        case signedOut, email, code, trial, ending, ended, offline, clock, legacy, here, other, all
        /// Signed in to an account with Pro, renewing on a date, with three apps.
        case pro
        /// Signed in to an account whose Pro has lapsed.
        case noPro
        /// A sixth sign-in refused: the code was asked and the account holds five apps.
        case limit
    }

    static let demoAddress = "ana@example.com"

    func showForDemo(_ demo: Demo) {
        let now = Int64(Date().timeIntervalSince1970)
        let day: Int64 = 86_400
        // Not the computer's own name, which would reach the images.
        #if os(macOS)
        let thisLabel: String? = "MacBook Air"
        #else
        let thisLabel = Self.currentLabel
        #endif
        let this = ProDevice(id: "demo-this", platform: Self.currentPlatform, label: thisLabel, lastActive: now, this: true)
        let others = [
            ProDevice(id: "demo-studio", platform: "macos", label: "Mac Studio", lastActive: now - 2 * 3_600, this: nil),
            ProDevice(id: "demo-ipad", platform: "ipados", label: "iPad", lastActive: now - 3 * day, this: nil),
            ProDevice(id: "demo-iphone", platform: "ios", label: "iPhone", lastActive: now - 5 * day, this: nil),
            ProDevice(id: "demo-linux", platform: "linux", label: "workstation", lastActive: now - 9 * day, this: nil),
            ProDevice(id: "demo-android", platform: "android", label: "Pixel", lastActive: now - 20 * day, this: nil),
        ]
        self.demo = demo
        failure = nil
        busy = false
        switch demo {
        case .signedOut, .email, .code:
            answer = nil
            step = demo == .code ? .code(Self.demoAddress) : .address
            state = .signedOut
        case .pro, .noPro, .trial, .ending, .ended, .offline, .clock, .legacy, .here, .other, .all:
            let active = demo != .noPro && demo != .ended
            var value = ProAccountAnswer(email: Self.demoAddress, pro: active,
                                      renewsAt: demo == .pro ? now + 23 * day : nil, endsAt: demo == .ending ? now + 9 * day : nil, proof: nil,
                                      devices: [this] + others.prefix(2), serverTime: now)
            step = .address
            value.subscription = switch demo {
            case .noPro: "never"
            case .ended: "ended"
            case .ending: "canceling"
            case .trial: "trialing"
            case .legacy: nil
            default: "active"
            }
            if demo == .trial { value.trialEndsAt = now + 11 * day }
            if demo == .ended { value.endedAt = now - 18 * day }
            #if os(macOS)
            if demo != .legacy { value.trialAvailable = demo == .noPro }
            if demo == .trial { value.nextCharge = ProAmount(["amount": 3499, "currency": "eur"]) }
            #endif
            answer = value
            state = demo == .offline ? .unreachable : demo == .clock ? .clockWrong : active ? .pro : .noPro
        case .limit:
            answer = nil
            step = .code(Self.demoAddress)
            state = .signedOut
            failure = .installationLimit(limit: others.count, devices: others)
        }
        hasPush = state == .pro
    }
}
#endif
