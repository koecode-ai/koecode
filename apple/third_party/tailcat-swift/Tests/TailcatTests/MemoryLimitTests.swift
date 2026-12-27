// Copyright (c) 2026 Think Big Labs S.L.
// SPDX-License-Identifier: BSD-3-Clause
import Foundation
import XCTest
@testable import Tailcat

private actor SentPackets {
    private(set) var packets: [Data] = []
    func record(_ packet: Data) { packets.append(packet) }
}

/// A peer that ignores the advertised windows must not grow the memory the
/// stack keeps for the application past the fixed per-flow and total budgets.
final class MemoryLimitTests: XCTestCase {
    private let addressA = Data([0xfd, 0x7a, 0x11, 0x5c, 0xa1, 0xe0] + [UInt8](repeating: 0, count: 9) + [1])
    private let addressB = Data([0xfd, 0x7a, 0x11, 0x5c, 0xa1, 0xe0] + [UInt8](repeating: 0, count: 9) + [2])

    func testHostilePeerFloodStaysWithinPerFlowAndTotalBudgets() async throws {
        let perFlow = 65_535, total = 3 * 65_535
        let log = SentPackets()
        let stack = IPStack(address: addressA, receiveCapacity: perFlow, totalReceiveCapacity: total) { await log.record($0) }
        var ports: [UInt16] = []
        var acks: [UInt32] = []
        var streams: [TailcatConnection] = []
        for _ in 0..<6 {
            let before = await log.packets.count
            let peer = addressB
            let connect = Task { try await stack.connect(peer: peer, port: 80) }
            let syn = try await nextSYN(log, after: before)
            let local = UInt16(syn[40]) << 8 | UInt16(syn[41])
            await stack.receive(segment(ports: (80, local), sequence: 500, ack: sequence(syn) &+ 1, flags: 0x12,
                                        window: 65_535, options: [2, 4, 0x04, 0xc4]))
            streams.append(try await connect.value)
            ports.append(local)
            // The stack's sequence numbers start at random; a constant ACK would
            // fall ahead of SND.NXT for about half the flows, which then drop
            // every segment, so the flood must acknowledge what A really sent.
            acks.append(sequence(syn) &+ 1)
        }
        // Each flow gets in-order data far past its window, and out-of-order
        // segments spread over and beyond it; the application never reads.
        let chunk = [UInt8](repeating: 0x5a, count: 1_000)
        for (local, ack) in zip(ports, acks) {
            for index in 0..<2_000 {
                let offset = UInt32(1_000 + index * 37)
                await stack.receive(segment(ports: (80, local), sequence: 501 &+ offset, ack: ack,
                                            flags: 0x18, window: 65_535, payload: Array(chunk.prefix(500))))
            }
            for index in 0..<200 {
                await stack.receive(segment(ports: (80, local), sequence: 501 &+ UInt32(index * 1_000), ack: ack,
                                            flags: 0x18, window: 65_535, payload: chunk))
            }
            let buffered = await stack.receiveBuffered
            XCTAssertLessThanOrEqual(buffered.largestFlow, perFlow)
            XCTAssertLessThanOrEqual(buffered.total, total)
        }
        let buffered = await stack.receiveBuffered
        XCTAssertEqual(buffered.total, total, "the flood fills the total budget and no more")
        // Reading frees the budget for the other flows.
        _ = try await streams[0].read(maximumBytes: perFlow)
        let afterRead = await stack.receiveBuffered
        XCTAssertLessThan(afterRead.total, total)
        await stack.close()
    }

    func testRelayPacketsLargerThanTheTunnelNeedsAreDroppedNotQueued() throws {
        let source = Data(repeating: 7, count: 32)
        let largest = Data(repeating: 1, count: DERPFrame.maximumPacketPayload)
        XCTAssertEqual(try DERPFrame.inbound(type: 5, payload: source + largest),
                       .packet(DERPPacket(source: source, payload: largest)))
        XCTAssertEqual(try DERPFrame.inbound(type: 5, payload: source + largest + Data([0])), .oversizedPacket)
        XCTAssertThrowsError(try DERPFrame.inbound(type: 5, payload: Data(count: 31)))
        // The receive queue holds at most this many bytes of packets.
        XCTAssertLessThanOrEqual(DERPTransport.receiveCapacity * DERPFrame.maximumPacketPayload, 4 << 20)
        // A frame being assembled is bounded before its bytes are read.
        let header = Data([5, 0x00, 0x10, 0x00, 0x41])
        XCTAssertThrowsError(try DERPFrame.header(header))
        // The largest disco message still fits a relay packet.
        let endpoints = (0..<128).map { DiscoveryEndpoint(host: "2001:db8::\($0 + 1)", port: 41641) }
        let callMeMaybe = try DiscoveryMessage.callMeMaybe(endpoints).encode()
        XCTAssertLessThanOrEqual(Discovery.magic.count + 32 + 24 + 16 + callMeMaybe.count, DERPFrame.maximumPacketPayload)
    }

    func testDirectDatagramsAreBoundedInSizeAndCount() {
        let ingress = UDPIngress()
        let endpoint = DiscoveryEndpoint(host: "192.0.2.1", port: 41641)
        XCTAssertEqual(ingress.offer(Data(count: UDPIngress.maximumDatagramSize + 1), from: endpoint), .rejected)
        for _ in 0..<UDPIngress.capacity {
            XCTAssertEqual(ingress.offer(Data(count: UDPIngress.maximumDatagramSize), from: endpoint), .queued)
        }
        // Past the queue the oldest datagram is dropped, so memory stays fixed.
        XCTAssertEqual(ingress.offer(Data(count: 1), from: endpoint), .overflow)
        XCTAssertEqual(ingress.dropped, 1)
        ingress.finish()
    }

    /// The stack drains its output asynchronously, so the previous flow's
    /// handshake ACK can still land after `count`: skip anything but a SYN.
    private func nextSYN(_ log: SentPackets, after count: Int) async throws -> Data {
        for _ in 0..<300 {
            let packets = await log.packets
            if let syn = packets.dropFirst(count).first(where: { $0.count >= 54 && $0[53] & 0x12 == 0x02 }) {
                return syn
            }
            try await Task.sleep(nanoseconds: 10_000_000)
        }
        throw TailcatTransportError.timedOut
    }

    private func sequence(_ packet: Data) -> UInt32 { packet[44..<48].reduce(0) { $0 << 8 | UInt32($1) } }

    /// A segment from B to A, as a peer that ignores A's window would send it.
    private func segment(ports: (UInt16, UInt16), sequence: UInt32, ack: UInt32, flags: UInt8,
                         window: UInt16, options: [UInt8] = [], payload: [UInt8] = []) -> Data {
        var tcp = [UInt8](repeating: 0, count: 20) + options + payload
        func put16(_ offset: Int, _ value: UInt16) {
            tcp[offset] = UInt8(value >> 8); tcp[offset + 1] = UInt8(truncatingIfNeeded: value)
        }
        put16(0, ports.0); put16(2, ports.1)
        put16(4, UInt16(sequence >> 16)); put16(6, UInt16(truncatingIfNeeded: sequence))
        put16(8, UInt16(ack >> 16)); put16(10, UInt16(truncatingIfNeeded: ack))
        tcp[12] = UInt8((20 + options.count) / 4) << 4
        tcp[13] = flags
        put16(14, window)
        let summed = [UInt8](addressB + addressA) + tcp + (tcp.count % 2 == 1 ? [0] : [])
        var sum = UInt32(tcp.count) + 6
        for index in stride(from: 0, to: summed.count, by: 2) { sum += UInt32(summed[index]) << 8 | UInt32(summed[index + 1]) }
        while sum >> 16 != 0 { sum = (sum & 0xffff) + (sum >> 16) }
        put16(16, ~UInt16(sum))
        var ip = [UInt8](repeating: 0, count: 40)
        ip[0] = 0x60; ip[4] = UInt8(tcp.count >> 8); ip[5] = UInt8(truncatingIfNeeded: tcp.count); ip[6] = 6; ip[7] = 64
        ip.replaceSubrange(8..<24, with: addressB)
        ip.replaceSubrange(24..<40, with: addressA)
        return Data(ip + tcp)
    }
}
