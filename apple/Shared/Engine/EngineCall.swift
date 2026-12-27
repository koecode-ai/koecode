// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import Foundation
import KoeWire
import os

// The one call of the remote views to their host's engine: the file
// explorer, the Git tab, the knowledge base and Koe's log ask through it, with one timeout and
// one wording of what went wrong. Who only wants the answer maps the failure to nil.

/// How long a remote view waits for an engine answer; past it the call fails as «no response».
nonisolated let engineRequestTimeout: Duration = .seconds(15)

/// A call that failed, already worded for the user.
nonisolated struct EngineCallError: LocalizedError, Sendable, Equatable {
    let message: String
    /// The engine's code, when it was the engine that refused the call.
    var code: RPCErrorCode?
    /// The code of the reason it gave (`RpcError.detail`), when it gave one.
    var detailCode: String?
    var errorDescription: String? { message }
}

/// A view model of a host that calls its engine.
@MainActor
protocol EngineCalling: AnyObject {
    var engine: EngineClientProvider? { get }
    /// False while the host is known to be disconnected: a call then fails at once.
    var engineIsConnected: Bool { get }
    /// An engine error worded for the user (a timeout always reads as «no response»).
    func engineFailureMessage(_ error: Error) -> String
}

extension EngineCalling {
    var engineIsConnected: Bool { true }

    func engineFailureMessage(_ error: Error) -> String {
        EngineDataError.message(error)
    }

    func engineCall<M: RPCMethod>(_ method: M.Type, _ params: M.Params) async -> Result<M.Result, EngineCallError>
    where M.Params: Sendable, M.Result: Sendable {
        await engineRun(M.name) { try await $0.call(method, params, timeout: engineRequestTimeout) }
    }

    /// Some calls to the engine named `name` in the log; `work` passes `engineRequestTimeout`.
    func engineRun<T>(_ name: String, _ work: (EngineClient) async throws -> T) async -> Result<T, EngineCallError> {
        guard let engine, engineIsConnected else {
            return .failure(EngineCallError(message: L10n.knowledgeRemoteNoConnection))
        }
        do {
            return .success(try await work(engine()))
        } catch {
            Logger.iOSServices.info("\(name, privacy: .public) failed: \(String(describing: error), privacy: .public)")
            if case .timedOut = error as? EngineRPCError {
                return .failure(EngineCallError(message: L10n.knowledgeRemoteNoResponse))
            }
            var refusal: RPCError?
            if case .engine(let error) = error as? EngineRPCError { refusal = error }
            return .failure(EngineCallError(message: engineFailureMessage(error), code: refusal?.code,
                                            detailCode: refusal?.detail?.code))
        }
    }
}

extension Result {
    /// The answer, or nil for a failure.
    var value: Success? {
        if case .success(let value) = self { return value }
        return nil
    }
}
