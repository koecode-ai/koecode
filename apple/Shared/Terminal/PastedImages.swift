// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import Foundation
import SwiftUI
import UniformTypeIdentifiers
#if os(macOS)
import AppKit
#elseif os(iOS)
import UIKit
#endif

/// The images of a paste or a drop, for the chat's field and a remote session's terminal: each
/// one is read when it is asked for.
struct PastedImages {
    typealias Read = @MainActor () async -> Data?

    let reads: [Read]

    init(_ reads: [Read]) {
        self.reads = reads
    }

    init(files: [URL]) {
        reads = files.map { url in
            {
                await Task.detached {
                    let access = url.startAccessingSecurityScopedResource()
                    defer { if access { url.stopAccessingSecurityScopedResource() } }
                    return try? Data(contentsOf: url)
                }.value
            }
        }
    }

    /// Every transfer starts now: a drop's must before its callback returns.
    init(_ providers: [NSItemProvider]) {
        reads = providers.filter { $0.hasItemConformingToTypeIdentifier(UTType.image.identifier) }.map { item in
            let transfer = AsyncStream<Data> { continuation in
                item.loadDataRepresentation(forTypeIdentifier: UTType.image.identifier) { data, _ in
                    if let data { continuation.yield(data) }
                    continuation.finish()
                }
            }
            return {
                for await bytes in transfer { return bytes }
                return nil
            }
        }
    }

    #if os(macOS)
    /// What `board` pastes as images by `ChatImagePaste`'s rule; nil when its paste is the text view's.
    init?(_ board: NSPasteboard) {
        switch ChatImagePaste(board) {
        case .native: return nil
        case .files(let urls): self.init(files: urls)
        case .imageData:
            let images = (board.pasteboardItems ?? []).compactMap { item -> Data? in
                guard let type = item.types.first(where: { UTType($0.rawValue)?.conforms(to: .image) == true })
                else { return nil }
                return item.data(forType: type)
            }
            guard !images.isEmpty else { return nil }
            self.init(images.map { data -> Read in { data } })
        }
    }
    #elseif os(iOS)
    /// What `board` pastes as images by `ChatImagePaste`'s rule; nil when its paste is the text view's.
    init?(_ board: UIPasteboard) {
        switch ChatImagePaste(board) {
        case .native: return nil
        case .files(let urls): self.init(files: urls)
        case .imageData:
            self.init(board.itemProviders)
            if reads.isEmpty { return nil }
        }
    }
    #endif
}

#if os(macOS)
extension ChatImagePaste {
    init(_ board: NSPasteboard) {
        let types = board.types ?? []
        let hasFiles = types.contains(.fileURL)
        let urls = hasFiles ? board.readObjects(forClasses: [NSURL.self],
                                                options: [.urlReadingFileURLsOnly: true]) as? [URL] : nil
        let content = types.compactMap { UTType($0.rawValue) }
        self.init(files: urls ?? [], declaresFiles: hasFiles,
                  hasText: types.contains(.string) || content.contains { $0.conforms(to: .plainText) },
                  hasImage: content.contains { $0.conforms(to: .image) })
    }
}
#elseif os(iOS)
extension ChatImagePaste {
    init(_ board: UIPasteboard) {
        let fileType = UTType.fileURL.identifier
        let hasFiles = board.contains(pasteboardTypes: [fileType])
        var files = board.hasURLs ? (board.urls ?? []).filter(\.isFileURL) : []
        if hasFiles && files.isEmpty {
            files = (board.values(forPasteboardType: fileType, inItemSet: nil) ?? []).compactMap { value in
                if let url = value as? URL { return url }
                if let data = value as? Data { return URL(dataRepresentation: data, relativeTo: nil) }
                return (value as? String).flatMap { URL(string: $0) }
            }
        }
        self.init(files: files, declaresFiles: hasFiles || !files.isEmpty,
                  hasText: board.hasStrings, hasImage: board.hasImages)
    }
}
#endif

extension View {
    /// Over the foot of a terminal while the images pasted in it are on their way.
    func pastingImages(_ isPasting: Bool) -> some View {
        overlay(alignment: .bottom) {
            if isPasting {
                HStack(spacing: 8) {
                    ProgressView().controlSize(.small)
                    Text(L10n.terminalImagesPasting).font(.callout)
                }
                .padding(.horizontal, 14)
                .padding(.vertical, 8)
                .background(.regularMaterial, in: Capsule())
                // The terminal is always dark: so is what goes over it.
                .environment(\.colorScheme, .dark)
                .padding(.bottom, 12)
                .allowsHitTesting(false)
                .accessibilityElement(children: .combine)
                .transition(.opacity)
            }
        }
        .animation(.easeInOut(duration: 0.2), value: isPasting)
    }
}
