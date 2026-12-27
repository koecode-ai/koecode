// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.
//
// The lifecycle of a web annotation: the snapshot, the editor, the merge, and the image that
// goes with the next prompt (`session.send.images`).

import KoeWire
#if canImport(UIKit)
import UIKit
public typealias PlatformImage = UIImage
#elseif canImport(AppKit)
import AppKit
public typealias PlatformImage = NSImage
#endif

@MainActor
@Observable
public final class AnnotationService {

    // MARK: - State

    /// Snapshot image to annotate (set when user taps annotate button)
    public private(set) var snapshot: PlatformImage?

    /// Whether the annotation modal should be presented
    public var isPresented: Bool = false

    /// Closure set by WebAnnotationView to merge snapshot + drawing on demand
    @ObservationIgnored
    public var mergeProvider: (() -> PlatformImage?)?

    weak var state: AppState?
    private weak var session: ObservedSession?
    private var preparing = false
    @ObservationIgnored var drawingPresent: (() -> Bool)?

    func hasDrawing(for target: ObservedSession) -> Bool {
        isPresented && session === target && drawingPresent?() == true
    }

    /// Why the last «Send» did not take the annotation; the editor shows it and stays open.
    public var failure: String?

    // MARK: - Lifecycle

    public init() {}

    public func open(snapshot: PlatformImage) {
        session = state?.activeSessionId.flatMap { state?.observedSession(for: $0) }
        self.snapshot = snapshot
        self.isPresented = true
    }

    public func dismiss() {
        self.isPresented = false
        self.snapshot = nil
        self.mergeProvider = nil
        drawingPresent = nil
        self.failure = nil
    }

    // MARK: - Sending

    /// The merged page joins the same per-session draft as pasted and selected images.
    @discardableResult
    func send() async -> Bool {
        guard !preparing, let draft = session?.imageDraft, !draft.busy,
              let image = mergeProvider?(), let bitmap = Self.cgImage(of: image) else { return false }
        guard draft.images.count < 16 else { failure = L10n.chatImageLimit; return false }
        preparing = true
        defer { preparing = false }
        guard let encoded = await Task.detached(operation: { PromptImageEncoding.encode(bitmap) }).value else {
            failure = L10n.annotationNotPrepared
            return false
        }
        guard isPresented, session?.imageDraft === draft else { return false }
        draft.images.append(ChatAttachment(image: encoded))
        dismiss()
        return true
    }

    private static func cgImage(of image: PlatformImage) -> CGImage? {
        #if canImport(UIKit)
        image.cgImage
        #else
        image.cgImage(forProposedRect: nil, context: nil, hints: nil)
        #endif
    }

}
