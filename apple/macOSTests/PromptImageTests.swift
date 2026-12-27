// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import AppKit
import SwiftUI
import CoreGraphics
import Foundation
import ImageIO
import KoeWire
import UniformTypeIdentifiers
import XCTest
@testable import KoeCode

/// Images for a test: a whole iPhone screen, of noise (the worst case: it does not compress)
/// or of smooth colour (as most pages are).
enum PromptImageFixture {
    static func noise(width: Int, height: Int) -> CGImage {
        var generator = SystemRandomNumberGenerator()
        var bytes = [UInt8](repeating: 255, count: width * height * 4)
        for i in bytes.indices where i % 4 != 3 { bytes[i] = UInt8.random(in: 0...255, using: &generator) }
        return image(bytes, width: width, height: height)
    }

    static func gradient(width: Int, height: Int) -> CGImage {
        var bytes = [UInt8](repeating: 255, count: width * height * 4)
        for y in 0..<height {
            for x in 0..<width {
                let i = (y * width + x) * 4
                bytes[i] = UInt8(x * 255 / width)
                bytes[i + 1] = UInt8(y * 255 / height)
                bytes[i + 2] = 200
            }
        }
        return image(bytes, width: width, height: height)
    }

    static func png(_ image: CGImage) -> Data {
        let data = NSMutableData()
        let destination = CGImageDestinationCreateWithData(data, UTType.png.identifier as CFString, 1, nil)!
        CGImageDestinationAddImage(destination, image, nil)
        CGImageDestinationFinalize(destination)
        return data as Data
    }

    static func size(of data: Data) -> CGSize? {
        guard let source = CGImageSourceCreateWithData(data as CFData, nil),
              let image = CGImageSourceCreateImageAtIndex(source, 0, nil) else { return nil }
        return CGSize(width: image.width, height: image.height)
    }

    private static func image(_ bytes: [UInt8], width: Int, height: Int) -> CGImage {
        let provider = CGDataProvider(data: Data(bytes) as CFData)!
        return CGImage(width: width, height: height, bitsPerComponent: 8, bitsPerPixel: 32, bytesPerRow: width * 4,
                       space: CGColorSpace(name: CGColorSpace.sRGB)!,
                       bitmapInfo: CGBitmapInfo(rawValue: CGImageAlphaInfo.noneSkipLast.rawValue),
                       provider: provider, decode: nil, shouldInterpolate: false, intent: .defaultIntent)!
    }
}

/// The web preview's annotated screenshot and `webview.screenshot`: an iPhone screen (1206×2622)
/// as PNG does not fit a KoeWire frame, so the image is encoded within the frame's budget in
/// one place (`PromptImageEncoding`), and goes with the prompt (`session.send.images`).
@MainActor
final class PromptImageTests: XCTestCase {
    private let maxFrameBytes = 1 << 20

    /// What failed before: the whole screen as PNG is larger than a frame.
    func testAScreenAsPNGDoesNotFitAFrame() {
        let png = PromptImageFixture.png(PromptImageFixture.noise(width: 1206, height: 2622))
        XCTAssertGreaterThan(png.count, maxFrameBytes)
    }

    /// The worst screen still fits: a `session.send` with it encodes within a frame.
    func testAnEncodedScreenFitsAFrameWithItsPrompt() throws {
        let image = try XCTUnwrap(PromptImageEncoding.encode(PromptImageFixture.noise(width: 1206, height: 2622)))
        XCTAssertEqual(image.mimeType, "image/jpeg")
        XCTAssertLessThanOrEqual(image.data.count, PromptImageEncoding.budget)
        let params = SessionSendParams(sessionID: "s", messageID: "m", text: String(repeating: "texto ", count: 2000),
                                       images: [image])
        guard case .map(let map) = params.toValue() else { return XCTFail("params are a map") }
        let frame = Frame(RPC(id: "c1", method: RPCMethods.SessionSend.name, params: map)).encode()
        XCTAssertLessThanOrEqual(frame.count, maxFrameBytes)
        XCTAssertLessThanOrEqual(image.data.count * 4 / 3 + 64 * 1024, maxFrameBytes, "as base64 in JSON too")
    }

    func testHEICBecomesAnOrientedJPEGWithoutGPS() throws {
        let data = NSMutableData()
        let writer = try XCTUnwrap(CGImageDestinationCreateWithData(data, UTType.heic.identifier as CFString, 1, nil))
        let gps: [CFString: Any] = [kCGImagePropertyGPSLatitude: 30, kCGImagePropertyGPSLatitudeRef: "N",
                                    kCGImagePropertyGPSLongitude: 10, kCGImagePropertyGPSLongitudeRef: "E"]
        CGImageDestinationAddImage(writer, PromptImageFixture.gradient(width: 640, height: 480),
                                   [kCGImagePropertyGPSDictionary: gps] as CFDictionary)
        XCTAssertTrue(CGImageDestinationFinalize(writer))
        let pixels = try XCTUnwrap(PromptImageEncoding.decode(data as Data))
        let photo = try XCTUnwrap(PromptImageEncoding.encode(pixels))
        XCTAssertEqual(photo.mimeType, "image/jpeg")
        let source = try XCTUnwrap(CGImageSourceCreateWithData(photo.data as CFData, nil))
        let properties = try XCTUnwrap(CGImageSourceCopyPropertiesAtIndex(source, 0, nil) as? [CFString: Any])
        XCTAssertNil(properties[kCGImagePropertyGPSDictionary])
    }

    func testWholeFrameIncludesTextAndOrderedAttachments() throws {
        let photo = try XCTUnwrap(PromptImageEncoding.encode(PromptImageFixture.gradient(width: 640, height: 480)))
        var params = SessionSendParams(sessionID: "s", messageID: "m", text: "")
        XCTAssertEqual(PromptImageEncoding.prepare([photo, photo], params: params, limit: maxFrameBytes), [photo, photo])
        params.text = String(repeating: "x", count: 4096)
        XCTAssertNil(PromptImageEncoding.prepare([photo], params: params, limit: 4096))
    }

    func testReducedTransparentImageKeepsWhiteBackground() throws {
        let space = CGColorSpaceCreateDeviceRGB()
        let canvas = try XCTUnwrap(CGContext(data: nil, width: 900, height: 900, bitsPerComponent: 8,
                                             bytesPerRow: 0, space: space,
                                             bitmapInfo: CGImageAlphaInfo.premultipliedLast.rawValue))
        canvas.clear(CGRect(x: 0, y: 0, width: 900, height: 900))
        let source = try XCTUnwrap(canvas.makeImage())
        let png = PromptImageFixture.png(source)
        let pixels = try XCTUnwrap(PromptImageEncoding.decode(png))
        let photo = try XCTUnwrap(PromptImageEncoding.encode(pixels, budget: 6000))
        let result = try XCTUnwrap(PromptImageEncoding.decode(photo.data))
        XCTAssertLessThan(result.width, 900)
        canvas.draw(result, in: CGRect(x: 0, y: 0, width: 900, height: 900))
        XCTAssertGreaterThan(try XCTUnwrap(canvas.data).load(as: UInt8.self), 240)
    }

    /// A page as most are keeps its resolution: only what does not fit is made smaller.
    func testAnOrdinaryScreenKeepsItsSize() throws {
        let image = try XCTUnwrap(PromptImageEncoding.encode(PromptImageFixture.gradient(width: 1206, height: 2622)))
        XCTAssertEqual(PromptImageFixture.size(of: image.data), CGSize(width: 1206, height: 2622))
    }
}

/// The prompt that takes the annotation, from the iPhone or the iPad (`HostSessionFeed`), over
/// the in-memory engine.
@MainActor
final class PromptImagesFeedTests: XCTestCase {
    private let s = UUID()
    private var engine: FakeEngine!
    private var client: EngineClient!
    private var state: AppState!
    private var feed: HostSessionFeed!
    private let image = PromptImage(data: Data([0xFF, 0xD8, 0xFF, 0x00]), mimeType: "image/jpeg")

    private func connect() async throws {
        engine = FakeEngine()
        engine.rpcResponder = { rpc in
            guard rpc.method == RPCMethods.SessionSend.name,
                  case .string(let messageId)? = rpc.params?["message_id"] else { return RPCResult(id: rpc.id, result: [:]) }
            return RPCResult(id: rpc.id, RPCMethods.SessionSend.self, result: SessionSendResult(itemID: messageId))
        }
        engine.resyncResponder = { resync in [Frame(ResyncComplete(lastSeq: resync.lastSeq, replayed: 0, gap: false))] }
        client = EngineClient(configuration: engine.configuration())
        let connected = await client.connect()
        XCTAssertTrue(connected.isConnected, "\(connected)")
        state = AppState()
        state.upsertSession(SessionSnapshot(id: s))
        state.activeSessionId = s
        feed = HostSessionFeed(client: client)
        feed.appState = state
        feed.start()
        try await waitUntil(3, "the feed takes the connection") { self.feed.isAuthenticated }
    }

    override func tearDown() async throws {
        feed?.stop()
        await client?.disconnect()
        client = nil
        engine = nil
        feed = nil
        try await super.tearDown()
    }

    private func sentParams() throws -> [SessionSendParams] {
        try engine.transports.flatMap(\.sentFrames).compactMap { frame in
            guard case .rpc(let rpc) = frame.message, rpc.method == RPCMethods.SessionSend.name else { return nil }
            return try SessionSendParams(value: .map(rpc.params ?? [:]))
        }
    }

    func testOfflinePhotoWaitsForRunningSessionAndUsesOriginalID() async throws {
        engine = FakeEngine()
        let wire = EngineID.wire(s)
        engine.rpcResponder = { [weak engine] rpc in
            if rpc.method == RPCMethods.SessionList.name {
                let started = engine?.transports.flatMap(\.sentFrames).contains {
                    if case .rpc(let call) = $0.message { return call.method == RPCMethods.SessionStart.name }
                    return false
                } == true
                var session = KoeWire.Session(id: wire, rev: 1, name: "demo", kind: .agent, path: "/", fullPath: "/",
                                              sortOrder: 0, isOrchestrator: false, status: started ? .running : .stopped,
                                              activity: .idle, activeSubagentIDs: [], holdingPeerMessage: false)
                if started { session.imageInput = true }
                return RPCResult(id: rpc.id, RPCMethods.SessionList.self, asOfSeq: 1, result: .init(sessions: [session]))
            }
            if rpc.method == RPCMethods.SessionSend.name, case .string(let id)? = rpc.params?["message_id"] {
                return RPCResult(id: rpc.id, RPCMethods.SessionSend.self, result: .init(itemID: id))
            }
            return RPCResult(id: rpc.id, result: [:])
        }
        client = EngineClient(configuration: engine.configuration())
        state = AppState()
        state.upsertSession(SessionSnapshot(id: s))
        feed = HostSessionFeed(client: client)
        feed.appState = state
        let id = try XCTUnwrap(feed.sendPrompt("", to: s, isVoice: false, images: [image]))
        let next = try XCTUnwrap(feed.sendPrompt("after", to: s, isVoice: false))
        feed.start()
        _ = await client.connect()
        try await waitUntil(4, "queued upload") { (try? self.sentParams().count) == 2 }
        XCTAssertEqual(try sentParams().map(\.messageID), [id, next])
        XCTAssertEqual(state.messages(for: s).filter { $0.type == .user }.map(\.id), [id, next])
    }

    func testBlockedDictationStaysAlongsideTypedText() async throws {
        try await connect()
        let session = state.observedSession(for: s)
        let drafts = ChatDrafts<UUID>()
        drafts.setDraft("typed", for: s)
        session.imageFeed = feed
        session.imageInput = false
        session.imageDraft.images = [ChatAttachment(image: image)]
        await session.imageDraft.submit("spoken", session: session, isVoice: true, drafts: drafts)
        XCTAssertEqual(drafts.draft(for: s), "typed\nspoken")
        XCTAssertNotNil(session.imageDraft.problem)
        XCTAssertTrue(try sentParams().isEmpty)
    }

    func testBusyDictationAndEmptyAnnotation() async throws {
        try await connect()
        let session = state.observedSession(for: s)
        let drafts = ChatDrafts<UUID>()
        let editor = AnnotationService()
        editor.state = state
        editor.open(snapshot: NSImage(size: .init(width: 8, height: 8)))
        editor.drawingPresent = { false }
        let dispatcher = ActionDispatcher(state: state)
        let draft = session.imageDraft
        XCTAssertFalse(draft.handleDictation("plain", session: session, isVoice: true, drafts: drafts,
                                              annotation: editor, dispatcher: dispatcher))
        draft.busy = true
        XCTAssertTrue(draft.handleDictation("keep", session: session, isVoice: true, drafts: drafts,
                                             annotation: editor, dispatcher: dispatcher))
        try await waitUntil(2, "dictation restored") { drafts.draft(for: self.s) == "keep" }
        XCTAssertEqual(draft.problem, L10n.chatImageBusy)
    }

    func testTypedVoicePromptKeepsSubsequentKeystrokes() async throws {
        try await connect()
        let session = state.observedSession(for: s)
        let drafts = ChatDrafts<UUID>()
        session.imageFeed = feed
        session.imageInput = true
        session.imageDraft.images = [ChatAttachment(image: image)]
        drafts.setDraft("firstsecond", for: s)
        let sent = await session.imageDraft.submit("first", session: session, isVoice: true, drafts: drafts,
                                                   dictated: false, originalText: "first")
        XCTAssertTrue(sent)
        XCTAssertEqual(drafts.draft(for: s), "second")
        try await waitUntil(3, "typed voice prompt") { (try? self.sentParams().count) == 1 }
        XCTAssertNotNil(try sentParams().first?.voice)
    }

    func testHistoryRetiresUntouchedRestorationAndNeverDuplicatesRow() async throws {
        try await connect()
        let session = state.observedSession(for: s)
        let drafts = ChatDrafts<UUID>()
        session.imageFeed = feed
        session.imageInput = true
        session.imageDraft.images = [ChatAttachment(image: image)]
        await session.imageDraft.submit("photo", session: session, isVoice: false, drafts: drafts)
        let id = try XCTUnwrap(state.messages(for: s).first?.id)
        let entry = PromptOutbox().entry("photo", messageId: id, sessionId: s, isVoice: false, images: [image])
        XCTAssertTrue(session.imageDraft.restore(entry))
        let item = ChatItem(id: id, sessionID: EngineID.wire(s), rev: 1, ts: 1, kind: .user,
                            user: ChatUser(text: "photo", voice: false, delivery: .delivered))
        var translator = EngineSessionTranslator(appSessionId: s)
        HostSessionFeed.applyHistory([item], replaces: true, to: state, sessionId: s, translator: &translator)
        XCTAssertEqual(drafts.draft(for: s), "")
        XCTAssertTrue(session.imageDraft.images.isEmpty)
        feed.sendPrompt("photo", to: s, isVoice: false, images: [image], messageId: id)
        XCTAssertEqual(state.messages(for: s).filter { $0.id == id }.count, 1)
        XCTAssertTrue(session.imageDraft.restore(entry))
        drafts.setDraft("new", for: s)
        session.imageDraft.confirm(id)
        XCTAssertEqual(drafts.draft(for: s), "new")
        XCTAssertEqual(session.imageDraft.images.map(\.image), [image])
    }

    func testChatImageFitsBothAxesAndEnlargesSmallImages() {
        let bounds = CGSize(width: 960, height: 720)
        for (width, height) in [(1600, 900), (390, 844), (96, 64)] {
            let input = CGSize(width: width, height: height)
            let fit = ImagePreviewView.fittedSize(input, in: bounds)
            XCTAssertEqual(fit.width / fit.height, input.width / input.height, accuracy: 0.001)
            XCTAssertEqual(max(fit.width / bounds.width, fit.height / bounds.height), 1, accuracy: 0.001)
        }
    }

    func testPreviewCloseKeepsDraftAndRemoveUsesAttachmentIdentity() {
        let draft = ChatImageDraft()
        let photos = [image, image, image].map(ChatAttachment.init)
        draft.images = photos
        var presented = true
        let photo = ChatPhoto(data: image.data, showing: Binding(get: { presented }, set: { presented = $0 }),
                              attachment: .init(draft: draft, id: photos[1].id, position: 2))
        photo.close()
        XCTAssertFalse(presented)
        XCTAssertEqual(draft.images, photos)
        presented = true
        draft.remove(photos[0].id)
        photo.close(removing: true)
        XCTAssertFalse(presented)
        XCTAssertEqual(draft.images, [photos[2]])
    }

    func testDraftPhotoHitsFollowScrollingAndLeaveGapsOpen() {
        let bounds = CGRect(x: 0, y: 0, width: 180, height: 68)
        let hits = DraftPhotoTargets(count: 2, offset: 20).path(in: bounds)
        XCTAssertTrue(hits.contains(CGPoint(x: 12, y: 32)))
        XCTAssertFalse(hits.contains(CGPoint(x: 40, y: 32)))
        XCTAssertTrue(hits.contains(CGPoint(x: 48, y: 32)))
        XCTAssertFalse(hits.contains(CGPoint(x: 110, y: 32)))
    }

    func testMountedImages() async throws {
        try await connect()
        let session = state.observedSession(for: s)
        session.imageFeed = feed
        session.imageInput = true
        let draft = session.imageDraft
        let bar = ChatBar(content: .field, appState: state, session: session, drafts: ChatDrafts<UUID>(),
                          isConnected: true, actions: ChatBarActions(send: { _ in true }, toggleVoice: {}, dispatch: { _ in }))
        let composer = NSHostingView(rootView: bar.frame(width: 400))
        let emptyHeight = composer.fittingSize.height
        draft.images = [image, image].map(ChatAttachment.init)
        composer.layoutSubtreeIfNeeded()
        XCTAssertEqual(composer.fittingSize.height, emptyHeight)
        let host = NSHostingView(rootView: HStack { chatImageRows(draft) })
        host.frame = NSRect(x: 0, y: 0, width: 240, height: 64)
        defer { host.layoutSubtreeIfNeeded() }

        // SwiftUI can still request the previous generation's last row during removal.
        for _ in 0..<2 {
            host.layoutSubtreeIfNeeded()
            let rows = chatImageRows(draft)
            let last = try XCTUnwrap(rows.data.last)
            let first = try XCTUnwrap(draft.images.first)
            draft.remove(first.id)
            if rows.data.count == 2 {
                XCTAssertNotEqual(first.id, last.element.id)
                XCTAssertEqual(draft.images, [last.element])
                draft.remove(first.id)
                XCTAssertEqual(draft.images, [last.element])
            }
            _ = rows.content(last)
        }
        XCTAssertTrue(draft.images.isEmpty)
        draft.images = [ChatAttachment(image: image)]
        host.layoutSubtreeIfNeeded()
        let rows = chatImageRows(draft)
        let last = try XCTUnwrap(rows.data.last)
        await draft.submit("", session: session, isVoice: false, drafts: ChatDrafts<UUID>())
        XCTAssertTrue(draft.images.isEmpty)
        _ = rows.content(last)
    }

    func testDraftSurvivesChannelLossAndSendsAfterReconnect() async throws {
        try await connect()
        let session = state.observedSession(for: s)
        let drafts = ChatDrafts<UUID>()
        session.imageFeed = feed
        session.imageInput = true
        session.imageDraft.images = [ChatAttachment(image: image)]
        session.imageInput = false
        await session.imageDraft.submit("", session: session, isVoice: false, drafts: drafts)
        XCTAssertTrue(try sentParams().isEmpty)
        XCTAssertEqual(state.observedSession(for: s).imageDraft.images.map(\.image), [image])
        XCTAssertTrue(state.observedSession(for: UUID()).imageDraft.images.isEmpty)
        session.imageInput = true
        await session.imageDraft.submit("", session: session, isVoice: false, drafts: drafts)
        try await waitUntil(3, "image prompt") { (try? self.sentParams().count) == 1 }
        XCTAssertTrue(session.imageDraft.images.isEmpty)
    }

    func testCacheEvictsLeastRecentlyViewedByByteCost() {
        var cache = ChatImageCache<String>(limit: 5000)
        let small = ChatImageResult(data: Data(count: 1500), expired: false)
        cache.store(small, for: "first")
        cache.store(small, for: "second")
        XCTAssertEqual(cache.read("first"), small)
        cache.store(ChatImageResult(data: Data(count: 3200), expired: false), for: "large")
        XCTAssertNil(cache.read("second"))
        XCTAssertEqual(cache.read("first"), small)
        XCTAssertNotNil(cache.read("large"))
    }

    func testConcurrentReadersShareOneDownloadAndCacheExpiry() async throws {
        try await connect()
        engine.rpcResponder = { rpc in
            RPCResult(id: rpc.id, RPCMethods.ChatImage.self, result: ChatImageResult(data: Data(), expired: true))
        }
        let first = Task { try await self.feed.image("photo", in: self.s) }
        let second = try await feed.image("photo", in: s)
        let result = try await first.value
        XCTAssertTrue(result.expired && second.expired)
        _ = try await feed.image("photo", in: s)
        let calls = engine.transports.flatMap(\.sentFrames).filter {
            if case .rpc(let rpc) = $0.message { return rpc.method == RPCMethods.ChatImage.name }
            return false
        }
        XCTAssertEqual(calls.count, 1)
    }

    func testHistoryKeepsOrderedReferencesWithoutText() throws {
        let images = ["a", "b"].map { ChatImage(id: $0, mimeType: "image/png", size: 15) }
        let item = ChatItem(id: "m", sessionID: "s", rev: 1, ts: 1, kind: .user,
                            user: ChatUser(text: "", voice: false, delivery: .discarded, images: images))
        let row = try XCTUnwrap(HostSessionFeed.message(for: item))
        XCTAssertEqual(row.imageIDs, ["a", "b"])
        XCTAssertEqual(row.status, .cancelled)
    }

    func testImageOnlyPromptKeepsItsIdentifier() async throws {
        try await connect()
        let id = try XCTUnwrap(feed.sendPrompt("", isVoice: false, images: [image]))
        try await waitUntil(3, "image prompt") { (try? self.sentParams().count) == 1 }
        XCTAssertEqual(try sentParams().first?.messageID, id)
        XCTAssertEqual(try sentParams().first?.images, [image])
    }

    /// The annotation goes with the prompt, as bytes.
    func testThePromptCarriesTheImage() async throws {
        try await connect()
        let messageId = try XCTUnwrap(feed.sendPrompt("mira esto", isVoice: false, images: [image]))
        try await waitUntil(3, "session.send") { try self.sentParams().count == 1 }
        let sent = try sentParams()[0]
        XCTAssertEqual(sent.messageID, messageId)
        XCTAssertEqual(sent.images, [image])
    }
}
