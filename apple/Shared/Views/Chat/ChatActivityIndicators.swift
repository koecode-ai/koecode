// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.
//
// Core Animation-driven activity indicators for the chat bubbles.

import SwiftUI
import QuartzCore
#if canImport(AppKit)
import AppKit
#else
import UIKit
#endif

// Why platform views and not SwiftUI animations: a `repeatForever`
// animation (the three "thinking" dots) or a `ProgressView` spinner inside
// the chat keeps SwiftUI's display link firing for as long as the agent is
// non-lazy bubble list. On an iPhone, Time Profiler puts that at two thirds
// of the main thread and most of the AsyncRenderer thread. Core Animation
// runs these on the render server: SwiftUI is not involved per frame.

#if canImport(AppKit)
typealias ChatPlatformView = NSView
typealias ChatPlatformColor = NSColor
#else
typealias ChatPlatformView = UIView
typealias ChatPlatformColor = UIColor
#endif

// MARK: - Thinking dots

/// Three dots pulsing in scale and opacity, staggered 0.2 s apart, 26×6 pt.
struct ChatThinkingDotsView {
    static let size = CGSize(width: 26, height: 6)

    private func make() -> ThinkingDotsPlatformView {
        ThinkingDotsPlatformView(frame: CGRect(origin: .zero, size: Self.size))
    }
}

#if canImport(AppKit)
extension ChatThinkingDotsView: NSViewRepresentable {
    func makeNSView(context: Context) -> ThinkingDotsPlatformView { make() }
    func updateNSView(_ nsView: ThinkingDotsPlatformView, context: Context) {}
    func sizeThatFits(_ proposal: ProposedViewSize, nsView: ThinkingDotsPlatformView, context: Context) -> CGSize? { Self.size }
}
#else
extension ChatThinkingDotsView: UIViewRepresentable {
    func makeUIView(context: Context) -> ThinkingDotsPlatformView { make() }
    func updateUIView(_ uiView: ThinkingDotsPlatformView, context: Context) {}
    func sizeThatFits(_ proposal: ProposedViewSize, uiView: ThinkingDotsPlatformView, context: Context) -> CGSize? { Self.size }
}
#endif

final class ThinkingDotsPlatformView: ChatPlatformView {
    private static let dotSize: CGFloat = 6
    private static let spacing: CGFloat = 4
    private static let animationKey = "pulse"

    private var dots: [CAShapeLayer] = []

    override init(frame: CGRect) {
        super.init(frame: frame)
        #if canImport(AppKit)
        wantsLayer = true
        #else
        isUserInteractionEnabled = false
        #endif
        for index in 0..<3 {
            let dot = CAShapeLayer()
            let x = CGFloat(index) * (Self.dotSize + Self.spacing)
            dot.frame = CGRect(x: x, y: 0, width: Self.dotSize, height: Self.dotSize)
            dot.path = CGPath(ellipseIn: CGRect(origin: .zero, size: CGSize(width: Self.dotSize, height: Self.dotSize)), transform: nil)
            hostLayer?.addSublayer(dot)
            dots.append(dot)
        }
        applyColor()
        #if !canImport(AppKit)
        NotificationCenter.default.addObserver(
            self,
            selector: #selector(restartAnimations),
            name: UIApplication.willEnterForegroundNotification,
            object: nil
        )
        registerForTraitChanges(UITraitCollection.systemTraitsAffectingColorAppearance) { (view: ThinkingDotsPlatformView, _) in
            view.applyColor()
        }
        #endif
    }

    required init?(coder: NSCoder) {
        fatalError("init(coder:) is not supported")
    }

    /// `layer` is optional on NSView and not on UIView.
    private var hostLayer: CALayer? { layer }

    private func applyColor() {
        #if canImport(AppKit)
        let color = NSColor.secondaryLabelColor.cgColor
        #else
        let color = UIColor.secondaryLabel.resolvedColor(with: traitCollection).cgColor
        #endif
        dots.forEach { $0.fillColor = color }
    }

    /// Layer animations are dropped when the view leaves the window and,
    /// on iOS, when the app goes to the background; re-adding is idempotent.
    @objc private func restartAnimations() {
        guard window != nil else { return }
        for (index, dot) in dots.enumerated() {
            dot.removeAnimation(forKey: Self.animationKey)
            let scale = CABasicAnimation(keyPath: "transform.scale")
            scale.fromValue = 0.6
            scale.toValue = 1.0
            let opacity = CABasicAnimation(keyPath: "opacity")
            opacity.fromValue = 0.4
            opacity.toValue = 1.0
            let group = CAAnimationGroup()
            group.animations = [scale, opacity]
            group.duration = 0.6
            group.autoreverses = true
            group.repeatCount = .infinity
            group.timingFunction = CAMediaTimingFunction(name: .easeInEaseOut)
            group.beginTime = CACurrentMediaTime() + Double(index) * 0.2
            group.isRemovedOnCompletion = false
            dot.add(group, forKey: Self.animationKey)
        }
    }

    #if canImport(AppKit)
    override func viewDidMoveToWindow() {
        super.viewDidMoveToWindow()
        restartAnimations()
    }

    override func viewDidChangeEffectiveAppearance() {
        super.viewDidChangeEffectiveAppearance()
        applyColor()
    }

    override var intrinsicContentSize: NSSize { ChatThinkingDotsView.size }
    #else
    override func didMoveToWindow() {
        super.didMoveToWindow()
        restartAnimations()
    }

    override var intrinsicContentSize: CGSize { ChatThinkingDotsView.size }
    #endif
}

// MARK: - Tool spinner

/// Small indeterminate spinner for a tool call in progress (12×12 pt).
struct ChatToolSpinnerView {
    static let size = CGSize(width: 12, height: 12)
}

#if canImport(AppKit)
extension ChatToolSpinnerView: NSViewRepresentable {
    func makeNSView(context: Context) -> NSProgressIndicator {
        let indicator = NSProgressIndicator()
        indicator.style = .spinning
        indicator.controlSize = .mini
        indicator.isIndeterminate = true
        indicator.isDisplayedWhenStopped = false
        indicator.startAnimation(nil)
        return indicator
    }

    func updateNSView(_ nsView: NSProgressIndicator, context: Context) {}

    func sizeThatFits(_ proposal: ProposedViewSize, nsView: NSProgressIndicator, context: Context) -> CGSize? { Self.size }
}
#else
extension ChatToolSpinnerView: UIViewRepresentable {
    func makeUIView(context: Context) -> UIActivityIndicatorView {
        let indicator = UIActivityIndicatorView(style: .medium)
        indicator.color = .secondaryLabel
        indicator.hidesWhenStopped = false
        // .medium is 20 pt; scaled down to the 12 pt slot of the tool tag.
        indicator.transform = CGAffineTransform(scaleX: 0.6, y: 0.6)
        indicator.startAnimating()
        return indicator
    }

    func updateUIView(_ uiView: UIActivityIndicatorView, context: Context) {
        if !uiView.isAnimating {
            uiView.startAnimating()
        }
    }

    func sizeThatFits(_ proposal: ProposedViewSize, uiView: UIActivityIndicatorView, context: Context) -> CGSize? { Self.size }
}
#endif
