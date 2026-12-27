// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.
//
// The editor's web view on iOS and iPadOS: what a WKWebView leaves to its
// host when the editor is used with a trackpad, a mouse or a hardware
// keyboard.

#if os(iOS)
import UIKit
import UIKit.UIGestureRecognizerSubclass
import WebKit

/// The web view the file viewer and the Git diff host Monaco in on iOS.
///
/// **A click gives it the keyboard.** The keys of a hardware keyboard go to
/// UIKit's first responder. When the web view stops being it (the terminal,
/// the chat's field or another view took the keyboard), WebKit keeps the
/// page's focus on Monaco's hidden textarea on iPad. A finger's tap makes the
/// web view first responder again: WebKit's tap recognizer does it. A
/// trackpad's or a mouse's click does not: it reaches the page as mouse
/// events, and WebKit only takes first responder then for a focus that
/// changes element. Monaco focuses the textarea that already has the focus,
/// so nothing changes and what the user types goes nowhere. That is why a
/// pointer's press in the view makes it first responder, as a tap does.
///
/// **The focus follows the keyboard.** iPadOS has two owners of a hardware
/// keyboard's keys: UIKit's first responder, which gets the text, and the
/// focus system, which moves a highlight with the arrows and acts on Return
/// (the file list's rows, the sessions' sidebar). A text view keeps both in
/// step: it is a focus item, so taking the keyboard takes the focus too. A
/// plain web view is not one: a click in the editor would leave the focus on
/// the file list's row, and the focus system, which sees every press (WebKit
/// hands each one on to the next responder, and UIKit turns it into text only
/// at the end of that chain), would take the arrows and Return for the list.
/// So the editor is a focus item, in a focus group of its own (the arrows have
/// nowhere to take the focus inside it) and with no highlight, and taking the
/// keyboard takes the focus too. The list has its keys back when the user
/// clicks it.
///
/// **Monaco's keyboard button only on the iPad's touch screen.** On iOS,
/// Monaco puts a keyboard button over an editable editor (its
/// `iPadShowKeyboard` contribution, a textarea drawn as a keyboard) for
/// bringing up the on-screen keyboard. With a hardware keyboard connected it
/// is a touch button with nothing to do. On the iPhone it sits over the code
/// of a narrow screen, drawn as a broken block, and a tap on the code brings up
/// the keyboard already (Monaco's tap focuses its textarea). The page's root
/// gets the class `no-keyboard-button` in either case, and the editor's pages
/// hide the button under it.
final class MonacoWebView: WKWebView {
    weak var panelRequest: PanelKeyboardRequest?

    // Monaco creates its input after loading the page. Only focus it if the
    // panel still owns the keyboard when the editor signals readiness.
    var panelFocusScript: String? {
        didSet {
            if panelRequest != nil, holdsFirstResponder, let panelFocusScript {
                evaluateJavaScript(panelFocusScript, completionHandler: nil)
            }
        }
    }

    func takePanelKeyboard() {
        takeKeyboardFocus()
        if let panelFocusScript { evaluateJavaScript(panelFocusScript, completionHandler: nil) }
    }

    override func didMoveToWindow() {
        super.didMoveToWindow()
        deliverPanelKeyboard()
    }

    /// The class the page's root element gets while Monaco's keyboard button has no place.
    static let noKeyboardButtonClass = "no-keyboard-button"

    private let keyboard: HardwareKeyboard
    /// The iPhone: no keyboard button, with or without a hardware keyboard.
    private let isPhone: Bool
    private var keyboardObserver: NSObjectProtocol?
    /// Takes the keyboard on a trackpad's or a mouse's press.
    let pointerPress = PointerPressRecognizer()

    init(frame: CGRect, configuration: WKWebViewConfiguration, keyboard: HardwareKeyboard? = nil,
         isPhone: Bool = UIDevice.current.userInterfaceIdiom == .phone) {
        let keyboard = keyboard ?? .shared
        self.keyboard = keyboard
        self.isPhone = isPhone
        super.init(frame: frame, configuration: configuration)
        focusGroupIdentifier = "koe.editor.\(ObjectIdentifier(self).hashValue)"
        focusEffect = nil
        pointerPress.onPress = { [weak self] in self?.takeKeyboardFocus() }
        addGestureRecognizer(pointerPress)
        applyKeyboardButton()
        keyboardObserver = keyboard.center.addObserver(forName: HardwareKeyboard.didChange, object: keyboard,
                                                       queue: .main) { [weak self] _ in
            MainActor.assumeIsolated { self?.applyKeyboardButton() }
        }
    }

    @available(*, unavailable)
    required init?(coder: NSCoder) {
        fatalError("init(coder:) is not used")
    }

    deinit {
        if let keyboardObserver { keyboard.center.removeObserver(keyboardObserver) }
    }

    /// Whether this web view, or the view WebKit draws and edits the page in,
    /// is the first responder.
    var holdsFirstResponder: Bool {
        func holds(_ view: UIView) -> Bool {
            view.isFirstResponder || view.subviews.contains(where: holds)
        }
        return holds(self)
    }

    /// What a pointer's press does: the keyboard's keys come here, and so
    /// does the focus.
    func takeKeyboardFocus() {
        if !holdsFirstResponder { becomeFirstResponder() }
        guard let window, let focus = UIFocusSystem.focusSystem(for: window),
              focus.focusedItem !== self else { return }
        focus.requestFocusUpdate(to: self)
        focus.updateFocusIfNeeded()
    }

    override var canBecomeFocused: Bool { true }

    /// The state for the page shown now, and for the next one: a user script
    /// marks the root as soon as a page starts, before Monaco draws.
    private func applyKeyboardButton() {
        let hidesButton = isPhone || keyboard.isConnected
        let script = "document.documentElement.classList.toggle('\(Self.noKeyboardButtonClass)', \(hidesButton));"
        let contentController = configuration.userContentController
        contentController.removeAllUserScripts()
        contentController.addUserScript(WKUserScript(source: script, injectionTime: .atDocumentStart,
                                                     forMainFrameOnly: true))
        evaluateJavaScript(script, completionHandler: nil)
    }
}

/// Calls its action when a trackpad's or a mouse's button goes down in its
/// view, and never recognizes: the press goes on to WebKit untouched, and
/// fingers and the Apple Pencil do not reach it.
final class PointerPressRecognizer: UIGestureRecognizer {
    var onPress: (() -> Void)?

    init() {
        super.init(target: nil, action: nil)
        allowedTouchTypes = [NSNumber(value: UITouch.TouchType.indirectPointer.rawValue)]
        cancelsTouchesInView = false
        delaysTouchesBegan = false
        delaysTouchesEnded = false
    }

    override func touchesBegan(_ touches: Set<UITouch>, with event: UIEvent) {
        onPress?()
        state = .failed
    }
}
#endif
