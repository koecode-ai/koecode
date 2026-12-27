// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.
//
// Watches the resources that ran out in past freezes (the main thread,
// Swift's cooperative pool, GCD's global pool, threads,
// descriptors) and saves the evidence when one does.

import Foundation
import Darwin
import os

// Developer builds only (Debug, Fast): suspending threads to read their
// stacks is not something to ship until it has proven itself.
#if DEBUG

/// Runs on threads of its own: main, the cooperative pool and GCD are exactly
/// what it watches, and any of them may be stuck when it has to act.
nonisolated final class HealthMonitor: @unchecked Sendable {

    struct Configuration: Sendable {
        var tick: TimeInterval = 0.5
        /// Main thread or a pool probe pending this long is a hang.
        var hangThreshold: TimeInterval = 1
        var probeInterval: TimeInterval = 2
        /// A hang still going this long also gets a `sample` of the process.
        var sampleAfter: TimeInterval = 3
        var runsSample = true
        var captureCooldown: TimeInterval = 300
        var maxCaptureFiles = 20
        /// A saturated pool this long warns the user, at most once per cooldown and kind.
        var warnAfter: TimeInterval = 10
        var warnCooldown: TimeInterval = 3_600
        /// The engine client connected this long without handling an inbound frame is stalled
        /// (and warns at once): its keep-alive pings every 15 s, so a healthy one handles a
        /// pong well within it.
        var engineClientStallAfter: TimeInterval = 30
        /// The client watched: the app's own (`EngineService`'s). Tests pass their own.
        var engineClientPulse: EngineClientPulse? = .app
        var threadLimit = 200
        var descriptorRatio = 0.8
    }

    enum Trigger: String, Sendable, Codable, CaseIterable {
        case mainThread, cooperativePool, dispatchPool, threads, descriptors, engineClient

        var summary: String {
            switch self {
            case .mainThread: return "main thread unresponsive"
            case .cooperativePool: return "Swift cooperative pool saturated (a detached task did not start)"
            case .dispatchPool: return "GCD global pool saturated (a global queue block did not start)"
            case .threads: return "thread count over the limit"
            case .descriptors: return "open descriptors near the limit"
            case .engineClient: return "engine client stalled (connected, no inbound frame handled)"
            }
        }

        /// What the user is told about, if anything.
        var warning: Warning? {
            switch self {
            case .cooperativePool, .dispatchPool: return .pool
            case .engineClient: return .engineClient
            case .mainThread, .threads, .descriptors: return nil
            }
        }
    }

    /// The kinds of warning the user gets, each at most once per `warnCooldown`.
    enum Warning: String, Sendable, Hashable {
        case pool, engineClient
    }

    struct Gauges: Codable, Sendable {
        var threads = 0
        var children: [String: Int] = [:]
        var openDescriptors = 0
        var descriptorLimit = 0
        var footprintMB = 0.0
        var blockingWorkInFlight = 0
    }

    struct Snapshot: Codable, Sendable {
        var uptimeSeconds: Double
        var gauges: Gauges
        var mainPendingMs: Int?
        var mainWorstMsLastMinute: Int
        var cooperativeProbeMs: Int?
        var dispatchProbeMs: Int?
        /// Since the engine client last handled an inbound frame; nil while it is not connected.
        var engineClientIdleMs: Int?
        var activeTriggers: [Trigger]
        var episodes: Int
        var captures: [String]
    }

    static let shared = HealthMonitor()

    let directory: URL?
    private let configuration: Configuration
    private let lock = NSLock()

    // Everything below is guarded by `lock`.
    private var started = false
    private var startedAt: UInt64 = 0
    private var mainThread: thread_t = 0
    private var mainPingSentAt: UInt64?
    private var mainLatencies: [(at: UInt64, latency: UInt64)] = []
    private var probeSentAt: [Probe: UInt64] = [:]
    private var probeLatency: [Probe: UInt64] = [:]
    private var gauges = Gauges()
    private var episodes: [Trigger: Episode] = [:]
    private var episodeCount = 0
    private var lastCaptureAt: UInt64?
    private var lastWarningAt: [Warning: UInt64] = [:]
    /// Moved forward when the monitor was stopped, so the engine client's idle time never
    /// counts a debugger pause.
    private var engineClientBaseline: UInt64 = 0
    private var samplePids: [pid_t] = []
    private var onWarning: (@MainActor (Warning) -> Void)?

    private struct Episode {
        let startedAt: UInt64
        var file: URL?
        var stamp: String?
        var sampled = false
        var warned = false
    }

    /// Each priority has its own share of the cooperative pool, and GCD
    /// schedules its global pool by QoS too: tasks parked at one priority do
    /// not delay a probe at another. So there is one probe per priority the
    /// app uses, in each pool.
    private struct Probe: Hashable {
        let trigger: Trigger
        let qos: DispatchQoS.QoSClass

        static let all: [Probe] = [DispatchQoS.QoSClass.utility, .default, .userInitiated].flatMap {
            [Probe(trigger: .cooperativePool, qos: $0), Probe(trigger: .dispatchPool, qos: $0)]
        }

        var label: String {
            switch qos {
            case .utility: return "utility"
            case .default: return "default"
            case .userInitiated: return "userInitiated"
            default: return "other"
            }
        }

        var taskPriority: _Concurrency.TaskPriority {
            switch qos {
            case .utility: return .utility
            case .userInitiated: return .userInitiated
            default: return .medium
            }
        }
    }

    init(configuration: Configuration = Configuration(),
         directory: URL? = FileManager.default.urls(for: .applicationSupportDirectory, in: .userDomainMask).first?
            .appendingPathComponent("KoeCode/Diagnostics", isDirectory: true)) {
        self.configuration = configuration
        self.directory = directory
    }

    /// `onWarning` tells the user a pool stayed saturated or the engine client stalled.
    func setActions(onWarning: @escaping @MainActor (Warning) -> Void) {
        lock.withLock { self.onWarning = onWarning }
    }

    /// Call on the main thread: it records which thread to watch.
    func start() {
        guard Thread.isMainThread else {
            Logger.health.error("HealthMonitor.start() must be called on the main thread")
            return
        }
        let main = mach_thread_self()
        let shouldStart: Bool = lock.withLock {
            guard !started else { return false }
            started = true
            startedAt = Self.now()
            mainThread = main
            return true
        }
        guard shouldStart else { return }
        let monitor = Thread { [self] in runMonitor() }
        monitor.name = "KoeCode.HealthMonitor"
        monitor.qualityOfService = .userInteractive
        monitor.start()
    }

    func snapshot() -> Snapshot {
        let now = Self.now()
        var snapshot: Snapshot = lock.withLock {
            let minuteAgo = now &- Self.nanoseconds(60)
            let worst = mainLatencies.filter { $0.at >= minuteAgo }.map(\.latency).max() ?? 0
            return Snapshot(
                uptimeSeconds: Self.seconds(now &- startedAt),
                gauges: gauges,
                mainPendingMs: mainPingSentAt.map { Self.milliseconds(now &- $0) },
                mainWorstMsLastMinute: Self.milliseconds(worst),
                cooperativeProbeMs: worstLatency(of: .cooperativePool, at: now).map(Self.milliseconds),
                dispatchProbeMs: worstLatency(of: .dispatchPool, at: now).map(Self.milliseconds),
                engineClientIdleMs: configuration.engineClientPulse?.lastInboundUptime
                    .map { Self.milliseconds(now &- Swift.min(now, $0)) },
                activeTriggers: Trigger.allCases.filter { episodes[$0] != nil },
                episodes: episodeCount,
                captures: []
            )
        }
        snapshot.captures = captureFiles().map(\.lastPathComponent)
        return snapshot
    }

    // MARK: - Monitor thread

    private func runMonitor() {
        var lastProbe: UInt64 = 0
        var lastTick = Self.now()
        while true {
            let now = Self.now()
            // The monitor itself was stopped (a debugger breakpoint stops every
            // thread): whatever is pending waited for the process, not for
            // main or a pool. Restart the clocks instead of reporting a hang.
            if now &- lastTick > Self.nanoseconds(configuration.tick + 1) {
                lock.withLock {
                    if mainPingSentAt != nil { mainPingSentAt = now }
                    for probe in probeSentAt.keys { probeSentAt[probe] = now }
                    engineClientBaseline = now
                }
            }
            lastTick = now
            checkMainThread(at: now)
            if now &- lastProbe >= Self.nanoseconds(configuration.probeInterval) {
                lastProbe = now
                launchPoolProbes(at: now)
                refreshGauges(at: now)
            }
            checkPoolProbes(at: now)
            checkEngineClient(at: now)
            reapSamples()
            usleep(useconds_t(configuration.tick * 1_000_000))
        }
    }

    private func checkMainThread(at now: UInt64) {
        let pending: UInt64? = lock.withLock {
            if let sent = mainPingSentAt { return sent }
            mainPingSentAt = now
            return nil
        }
        guard let pending else {
            // The main queue is drained by the main run loop in every common
            // mode (menus and drags included) and needs no pool thread.
            DispatchQueue.main.async { [weak self] in self?.mainAnswered() }
            return
        }
        let age = now &- pending
        if age >= Self.nanoseconds(configuration.hangThreshold) {
            trip(.mainThread, at: now, age: age)
        }
    }

    private func mainAnswered() {
        let now = Self.now()
        let wasHung: Bool = lock.withLock {
            guard let sent = mainPingSentAt else { return false }
            mainPingSentAt = nil
            mainLatencies.append((now, now &- sent))
            let minuteAgo = now &- Self.nanoseconds(60)
            mainLatencies.removeAll { $0.at < minuteAgo }
            return episodes[.mainThread] != nil
        }
        if wasHung { endEpisode(.mainThread, at: now) }
    }

    private func launchPoolProbes(at now: UInt64) {
        let launch: [Probe] = lock.withLock {
            let idle = Probe.all.filter { probeSentAt[$0] == nil }
            for probe in idle { probeSentAt[probe] = now }
            return idle
        }
        for probe in launch {
            switch probe.trigger {
            case .cooperativePool:
                Task.detached(priority: probe.taskPriority) { [weak self] in self?.probeAnswered(probe) }
            default:
                DispatchQueue.global(qos: probe.qos).async { [weak self] in self?.probeAnswered(probe) }
            }
        }
    }

    private func probeAnswered(_ probe: Probe) {
        let now = Self.now()
        let recovered: Bool = lock.withLock {
            guard let sent = probeSentAt.removeValue(forKey: probe) else { return false }
            probeLatency[probe] = now &- sent
            let stillPending = probeSentAt.keys.contains { $0.trigger == probe.trigger }
            return episodes[probe.trigger] != nil && !stillPending
        }
        if recovered { endEpisode(probe.trigger, at: now) }
    }

    private func checkPoolProbes(at now: UInt64) {
        let pending = lock.withLock { probeSentAt }
        for trigger in [Trigger.cooperativePool, .dispatchPool] {
            let stuck = pending.filter { $0.key.trigger == trigger }
            guard let oldest = stuck.values.min() else { continue }
            let age = now &- oldest
            if age >= Self.nanoseconds(configuration.hangThreshold) {
                let labels = stuck.filter { now &- $0.value >= Self.nanoseconds(configuration.hangThreshold) }
                    .map(\.key.label).sorted().joined(separator: ", ")
                trip(trigger, at: now, age: age, detail: "stuck priorities: \(labels)")
            }
        }
    }

    private func checkEngineClient(at now: UInt64) {
        let (baseline, active) = lock.withLock { (engineClientBaseline, episodes[.engineClient] != nil) }
        guard let lastInbound = configuration.engineClientPulse?.lastInboundUptime else {
            if active { endEpisode(.engineClient, at: now) }
            return
        }
        let since = Swift.max(lastInbound, baseline)
        let idle = now &- Swift.min(now, since)
        if idle >= Self.nanoseconds(configuration.engineClientStallAfter) {
            trip(.engineClient, at: now, age: idle, detail: "connected, idle \(Self.milliseconds(idle)) ms")
        } else if active {
            endEpisode(.engineClient, at: now)
        }
    }

    /// Pending age if a probe of `trigger` is still waiting, else the worst
    /// last latency. Call with `lock` held.
    private func worstLatency(of trigger: Trigger, at now: UInt64) -> UInt64? {
        let pending = probeSentAt.filter { $0.key.trigger == trigger }.values.map { now &- $0 }
        let finished = probeLatency.filter { $0.key.trigger == trigger }.values
        return (pending + finished).max()
    }

    private func refreshGauges(at now: UInt64) {
        let measured = Self.measureGauges()
        let active: Set<Trigger> = lock.withLock {
            gauges = measured
            return Set(episodes.keys)
        }
        if measured.threads > configuration.threadLimit {
            trip(.threads, at: now, age: 0)
        } else if active.contains(.threads) {
            endEpisode(.threads, at: now)
        }
        let descriptorsHigh = measured.descriptorLimit > 0
            && Double(measured.openDescriptors) > Double(measured.descriptorLimit) * configuration.descriptorRatio
        if descriptorsHigh {
            trip(.descriptors, at: now, age: 0)
        } else if active.contains(.descriptors) {
            endEpisode(.descriptors, at: now)
        }
    }

    // MARK: - Episodes and captures

    /// A trigger fired. The first time starts an episode (with a capture
    /// unless one was taken within the cooldown); later calls may add a
    /// `sample` or warn the user.
    private func trip(_ trigger: Trigger, at now: UInt64, age: UInt64, detail: String? = nil) {
        var isNew = false
        var capture = false
        var sampleStamp: String?
        var warn: (@MainActor (Warning) -> Void)?
        let warning = trigger.warning
        lock.withLock {
            var episode: Episode
            if let existing = episodes[trigger] {
                episode = existing
            } else {
                isNew = true
                episodeCount += 1
                episode = Episode(startedAt: now)
                if lastCaptureAt.map({ now &- $0 >= Self.nanoseconds(configuration.captureCooldown) }) ?? true {
                    lastCaptureAt = now
                    capture = true
                    episode.stamp = Self.stamp()
                }
            }
            if configuration.runsSample, !episode.sampled, let stamp = episode.stamp,
               age >= Self.nanoseconds(configuration.sampleAfter) {
                episode.sampled = true
                sampleStamp = stamp
            }
            // A stalled client already waited `engineClientStallAfter` before the episode began.
            let warnAfter = warning == .engineClient ? 0 : configuration.warnAfter
            if let warning, !episode.warned, now &- episode.startedAt >= Self.nanoseconds(warnAfter),
               lastWarningAt[warning].map({ now &- $0 >= Self.nanoseconds(configuration.warnCooldown) }) ?? true {
                episode.warned = true
                lastWarningAt[warning] = now
                warn = onWarning
            }
            episodes[trigger] = episode
        }

        if isNew {
            Logger.health.fault("\(trigger.summary, privacy: .public) (\(Self.milliseconds(age), privacy: .public) ms) \(detail ?? "", privacy: .public)")
        }
        if capture, let stamp = lock.withLock({ episodes[trigger]?.stamp }) {
            let file = writeCapture(trigger, age: age, detail: detail, stamp: stamp)
            lock.withLock { episodes[trigger]?.file = file }
        }
        if let sampleStamp {
            spawnSample(stamp: sampleStamp)
        }
        if let warning, let warn {
            Logger.health.fault("warning the user: \(warning.rawValue, privacy: .public)")
            DispatchQueue.main.async { MainActor.assumeIsolated { warn(warning) } }
        }
    }

    private func endEpisode(_ trigger: Trigger, at now: UInt64) {
        guard let episode = lock.withLock({ episodes.removeValue(forKey: trigger) }) else { return }
        let duration = Self.seconds(now &- episode.startedAt)
        Logger.health.notice("\(trigger.rawValue, privacy: .public) recovered after \(duration, format: .fixed(precision: 1), privacy: .public) s")
        guard let file = episode.file, let handle = try? FileHandle(forWritingTo: file) else { return }
        defer { try? handle.close() }
        _ = try? handle.seekToEnd()
        try? handle.write(contentsOf: Data(String(format: "\nRecovered after %.1f s\n", duration).utf8))
    }

    private func writeCapture(_ trigger: Trigger, age: UInt64, detail: String?, stamp: String) -> URL? {
        let main = lock.withLock { mainThread }
        let stacks = ThreadStackCapture.captureAll(mainThread: main)
        let snapshot = snapshot()

        var text = "KoeCode health capture\n"
        text += "Reason: \(trigger.summary) (pending \(Self.milliseconds(age)) ms)\n"
        if let detail { text += "Detail: \(detail)\n" }
        text += "Date: \(ISO8601DateFormatter().string(from: Date()))\n"
        let info = Bundle.main.infoDictionary
        text += "App: \(info?["CFBundleShortVersionString"] as? String ?? "?") (\(info?["CFBundleVersion"] as? String ?? "?"))"
        #if DEBUG
        text += " DEBUG"
        #endif
        text += ", pid \(getpid()), uptime \(Int(snapshot.uptimeSeconds)) s\n\n"

        let gauges = snapshot.gauges
        text += "Threads: \(gauges.threads)\n"
        text += "Children: \(gauges.children.sorted { $0.value > $1.value }.map { "\($0.key) \($0.value)" }.joined(separator: ", "))\n"
        text += "Descriptors: \(gauges.openDescriptors) of \(gauges.descriptorLimit)\n"
        text += String(format: "Footprint: %.0f MB\n", gauges.footprintMB)
        text += "BlockingWork in flight: \(gauges.blockingWorkInFlight)\n"
        text += "Main thread: pending \(snapshot.mainPendingMs.map { "\($0) ms" } ?? "no"), worst last minute \(snapshot.mainWorstMsLastMinute) ms\n"
        text += "Probes: cooperative \(snapshot.cooperativeProbeMs.map { "\($0) ms" } ?? "-"), GCD \(snapshot.dispatchProbeMs.map { "\($0) ms" } ?? "-")\n"
        text += "Engine client: \(snapshot.engineClientIdleMs.map { "last inbound frame \($0) ms ago" } ?? "not connected")\n"
        text += "Active triggers: \(snapshot.activeTriggers.map(\.rawValue).joined(separator: ", "))\n"

        let ordered = stacks.filter(\.isMain) + stacks.filter { !$0.isMain }
        text += "\n\(stacks.count) threads (main first; frame 0 is the pc, frame 1 the link register):\n"
        for stack in ordered {
            var title = "\nThread \(stack.threadId)"
            if !stack.name.isEmpty { title += " \"\(stack.name)\"" }
            if stack.isMain { title += " [main]" }
            if stack.isCaller { title += " [health monitor]" }
            title += String(format: "  cpu %.1f%%  state %d\n", stack.cpuUsage, stack.runState)
            text += title
            for (index, frame) in stack.frames.enumerated() {
                text += String(format: "  %3d  ", index) + ThreadStackCapture.symbolicate(frame, isReturnAddress: index > 0) + "\n"
            }
        }

        guard let directory else { return nil }
        do {
            try FileManager.default.createDirectory(at: directory, withIntermediateDirectories: true)
            let file = directory.appendingPathComponent("hang-\(stamp)-\(trigger.rawValue).txt")
            try Data(text.utf8).write(to: file)
            pruneCaptures()
            Logger.health.fault("capture saved: \(file.path, privacy: .public)")
            return file
        } catch {
            Logger.health.error("could not save capture: \(error, privacy: .public)")
            return nil
        }
    }

    /// `sample` names every queue and symbolicates every frame. It is
    /// launched with posix_spawn and reaped by polling: `Process` needs GCD.
    private func spawnSample(stamp: String) {
        guard let directory else { return }
        let path = directory.appendingPathComponent("sample-\(stamp).txt").path
        let arguments = ["/usr/bin/sample", "\(getpid())", "3", "-file", path]
        var argv: [UnsafeMutablePointer<CChar>?] = arguments.map { strdup($0) } + [nil]
        defer { argv.forEach { free($0) } }
        var actions: posix_spawn_file_actions_t?
        posix_spawn_file_actions_init(&actions)
        defer { posix_spawn_file_actions_destroy(&actions) }
        posix_spawn_file_actions_addopen(&actions, 0, "/dev/null", O_RDONLY, 0)
        posix_spawn_file_actions_addopen(&actions, 1, "/dev/null", O_WRONLY, 0)
        posix_spawn_file_actions_addopen(&actions, 2, "/dev/null", O_WRONLY, 0)
        var pid: pid_t = 0
        let result = posix_spawn(&pid, arguments[0], &actions, nil, &argv, nil)
        if result == 0 {
            lock.withLock { samplePids.append(pid) }
            Logger.health.fault("sampling the app into \(path, privacy: .public)")
        } else {
            Logger.health.error("could not launch sample: \(result, privacy: .public)")
        }
    }

    private func reapSamples() {
        let pids = lock.withLock { samplePids }
        guard !pids.isEmpty else { return }
        var finished: Set<pid_t> = []
        for pid in pids {
            var status: Int32 = 0
            let result = waitpid(pid, &status, WNOHANG)
            if result == pid || (result < 0 && errno == ECHILD) { finished.insert(pid) }
        }
        if !finished.isEmpty {
            lock.withLock { samplePids.removeAll { finished.contains($0) } }
            pruneCaptures()
        }
    }

    private func captureFiles() -> [URL] {
        guard let directory,
              let files = try? FileManager.default.contentsOfDirectory(at: directory, includingPropertiesForKeys: nil)
        else { return [] }
        return files
            .filter { $0.pathExtension == "txt" }
            .sorted { $0.lastPathComponent.replacingOccurrences(of: "sample-", with: "hang-")
                > $1.lastPathComponent.replacingOccurrences(of: "sample-", with: "hang-") }
    }

    private func pruneCaptures() {
        for file in captureFiles().dropFirst(configuration.maxCaptureFiles) {
            try? FileManager.default.removeItem(at: file)
        }
    }

    // MARK: - Gauges

    static func measureGauges() -> Gauges {
        var gauges = Gauges()

        var list: thread_act_array_t?
        var count: mach_msg_type_number_t = 0
        if task_threads(mach_task_self_, &list, &count) == KERN_SUCCESS, let list {
            gauges.threads = Int(count)
            for index in 0..<Int(count) { mach_port_deallocate(mach_task_self_, list[index]) }
            vm_deallocate(mach_task_self_, vm_address_t(UInt(bitPattern: list)),
                          vm_size_t(Int(count) * MemoryLayout<thread_t>.stride))
        }

        let pid = getpid()
        let childCount = proc_listchildpids(pid, nil, 0)
        if childCount > 0 {
            var pids = [pid_t](repeating: 0, count: Int(childCount) + 16)
            let found = proc_listchildpids(pid, &pids, Int32(pids.count * MemoryLayout<pid_t>.size))
            var path = [CChar](repeating: 0, count: 4_096)
            for child in pids.prefix(max(0, Int(found))) where child > 0 {
                var kind = "?"
                if proc_pidpath(child, &path, UInt32(path.count)) > 0 {
                    let executable = String(cString: path)
                    // The CLI binary is named after its version (…/claude/versions/2.1.304).
                    kind = executable.contains("/claude/versions/") ? "claude" : (executable as NSString).lastPathComponent
                }
                gauges.children[kind, default: 0] += 1
            }
        }

        let needed = proc_pidinfo(pid, PROC_PIDLISTFDS, 0, nil, 0)
        if needed > 0 {
            let stride = MemoryLayout<proc_fdinfo>.stride
            let capacity = Int(needed) / stride + 32
            let buffer = UnsafeMutablePointer<proc_fdinfo>.allocate(capacity: capacity)
            defer { buffer.deallocate() }
            let used = proc_pidinfo(pid, PROC_PIDLISTFDS, 0, buffer, Int32(capacity * stride))
            gauges.openDescriptors = max(0, Int(used) / stride)
        }
        var limit = rlimit()
        if getrlimit(RLIMIT_NOFILE, &limit) == 0 {
            gauges.descriptorLimit = Int(clamping: limit.rlim_cur)
        }

        var vmInfo = task_vm_info_data_t()
        var vmCount = mach_msg_type_number_t(MemoryLayout<task_vm_info_data_t>.size / MemoryLayout<natural_t>.size)
        let vmResult = withUnsafeMutablePointer(to: &vmInfo) { pointer in
            pointer.withMemoryRebound(to: integer_t.self, capacity: Int(vmCount)) {
                task_info(mach_task_self_, task_flavor_t(TASK_VM_INFO), $0, &vmCount)
            }
        }
        if vmResult == KERN_SUCCESS {
            gauges.footprintMB = Double(vmInfo.phys_footprint) / 1_048_576
        }
        gauges.blockingWorkInFlight = HealthCounters.blockingWorkInFlight
        return gauges
    }

    // MARK: - Time

    private static func now() -> UInt64 { clock_gettime_nsec_np(CLOCK_UPTIME_RAW) }
    private static func nanoseconds(_ seconds: TimeInterval) -> UInt64 { UInt64(seconds * 1_000_000_000) }
    private static func milliseconds(_ nanoseconds: UInt64) -> Int { Int(nanoseconds / 1_000_000) }
    private static func seconds(_ nanoseconds: UInt64) -> Double { Double(nanoseconds) / 1_000_000_000 }

    private static func stamp() -> String {
        let formatter = DateFormatter()
        formatter.locale = Locale(identifier: "en_US_POSIX")
        formatter.dateFormat = "yyyyMMdd-HHmmss"
        return formatter.string(from: Date())
    }
}
#endif
