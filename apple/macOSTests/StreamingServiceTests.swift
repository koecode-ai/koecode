// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import XCTest
@testable import KoeCode

/// The streaming services: their keys go only to the server they were entered for, and the list keeps
/// what each device did to it.
@MainActor
final class StreamingServiceTests: XCTestCase {
    private let twitch = StreamingService(name: "Twitch", url: "rtmp://live.twitch.tv/app")

    private func moved(_ service: StreamingService, to url: String) -> StreamingService {
        StreamingService(id: service.id, name: service.name, url: url)
    }

    // MARK: Keys

    func testAKeyIsNotGivenToAnotherServer() {
        let keys = StreamKeys(items: MemoryItems())
        XCTAssertTrue(keys.save("secret", for: twitch))
        let elsewhere = moved(twitch, to: "rtmp://other.example/app")
        XCTAssertEqual(keys.key(for: elsewhere), .missing)
        XCTAssertEqual(keys.key(for: twitch), .found("secret"), "the change undone, the key is still there")

        XCTAssertTrue(keys.save("new", for: elsewhere))
        XCTAssertEqual(keys.key(for: elsewhere), .found("new"))
        XCTAssertEqual(keys.key(for: twitch), .missing)
    }

    func testAKeySavedAloneKeepsWorkingAndTakesItsServerBeforeTheListChanges() {
        let items = MemoryItems()
        items.write(Data("secret".utf8), item: twitch.id.uuidString)
        let keys = StreamKeys(items: items)
        XCTAssertEqual(keys.key(for: twitch), .found("secret"))

        XCTAssertTrue(keys.bindKeysSavedAlone(to: [twitch, StreamingService(name: "No key", url: "rtmp://b")]))
        XCTAssertEqual(keys.key(for: twitch), .found("secret"))
        XCTAssertEqual(keys.key(for: moved(twitch, to: "rtmp://other.example/app")), .missing)
    }

    func testChangingTheServerInTheFormDoesNotTakeAKeySavedAloneThere() {
        let items = MemoryItems()
        items.write(Data("secret".utf8), item: twitch.id.uuidString)
        let keys = StreamKeys(items: items)
        let elsewhere = moved(twitch, to: "rtmp://other.example/app")
        XCTAssertTrue(keys.save(nil, changing: twitch, to: elsewhere))
        XCTAssertEqual(keys.key(for: elsewhere), .missing)
        XCTAssertEqual(keys.key(for: twitch), .found("secret"))

        XCTAssertTrue(keys.save("new", changing: twitch, to: elsewhere))
        XCTAssertEqual(keys.key(for: elsewhere), .found("new"))

        let closed = StreamKeys(items: ClosedItems())
        XCTAssertFalse(closed.save(nil, changing: twitch, to: elsewhere), "it is not known whose the key is")
        XCTAssertTrue(closed.save(nil, changing: twitch, to: twitch), "only the name changed")
    }

    func testASlashAtTheEndIsTheSameServer() {
        let keys = StreamKeys(items: MemoryItems())
        XCTAssertTrue(keys.save("secret", for: twitch))
        XCTAssertEqual(keys.key(for: moved(twitch, to: twitch.url + "/")), .found("secret"))
        XCTAssertEqual(keys.key(for: moved(twitch, to: twitch.url + "2")), .missing)
    }

    func testAKeychainThatDoesNotAnswerIsNotAMissingKey() {
        let keys = StreamKeys(items: ClosedItems())
        XCTAssertEqual(keys.key(for: twitch), .unreadable)
        XCTAssertFalse(keys.save("secret", for: twitch))
        XCTAssertFalse(keys.bindKeysSavedAlone(to: [twitch]))
    }

    func testAnEmptyKeyDeletesIt() {
        let items = MemoryItems()
        let keys = StreamKeys(items: items)
        XCTAssertTrue(keys.save("secret", for: twitch))
        XCTAssertTrue(keys.save("", for: twitch))
        XCTAssertEqual(items.itemNames, [])
    }

    /// The system's field gives the same text again when it takes the keyboard.
    func testTheTextTheFieldAlreadyHadIsNoNewKey() {
        var field = StreamKeyField(saved: "secret")
        field.give("secret", isOfServer: true)
        XCTAssertNil(field.typed)
        field.give("", isOfServer: false)
        XCTAssertNil(field.typed, "the server changed: the saved key is still of the other one")
        field.give("new", isOfServer: false)
        XCTAssertEqual(field.typed, "new")
        field.give("", isOfServer: false)
        XCTAssertEqual(field.typed, "", "emptied by the user")
    }

    // MARK: The list on two devices

    private func merge(base: [StreamingService], mine: [StreamingService], theirs: [StreamingService]) throws -> [StreamingService] {
        func values(_ list: [StreamingService]) throws -> SettingsReplica.Values {
            if list.isEmpty { return [:] }
            let json = String(decoding: try JSONEncoder().encode(list), as: UTF8.self)
            return [SettingsReplica.servicesKey: try JSONEncoder().encode(json)]
        }
        let replica = SettingsReplica(local: try values(mine), owner: "A", baseline: try values(base))
        let merged = try XCTUnwrap(replica.merged(with: try values(theirs), account: "A"))
        guard let value = merged[SettingsReplica.servicesKey] else { return [] }
        return try JSONDecoder().decode([StreamingService].self, from: Data(JSONDecoder().decode(String.self, from: value).utf8))
    }

    func testWhatEachDeviceDidStays() throws {
        let a = StreamingService(name: "a", url: "rtmp://a"), b = StreamingService(name: "b", url: "rtmp://b")
        let c = StreamingService(name: "c", url: "rtmp://c"), d = StreamingService(name: "d", url: "rtmp://d")
        XCTAssertEqual(try merge(base: [], mine: [a], theirs: [b]), [b, a], "both added")
        XCTAssertEqual(try merge(base: [a, b], mine: [b, c], theirs: [a, b, d]), [b, d, c], "one deleted here, two added")
        XCTAssertEqual(try merge(base: [a, b], mine: [a, b, c], theirs: [b]), [b, c], "one deleted there")
        XCTAssertEqual(try merge(base: [a, b], mine: [moved(a, to: "rtmp://mine"), b], theirs: [a, moved(b, to: "rtmp://theirs")]),
                       [moved(a, to: "rtmp://mine"), moved(b, to: "rtmp://theirs")], "another one changed on each")
        XCTAssertEqual(try merge(base: [a], mine: [moved(a, to: "rtmp://mine")], theirs: [moved(a, to: "rtmp://theirs")]),
                       [moved(a, to: "rtmp://mine")], "the same one: this device's edit")
        XCTAssertEqual(try merge(base: [a], mine: [], theirs: [a]), [])
    }
}

/// A keychain of a locked device.
private final class ClosedItems: SecureItemStore {
    func lookup(_ item: String) -> SecureItemLookup { .unreadable }
    func write(_ data: Data, item: String) -> Bool { false }
    func delete(_ item: String) {}
}
