// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import Foundation

/// Helpers of the KoeWire client core's tests. This file does not import
/// KoeWire, so `Task` here is Swift's.

struct TimedOut: Error, CustomStringConvertible {
    let what: String
    var description: String { "timed out waiting for \(what)" }
}

/// Polls `condition` on the main actor every 20 ms until it holds, failing with `TimedOut`
/// after `seconds`. A condition that throws is tried again; its last error goes in the failure.
/// The only `waitUntil` of the tests: no private copies.
@MainActor
func waitUntil(_ seconds: Double, _ what: String, _ condition: @MainActor () async throws -> Bool) async throws {
    let deadline = Date().addingTimeInterval(seconds)
    var lastError: Error?
    while true {
        do {
            if try await condition() { return }
        } catch {
            lastError = error
        }
        if Date() >= deadline {
            throw TimedOut(what: what + (lastError.map { " (last error: \($0))" } ?? ""))
        }
        try await Task.sleep(for: .milliseconds(20))
    }
}

/// Runs `body`, failing with `TimedOut` after `seconds`.
func within<T: Sendable>(_ seconds: Double, _ what: String,
                         _ body: @escaping @Sendable () async throws -> T) async throws -> T {
    try await withThrowingTaskGroup(of: T.self) { group in
        group.addTask { try await body() }
        group.addTask {
            try await Task.sleep(for: .seconds(seconds))
            throw TimedOut(what: what)
        }
        defer { group.cancelAll() }
        // swiftlint:disable:next force_unwrapping
        return try await group.next()!
    }
}

/// Drains an `AsyncStream` into a buffer, so a test can take its elements one by one with a
/// deadline (an `AsyncIterator` cannot be shared with a timeout task).
final class StreamProbe<Element: Sendable>: @unchecked Sendable {
    private let lock = NSLock()
    private var buffer: [Element] = []
    private var finished = false
    private var drain: Task<Void, Never>?

    init(_ stream: AsyncStream<Element>) {
        drain = Task { [weak self] in
            for await element in stream {
                self?.append(element)
            }
            self?.finish()
        }
    }

    deinit { drain?.cancel() }

    private func append(_ element: Element) { lock.withLock { buffer.append(element) } }
    private func finish() { lock.withLock { finished = true } }

    /// The next element; nil once the stream finished and everything was taken. Throws
    /// `TimedOut` when nothing comes within `seconds`.
    func next(within seconds: Double = 5, _ what: String = "the next element") async throws -> Element? {
        let deadline = Date().addingTimeInterval(seconds)
        while true {
            let taken: (Element?, Bool) = lock.withLock {
                if !buffer.isEmpty { return (buffer.removeFirst(), false) }
                return (nil, finished)
            }
            if let element = taken.0 { return element }
            if taken.1 { return nil }
            if Date() >= deadline { throw TimedOut(what: what) }
            try await Task.sleep(for: .milliseconds(5))
        }
    }

    /// Every remaining element until the stream finishes.
    func rest(within seconds: Double = 5) async throws -> [Element] {
        var all: [Element] = []
        while let element = try await next(within: seconds, "the end of the stream") { all.append(element) }
        return all
    }
}
