// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import Darwin
import Foundation

/// The harness's view of the process table: the user's own processes read with `sysctl`, the
/// descendants of a pid found by walking parent pids, and a process's environment read with
/// `KERN_PROCARGS2`. Nothing here matches a process by its name or command line: the harness
/// only ever terminates what descends from an engine it launched or carries its marker
/// (`KOE_HARNESS_RUN`) in its environment.
enum HarnessProcesses {
    struct Entry: Equatable {
        let pid: pid_t
        let ppid: pid_t
        /// Seconds and microseconds since the epoch: with the pid, it names one process even
        /// when the pid is reused.
        let start: UInt64
        let isZombie: Bool
    }

    /// The marker variable every child of a harness carries.
    static let markerVariable = "KOE_HARNESS_RUN"

    // MARK: Table

    /// Every process of the current user.
    static func snapshot() -> [Entry] {
        var mib: [Int32] = [CTL_KERN, KERN_PROC, KERN_PROC_UID, Int32(bitPattern: getuid())]
        for _ in 0..<5 {
            var size = 0
            guard sysctl(&mib, UInt32(mib.count), nil, &size, nil, 0) == 0, size > 0 else { return [] }
            // Room for the processes started between the two calls.
            size += size / 8
            var procs = [kinfo_proc](repeating: kinfo_proc(), count: size / MemoryLayout<kinfo_proc>.stride)
            let rc = procs.withUnsafeMutableBytes { raw in
                sysctl(&mib, UInt32(mib.count), raw.baseAddress, &size, nil, 0)
            }
            if rc != 0 {
                if errno == ENOMEM { continue }
                return []
            }
            return procs.prefix(size / MemoryLayout<kinfo_proc>.stride).map(entry)
        }
        return []
    }

    /// One process, or nil when it no longer exists.
    static func entry(of pid: pid_t) -> Entry? {
        var mib: [Int32] = [CTL_KERN, KERN_PROC, KERN_PROC_PID, pid]
        var info = kinfo_proc()
        var size = MemoryLayout<kinfo_proc>.stride
        guard sysctl(&mib, UInt32(mib.count), &info, &size, nil, 0) == 0, size > 0 else { return nil }
        let e = entry(info)
        return e.pid == pid ? e : nil
    }

    private static func entry(_ info: kinfo_proc) -> Entry {
        let started = info.kp_proc.p_un.__p_starttime
        return Entry(pid: info.kp_proc.p_pid, ppid: info.kp_eproc.e_ppid,
                     start: UInt64(started.tv_sec) * 1_000_000 + UInt64(started.tv_usec),
                     isZombie: info.kp_proc.p_stat == CChar(SZOMB))
    }

    /// Alive and not a zombie.
    static func isAlive(_ pid: pid_t) -> Bool {
        guard let e = entry(of: pid) else { return false }
        return !e.isZombie
    }

    /// Every live descendant of `roots` (not the roots themselves), walking parent pids.
    static func descendants(of roots: [pid_t], in table: [Entry]) -> [Entry] {
        var children: [pid_t: [Entry]] = [:]
        for e in table where !e.isZombie {
            children[e.ppid, default: []].append(e)
        }
        var found: [Entry] = []
        var seen = Set(roots)
        var queue = roots
        while let pid = queue.popLast() {
            for child in children[pid] ?? [] where seen.insert(child.pid).inserted {
                found.append(child)
                queue.append(child.pid)
            }
        }
        return found
    }

    static func descendants(of pid: pid_t) -> [Entry] {
        descendants(of: [pid], in: snapshot())
    }

    // MARK: Environment

    /// The environment a process was started with (`KERN_PROCARGS2`), or nil when it cannot
    /// be read (gone, a zombie, another user's).
    static func environment(of pid: pid_t) -> [String: String]? {
        var argmaxMib: [Int32] = [CTL_KERN, KERN_ARGMAX]
        var argmax: Int32 = 0
        var argmaxSize = MemoryLayout<Int32>.size
        guard sysctl(&argmaxMib, 2, &argmax, &argmaxSize, nil, 0) == 0, argmax > 0 else { return nil }
        var mib: [Int32] = [CTL_KERN, KERN_PROCARGS2, pid]
        var size = Int(argmax)
        var buffer = [UInt8](repeating: 0, count: size)
        let rc = buffer.withUnsafeMutableBytes { sysctl(&mib, 3, $0.baseAddress, &size, nil, 0) }
        guard rc == 0, size > MemoryLayout<Int32>.size else { return nil }
        let bytes = buffer.prefix(size)

        // argc, the executable's path, NUL padding, argv[argc], then the environment.
        let argc = bytes.withUnsafeBytes { $0.loadUnaligned(as: Int32.self) }
        var i = bytes.startIndex + MemoryLayout<Int32>.size
        func skipString() {
            while i < bytes.endIndex && bytes[i] != 0 { i += 1 }
        }
        func skipNULs() {
            while i < bytes.endIndex && bytes[i] == 0 { i += 1 }
        }
        skipString()
        skipNULs()
        for _ in 0..<max(argc, 0) {
            skipString()
            i += 1
        }
        var env: [String: String] = [:]
        while i < bytes.endIndex && bytes[i] != 0 {
            let start = i
            skipString()
            let pair = String(decoding: bytes[start..<i], as: UTF8.self)
            i += 1
            if let eq = pair.firstIndex(of: "=") {
                env[String(pair[..<eq])] = String(pair[pair.index(after: eq)...])
            }
        }
        return env
    }

    // MARK: Terminating

    /// SIGKILLs `roots` and every process that descends from them, and waits (up to
    /// `timeout`) until none is alive. The tree is first stopped with SIGSTOP, round after
    /// round until no new descendant shows up, so that nothing forks past the walk.
    /// Returns the processes still alive (normally none).
    @discardableResult
    static func killTrees(_ roots: [Entry], timeout: TimeInterval = 5) -> [Entry] {
        var targets: [pid_t: Entry] = [:]
        for root in roots where verify(root) {
            targets[root.pid] = root
        }
        guard !targets.isEmpty else { return [] }
        for _ in 0..<20 {
            for e in targets.values { Darwin.kill(e.pid, SIGSTOP) }
            let table = snapshot()
            let fresh = descendants(of: Array(targets.keys), in: table).filter { targets[$0.pid] == nil }
            if fresh.isEmpty { break }
            for e in fresh { targets[e.pid] = e }
        }
        for e in targets.values where verify(e) {
            Darwin.kill(e.pid, SIGKILL)
        }
        // A stopped process gets SIGKILL anyway; SIGCONT just makes it explicit.
        for e in targets.values where verify(e) {
            Darwin.kill(e.pid, SIGCONT)
        }
        let deadline = Date().addingTimeInterval(timeout)
        var alive = Array(targets.values)
        repeat {
            alive = alive.filter(verify)
            if alive.isEmpty { return [] }
            usleep(10_000)
        } while Date() < deadline
        return alive
    }

    /// Still the same process (same pid and start time), alive and not a zombie.
    static func verify(_ e: Entry) -> Bool {
        guard let now = entry(of: e.pid) else { return false }
        return now.start == e.start && !now.isZombie
    }

    // MARK: Marked processes

    /// The processes reparented to launchd whose `KOE_HARNESS_RUN` satisfies `matches`: an
    /// engine (or a child of it) whose parent died. Whatever a marked process launched is
    /// below it in the tree, so only the top ones need reading.
    static func markedOrphans(where matches: (String) -> Bool) -> [Entry] {
        snapshot().filter { e in
            guard !e.isZombie, e.ppid == 1, e.pid != getpid(),
                  let marker = environment(of: e.pid)?[markerVariable] else { return false }
            return matches(marker)
        }
    }

    /// Kills, round after round, the orphans carrying a marker that satisfies `matches`
    /// and their trees (a killed engine's children are reparented and show up next round).
    @discardableResult
    static func killMarkedOrphans(where matches: (String) -> Bool) -> [Entry] {
        var killed: [Entry] = []
        for _ in 0..<5 {
            let found = markedOrphans(where: matches)
            if found.isEmpty { break }
            killed += found
            killTrees(found)
        }
        return killed
    }
}

/// Every process an engine of the harness ran, sampled while it runs and written to a file
/// in the harness's folder. The marker alone is not enough: macOS hides the environment of
/// platform binaries (`/bin/sleep`, `zsh`…, what a project's process or a shell runs), so an
/// orphan of a killed engine is found again by its pid and start time. The file lets a later
/// harness do the same when this test process died without its teardown.
final class HarnessProcessTracker {
    static let fileName = ".koe-harness-pids"

    private let lock = NSLock()
    private var known: [pid_t: HarnessProcesses.Entry] = [:]
    private let file: URL
    private var timer: DispatchSourceTimer?
    private let queue = DispatchQueue(label: "ai.koecode.harness.tracker")

    init(file: URL) {
        self.file = file
    }

    deinit {
        timer?.cancel()
    }

    var entries: [HarnessProcesses.Entry] {
        lock.lock()
        defer { lock.unlock() }
        return Array(known.values)
    }

    /// Samples `engine` and its descendants now and every `interval` until `stop()`.
    func follow(_ engine: pid_t, interval: TimeInterval = 0.2) {
        stop()
        sample(engine)
        let timer = DispatchSource.makeTimerSource(queue: queue)
        timer.schedule(deadline: .now() + interval, repeating: interval)
        timer.setEventHandler { [weak self] in self?.sample(engine) }
        timer.resume()
        lock.lock()
        self.timer = timer
        lock.unlock()
    }

    func stop() {
        lock.lock()
        let t = timer
        timer = nil
        lock.unlock()
        t?.cancel()
    }

    /// Records `engine` and its live descendants.
    func sample(_ engine: pid_t) {
        let table = HarnessProcesses.snapshot()
        let found = table.filter { $0.pid == engine && !$0.isZombie }
            + HarnessProcesses.descendants(of: [engine], in: table)
        lock.lock()
        var fresh: [HarnessProcesses.Entry] = []
        for e in found where known[e.pid]?.start != e.start {
            known[e.pid] = e
            fresh.append(e)
        }
        lock.unlock()
        guard !fresh.isEmpty else { return }
        let lines = fresh.map { "\($0.pid) \($0.start)\n" }.joined()
        if let handle = try? FileHandle(forWritingTo: file) {
            _ = try? handle.seekToEnd()
            try? handle.write(contentsOf: Data(lines.utf8))
            try? handle.close()
        } else {
            try? Data(lines.utf8).write(to: file)
        }
    }

    /// The processes a tracker file lists that are still the same processes and alive.
    static func liveEntries(inFile file: URL) -> [HarnessProcesses.Entry] {
        guard let text = try? String(contentsOf: file, encoding: .utf8) else { return [] }
        return text.split(separator: "\n").compactMap { line in
            let fields = line.split(separator: " ")
            guard fields.count == 2, let pid = pid_t(fields[0]), let start = UInt64(fields[1]),
                  let now = HarnessProcesses.entry(of: pid), now.start == start, !now.isZombie else { return nil }
            return now
        }
    }
}
