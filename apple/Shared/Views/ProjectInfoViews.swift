// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.
//
// Read-only project information shared by macOS and iOS: the root folder row.

import SwiftUI

/// Root folder line of a project: folder icon + path, or "no root folder".
/// Callers decide what is platform-specific: how the path is written,
/// single or multiple lines, and extra actions next to it.
struct ProjectRootFolderRow<Accessory: View>: View {
    let path: String?
    var singleLine: Bool = false
    @ViewBuilder var accessory: () -> Accessory

    var body: some View {
        Group {
            if let path {
                HStack(alignment: singleLine ? .center : .firstTextBaseline, spacing: 6) {
                    Image(systemName: "folder")
                    Text(path)
                        .lineLimit(singleLine ? 1 : nil)
                        .truncationMode(.middle)
                        .fixedSize(horizontal: false, vertical: !singleLine)
                    accessory()
                }
            } else {
                Text(L10n.noProjectRootFolder)
            }
        }
        .font(.callout)
        .foregroundStyle(.secondary)
    }
}

extension ProjectRootFolderRow where Accessory == EmptyView {
    init(path: String?, singleLine: Bool = false) {
        self.init(path: path, singleLine: singleLine) { EmptyView() }
    }
}

#if DEBUG
private let previewLongPath = "/Users/demo/Library/Application Support/Café/proyecto-con-un-nombre-muy-largo"

#Preview("Root folder row") {
    VStack(alignment: .leading, spacing: 16) {
        ProjectRootFolderRow(path: "/Users/demo/Proyectos/koe")
        ProjectRootFolderRow(path: previewLongPath)
        ProjectRootFolderRow(path: previewLongPath, singleLine: true) {
            Button("…") {}
                .buttonStyle(.borderless)
        }
        ProjectRootFolderRow(path: nil)
    }
    .padding()
    .frame(width: 320)
}

#endif
