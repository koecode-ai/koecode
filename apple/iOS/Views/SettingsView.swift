// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.
//
// Settings on the iPhone, pushed onto its navigation stack, and in a sheet over the connection
// screen of the iPad. A list of categories, each pushing its section, like the iPad's settings.

import KoeWire
import SwiftUI

struct SettingsView: View {
    /// The category a screenshot scene opens over the list (nil outside the scenes).
    @State private var demoCategory: SettingsCategory? = {
        #if DEBUG
        ScreenshotDemo.initialRoutes.count > 1 ? nil : ScreenshotDemo.initialSettingsCategory
        #else
        nil
        #endif
    }()

    var body: some View {
        AdaptiveScreen(L10n.settings, closePlacement: .navigationBarTrailing) {
            List {
                ForEach(SettingsCategory.groups, id: \.self) { group in
                    Section {
                        ForEach(group) { category in
                            NavigationLink(value: category) {
                                HStack {
                                    Label(category.displayName, systemImage: category.icon)
                                    if category == .account { Spacer(); AccountMenuStatus() }
                                }
                            }
                        }
                    }
                }
            }
            .navigationDestination(for: SettingsCategory.self) { category in
                section(category)
            }
            .navigationDestination(item: $demoCategory) { category in
                section(category)
            }
        }
    }

    private func section(_ category: SettingsCategory) -> some View {
        SettingsCategoryView(category: category)
            .navigationTitle(category.displayName)
            .navigationBarTitleDisplayMode(.inline)
            .toolbar {
                ToolbarItem(placement: .topBarTrailing) {
                    GuideHelpButton(page: category.guidePage)
                }
            }
    }
}
