// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.
//
// Annotation view over screenshots of the web view.
// Uses PencilKit to draw over a snapshot of the web page.

import SwiftUI
import PencilKit

struct WebAnnotationView: View {
    @Environment(AnnotationService.self) private var annotationService

    @State private var canvasView = PKCanvasView()
    @State private var toolPicker = PKToolPicker()
    @State private var isToolPickerVisible = true
    @State private var hasDrawing = false
    /// Where the system's tool picker is: the tools' capsule floats above it when it is docked at
    /// the bottom (the iPhone), and at the top when it floats wherever the person moves it (the iPad).
    @State private var toolPickerPlacement = ToolPickerPlacement.hidden

    var body: some View {
        // The screenshot takes the whole screen, as the page did; Cancel and Send float over it at
        // the top (the system's glass), the drawing's tools at the bottom in the preview's capsule.
        NavigationStack {
            GeometryReader { screen in
                ZStack(alignment: .bottom) {
                    page.ignoresSafeArea()
                    if !toolPickerPlacement.floats {
                        toolsBar.padding(.bottom, bottomPadding(safeArea: screen.safeAreaInsets))
                    }
                }
                .animation(.smooth(duration: 0.25), value: toolPickerPlacement)
            }
            .toolbarBackgroundVisibility(.hidden, for: .navigationBar)
            .onAppear {
                annotationService.drawingPresent = { [self] in hasDrawing }
                annotationService.mergeProvider = { [self] in
                    guard hasDrawing else { return nil }
                    return mergeSnapshotAndDrawing()
                }
            }
            .onDisappear {
                annotationService.mergeProvider = nil
                annotationService.drawingPresent = nil
            }
            // «Send» could not take the screenshot: said here, and the drawing stays.
            .alert(annotationService.failure ?? "", isPresented: Binding(
                get: { annotationService.failure != nil },
                set: { if !$0 { annotationService.failure = nil } })) {
                Button(L10n.ok) {}
            }
            .toolbar {
                ToolbarItem(placement: .cancellationAction) {
                    Button(L10n.cancel) {
                        annotationService.dismiss()
                    }
                }

                if toolPickerPlacement.floats {
                    ToolbarItem(placement: .principal) { toolsBar }
                }

                ToolbarItem(placement: .confirmationAction) {
                    Button {
                        Task { await annotationService.send() }
                    } label: {
                        Label(L10n.chatSend, systemImage: "paperplane.fill")
                    }
                    .disabled(!hasDrawing)
                }
            }
        }
    }

    /// The screenshot, fitted to the screen, with the canvas over it.
    private var page: some View {
        GeometryReader { geometry in
            ZStack {
                if let snapshot = annotationService.snapshot {
                    let imageSize = fitSize(for: snapshot.size, in: geometry.size)

                    // Where the screenshot does not fill the screen (the iPad's Web tab), its
                    // own colours, blurred, instead of bands.
                    Image(uiImage: snapshot)
                        .resizable()
                        .aspectRatio(contentMode: .fill)
                        .frame(width: geometry.size.width, height: geometry.size.height)
                        .blur(radius: 40)
                        .overlay(Color(.systemBackground).opacity(0.35))
                        .clipped()
                        .accessibilityHidden(true)

                    ZStack {
                        Image(uiImage: snapshot)
                            .resizable()
                            .aspectRatio(contentMode: .fit)
                            .frame(width: imageSize.width, height: imageSize.height)

                        CanvasRepresentable(
                            canvasView: $canvasView,
                            toolPicker: $toolPicker,
                            isToolPickerVisible: $isToolPickerVisible,
                            hasDrawing: $hasDrawing,
                            toolPickerPlacement: $toolPickerPlacement
                        )
                        .frame(width: imageSize.width, height: imageSize.height)
                    }
                    .frame(maxWidth: .infinity, maxHeight: .infinity)
                    #if DEBUG
                    .onAppear {
                        guard ScreenshotDemo.opensAnnotation else { return }
                        // Once the canvas is in its window: a drawing set before is not shown.
                        Task { @MainActor in
                            try? await Task.sleep(for: .milliseconds(300))
                            canvasView.drawing = ScreenshotDemo.annotationDemoDrawing(in: canvasView.bounds.size)
                            hasDrawing = true
                        }
                    }
                    #endif
                } else {
                    Color(.systemBackground)
                }
            }
        }
    }

    /// Above the docked tool picker, or above the home indicator while it is hidden.
    private func bottomPadding(safeArea: EdgeInsets) -> CGFloat {
        if case .docked(let height) = toolPickerPlacement { max(4, height - safeArea.bottom + 8) } else { 4 }
    }

    /// Undo, clear and the drawing tools, in the capsule of the preview's address bar.
    private var toolsBar: some View {
        FloatingGlassBar {
            FloatingGlassBarButton(symbol: "arrow.uturn.backward", label: L10n.annotationUndo, enabled: hasDrawing) {
                canvasView.undoManager?.undo()
            }
            FloatingGlassBarButton(symbol: "trash", label: L10n.annotationClear, enabled: hasDrawing) {
                canvasView.drawing = PKDrawing()
                hasDrawing = false
            }
            FloatingGlassBarButton(symbol: isToolPickerVisible ? "pencil.tip.crop.circle.fill" : "pencil.tip.crop.circle",
                                   label: L10n.annotationTools) {
                isToolPickerVisible.toggle()
            }
            .accessibilityAddTraits(isToolPickerVisible ? .isSelected : [])
        }
        .fixedSize()
    }

    private func mergeSnapshotAndDrawing() -> UIImage? {
        guard let snapshot = annotationService.snapshot else { return nil }
        let imageSize = snapshot.size
        let renderer = UIGraphicsImageRenderer(size: imageSize)

        return renderer.image { _ in
            snapshot.draw(in: CGRect(origin: .zero, size: imageSize))

            let drawing = canvasView.drawing
            let canvasSize = canvasView.bounds.size
            guard canvasSize.width > 0, canvasSize.height > 0 else { return }

            let scaleX = imageSize.width / canvasSize.width
            let scaleY = imageSize.height / canvasSize.height
            let drawingImage = drawing.image(from: canvasView.bounds, scale: max(scaleX, scaleY))
            drawingImage.draw(in: CGRect(origin: .zero, size: imageSize))
        }
    }

    private func fitSize(for imageSize: CGSize, in containerSize: CGSize) -> CGSize {
        let widthRatio = containerSize.width / imageSize.width
        let heightRatio = containerSize.height / imageSize.height
        let scale = min(widthRatio, heightRatio)
        return CGSize(
            width: imageSize.width * scale,
            height: imageSize.height * scale
        )
    }
}

// MARK: - PKCanvasView Representable

private struct CanvasRepresentable: UIViewRepresentable {
    @Binding var canvasView: PKCanvasView
    @Binding var toolPicker: PKToolPicker
    @Binding var isToolPickerVisible: Bool
    @Binding var hasDrawing: Bool
    @Binding var toolPickerPlacement: ToolPickerPlacement

    func makeCoordinator() -> Coordinator {
        Coordinator(hasDrawing: $hasDrawing, toolPickerPlacement: $toolPickerPlacement)
    }

    func makeUIView(context: Context) -> PKCanvasView {
        canvasView.backgroundColor = .clear
        canvasView.isOpaque = false
        canvasView.drawingPolicy = .anyInput
        canvasView.overrideUserInterfaceStyle = .dark
        canvasView.delegate = context.coordinator

        context.coordinator.canvasView = canvasView
        toolPicker.addObserver(canvasView)
        toolPicker.addObserver(context.coordinator)
        toolPicker.setVisible(true, forFirstResponder: canvasView)
        canvasView.becomeFirstResponder()

        canvasView.tool = PKInkingTool(.pen, color: .systemRed, width: 5)

        return canvasView
    }

    func updateUIView(_ uiView: PKCanvasView, context: Context) {
        toolPicker.setVisible(isToolPickerVisible, forFirstResponder: uiView)
        // The picker shows or hides after this pass: its frame is read on the next one.
        DispatchQueue.main.async { [coordinator = context.coordinator, toolPicker] in
            coordinator.updateToolPickerPlacement(toolPicker)
        }
    }

    class Coordinator: NSObject, PKCanvasViewDelegate, PKToolPickerObserver {
        @Binding var hasDrawing: Bool
        @Binding var toolPickerPlacement: ToolPickerPlacement
        weak var canvasView: PKCanvasView?

        init(hasDrawing: Binding<Bool>, toolPickerPlacement: Binding<ToolPickerPlacement>) {
            _hasDrawing = hasDrawing
            _toolPickerPlacement = toolPickerPlacement
        }

        func canvasViewDrawingDidChange(_ canvasView: PKCanvasView) {
            hasDrawing = !canvasView.drawing.strokes.isEmpty
        }

        func toolPickerVisibilityDidChange(_ toolPicker: PKToolPicker) {
            updateToolPickerPlacement(toolPicker)
        }

        func toolPickerFramesObscuredDidChange(_ toolPicker: PKToolPicker) {
            updateToolPickerPlacement(toolPicker)
        }

        /// The picker's place: hidden, docked (the part of the window's bottom it covers, from
        /// its top edge down) or floating (it covers nothing: PencilKit gives no frame for it).
        func updateToolPickerPlacement(_ toolPicker: PKToolPicker) {
            guard let canvasView, let window = canvasView.window else { return }
            let frame = toolPicker.frameObscured(in: canvasView)
            let placement: ToolPickerPlacement
            if !toolPicker.isVisible {
                placement = .hidden
            } else if frame.isNull || frame.isInfinite {
                placement = .floating
            } else {
                placement = .docked(height: max(0, window.bounds.maxY - canvasView.convert(frame, to: window).minY))
            }
            if placement != toolPickerPlacement { toolPickerPlacement = placement }
        }
    }
}

/// Where the system's tool picker sits, for the tools' capsule to keep clear of it.
enum ToolPickerPlacement: Equatable {
    case hidden
    /// Docked at the bottom of the screen, covering this much of it.
    case docked(height: CGFloat)
    /// Floating where the person put it.
    case floating

    var floats: Bool { self == .floating }
}
