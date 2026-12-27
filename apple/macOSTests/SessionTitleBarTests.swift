// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import AppKit
import Testing
@testable import KoeCode

/// The session's part of the window's toolbar (SessionTitleBar.swift, SessionIslands.swift): which entries the title's
/// menu offers for each session (its row's menu, `MacSessionMenuEntry`), and the island's capsule
/// for the focused panel: the agent's view and clear context, the shell's and the page's one ×,
/// the grey mark and «Cerrar panel».
@MainActor
struct SessionTitleBarTests {
    // MARK: - The title's menu

    @Test func aRunningMainSessionOffersFootprintDuplicateCloseAndClearButIsNotMovedNorDeleted() {
        let entries = MacSessionMenuEntry.local(isOrchestrator: false, isRunning: true, footprint: .give,
                                                canBecomeMain: false, isMain: true, canMove: true)
        #expect(entries == [.rename, .koeFootprint(.give), .duplicate, .close, .clear])
        #expect(entries.koeFootprint == .give)
    }

    @Test func anotherSessionAtTheProjectsRootCanBecomeMainAndBeMovedAndDeleted() {
        let entries = MacSessionMenuEntry.local(isOrchestrator: false, isRunning: true, footprint: .take,
                                                canBecomeMain: true, isMain: false, canMove: true)
        #expect(entries == [.rename, .koeFootprint(.take), .makeMain, .duplicate, .moveToProject, .close, .clear, .delete])
    }

    @Test func koeIsNeitherDuplicatedNorMovedAndAStoppedSessionIsNotClosed() {
        let koe = MacSessionMenuEntry.local(isOrchestrator: true, isRunning: true, footprint: nil,
                                            canBecomeMain: false, isMain: false, canMove: true)
        #expect(!koe.contains(.duplicate))
        #expect(!koe.contains(.moveToProject))
        #expect(koe.koeFootprint == nil)
        #expect(koe == [.close, .clear], "Koe is neither renamed nor deleted")
        let stopped = MacSessionMenuEntry.local(isOrchestrator: false, isRunning: false, footprint: nil,
                                                canBecomeMain: false, isMain: false, canMove: true)
        #expect(!stopped.contains(.close))
        #expect(stopped.contains(.clear), "clear is shown, disabled while the session cannot take a prompt")
    }

    @Test func aRemoteSessionStartsWhileStoppedAndARemoteKoeKeepsItsName() {
        #expect(MacSessionMenuEntry.remote(isOrchestrator: false, isRunning: false, footprint: nil, isMain: true, canMove: true)
            == [.start, .rename, .clear])
        #expect(MacSessionMenuEntry.remote(isOrchestrator: false, isRunning: true, footprint: .give, isMain: false, canMove: true)
            == [.koeFootprint(.give), .rename, .moveToProject, .close, .clear, .delete])
        #expect(MacSessionMenuEntry.remote(isOrchestrator: true, isRunning: true, footprint: nil, isMain: false, canMove: true)
            == [.close, .clear], "another engine's Koe is as this Mac's")
        #expect(MacSessionMenuEntry.remote(isOrchestrator: true, isRunning: false, footprint: nil, isMain: false, canMove: true)
            == [.start, .clear])
    }

    @Test func anEngineThatDoesNotMoveSessionsOffersNoMove() {
        #expect(MacSessionMenuEntry.local(isOrchestrator: false, isRunning: true, footprint: nil,
                                          canBecomeMain: false, isMain: false, canMove: false)
            == [.rename, .duplicate, .close, .clear, .delete])
        #expect(MacSessionMenuEntry.remote(isOrchestrator: false, isRunning: true, footprint: nil,
                                           isMain: false, canMove: false)
            == [.rename, .close, .clear, .delete])
    }

    @Test func theTitlesPlacementIsTheOneThatWritesTheCloseShortcut() {
        #expect(MacSessionMenuPlacement.title.isTitle)
        #expect(!MacSessionMenuPlacement.contextMenu.isTitle)
        // The Window menu's «Cerrar sesión», as the row of the title's popover writes it.
        #expect(MacSessionMenuPlacement.closeShortcut == "⌃Q")
    }

    @Test func theTitleHasAProjectPartAndASessionPart() {
        #expect(MacTitlePart.allCases == [.project, .session])
        #expect(L10n.projectActions != L10n.sessionActions)
    }

    // MARK: - The island's capsule

    /// The agent alone and the agent beside `tab`, the focus on `focused`.
    private static func layout(_ tab: SessionTab, besideAgent: Bool) -> PanelLayout {
        guard besideAgent else {
            return PanelLayout(root: .leaf(PanelLeaf(id: 1, tabs: [tab], active: tab)), focus: 1)
        }
        var layout = PanelLayout.agentAlone
        if tab == .agent {
            layout.split(.files, beside: 1, edge: .right)
            layout.moveFocus(to: 1)
        } else {
            layout.split(tab, beside: 1, edge: .right)
        }
        return layout
    }

    private static let room = CGSize(width: 1600, height: 1000)

    private static func island(_ tab: SessionTab, panels: Int) -> PanelIsland {
        PanelIsland(layout(tab, besideAgent: panels == 2), in: room)
    }

    @Test func theAgentsCapsuleIsItsViewAndClearAndWithTwoPanelsItsMarkAndClosePanel() {
        #expect(Self.island(.agent, panels: 1).items == [.action(.view), .action(.clear)])
        #expect(Self.island(.agent, panels: 2).items
            == [.mark(.agent), .action(.view), .action(.clear), .closePanel])
    }

    @Test func theShellsCapsuleIsOneCrossThatClosesTheTerminal() {
        #expect(Self.island(.shell, panels: 1).items == [.action(.closeTerminal)])
        #expect(Self.island(.shell, panels: 2).items == [.mark(.shell), .action(.closeTerminal)],
                "no «Cerrar panel»: closing the terminal closes its panel")
    }

    @Test func thePagesCapsuleIsOneCrossThatClosesThePage() {
        #expect(Self.island(.web, panels: 1).items == [.action(.closeWebPage)])
        #expect(Self.island(.web, panels: 2).items == [.mark(.web), .action(.closeWebPage)])
    }

    @Test func filesHasNoCapsuleAloneAndItsMarkAndClosePanelBesideAnother() {
        let alone = Self.island(.files, panels: 1)
        #expect(alone.items.isEmpty)
        #expect(!alone.hasCapsule, "nothing to draw: no capsule")
        let beside = Self.island(.files, panels: 2)
        #expect(beside.items == [.mark(.files), .closePanel])
        #expect(beside.hasCapsule)
    }

    @Test func theIslandFollowsTheFocusedPanel() {
        var layout = Self.layout(.shell, besideAgent: true)
        let observed = ObservedSession(id: UUID())
        let actions = { SessionIslandActions(observed: observed, island: PanelIsland(layout, in: Self.room),
                                             onClear: {}, sendAgentTerminalChoice: { _ in }) }
        #expect(actions().focusedTab == .shell)
        layout.moveFocus(to: 1)
        #expect(actions().focusedTab == .agent)
        #expect(actions().island.items.first == .mark(.agent))
    }

    // MARK: - The view button and clear context

    @Test func theViewButtonShowsWhereItGoesNotWhereYouAre() {
        let inChat = SessionViewToggle(showsChat: true, hasTerminal: true)
        #expect(inChat.destination == .terminal)
        #expect(inChat.isEnabled)
        #expect(inChat.help(hasTerminal: true) == L10n.viewTerminal)
        let inTerminal = SessionViewToggle(showsChat: false, hasTerminal: true)
        #expect(inTerminal.destination == .chat)
        #expect(inTerminal.help(hasTerminal: true) == L10n.viewChat)
    }

    @Test func aChatOnlyAgentsButtonPointsAtTheTerminalDisabledWithItsReason() {
        let chatOnly = SessionViewToggle(showsChat: true, hasTerminal: false)
        #expect(chatOnly.destination == .terminal)
        #expect(!chatOnly.isEnabled)
        #expect(chatOnly.help(hasTerminal: false) == L10n.chatOnlyHelp)
    }

    @Test func pressingTheButtonOnTheAgentIsTheUsersChoice() {
        var sent: [Bool] = []
        let observed = ObservedSession(id: UUID())
        var nowhere = SessionSnapshot(id: observed.id)
        nowhere.terminalDevice = "this-mac"
        observed.sync(from: nowhere)
        let actions = SessionIslandActions(observed: observed, island: PanelIsland(.agentAlone, in: nil),
                                           onClear: {}, sendAgentTerminalChoice: { sent.append($0) })
        #expect(observed.showsChat, "open on no device")
        actions.chooseAgentTerminal(true)
        #expect(!observed.showsChat, "the terminal shows at once")
        actions.chooseAgentTerminal(false)
        #expect(observed.showsChat)
        #expect(sent == [true, false], "the engine hears both")
    }

    @Test func clearContextActsOnlyOnAReadySessionOfAReachableEngine() {
        let observed = ObservedSession(id: UUID())
        let actions = { (enabled: Bool) in
            SessionIslandActions(observed: observed, island: PanelIsland(.agentAlone, in: nil), onClear: {},
                                 sendAgentTerminalChoice: { _ in }, isEnabled: enabled)
        }
        #expect(!actions(true).canClear, "not ready yet")
        var snapshot = SessionSnapshot(id: observed.id)
        snapshot.isSessionReady = true
        observed.sync(from: snapshot)
        #expect(actions(true).canClear)
        #expect(!actions(false).canClear, "its engine out of reach")
        snapshot.isProcessing = true
        observed.sync(from: snapshot)
        #expect(!actions(true).canClear, "working")
    }

    @Test func theTerminalsIconIsTheBarePromptAtTheBubblesSizeNamedTerminal() throws {
        let prompt = SessionViewIcon.promptImage(size: NSSize(width: 16, height: 14))
        #expect(prompt.isTemplate)
        #expect(prompt.size == NSSize(width: 16, height: 14))
        #expect(prompt.accessibilityDescription == L10n.sessionViewTerminal)
        #expect(SessionViewIcon.bubbleSize.width >= 14)
    }
}
