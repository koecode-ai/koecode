// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.
//
// Annotation view over screenshots of the web view (macOS).
// Custom NSView canvas (PKCanvasView is not available on macOS).
// WIP: mouse input only, no pressure sensitivity.

import SwiftUI

struct WebAnnotationView: View {
    @Environment(AnnotationService.self) private var annotationService

    @State private var drawingCanvas = DrawingCanvasState()

    var body: some View {
        VStack(spacing: 0) {
            HStack(spacing: 16) {
                Button(L10n.cancel) {
                    annotationService.dismiss()
                }

                Spacer()

                HStack(spacing: 12) {
                    Button {
                        drawingCanvas.undo()
                    } label: {
                        Image(systemName: "arrow.uturn.backward")
                    }
                    .disabled(!drawingCanvas.canUndo)

                    Button {
                        drawingCanvas.clear()
                    } label: {
                        Image(systemName: "trash")
                    }
                    .disabled(!drawingCanvas.hasDrawing)

                    ColorPicker("", selection: $drawingCanvas.strokeColor, supportsOpacity: false)
                        .labelsHidden()
                        .frame(width: 24, height: 24)

                    Slider(value: $drawingCanvas.strokeWidth, in: 2...20, step: 1)
                        .frame(width: 80)
                        .help(L10n.annotationStrokeWidth)
                }

                Spacer()

                Button {
                    Task { await annotationService.send() }
                } label: {
                    Label("Send", systemImage: "paperplane.fill")
                }
                .disabled(!drawingCanvas.hasDrawing)
            }
            .padding(.horizontal, 16)
            .padding(.vertical, 10)
            .background(Color(nsColor: .windowBackgroundColor))

            Divider()

            ZStack {
                Color.black

                if let snapshot = annotationService.snapshot {
                    GeometryReader { geometry in
                        let imageSize = fitSize(for: snapshot.size, in: geometry.size)

                        ZStack {
                            Image(nsImage: snapshot)
                                .resizable()
                                .aspectRatio(contentMode: .fit)
                                .frame(width: imageSize.width, height: imageSize.height)

                            DrawingCanvasRepresentable(state: drawingCanvas)
                                .frame(width: imageSize.width, height: imageSize.height)
                        }
                        .frame(maxWidth: .infinity, maxHeight: .infinity)
                    }
                }
            }
        }
        .onAppear {
            annotationService.drawingPresent = { drawingCanvas.hasDrawing }
            annotationService.mergeProvider = {
                guard drawingCanvas.hasDrawing else { return nil }
                return mergeSnapshotAndDrawing()
            }
        }
        .onDisappear {
            annotationService.mergeProvider = nil
            annotationService.drawingPresent = nil
        }
    }

    private func mergeSnapshotAndDrawing() -> NSImage? {
        guard let snapshot = annotationService.snapshot,
              let canvasView = drawingCanvas.canvasView else { return nil }
        let imageSize = snapshot.size
        let canvasSize = canvasView.bounds.size

        guard canvasSize.width > 0, canvasSize.height > 0 else { return nil }

        let newImage = NSImage(size: imageSize)
        newImage.lockFocus()

        snapshot.draw(in: NSRect(origin: .zero, size: imageSize))

        let scaleX = imageSize.width / canvasSize.width
        let scaleY = imageSize.height / canvasSize.height

        guard let context = NSGraphicsContext.current?.cgContext else {
            newImage.unlockFocus()
            return newImage
        }
        context.saveGState()
        context.scaleBy(x: scaleX, y: scaleY)

        for stroke in drawingCanvas.strokes {
            guard stroke.points.count >= 2 else { continue }
            context.setStrokeColor(NSColor(stroke.color).cgColor)
            context.setLineWidth(stroke.width)
            context.setLineCap(.round)
            context.setLineJoin(.round)

            context.beginPath()
            // NSView is flipped (true above); image draws bottom-up, so invert y.
            let firstPoint = stroke.points[0]
            context.move(to: CGPoint(x: firstPoint.x, y: canvasSize.height - firstPoint.y))
            for point in stroke.points.dropFirst() {
                context.addLine(to: CGPoint(x: point.x, y: canvasSize.height - point.y))
            }
            context.strokePath()
        }

        context.restoreGState()
        newImage.unlockFocus()
        return newImage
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

// MARK: - Drawing Data Model

private struct Stroke {
    let color: Color
    let width: CGFloat
    var points: [CGPoint]
}

@Observable
private final class DrawingCanvasState {
    var strokes: [Stroke] = []
    var strokeColor: Color = .red
    var strokeWidth: CGFloat = 5
    var hasDrawing: Bool = false
    var canUndo: Bool = false

    @ObservationIgnored weak var canvasView: DrawingCanvasNSView?
    @ObservationIgnored var currentStroke: Stroke?

    func addPoint(_ point: CGPoint) {
        if currentStroke == nil {
            currentStroke = Stroke(color: strokeColor, width: strokeWidth, points: [point])
        } else {
            currentStroke?.points.append(point)
        }
    }

    func finishStroke() {
        if let stroke = currentStroke, stroke.points.count >= 2 {
            strokes.append(stroke)
            hasDrawing = true
            canUndo = true
        }
        currentStroke = nil
    }

    func undo() {
        guard !strokes.isEmpty else { return }
        strokes.removeLast()
        hasDrawing = !strokes.isEmpty
        canUndo = !strokes.isEmpty
        canvasView?.needsDisplay = true
    }

    func clear() {
        strokes.removeAll()
        currentStroke = nil
        hasDrawing = false
        canUndo = false
        canvasView?.needsDisplay = true
    }
}

// MARK: - Drawing Canvas NSView

private class DrawingCanvasNSView: NSView {
    weak var state: DrawingCanvasState?

    override var isFlipped: Bool { true }

    override func draw(_ dirtyRect: NSRect) {
        NSColor.clear.setFill()
        dirtyRect.fill()

        guard let state = state, let context = NSGraphicsContext.current?.cgContext else { return }

        for stroke in state.strokes {
            drawStroke(stroke, in: context)
        }
        if let currentStroke = state.currentStroke {
            drawStroke(currentStroke, in: context)
        }
    }

    private func drawStroke(_ stroke: Stroke, in context: CGContext) {
        guard stroke.points.count >= 2 else { return }
        context.setStrokeColor(NSColor(stroke.color).cgColor)
        context.setLineWidth(stroke.width)
        context.setLineCap(.round)
        context.setLineJoin(.round)

        context.beginPath()
        context.move(to: stroke.points[0])
        for point in stroke.points.dropFirst() {
            context.addLine(to: point)
        }
        context.strokePath()
    }

    override func mouseDown(with event: NSEvent) {
        let point = convert(event.locationInWindow, from: nil)
        state?.addPoint(point)
        needsDisplay = true
    }

    override func mouseDragged(with event: NSEvent) {
        let point = convert(event.locationInWindow, from: nil)
        state?.addPoint(point)
        needsDisplay = true
    }

    override func mouseUp(with event: NSEvent) {
        state?.finishStroke()
        needsDisplay = true
    }
}

private struct DrawingCanvasRepresentable: NSViewRepresentable {
    let state: DrawingCanvasState

    func makeNSView(context: Context) -> DrawingCanvasNSView {
        let view = DrawingCanvasNSView()
        view.state = state
        state.canvasView = view
        return view
    }

    func updateNSView(_ nsView: DrawingCanvasNSView, context: Context) {
        nsView.needsDisplay = true
    }
}
