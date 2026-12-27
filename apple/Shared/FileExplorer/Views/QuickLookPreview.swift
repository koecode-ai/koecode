// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.
//
// The system's Quick Look viewer embedded in the Files panel's viewer area: `QLPreviewView` on
// the Mac, `QLPreviewController` as a child on the iPhone and the iPad. Read-only, with only the
// viewer's own controls (pages, zoom, playback): the app adds no buttons over it.

import SwiftUI
#if os(macOS)
import Quartz
#else
import QuickLook
#endif

struct QuickLookPreview: View {
    /// The file to show: the project's own (the Mac's engine) or a copy in the caches.
    let fileURL: URL

    var body: some View {
        QuickLookRepresentable(fileURL: fileURL)
            .accessibilityElement(children: .contain)
            .accessibilityLabel(L10n.filesPreviewOf(name: fileURL.lastPathComponent))
    }
}

#if os(macOS)
private struct QuickLookRepresentable: NSViewRepresentable {
    let fileURL: URL

    func makeNSView(context: Context) -> QLPreviewView {
        let view = QLPreviewView(frame: .zero, style: .normal) ?? QLPreviewView()
        // The view lives in a tab that outlasts window changes; it closes when it goes away.
        view.shouldCloseWithWindow = false
        view.autostarts = false
        view.previewItem = fileURL as NSURL
        return view
    }

    func updateNSView(_ view: QLPreviewView, context: Context) {
        if (view.previewItem as? NSURL) as URL? != fileURL {
            view.previewItem = fileURL as NSURL
        }
    }

    static func dismantleNSView(_ view: QLPreviewView, coordinator: ()) {
        // Lets go of the file, so a copy removed with its tab is not held open.
        view.close()
    }
}
#else
private struct QuickLookRepresentable: UIViewControllerRepresentable {
    let fileURL: URL

    func makeCoordinator() -> Coordinator { Coordinator(fileURL: fileURL) }

    func makeUIViewController(context: Context) -> QLPreviewController {
        let controller = QLPreviewController()
        controller.dataSource = context.coordinator
        controller.delegate = context.coordinator
        return controller
    }

    func updateUIViewController(_ controller: QLPreviewController, context: Context) {
        guard context.coordinator.fileURL != fileURL else { return }
        context.coordinator.fileURL = fileURL
        controller.reloadData()
    }

    final class Coordinator: NSObject, QLPreviewControllerDataSource, QLPreviewControllerDelegate {
        var fileURL: URL

        init(fileURL: URL) {
            self.fileURL = fileURL
        }

        func numberOfPreviewItems(in controller: QLPreviewController) -> Int { 1 }

        func previewController(_ controller: QLPreviewController, previewItemAt index: Int) -> QLPreviewItem {
            fileURL as NSURL
        }

        /// No markup: a preview never writes to the file or its copy.
        func previewController(
            _ controller: QLPreviewController,
            editingModeFor previewItem: QLPreviewItem
        ) -> QLPreviewItemEditingMode {
            .disabled
        }
    }
}
#endif
