// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import Darwin
import Foundation
import os

/// One `koecode serve` run by the app as its child: launched with
/// `posix_spawn` in a process group of its own, its stdout and stderr appended to a known file,
/// and reaped by a GCD process source (one source per child, no thread blocked in `waitpid`).
nonisolated final class EngineChildProcess: @unchecked Sendable {
    let pid: pid_t
    let launchedAt: ContinuousClock.Instant

    private let lock = NSLock()
    private var _exitStatus: EngineExitStatus?
    private var exitWaiters: [CheckedContinuation<EngineExitStatus, Never>] = []
    private var source: DispatchSourceProcess?

    private static let reapQueue = DispatchQueue(label: DiagnosticNames.queueLabel("engine.child-reaper"))

    private init(pid: pid_t) {
        self.pid = pid
        launchedAt = .now
    }

    /// Launches `binary arguments…` with exactly `environment`, in `workingDirectory`, its
    /// output appended to `outputURL` (created with its folder when missing).
    static func launch(binary: URL, arguments: [String], environment: [String: String],
                       workingDirectory: URL, outputURL: URL) throws(EngineStartFailure) -> EngineChildProcess {
        let fm = FileManager.default
        var isDirectory: ObjCBool = false
        guard fm.fileExists(atPath: binary.path, isDirectory: &isDirectory), !isDirectory.boolValue else {
            throw .binaryMissing(path: binary.path)
        }
        guard fm.isExecutableFile(atPath: binary.path) else {
            throw .binaryNotExecutable(path: binary.path)
        }
        try? fm.createDirectory(at: workingDirectory, withIntermediateDirectories: true)
        try? fm.createDirectory(at: outputURL.deletingLastPathComponent(), withIntermediateDirectories: true)

        var attr: posix_spawnattr_t?
        posix_spawnattr_init(&attr)
        defer { posix_spawnattr_destroy(&attr) }
        // Its own process group, so a signal to the app's group (a terminal's ^C when the app
        // runs from one) does not reach it; default signal dispositions and an empty mask (the
        // app's are not the engine's); none of the app's descriptors.
        posix_spawnattr_setpgroup(&attr, 0)
        var allSignals = sigset_t()
        sigfillset(&allSignals)
        posix_spawnattr_setsigdefault(&attr, &allSignals)
        var noSignals = sigset_t()
        sigemptyset(&noSignals)
        posix_spawnattr_setsigmask(&attr, &noSignals)
        posix_spawnattr_setflags(&attr, Int16(POSIX_SPAWN_SETPGROUP | POSIX_SPAWN_SETSIGDEF
                                              | POSIX_SPAWN_SETSIGMASK | POSIX_SPAWN_CLOEXEC_DEFAULT))

        var actions: posix_spawn_file_actions_t?
        posix_spawn_file_actions_init(&actions)
        defer { posix_spawn_file_actions_destroy(&actions) }
        posix_spawn_file_actions_addopen(&actions, 0, "/dev/null", O_RDONLY, 0)
        posix_spawn_file_actions_addopen(&actions, 1, outputURL.path, O_WRONLY | O_APPEND | O_CREAT, 0o600)
        posix_spawn_file_actions_adddup2(&actions, 1, 2)
        posix_spawn_file_actions_addchdir(&actions, workingDirectory.path)

        let argv = ([binary.path] + arguments).map { strdup($0) } + [nil]
        let envp = environment.sorted { $0.key < $1.key }.map { strdup("\($0.key)=\($0.value)") } + [nil]
        defer {
            argv.forEach { free($0) }
            envp.forEach { free($0) }
        }
        var pid: pid_t = 0
        let rc = posix_spawn(&pid, binary.path, &actions, &attr, argv, envp)
        guard rc == 0 else { throw .launchFailed(posixCode: rc) }

        let child = EngineChildProcess(pid: pid)
        child.watchExit()
        Logger.engine.info("Engine child launched: pid \(pid)")
        return child
    }

    // MARK: Exit

    /// How it ended, once it did (and was reaped).
    var exitStatus: EngineExitStatus? { lock.withLock { _exitStatus } }

    var isRunning: Bool { exitStatus == nil }

    /// Returns when it exits; at once when it already did.
    func waitForExit() async -> EngineExitStatus {
        await withCheckedContinuation { continuation in
            let done: EngineExitStatus? = lock.withLock {
                if let status = _exitStatus { return status }
                exitWaiters.append(continuation)
                return nil
            }
            if let done { continuation.resume(returning: done) }
        }
    }

    /// How it ended if it exits within `timeout`, nil otherwise.
    func waitForExit(within timeout: Duration) async -> EngineExitStatus? {
        let deadline = ContinuousClock.now + timeout
        while ContinuousClock.now < deadline {
            if let status = exitStatus { return status }
            try? await Task.sleep(for: .milliseconds(20))
        }
        return exitStatus
    }

    func signal(_ signal: Int32) {
        guard isRunning else { return }
        Darwin.kill(pid, signal)
    }

    /// SIGTERM, and SIGKILL when it has not exited within `grace`. Blocks the caller: for
    /// the app quitting, where nothing else may run after it (the engine leaves on SIGTERM
    /// in well under the grace).
    func terminateAndWait(grace: Duration) {
        signal(SIGTERM)
        let deadline = ContinuousClock.now + grace
        while ContinuousClock.now < deadline {
            reap()
            if !isRunning { return }
            usleep(10_000)
        }
        signal(SIGKILL)
        let killDeadline = ContinuousClock.now + .seconds(2)
        while ContinuousClock.now < killDeadline {
            reap()
            if !isRunning { return }
            usleep(10_000)
        }
        Logger.engine.error("Engine child \(self.pid) did not exit after SIGKILL")
    }

    private func watchExit() {
        let source = DispatchSource.makeProcessSource(identifier: pid, eventMask: .exit, queue: Self.reapQueue)
        source.setEventHandler { [weak self] in self?.reap() }
        lock.withLock { self.source = source }
        source.resume()
        // It may have exited before the source was armed.
        Self.reapQueue.async { [weak self] in self?.reap() }
    }

    /// Collects the exit status once; idempotent and safe from any thread.
    private func reap() {
        let waiters: [CheckedContinuation<EngineExitStatus, Never>]
        let status: EngineExitStatus
        lock.lock()
        guard _exitStatus == nil else { lock.unlock(); return }
        var raw: Int32 = 0
        let result = waitpid(pid, &raw, WNOHANG)
        if result == pid {
            status = EngineExitStatus(waitStatus: raw)
        } else if result == -1 && errno == ECHILD {
            // Reaped by someone else: the status is lost.
            status = .signaled(0)
        } else {
            lock.unlock()
            return
        }
        _exitStatus = status
        waiters = exitWaiters
        exitWaiters = []
        source?.cancel()
        source = nil
        lock.unlock()
        Logger.engine.info("Engine child \(self.pid) ended: \(status.description, privacy: .public)")
        for waiter in waiters { waiter.resume(returning: status) }
    }
}

/// An engine that a run of the app launched as its child and that outlived it: the app ended
/// without quitting (a crash, a kill, Xcode's stop), so nothing stopped the child and launchd
/// became its parent. The next run adopts it from the socket, and it is the app's child as
/// much as one it launched: nobody else restarts it, updates it or stops it.
nonisolated enum EngineLeftBehind {
    /// Whether `pid` is such an engine: its parent is launchd and it runs `serve --embedded`,
    /// as the app's child does. An engine started by hand or by a test has its own parent, and
    /// the headless service's runs without `--embedded`: neither is the app's to stop.
    static func isAppChild(_ pid: pid_t) -> Bool {
        guard parentPID(of: pid) == 1, let arguments = arguments(of: pid) else { return false }
        return arguments.dropFirst().first == "serve" && arguments.contains("--embedded")
    }

    /// SIGTERM, and SIGKILL when it is still there after `grace`; returns once it is gone.
    /// Blocks the caller, as `EngineChildProcess.terminateAndWait` does (launchd reaps it).
    static func terminateAndWait(_ pid: pid_t, grace: Duration) {
        Logger.engine.info("Stopping the engine \(pid) a previous run of the app left behind")
        Darwin.kill(pid, SIGTERM)
        if waitUntilGone(pid, within: grace) { return }
        Darwin.kill(pid, SIGKILL)
        if !waitUntilGone(pid, within: .seconds(2)) {
            Logger.engine.error("Engine \(pid) did not exit after SIGKILL")
        }
    }

    private static func waitUntilGone(_ pid: pid_t, within timeout: Duration) -> Bool {
        let deadline = ContinuousClock.now + timeout
        while ContinuousClock.now < deadline {
            if Darwin.kill(pid, 0) != 0 && errno == ESRCH { return true }
            usleep(10_000)
        }
        return false
    }

    static func parentPID(of pid: pid_t) -> pid_t? {
        var info = kinfo_proc()
        var size = MemoryLayout<kinfo_proc>.stride
        var mib: [Int32] = [CTL_KERN, KERN_PROC, KERN_PROC_PID, pid]
        guard sysctl(&mib, u_int(mib.count), &info, &size, nil, 0) == 0, size > 0 else { return nil }
        return info.kp_eproc.e_ppid
    }

    /// Its argv (`KERN_PROCARGS2`: argc, the executable's path, padding, then argv); nil for
    /// a process of another user or one that is gone.
    static func arguments(of pid: pid_t) -> [String]? {
        var mib: [Int32] = [CTL_KERN, KERN_ARGMAX]
        var argMax: Int32 = 0
        var size = MemoryLayout<Int32>.size
        guard sysctl(&mib, 2, &argMax, &size, nil, 0) == 0, argMax > 0 else { return nil }
        var buffer = [UInt8](repeating: 0, count: Int(argMax))
        mib = [CTL_KERN, KERN_PROCARGS2, pid]
        size = buffer.count
        guard sysctl(&mib, 3, &buffer, &size, nil, 0) == 0, size > MemoryLayout<Int32>.size else { return nil }
        let argc = buffer.withUnsafeBytes { $0.loadUnaligned(as: Int32.self) }
        var index = MemoryLayout<Int32>.size
        // The executable's path, then the NULs that pad it.
        while index < size, buffer[index] != 0 { index += 1 }
        while index < size, buffer[index] == 0 { index += 1 }
        var arguments: [String] = []
        while arguments.count < argc, index < size {
            let start = index
            while index < size, buffer[index] != 0 { index += 1 }
            arguments.append(String(decoding: buffer[start..<index], as: UTF8.self))
            index += 1
        }
        return arguments
    }
}

/// Whether something accepts connections on a Unix socket: how the service tells a running
/// engine (to adopt, or a child that is ready) from a stale socket file.
nonisolated enum EngineSocketProbe {
    /// A blocking `connect`, quick on a local socket; call it off the main actor.
    static func accepts(_ path: String) -> Bool {
        guard let fd = connectedSocket(path) else { return false }
        close(fd)
        return true
    }

    /// A socket connected to `path`, which the caller closes; nil when nothing accepts.
    static func connectedSocket(_ path: String) -> Int32? {
        let fd = socket(AF_UNIX, SOCK_STREAM, 0)
        guard fd >= 0 else { return nil }
        var addr = sockaddr_un()
        addr.sun_family = sa_family_t(AF_UNIX)
        let bytes = Array(path.utf8)
        guard bytes.count < MemoryLayout.size(ofValue: addr.sun_path) else {
            close(fd)
            return nil
        }
        withUnsafeMutableBytes(of: &addr.sun_path) { raw in
            raw.copyBytes(from: bytes)
            raw[bytes.count] = 0
        }
        addr.sun_len = UInt8(MemoryLayout<sockaddr_un>.size)
        let connected = withUnsafePointer(to: &addr) {
            $0.withMemoryRebound(to: sockaddr.self, capacity: 1) {
                connect(fd, $0, socklen_t(MemoryLayout<sockaddr_un>.size)) == 0
            }
        }
        guard connected else {
            close(fd)
            return nil
        }
        return fd
    }

    @concurrent
    static func acceptsOffMain(_ path: String) async -> Bool {
        accepts(path)
    }
}
