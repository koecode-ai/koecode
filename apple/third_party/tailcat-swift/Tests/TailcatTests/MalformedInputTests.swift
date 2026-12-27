// Copyright (c) 2026 Think Big Labs S.L.
// SPDX-License-Identifier: BSD-3-Clause
import Foundation
import XCTest
@testable import Tailcat

/// A seeded generator, so a failure names an input that can be replayed.
private struct SplitMix64: RandomNumberGenerator {
    var state: UInt64
    mutating func next() -> UInt64 {
        state &+= 0x9e37_79b9_7f4a_7c15
        var z = state
        z = (z ^ (z >> 30)) &* 0xbf58_476d_1ce4_e5b9
        z = (z ^ (z >> 27)) &* 0x94d0_49bb_1331_11eb
        return z ^ (z >> 31)
    }
}

/// Random and mutated inputs for the parsers that read what a peer or a relay
/// sends: the address (CBOR), DERP frames, disco messages and WireGuard
/// messages. Each must reject
/// what it cannot read by throwing, never by crashing or hanging.
final class MalformedInputTests: XCTestCase {
    private static let iterations = 10_000
    /// `TAILCAT_FUZZ_SECONDS=<n>` runs each target for n seconds instead of
    /// `iterations` inputs (the long campaign); `TAILCAT_FUZZ_SEED` changes
    /// the generator's seed, so two campaigns explore different inputs.
    private static let campaignSeconds = ProcessInfo.processInfo.environment["TAILCAT_FUZZ_SECONDS"].flatMap(TimeInterval.init)
    private static let seed = ProcessInfo.processInfo.environment["TAILCAT_FUZZ_SEED"].flatMap { UInt64($0) } ?? 0x7a11_ca7

    /// The input indexes of one target: `iterations` of them, or as many as
    /// fit in the campaign's time.
    private static func inputs() -> UnfoldSequence<Int, Int> {
        let deadline = campaignSeconds.map { Date().addingTimeInterval($0) }
        return sequence(state: 0) { (index: inout Int) -> Int? in
            if let deadline {
                guard Date() < deadline else { return nil }
            } else if index >= iterations {
                return nil
            }
            defer { index += 1 }
            return index
        }
    }
    /// Far more than any parser needs for a 64 KiB input; a parser that loops
    /// on some input shows up here instead of as a stuck test run.
    private static let slowInput: TimeInterval = 0.5

    private var random = SplitMix64(state: MalformedInputTests.seed)

    private func bytes(_ count: Int) -> Data { Data((0..<count).map { _ in UInt8.random(in: .min ... .max, using: &random) }) }

    /// One of: bit flips, byte overwrites with boundary values, truncation,
    /// insertion, deletion, duplication of a slice, or a random tail.
    private func mutate(_ input: Data) -> Data {
        var b = [UInt8](input)
        let rounds = Int.random(in: 1...4, using: &random)
        for _ in 0..<rounds {
            let position = b.isEmpty ? 0 : Int.random(in: 0..<b.count, using: &random)
            switch Int.random(in: 0..<7, using: &random) {
            case 0 where !b.isEmpty: b[position] ^= UInt8(1) << UInt8.random(in: 0..<8, using: &random)
            case 1 where !b.isEmpty: b[position] = [0x00, 0x01, 0x17, 0x18, 0x1f, 0x7f, 0x80, 0xbf, 0xf6, 0xff].randomElement(using: &random)!
            case 2: b = Array(b.prefix(position))
            case 3: b.insert(contentsOf: [UInt8](bytes(Int.random(in: 1...8, using: &random))), at: position)
            case 4 where !b.isEmpty: b.removeSubrange(position..<min(b.count, position + Int.random(in: 1...8, using: &random)))
            case 5 where !b.isEmpty:
                let end = min(b.count, position + Int.random(in: 1...32, using: &random))
                b.insert(contentsOf: b[position..<end], at: position)
            default: b += [UInt8](bytes(Int.random(in: 0...16, using: &random)))
            }
        }
        return Data(b)
    }

    private func timed(_ label: String, _ index: Int, _ body: () -> Void) {
        let start = Date()
        body()
        let elapsed = Date().timeIntervalSince(start)
        XCTAssertLessThan(elapsed, Self.slowInput, "\(label) input \(index) took \(elapsed) s")
    }

    private func base64URL(_ data: Data) -> String {
        data.base64EncodedString().replacingOccurrences(of: "+", with: "-")
            .replacingOccurrences(of: "/", with: "_").replacingOccurrences(of: "=", with: "")
    }

    func testAddressParserRejectsRandomAndMutatedInput() throws {
        let node = DERPNode(regionID: 900, hostName: "relay.example", certName: "cert.example", ipv4: "192.0.2.1",
                            ipv6: "2001:db8::1", stunPort: 3478, derpPort: 443)
        let address = try TailcatAddress(serverPublicKey: NodePublicKey(rawValue: Data(repeating: 1, count: 32)),
                                         serverDiscoPublicKey: Data(repeating: 2, count: 32),
                                         presharedKey: PresharedKey(rawValue: Data(repeating: 3, count: 32)),
                                         regions: [DERPRegion(regionID: 900, regionCode: "x", regionName: "X", nodes: [node, node])],
                                         regionID: 900)
        let encoded = try XCTUnwrap(Data(base64Encoded: {
            var text = String(address.description.dropFirst(2))
                .replacingOccurrences(of: "-", with: "+").replacingOccurrences(of: "_", with: "/")
            text += String(repeating: "=", count: (4 - text.count % 4) % 4)
            return text
        }()))
        XCTAssertEqual(try TailcatAddress(address.description).description, address.description)
        let alphabet = Array("ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789-_=+/ .%\u{0}é💬")
        var accepted = 0
        var runs = 0
        for index in Self.inputs() {
            runs += 1
            let text: String
            let cbor: Data
            switch index % 4 {
            case 0:
                cbor = mutate(encoded)
                text = "tc" + base64URL(cbor)
            case 1:
                cbor = bytes(Int.random(in: 0...256, using: &random))
                text = "tc" + base64URL(cbor)
            case 2:
                cbor = Data()
                text = "tc" + String((0..<Int.random(in: 0...400, using: &random)).map { _ in alphabet.randomElement(using: &random)! })
            default:
                cbor = Data()
                var characters = Array(address.description)
                let position = Int.random(in: 0..<characters.count, using: &random)
                characters[position] = alphabet.randomElement(using: &random)!
                text = String(characters.prefix(Int.random(in: 0...characters.count, using: &random)))
            }
            timed("address", index) {
                _ = try? CBOR.decode(cbor)
                if let parsed = try? TailcatAddress(text) {
                    accepted += 1
                    // Whatever is accepted must encode again without trapping.
                    _ = parsed.description
                    XCTAssertEqual(parsed.serverPublicKey.rawValue.count, 32)
                }
            }
        }
        XCTAssertLessThan(accepted, runs)
        // Fixed edge cases: empty, prefix only, oversized, deep nesting.
        for text in ["", "tc", "tc" + String(repeating: "A", count: 90_001),
                     "tc" + base64URL(Data(repeating: 0x81, count: 1_000)),
                     "tc" + base64URL(Data(repeating: 0x9a, count: 64) + Data([0xff, 0xff, 0xff, 0xff]))] {
            XCTAssertThrowsError(try TailcatAddress(text))
        }
    }

    func testDERPFrameParsersRejectRandomAndMutatedInput() throws {
        let source = Data(repeating: 9, count: 32)
        let valid: [Data] = try [
            DERPFrame.encode(type: 5, payload: source + Data(repeating: 1, count: 148)),
            DERPFrame.encode(type: 6, payload: Data()),
            DERPFrame.encode(type: 0x12, payload: Data(repeating: 4, count: 8)),
            DERPFrame.encode(type: 0x13, payload: Data(repeating: 4, count: 8)),
            DERPFrame.encode(type: 8, payload: source + Data([1])),
            DERPFrame.encode(type: 0x15, payload: Data([0, 0, 0x13, 0x88, 0, 0, 0, 0])),
            DERPFrame.encode(type: 2, payload: Data("DERP🔑".utf8) + source)
        ]
        var frames = 0
        var runs = 0
        for index in Self.inputs() {
            runs += 1
            let stream: Data
            if index % 3 == 0 {
                stream = bytes(Int.random(in: 0...512, using: &random))
            } else {
                let picked = (0..<Int.random(in: 1...4, using: &random)).map { _ in valid.randomElement(using: &random)! }
                stream = mutate(picked.reduce(Data(), +))
            }
            timed("DERP", index) {
                // As the relay connection reads: a header, then that many bytes.
                var rest = stream
                while rest.count >= 5 {
                    guard let header = try? DERPFrame.header(Data(rest.prefix(5))) else { break }
                    rest = Data(rest.dropFirst(5))
                    guard header.length <= rest.count else { break }
                    let payload = Data(rest.prefix(header.length))
                    rest = Data(rest.dropFirst(header.length))
                    frames += 1
                    if let inbound = try? DERPFrame.inbound(type: header.type, payload: payload),
                       case .packet(let packet) = inbound {
                        XCTAssertEqual(packet.source.count, 32)
                        XCTAssertLessThanOrEqual(packet.payload.count, DERPFrame.maximumPacketPayload)
                    }
                }
                _ = try? DERPHandshake.serverKey(greeting: stream)
                let name = String(decoding: stream.prefix(80), as: UTF8.self)
                _ = DERPHandshake.metadataServerKey(commonName: name, serialNumber: Data(stream.prefix(3)))
                _ = DERPHandshake.metadataServerKey(commonName: "derpkey" + name, serialNumber: Data([1]))
            }
        }
        XCTAssertGreaterThan(frames, runs / 2)
    }

    func testDiscoParsersRejectRandomAndMutatedInput() throws {
        let ours = Data(repeating: 0x21, count: 32), theirs = Data(repeating: 0x42, count: 32)
        let theirPublic = try NaClBox.publicKey(for: theirs)
        let endpoints = [DiscoveryEndpoint(host: "192.0.2.7", port: 41641), DiscoveryEndpoint(host: "2001:db8::7", port: 1)]
        let messages: [DiscoveryMessage] = [
            .ping(transaction: Data(repeating: 1, count: 12), nodeKey: Data(repeating: 2, count: 32)),
            .ping(transaction: Data(repeating: 1, count: 12), nodeKey: nil),
            .pong(transaction: Data(repeating: 3, count: 12), observed: endpoints[0]),
            .callMeMaybe(endpoints)
        ]
        let encoded = try messages.map { try $0.encode() }
        let sealed = try messages.map { try Discovery.seal($0, to: try NaClBox.publicKey(for: ours), privateKey: theirs) }
        let transaction = Data(repeating: 5, count: 12)
        var stun = Data([1, 1, 0, 12, 0x21, 0x12, 0xa4, 0x42]) + transaction
        stun += Data([0, 0x20, 0, 8, 0, 1, 0xa1, 0x7b, 0xe1, 0x12, 0xa6, 0x43])
        XCTAssertNoThrow(try STUN.response(stun, transaction: transaction))
        var opened = 0
        var runs = 0
        for index in Self.inputs() {
            runs += 1
            let message = index % 5 == 0 ? bytes(Int.random(in: 0...64, using: &random)) : mutate(encoded.randomElement(using: &random)!)
            let packet = index % 5 == 1 ? bytes(Int.random(in: 0...160, using: &random)) : mutate(sealed.randomElement(using: &random)!)
            let response = mutate(stun)
            timed("disco", index) {
                _ = try? DiscoveryMessage(encoded: message)
                if let (source, _) = try? Discovery.open(packet, privateKey: ours) {
                    // Only an intact box opens, and only from its real sender.
                    XCTAssertEqual(source, theirPublic)
                    opened += 1
                }
                _ = Discovery.sourceKey(packet)
                _ = try? STUN.response(response, transaction: transaction)
                _ = try? DiscoveryEndpoint(wire: Data(message.prefix(18)))
            }
        }
        // Mutations that leave the authenticated box alone (a longer tail of
        // the outer packet changes the box) are rare; none may open as forged.
        XCTAssertLessThan(opened, max(1, runs / 10))
    }

    func testWireGuardRejectsRandomAndMutatedInput() throws {
        let now = Date(timeIntervalSince1970: 1_700_000_000)
        let a = Data(0..<32), b = Data(32..<64), psk = Data(repeating: 0, count: 32)
        func fresh() throws -> WireGuard {
            try WireGuard(privateKey: b, peerPublicKey: TailcatCrypto.publicKey(privateKey: a), presharedKey: psk)
        }
        var initiator = try WireGuard(privateKey: a, peerPublicKey: TailcatCrypto.publicKey(privateKey: b), presharedKey: psk)
        var responder = try fresh()
        let initiation = try initiator.initiate(now: now)
        let response = try XCTUnwrap(responder.receive(initiation, now: now).response)
        let confirmation = try XCTUnwrap(initiator.receive(response, now: now).response)
        _ = try responder.receive(confirmation, now: now)
        var ip = [UInt8](repeating: 0, count: 23)
        ip[0] = 0x45; ip[3] = 23; ip[8] = 64; ip[9] = 17; ip[12] = 100; ip[16] = 100
        let transport = try initiator.encrypt(Data(ip), now: now)
        let samples = [initiation, response, confirmation, transport]
        // A peer that has seen nothing, and both ends of an established session.
        var stranger = try fresh()
        var runs = 0
        for index in Self.inputs() {
            runs += 1
            let input = index % 4 == 0 ? bytes(Int.random(in: 0...256, using: &random)) : mutate(samples.randomElement(using: &random)!)
            timed("WireGuard", index) {
                _ = try? stranger.receive(input, now: now)
                _ = try? responder.receive(input, now: now)
                _ = try? initiator.receive(input, now: now)
            }
            if index % 1_000 == 999 { stranger = try fresh() }
        }
        XCTAssertGreaterThan(runs, 0)
    }
}
