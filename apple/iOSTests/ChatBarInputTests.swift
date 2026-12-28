// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import SwiftUI
import UIKit
import UniformTypeIdentifiers
import XCTest
@testable import iOS

/// The chat bar's field on the iPhone and the iPad (`ChatBarTextView`): a hardware keyboard's Return sends and
/// leaves the keyboard in the field; with Shift it is the text view's, a line break.
@MainActor
final class ChatBarInputTests: XCTestCase {
    func testVoiceKeepsTheSingleLineBarHeight() throws {
        let scene = try XCTUnwrap(UIApplication.shared.connectedScenes.compactMap { $0 as? UIWindowScene }.first)
        let session = UUID()
        let drafts = ChatDrafts<UUID>()
        let video = LiveVideoSourceManager()
        let actions = ChatBarActions(send: { _ in false }, toggleVoice: {}, startVoiceRecording: {}, dispatch: { _ in })
        for floats in [true, false] {
            for size in [UIContentSizeCategory.large, .accessibilityMedium] {
                func height(_ voice: Bool, _ text: String) -> CGFloat {
                    let state = AppState()
                    state.activeSessionId = session
                    state.voiceFSMState = voice ? .listeningReady : .inactive
                    drafts.setDraft(text, for: session)
                    let bar = ChatBar(content: .field, appState: state, session: nil, drafts: drafts,
                                      isConnected: true, actions: actions, floats: floats)
                    let host = UIHostingController(rootView: bar.environment(video))
                    host.traitOverrides.preferredContentSizeCategory = size
                    let window = UIWindow(windowScene: scene)
                    window.frame = CGRect(x: 0, y: 0, width: floats ? 375 : 834, height: 300)
                    host.safeAreaRegions = []
                    window.rootViewController = host
                    window.isHidden = false
                    defer { window.isHidden = true }
                    window.layoutIfNeeded()
                    return host.sizeThatFits(in: window.bounds.size).height
                }
                let voice = height(true, "")
                for draft in ["", "Hello"] {
                    XCTAssertEqual(height(false, draft), voice, "floating: \(floats), size: \(size)")
                }
                XCTAssertGreaterThan(height(false, "Hello\nworld"), voice)
            }
        }
    }

    func testFilesClipboardDistinguishesPhotoFromDocumentIconAndCells() throws {
        let board = UIPasteboard.withUniqueName()
        defer { UIPasteboard.remove(withName: board.name) }
        let icon = UIGraphicsImageRenderer(size: CGSize(width: 8, height: 8)).pngData { _ in }
        let url = FileManager.default.temporaryDirectory.appendingPathComponent("photo.png")
        var item: [String: Any] = [UTType.fileURL.identifier: url.dataRepresentation,
                                   UTType.utf8PlainText.identifier: url.lastPathComponent,
                                   UTType.png.identifier: icon]
        board.items = [item]
        XCTAssertEqual(ChatImagePaste(board), .files([url]))
        item[UTType.fileURL.identifier] = url.deletingPathExtension().appendingPathExtension("pdf").dataRepresentation
        item[UTType.utf8PlainText.identifier] = "photo.pdf"
        board.items = [item]
        XCTAssertEqual(ChatImagePaste(board), .native)
        item[UTType.fileURL.identifier] = nil
        item[UTType.utf8PlainText.identifier] = "A\tB"
        board.items = [item]
        XCTAssertEqual(ChatImagePaste(board), .native)
    }

    func testReturnSendsAndTheFieldKeepsTheKeyboard() throws {
        let (window, field) = Self.fieldInWindow()
        defer { window.isHidden = true }
        var sent = 0
        field.onReturn = { sent += 1 }
        XCTAssertTrue(field.becomeFirstResponder())

        let press = try Self.press(modifiers: [])
        try Self.pressAndRelease(press, into: field)

        XCTAssertEqual(sent, 1, "Return went down once: one message")
        XCTAssertTrue(field.isFirstResponder, "the key going up does not end editing")
    }

    func testShiftReturnIsNotASend() throws {
        let (window, field) = Self.fieldInWindow()
        defer { window.isHidden = true }
        var sent = 0
        field.onReturn = { sent += 1 }
        XCTAssertTrue(field.becomeFirstResponder())

        try Self.pressAndRelease(Self.press(modifiers: .shift), into: field)

        XCTAssertEqual(sent, 0)
        XCTAssertTrue(field.isFirstResponder)
    }

    // MARK: - Helpers

    private static func fieldInWindow() -> (UIWindow, ChatBarTextView.FieldTextView) {
        let window = UIWindow(frame: CGRect(x: 0, y: 0, width: 400, height: 200))
        let controller = UIViewController()
        window.rootViewController = controller
        window.makeKeyAndVisible()
        let field = ChatBarTextView.FieldTextView(frame: CGRect(x: 0, y: 0, width: 300, height: 40))
        controller.view.addSubview(field)
        field.text = "hola"
        return (window, field)
    }

    /// One key press of Return going down, then up. UIKit makes no key press for a test: the key is UIKit's
    /// own `UIKey`, given its code and modifiers.
    private static func pressAndRelease(_ press: FakePress, into field: UITextView) throws {
        let event = try XCTUnwrap((NSClassFromString("UIPressesEvent") as? NSObject.Type)?.init() as? UIPressesEvent)
        press.fakePhase = .began
        field.pressesBegan([press], with: event)
        press.fakePhase = .ended
        field.pressesEnded([press], with: event)
        settle()
    }

    private static func press(modifiers: UIKeyModifierFlags) throws -> FakePress {
        let keyClass = try XCTUnwrap(NSClassFromString("UIKey") as? NSObject.Type)
        let key = keyClass.init()
        key.setValue(UIKeyboardHIDUsage.keyboardReturnOrEnter.rawValue, forKey: "_keyCode")
        key.setValue(modifiers.rawValue, forKey: "_modifierFlags")
        key.setValue("\r", forKey: "_modifiedInput")
        key.setValue("\r", forKey: "_unmodifiedInput")
        return FakePress(key: try XCTUnwrap(key as? UIKey))
    }

    private final class FakePress: UIPress {
        let fakeKey: UIKey
        var fakePhase: UIPress.Phase = .began
        init(key: UIKey) { fakeKey = key; super.init() }
        override var key: UIKey? { fakeKey }
        override var phase: UIPress.Phase { fakePhase }
    }

    private static func settle() {
        for _ in 0..<10 { RunLoop.current.run(until: Date().addingTimeInterval(0.02)) }
    }
}
