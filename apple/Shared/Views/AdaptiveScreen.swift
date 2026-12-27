// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.
//
// One view for a navigation screen, shown two ways: pushed onto the iPhone's navigation stack,
// with the system back button, or in a sheet with its own stack and a «Close» button (the iPad).


import SwiftUI

/// How a navigation screen is shown.
enum ScreenPresentation {
    /// In a sheet: the screen brings its own navigation stack and a «Close» button.
    case sheet
    /// Pushed onto the iPhone's stack: the system back button and the edge swipe take it away.
    case pushed
}

extension EnvironmentValues {
    /// Set on the destinations of the iPhone's stack (`pushedScreen()`); `AdaptiveScreen` reads it
    /// and gives its content the default back, so a sheet opened from inside is a sheet again.
    @Entry var screenPresentation: ScreenPresentation = .sheet
    /// True on the iPhone, whose screens live in one navigation stack: shared views push their
    /// details there (`adaptiveDestination`) instead of opening a sheet, as they do on the iPad
    /// and the Mac.
    @Entry var pushesDetails = false
}

extension View {
    /// A destination of the iPhone's navigation stack.
    func pushedScreen() -> some View {
        environment(\.screenPresentation, .pushed)
    }

    /// Shows `item`'s screen: pushed on the iPhone's stack, in a sheet anywhere else.
    func adaptiveDestination<Item: Identifiable & Hashable, Destination: View>(
        item: Binding<Item?>,
        @ViewBuilder destination: @escaping (Item) -> Destination
    ) -> some View {
        modifier(AdaptiveDestination(item: item, destination: destination))
    }
}

private struct AdaptiveDestination<Item: Identifiable & Hashable, Destination: View>: ViewModifier {
    @Binding var item: Item?
    let destination: (Item) -> Destination

    @Environment(\.pushesDetails) private var pushesDetails

    func body(content: Content) -> some View {
        #if os(iOS)
        if pushesDetails {
            content.navigationDestination(item: $item) { destination($0).pushedScreen() }
        } else {
            content.sheet(item: $item, content: destination)
        }
        #else
        content.sheet(item: $item, content: destination)
        #endif
    }
}

#if os(iOS)
/// A navigation screen: its title, and the way out that fits how it is shown. The content's own
/// toolbar items and pushes work the same both ways.
///
/// With `hasChanges`, leaving asks before dropping them: in a sheet the swipe down is disabled and
/// «Close» asks; pushed, the back button and the edge swipe give way to a «Cancel» that asks.
struct AdaptiveScreen<Content: View>: View {
    let title: String
    let hasChanges: Bool
    /// Where the sheet's «Close» goes.
    let closePlacement: ToolbarItemPlacement
    let content: Content

    @Environment(\.screenPresentation) private var presentation
    @Environment(\.dismiss) private var dismiss
    @State private var confirmingDiscard = false

    init(_ title: String, hasChanges: Bool = false, closePlacement: ToolbarItemPlacement = .cancellationAction,
         @ViewBuilder content: () -> Content) {
        self.title = title
        self.hasChanges = hasChanges
        self.closePlacement = closePlacement
        self.content = content()
    }

    var body: some View {
        switch presentation {
        case .pushed:
            screen
                .navigationBarBackButtonHidden(hasChanges)
                .toolbar {
                    if hasChanges {
                        ToolbarItem(placement: .cancellationAction) {
                            leaveButton(L10n.cancel)
                        }
                    }
                }
        case .sheet:
            NavigationStack {
                screen
                    .toolbar {
                        ToolbarItem(placement: closePlacement) {
                            leaveButton(L10n.close)
                        }
                    }
            }
            .interactiveDismissDisabled(hasChanges)
        }
    }

    private var screen: some View {
        content
            .environment(\.screenPresentation, .sheet)
            .navigationTitle(title)
            .navigationBarTitleDisplayMode(.inline)
    }

    private func leaveButton(_ label: String) -> some View {
        Button(label) {
            if hasChanges {
                confirmingDiscard = true
            } else {
                dismiss()
            }
        }
        .confirmationDialog(L10n.projectContextDiscardTitle, isPresented: $confirmingDiscard) {
            Button(L10n.projectContextDiscard, role: .destructive) { dismiss() }
            Button(L10n.projectContextKeepEditing, role: .cancel) {}
        }
    }
}
#endif
