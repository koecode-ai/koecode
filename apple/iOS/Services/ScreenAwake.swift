// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import SwiftUI
import UIKit.UIGestureRecognizerSubclass

enum ScreenDuration: Int, CaseIterable {
    case system = 0, two = 2, five = 5, ten = 10, fifteen = 15, thirty = 30, always = -1
    static let key = "keepScreenMinutes"

    var label: String {
        switch self {
        case .system: L10n.keepScreenSystem
        case .always: L10n.always
        default: L10n.keepScreenMinutes(count: rawValue)
        }
    }
}

struct ScreenDurationPicker: View {
    @AppStorage(ScreenDuration.key) private var duration = ScreenDuration.system

    var body: some View {
        HStack {
            VStack(alignment: .leading) {
                Text(L10n.keepScreenOn)
                Text(L10n.keepScreenHelp).font(.caption).foregroundStyle(.secondary)
                    .fixedSize(horizontal: false, vertical: true)
            }
            Spacer(minLength: 4)
            Picker(L10n.keepScreenOn, selection: $duration) {
                ForEach(ScreenDuration.allCases, id: \.self) { Text($0.label).tag($0) }
            }
            .labelsHidden().pickerStyle(.menu).fixedSize()
        }
    }
}

struct ScreenDeadline {
    let now: () -> ContinuousClock.Instant
    private var lastInput: ContinuousClock.Instant

    init(now: @escaping () -> ContinuousClock.Instant = { .now }) {
        self.now = now
        lastInput = now()
    }

    mutating func input() { lastInput = now() }

    func remaining(_ choice: ScreenDuration, active: Bool) -> Duration {
        guard active, choice != .system else { return .zero }
        if choice == .always { return .seconds(Int64.max) }
        return max(.zero, now().duration(to: lastInput + .seconds(choice.rawValue * 60)))
    }
}

// App-level scenePhase aggregates interactive windows, including iPad extended displays.
@MainActor
final class ScreenAwake: NSObject {
    static let shared = ScreenAwake()
    private var deadline = ScreenDeadline()
    private var choice = ScreenDuration.system
    private var active = false
    private var requested = false
    private var wakeup: Task<Void, Never>?

    func update(_ duration: ScreenDuration, active: Bool) {
        self.active = active
        if choice != duration {
            choice = duration
            HardwareKeyboard.shared.onKeyDown = duration.rawValue > 0 ? { [weak self] in self?.input() } : nil
            deadline.input()
        }
        for case let scene as UIWindowScene in UIApplication.shared.connectedScenes where scene.session.role == .windowApplication {
            for window in scene.windows { observe(window) }
        }
        refresh()
    }

    override init() {
        super.init()
        // Software keyboards edit the responder without sending a physical press.
        for name in [UITextField.textDidChangeNotification, UITextView.textDidChangeNotification] {
            NotificationCenter.default.addObserver(self, selector: #selector(edited), name: name, object: nil)
        }
        NotificationCenter.default.addObserver(self, selector: #selector(windowShown),
            name: UIWindow.didBecomeVisibleNotification, object: nil)
    }

    @objc private func edited(_ note: Notification) {
        if choice.rawValue > 0, let view = note.object as? UIView, view.isFirstResponder {
            input()
        }
    }

    @objc private func windowShown(_ note: Notification) {
        if let window = note.object as? UIWindow, window.windowScene?.session.role == .windowApplication {
            observe(window)
        }
    }

    private func observe(_ window: UIWindow) {
        let existing = window.gestureRecognizers?.first { $0 is InputObserver }
        if choice.rawValue > 0 {
            if existing == nil {
                let observer = InputObserver(target: nil, action: nil)
                observer.delaysTouchesEnded = false
                observer.cancelsTouchesInView = false
                window.addGestureRecognizer(observer)
            }
        } else if let existing {
            window.removeGestureRecognizer(existing)
        }
    }

    func input() {
        guard active else { return }
        deadline.input()
        // An existing wakeup will recheck the deadline after a drag or typing burst.
        if wakeup == nil { refresh() }
    }

    private func refresh() {
        wakeup?.cancel()
        wakeup = nil
        let remaining = deadline.remaining(choice, active: active)
        let app = UIApplication.shared
        if remaining > .zero {
            if !app.isIdleTimerDisabled {
                app.isIdleTimerDisabled = true
                requested = true
            }
            if choice != .always {
                wakeup = Task {
                    do { try await Task.sleep(for: remaining) } catch { return }
                    refresh()
                }
            }
        } else if requested {
            app.isIdleTimerDisabled = false
            requested = false
        }
    }
}

// Observe without ever recognizing, delaying or cancelling a control's input.
private final class InputObserver: UIGestureRecognizer {
    override func canPrevent(_ other: UIGestureRecognizer) -> Bool { false }
    override func canBePrevented(by other: UIGestureRecognizer) -> Bool { false }
    override func touchesBegan(_ touches: Set<UITouch>, with event: UIEvent) { ScreenAwake.shared.input() }
    override func touchesMoved(_ touches: Set<UITouch>, with event: UIEvent) { ScreenAwake.shared.input() }
    override func touchesEnded(_ touches: Set<UITouch>, with event: UIEvent) {
        ScreenAwake.shared.input()
        state = .failed
    }
}
