// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.
//
// Stacks of every thread of the app, taken from inside the process: works
// in release builds, where `sample` may not be allowed to attach.

import Foundation
import Darwin
import MachO

// Developer builds only (Debug, Fast): suspending threads to read their
// stacks is not something to ship until it has proven itself.
#if DEBUG

nonisolated enum ThreadStackCapture {

    struct ThreadStack: Sendable {
        let threadId: UInt64
        let name: String
        let isMain: Bool
        let isCaller: Bool
        /// Percent of one core over the kernel's recent window.
        let cpuUsage: Double
        let runState: Int32
        let frames: [UInt]
    }

    private static let maxFrames = 128

    /// Suspends each thread in turn, reads its registers and walks its
    /// frame-pointer chain. While a thread is suspended it may hold the malloc
    /// lock or any other lock, so that window only makes Mach calls and writes
    /// into memory allocated beforehand.
    static func captureAll(mainThread: thread_t) -> [ThreadStack] {
        var list: thread_act_array_t?
        var count: mach_msg_type_number_t = 0
        guard task_threads(mach_task_self_, &list, &count) == KERN_SUCCESS, let list else { return [] }
        let threadCount = Int(count)
        let me = mach_thread_self()
        defer {
            for index in 0..<threadCount { mach_port_deallocate(mach_task_self_, list[index]) }
            vm_deallocate(mach_task_self_, vm_address_t(UInt(bitPattern: list)),
                          vm_size_t(threadCount * MemoryLayout<thread_t>.stride))
            mach_port_deallocate(mach_task_self_, me)
        }

        // Everything that may allocate or lock happens before suspending.
        var described: [(id: UInt64, name: String, cpu: Double, state: Int32)] = []
        described.reserveCapacity(threadCount)
        for index in 0..<threadCount {
            described.append(describe(list[index]))
        }
        let frames = UnsafeMutablePointer<UInt>.allocate(capacity: threadCount * maxFrames)
        let frameCounts = UnsafeMutablePointer<Int>.allocate(capacity: threadCount)
        let record = UnsafeMutablePointer<UInt>.allocate(capacity: 2)
        defer {
            frames.deallocate()
            frameCounts.deallocate()
            record.deallocate()
        }

        for index in 0..<threadCount {
            frameCounts[index] = 0
            let thread = list[index]
            if thread == me {
                continue
            }
            guard thread_suspend(thread) == KERN_SUCCESS else { continue }
            frameCounts[index] = walk(thread, into: frames + index * maxFrames, record: record)
            thread_resume(thread)
        }

        var stacks: [ThreadStack] = []
        stacks.reserveCapacity(threadCount)
        for index in 0..<threadCount {
            let info = described[index]
            let start = frames + index * maxFrames
            stacks.append(ThreadStack(
                threadId: info.id,
                name: info.name,
                isMain: list[index] == mainThread,
                isCaller: list[index] == me,
                cpuUsage: info.cpu,
                runState: info.state,
                frames: Array(UnsafeBufferPointer(start: start, count: frameCounts[index]))
            ))
        }
        return stacks
    }

    private static func describe(_ thread: thread_t) -> (id: UInt64, name: String, cpu: Double, state: Int32) {
        var identifier = thread_identifier_info_data_t()
        var identifierCount = mach_msg_type_number_t(MemoryLayout<thread_identifier_info_data_t>.size / MemoryLayout<natural_t>.size)
        let id: UInt64 = withUnsafeMutablePointer(to: &identifier) { pointer in
            pointer.withMemoryRebound(to: integer_t.self, capacity: Int(identifierCount)) {
                thread_info(thread, thread_flavor_t(THREAD_IDENTIFIER_INFO), $0, &identifierCount)
            }
        } == KERN_SUCCESS ? identifier.thread_id : 0

        var basic = thread_basic_info_data_t()
        var basicCount = mach_msg_type_number_t(MemoryLayout<thread_basic_info_data_t>.size / MemoryLayout<natural_t>.size)
        let hasBasic = withUnsafeMutablePointer(to: &basic) { pointer in
            pointer.withMemoryRebound(to: integer_t.self, capacity: Int(basicCount)) {
                thread_info(thread, thread_flavor_t(THREAD_BASIC_INFO), $0, &basicCount)
            }
        } == KERN_SUCCESS

        var name = ""
        if let pthread = pthread_from_mach_thread_np(thread) {
            var buffer = [CChar](repeating: 0, count: 128)
            if pthread_getname_np(pthread, &buffer, buffer.count) == 0 {
                name = String(cString: buffer)
            }
        }
        return (
            id,
            name,
            hasBasic ? Double(basic.cpu_usage) / Double(TH_USAGE_SCALE) * 100 : 0,
            hasBasic ? basic.run_state : 0
        )
    }

    /// Program counter, link register, then the saved return addresses of the
    /// frame records. Memory is read with `mach_vm_read_overwrite`, which
    /// fails instead of crashing on a bad frame pointer.
    private static func walk(_ thread: thread_t, into frames: UnsafeMutablePointer<UInt>, record: UnsafeMutablePointer<UInt>) -> Int {
        #if arch(arm64)
        var state = arm_thread_state64_t()
        var stateCount = mach_msg_type_number_t(MemoryLayout<arm_thread_state64_t>.size / MemoryLayout<natural_t>.size)
        let result = withUnsafeMutablePointer(to: &state) { pointer in
            pointer.withMemoryRebound(to: natural_t.self, capacity: Int(stateCount)) {
                thread_get_state(thread, thread_state_flavor_t(ARM_THREAD_STATE64), $0, &stateCount)
            }
        }
        guard result == KERN_SUCCESS else { return 0 }
        let pc = UInt(state.__pc)
        let lr = UInt(state.__lr)
        var framePointer = UInt(state.__fp)
        #elseif arch(x86_64)
        var state = x86_thread_state64_t()
        var stateCount = mach_msg_type_number_t(MemoryLayout<x86_thread_state64_t>.size / MemoryLayout<natural_t>.size)
        let result = withUnsafeMutablePointer(to: &state) { pointer in
            pointer.withMemoryRebound(to: natural_t.self, capacity: Int(stateCount)) {
                thread_get_state(thread, thread_state_flavor_t(x86_THREAD_STATE64), $0, &stateCount)
            }
        }
        guard result == KERN_SUCCESS else { return 0 }
        let pc = UInt(state.__rip)
        let lr: UInt = 0
        var framePointer = UInt(state.__rbp)
        #else
        return 0
        #endif

        // No local closures here: in -Onone their captured state can be boxed
        // on the heap, and this runs while the thread is suspended.
        var count = 0
        let strippedPC = stripPointerAuthentication(pc)
        if strippedPC != 0 {
            frames[0] = strippedPC
            count = 1
        }
        let strippedLR = stripPointerAuthentication(lr)
        if strippedLR != 0, count == 0 || frames[count - 1] != strippedLR {
            frames[count] = strippedLR
            count += 1
        }
        guard count > 0 else { return 0 }
        while framePointer != 0, framePointer % 8 == 0, count < maxFrames {
            var size: mach_vm_size_t = 0
            let read = mach_vm_read_overwrite(
                mach_task_self_,
                mach_vm_address_t(framePointer),
                mach_vm_size_t(2 * MemoryLayout<UInt>.size),
                mach_vm_address_t(UInt(bitPattern: record)),
                &size
            )
            guard read == KERN_SUCCESS else { break }
            let next = record[0]
            let returnAddress = stripPointerAuthentication(record[1])
            guard returnAddress != 0 else { break }
            if frames[count - 1] != returnAddress {
                frames[count] = returnAddress
                count += 1
            }
            // Stacks grow down: each caller's record sits higher.
            guard next > framePointer else { break }
            framePointer = next
        }
        return count
    }

    /// Return addresses of arm64e code carry a signature in the high bits.
    private static func stripPointerAuthentication(_ address: UInt) -> UInt {
        address & 0x0000_7FFF_FFFF_FFFF
    }

    // MARK: - Symbols

    private typealias Demangle = @convention(c) (
        UnsafePointer<CChar>?, Int, UnsafeMutablePointer<CChar>?, UnsafeMutablePointer<Int>?, UInt32
    ) -> UnsafeMutablePointer<CChar>?

    private static let demangle: Demangle? = {
        guard let symbol = dlsym(UnsafeMutableRawPointer(bitPattern: -2), "swift_demangle") else { return nil }
        return unsafeBitCast(symbol, to: Demangle.self)
    }()

    /// "image  0xaddress  symbol + offset" (or "image + offset" for stripped
    /// code, enough for `atos -l`).
    static func symbolicate(_ address: UInt, isReturnAddress: Bool) -> String {
        // A return address points after the call; look up the call itself.
        let lookup = isReturnAddress && address > 0 ? address - 1 : address
        var info = Dl_info()
        guard let pointer = UnsafeRawPointer(bitPattern: lookup), dladdr(pointer, &info) != 0 else {
            return String(format: "???  0x%016lx", address)
        }
        let image = info.dli_fname.map { String(cString: $0) }.map { ($0 as NSString).lastPathComponent } ?? "???"
        let base = UInt(bitPattern: info.dli_fbase)
        guard let symbolPointer = info.dli_sname else {
            return String(format: "%@  0x%016lx  %@ + %lu", image, address, image, address - base)
        }
        let symbolAddress = UInt(bitPattern: info.dli_saddr)
        var symbol = String(cString: symbolPointer)
        if let demangle, let demangled = demangle(symbolPointer, strlen(symbolPointer), nil, nil, 0) {
            symbol = String(cString: demangled)
            free(demangled)
        }
        return String(format: "%@  0x%016lx  %@ + %lu", image, address, symbol, address - symbolAddress)
    }
}
#endif
