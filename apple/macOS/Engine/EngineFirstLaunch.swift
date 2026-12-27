// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import CryptoKit
import Foundation
import KoeWire
import os

/// What the first launch needs, injected: the app wires its own engine and defaults, the
/// tests an engine of theirs and a suite of their own.
@MainActor
struct EngineFirstLaunchEnvironment {
    /// The engine's connection (`EngineService.engine()` in the app).
    var engine: () async throws -> EngineClient
    /// Where the marker is written (`EngineLaunch.markerKey`).
    var defaults: UserDefaults
    /// The common name of the engine's new certificate.
    var commonName: String
    var rpcTimeout: Duration = .seconds(30)
}

/// What one first launch did.
struct EngineFirstLaunchResult: Sendable {
    /// `engine_id` as `identity.import` gave it.
    var engineID: String?
    /// The engine's TCP port right after the import.
    var tcp: TcpStatus?
    /// Why it failed, in English for the log; nil once the engine has its identity.
    var failure: String?

    var succeeded: Bool { failure == nil }
}

/// The first launch on a Mac where the version before the engine never ran. The app's engine
/// (`serve --embedded`) opens its TCP port for devices only once the app hands it an identity,
/// so the app makes a new one, never stored in the keychain, and hands it over with
/// `identity.import`, without devices. Then it writes the marker and nothing of it runs
/// again. A failure writes no marker: the next launch tries again with another new key, which
/// costs nothing since no device was paired with this one.
///
/// It shares nothing with the cut-over (`CutOver/`), which only a Mac with the old app's data
/// runs (`EngineLaunch.decide`).
@MainActor
enum EngineFirstLaunch {
    static func run(_ environment: EngineFirstLaunchEnvironment) async -> EngineFirstLaunchResult {
        var result = EngineFirstLaunchResult()
        do {
            let client = try await environment.engine()
            let (key, certificate) = try CertificateService.makeIdentity(commonName: environment.commonName)
            let answer = try await client.call(RPCMethods.IdentityImport.self,
                                               .init(privateKey: key.x963Representation, certificate: certificate),
                                               timeout: environment.rpcTimeout)
            result.engineID = answer.engineID
            result.tcp = answer.tcp
            EngineLaunch.markDone(in: environment.defaults)
            Logger.engine.notice("First launch: the engine has its identity (\(answer.engineID, privacy: .public)), tcp \(String(describing: answer.tcp.state), privacy: .public)")
        } catch {
            result.failure = String(describing: error)
            Logger.engine.error("First launch: the engine got no identity (\(String(describing: error), privacy: .public)); the next launch tries again")
        }
        return result
    }
}
