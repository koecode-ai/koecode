// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import Foundation
import KoeWire

/// The facts about KoeCode's services that the engine, the services and every app share:
/// `../assets/pro/services.json`, generated from their one source (`assets/signed/services.go`) and
/// written into the bundle at build (`scripts/build-pro-services.sh`). The app keeps no copy of these
/// values: the release URLs and audiences, the accounts service's published keys, the relay's cap on the
/// engines of one registration, its names of the APNs environments and the app platforms all come from
/// here.
nonisolated struct ProServices: Decodable, Sendable {
    struct Platform: Decodable, Sendable, Equatable {
        let name: String
        /// A Mac or desktop app's: it buys, opens an account at its sign-in and frees other installations.
        let computer: Bool
    }

    /// One APNs environment by both its names: KoeWire's (`ApnsEnvironment`) and the push relay's.
    struct APNsEnvironmentName: Decodable, Sendable, Equatable {
        let koewire: String
        let relay: String
    }

    struct PushRelay: Decodable, Sendable {
        let baseURL: URL
        let audience: String
        /// The most engines one registration names; more go in several calls.
        let maxItems: Int

        enum CodingKeys: String, CodingKey {
            case audience
            case baseURL = "base_url"
            case maxItems = "max_items"
        }
    }

    struct AccountsService: Decodable, Sendable {
        let baseURL: URL
        let audience: String
        /// `ed25519:<base64>`, as the service's `/v1/keys` lists them.
        let keys: [String]

        enum CodingKeys: String, CodingKey {
            case audience, keys
            case baseURL = "base_url"
        }
    }

    let appPlatforms: [Platform]
    let apnsEnvironments: [APNsEnvironmentName]
    let releasePushRelay: PushRelay
    let releaseAccountsService: AccountsService

    enum CodingKeys: String, CodingKey {
        case appPlatforms = "app_platforms"
        case apnsEnvironments = "apns_environments"
        case releasePushRelay = "release_push_relay"
        case releaseAccountsService = "release_accounts_service"
    }

    /// The platform named `name`, if an installation may declare it.
    func platform(_ name: String) -> Platform? {
        appPlatforms.first { $0.name == name }
    }

    /// The push relay's name of `environment`, if the relay pushes to it.
    func relayName(of environment: ApnsEnvironment) -> String? {
        apnsEnvironments.first { $0.koewire == environment.rawValue }?.relay
    }

    /// The file the build wrote into the bundle. Every build writes it, so its absence is a broken build.
    static let bundled: ProServices = {
        guard let url = Bundle.main.url(forResource: "services", withExtension: "json", subdirectory: "Pro"),
              let data = try? Data(contentsOf: url) else {
            preconditionFailure("Pro/services.json is not in the bundle: the build phase writes it (scripts/build-pro-services.sh)")
        }
        do {
            return try JSONDecoder().decode(ProServices.self, from: data)
        } catch {
            preconditionFailure("Pro/services.json is unreadable: \(error)")
        }
    }()
}
