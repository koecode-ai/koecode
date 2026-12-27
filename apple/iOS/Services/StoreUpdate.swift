// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import struct StoreKit.Storefront
import SwiftUI

@MainActor @Observable
final class StoreUpdate {
    private let defaults: UserDefaults
    private(set) var pending: String?

    init(defaults: UserDefaults = .standard) {
        self.defaults = defaults
    }

    func check(now: Date = .now,
               installed: String? = Bundle.main.infoDictionary?["CFBundleShortVersionString"] as? String,
               lookup: () async throws -> Data = StoreUpdate.fetch) async {
        let last = defaults.object(forKey: "storeUpdateAttempt") as? Date ?? .distantPast
        guard now.timeIntervalSince(last) >= 86400, let installed, let current = Self.parts(installed) else { return }
        defaults.set(now, forKey: "storeUpdateAttempt")
        pending = nil
        guard let data = try? await lookup(),
              let response = try? JSONDecoder().decode(Response.self, from: data),
              response.resultCount == 1, response.results.count == 1,
              let app = response.results.first, app.trackId == 6758522991,
              let available = Self.parts(app.version),
              current.lexicographicallyPrecedes(available) else { return }
        if let acknowledged = defaults.string(forKey: "storeUpdateAcknowledged").flatMap(Self.parts),
           !acknowledged.lexicographicallyPrecedes(available) { return }
        pending = app.version
    }

    func acknowledge(_ version: String) {
        guard pending == version else { return }
        defaults.set(version, forKey: "storeUpdateAcknowledged")
        pending = nil
    }

    private struct Response: Decodable {
        struct App: Decodable {
            let trackId: Int
            let version: String
        }
        let resultCount: Int
        let results: [App]
    }

    private static func parts(_ value: String) -> [Int]? {
        let fields = value.split(separator: ".", omittingEmptySubsequences: false)
        guard (1...3).contains(fields.count) else { return nil }
        var result = [0, 0, 0]
        for (index, field) in fields.enumerated() {
            guard field.allSatisfy({ $0.isASCII && $0.isNumber }), let number = Int(field) else { return nil }
            result[index] = number
        }
        return result
    }

    nonisolated static func country(_ code: String) -> String? {
        guard code.count == 3, let region = Locale(identifier: "und_\(code)").region,
              region.identifier.count == 2, Locale.Region.isoRegions.contains(region) else { return nil }
        return region.identifier
    }

    @concurrent private static func fetch() async throws -> Data {
        guard let storefront = await Storefront.current, let country = country(storefront.countryCode),
              let url = URL(string: "https://itunes.apple.com/lookup?id=6758522991&country=\(country)")
        else { throw URLError(.badURL) }
        let config = URLSessionConfiguration.ephemeral
        config.httpCookieStorage = nil
        config.urlCredentialStorage = nil
        let session = URLSession(configuration: config)
        defer { session.finishTasksAndInvalidate() }
        let (data, response) = try await session.data(from: url)
        guard (response as? HTTPURLResponse)?.statusCode == 200 else { throw URLError(.badServerResponse) }
        return data
    }
}

struct StoreUpdateRow: View {
    let update: StoreUpdate
    @Environment(\.openURL) private var openURL

    var body: some View {
        if let version = update.pending {
            VStack(alignment: .leading, spacing: 4) {
                Text(L10n.storeUpdate).font(.subheadline)
                ViewThatFits(in: .horizontal) {
                    HStack { actions(version) }
                    VStack(alignment: .leading) { actions(version) }
                }
                .fixedSize(horizontal: false, vertical: true)
            }
            .frame(maxWidth: .infinity, alignment: .leading)
            .padding(12)
            .background(.regularMaterial, in: RoundedRectangle(cornerRadius: 16))
            .padding(.horizontal)
        }
    }

    @ViewBuilder
    private func actions(_ version: String) -> some View {
        Button(L10n.storeUpdateOpen) {
            update.acknowledge(version)
            if let url = URL(string: "https://apps.apple.com/app/id6758522991") { openURL(url) }
        }
        .buttonStyle(.bordered)
        Button(L10n.notNow) { update.acknowledge(version) }
    }
}
