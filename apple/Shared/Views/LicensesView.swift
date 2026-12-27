// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import SwiftUI

/// Third-party licenses, read from the bundled `THIRD_PARTY_NOTICES`, so the list in the app is
/// the same as the file in the repository. Expects to be inside a navigation stack.
struct LicensesView: View {
    private let notices = ThirdPartyNotices.bundled()

    var body: some View {
        List {
            Section {
                if notices.isEmpty {
                    Text(L10n.licensesUnavailable)
                        .foregroundStyle(.secondary)
                }
                ForEach(notices) { notice in
                    SettingsPageLink(route: .license(notice.id)) {
                        LicenseDetailView(notice: notice)
                    } label: {
                        LicenseRow(notice: notice)
                    }
                }
            } header: {
                Text(L10n.licensesHeader)
            } footer: {
                Text(L10n.licensesFooter)
            }
        }
    }
}

private struct LicenseRow: View {
    let notice: ThirdPartyNotice

    var body: some View {
        VStack(alignment: .leading, spacing: 4) {
            HStack {
                Text(notice.name)
                    .fontWeight(.medium)
                Spacer()
                Text(notice.license)
                    .font(.caption)
                    .foregroundStyle(.secondary)
                    .lineLimit(1)
                    .padding(.horizontal, 8)
                    .padding(.vertical, 2)
                    .background(.quaternary, in: Capsule())
            }
            Text(notice.copyright)
                .font(.caption)
                .foregroundStyle(.secondary)
        }
        .padding(.vertical, 2)
    }
}

struct LicenseDetailView: View {
    let notice: ThirdPartyNotice

    var body: some View {
        List {
            Section {
                field(L10n.licenseVersion, notice.version)
                field(L10n.licenseSource, notice.source)
                field(L10n.licenseUse, notice.use)
                Text(notice.copyright)
                    .font(.callout)
                    .foregroundStyle(.secondary)
            } header: {
                Text(notice.license)
            }
            Section {
                Text(notice.text)
                    .font(.system(.caption, design: .monospaced))
                    .textSelection(.enabled)
            } header: {
                Text(L10n.licenseText)
            }
        }
        .navigationTitle(notice.name)
    }

    @ViewBuilder
    private func field(_ label: String, _ value: String) -> some View {
        if !value.isEmpty {
            VStack(alignment: .leading, spacing: 2) {
                Text(label)
                    .font(.caption)
                    .foregroundStyle(.secondary)
                Text(value)
                    .font(.callout)
                    .textSelection(.enabled)
            }
        }
    }
}

#Preview {
    NavigationStack {
        LicensesView()
    }
}
