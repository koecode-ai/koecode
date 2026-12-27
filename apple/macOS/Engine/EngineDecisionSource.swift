// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import Foundation
import KoeWire
import Observation

// Koe's escalations on one engine, for the Mac: the open items that `decision.list`
// gives, kept current by the `decision.*` events with no
// polling, and loaded again after a reconnection, a `resync` with a gap or a new engine run
// (`EngineMirrorLoop`). The list and its conversion to `UserDecision` are the iPhone's
// (`EngineDecisionList`, `EngineDecisionWire`). Nothing here reads or writes the
// app's `autonomy/` folder.

@MainActor @Observable
final class EngineDecisionSource {
    /// Open escalations, blocking first and then oldest: their detail in «Lo que te espera».
    private(set) var open: [UserDecision] = []
    /// Whether the engine has Koe paused (`decision.paused`); nil until its first list.
    private(set) var koePaused: Bool?
    private(set) var status: EngineDataStatus = .loading
    /// The last answer the engine refused or could not get, localized; cleared by
    /// the next one that goes through.
    private(set) var lastWriteError: String?

    @ObservationIgnored private let engine: EngineClientProvider
    @ObservationIgnored private let worker = EngineMirrorWorker()
    @ObservationIgnored private let reloads: AsyncStream<Void>.Continuation

    init(engine: @escaping EngineClientProvider) {
        self.engine = engine
        let (reloadStream, reloads) = AsyncStream.makeStream(of: Void.self, bufferingPolicy: .bufferingNewest(1))
        self.reloads = reloads
        worker.start { [weak self] in
            await EngineMirrorLoop.run(EngineDecisionList(), engine: engine, reloads: reloadStream) { [weak self] update in
                await self?.receive(update)
            }
        }
    }

    deinit {
        worker.cancel()
    }

    /// Stops following the engine (its connection was replaced or let go of).
    func stop() {
        worker.cancel()
        reloads.finish()
    }

    func item(_ id: UUID) -> UserDecision? {
        open.first { $0.id == id }
    }

    private func receive(_ update: EngineMirrorUpdate<EngineDecisionList>) {
        switch update {
        case .list(let list):
            let items = EngineDecisionWire.open(list)
            if open != items { open = items }
            if koePaused != list.koePaused { koePaused = list.koePaused }
        case .status(let status):
            if self.status != status { self.status = status }
        }
    }

    // MARK: The user's answers

    /// `decision.answer` (`EngineDecisionWrites`).
    @discardableResult
    func answer(_ id: UUID, optionIndex: Int?, text: String?) async throws -> UserDecision? {
        let answered = try await writes.answer(id, optionIndex: optionIndex, text: text)
        lastWriteError = nil
        return answered
    }

    /// «Pausar a Koe» / «Reanudar a Koe»: shown at once, `decision.paused` confirms it and a
    /// refusal loads the list again.
    func setKoePaused(_ paused: Bool) {
        koePaused = paused
        let writes = writes
        Task {
            if (try? await writes.setPaused(paused)) != nil { self.lastWriteError = nil }
        }
    }

    private var writes: EngineDecisionWrites {
        EngineDecisionWrites(engine: engine, reloads: reloads) { [weak self] error in
            self?.lastWriteError = L10n.engineDataWriteFailed(reason: EngineDataError.message(error))
        }
    }
}
