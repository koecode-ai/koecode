// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import Foundation
import KoeWire
import SwiftUI
import XCTest
@testable import KoeCode

/// The sidebar by engine (`MacSidebarGroups`): the local group first and the remote ones in
/// the registry's order; headers and engine labels only with more than one engine; the
/// cards' folding and what a folded one says; one «Sin sesiones»
/// for every engine; an offline engine's rows kept but disabled; a forgotten engine gone; a
/// project two engines share shown twice; a remote engine's names shown on one bounded line; and
/// a remote engine's Koe apart from its list.
@MainActor
final class MacSidebarGroupsTests: XCTestCase {
    private let server = UUID()
    private let studio = UUID()
    private let sharedProject = UUID()

    private func session(_ name: String, id: UUID = UUID(), project: UUID? = nil, running: Bool = false,
                         koe: Bool = false, order: Int = 0) -> SessionSnapshot {
        var snapshot = SessionSnapshot(id: id)
        snapshot.name = name
        snapshot.projectId = project
        snapshot.isRunning = running
        snapshot.isOrchestrator = koe
        snapshot.sortOrder = order
        return snapshot
    }

    private func project(_ id: UUID, _ name: String, root: String = "/work/api") -> ProjectSummary {
        ProjectSummary(id: id, name: name, color: "blue", icon: "folder.fill", rootDirectory: root)
    }

    private func local(name: String = "Studio", state: EngineLiveState = .connected,
                       sessions: [SessionSnapshot] = [], projects: [ProjectSummary] = []) -> EngineSidebarSource {
        EngineSidebarSource(key: MacEngines.localKey, isLocal: true, name: name, state: state,
                            projects: projects, sessions: sessions)
    }

    private func remote(_ key: UUID, name: String, host: String = "", state: EngineLiveState = .connected,
                        sessions: [SessionSnapshot] = [], projects: [ProjectSummary] = []) -> EngineSidebarSource {
        EngineSidebarSource(key: key, isLocal: false, name: name, host: host, state: state,
                            projects: projects, sessions: sessions)
    }

    // MARK: Headers and labels

    func testTheLocalEngineAloneShowsNoHeaderNorLabels() {
        let mine = session("mine")
        let groups = MacSidebarGroups(local: local(sessions: [mine]), remotes: [], registry: [])

        XCTAssertEqual(groups.groups.map(\.id), [MacEngines.localKey])
        XCTAssertFalse(groups.showsHeaders)
        XCTAssertFalse(groups.labelsEngines)
        XCTAssertNil(groups.engineLabel(ofSession: mine.id))
        XCTAssertNil(groups.engineLabel(of: MacEngines.localKey))
        XCTAssertTrue(groups.group(ofSession: mine.id)?.isEnabled == true)
    }

    func testASecondEngineBringsHeadersAndLabelsAndForgettingItTakesThemAway() {
        let mine = session("mine")
        let theirs = session("theirs")
        let both = MacSidebarGroups(local: local(sessions: [mine]),
                                    remotes: [remote(server, name: "Server", sessions: [theirs])],
                                    registry: [server])

        XCTAssertTrue(both.showsHeaders)
        XCTAssertTrue(both.labelsEngines)
        XCTAssertEqual(both.engineLabel(ofSession: mine.id), "Studio")
        XCTAssertEqual(both.engineLabel(ofSession: theirs.id), "Server")
        XCTAssertEqual(both.engineLabel(of: server), "Server")

        // Forgotten: its connection may still hold its lists, but it left the registry.
        let forgotten = MacSidebarGroups(local: local(sessions: [mine]),
                                         remotes: [remote(server, name: "Server", sessions: [theirs])],
                                         registry: [])
        XCTAssertEqual(forgotten.groups.map(\.id), [MacEngines.localKey])
        XCTAssertFalse(forgotten.showsHeaders)
        XCTAssertNil(forgotten.engineLabel(ofSession: theirs.id))
        XCTAssertNil(forgotten.group(server))
        XCTAssertFalse(forgotten.groups.contains { $0.sessionIds.contains(theirs.id) })
    }

    /// With no cache between launches, an engine offline since the app started has an empty
    /// group; it still counts as an engine, so the headers, the labels and the forms' picker
    /// show, as they do for one that dropped.
    func testARemoteEngineOfflineSinceTheStartCountsAsAnEngine() throws {
        let mine = session("mine")
        let groups = MacSidebarGroups(local: local(sessions: [mine]),
                                      remotes: [remote(server, name: "Server", state: .offline(nil))],
                                      registry: [server])

        XCTAssertEqual(groups.groups.map(\.id), [MacEngines.localKey, server])
        XCTAssertTrue(groups.showsHeaders)
        XCTAssertTrue(groups.labelsEngines)
        XCTAssertEqual(groups.engineLabel(ofSession: mine.id), "Studio")
        XCTAssertEqual(groups.engineLabel(of: MacEngines.localKey), "Studio")
        XCTAssertEqual(groups.engineLabel(of: server), "Server")
        let group = try XCTUnwrap(groups.group(server))
        XCTAssertTrue(group.projects.isEmpty)
        XCTAssertTrue(group.sessionIds.isEmpty)
        XCTAssertNil(group.koe)
        XCTAssertFalse(group.isEnabled)

        let engines = MacCreateEngines(groups: groups)
        XCTAssertTrue(engines.showsPicker)
        XCTAssertEqual(engines.choices.map(\.id), [MacEngines.localKey, server])
        XCTAssertFalse(engines.isAvailable(server))
    }

    /// The local engine alone, whatever it holds: no header, no label on any row (a project's
    /// session, a loose one, Koe's session) and no picker in the forms.
    func testTheLocalEngineAloneNamesNoEngineAnywhere() {
        let api = UUID()
        let inProject = session("in project", project: api, running: true)
        let loose = session("loose")
        let koe = session("Koe", running: true, koe: true)
        let groups = MacSidebarGroups(local: local(sessions: [inProject, loose, koe], projects: [project(api, "api")]),
                                      remotes: [], registry: [])

        XCTAssertFalse(groups.showsHeaders)
        XCTAssertFalse(groups.labelsEngines)
        for row in [inProject, loose, koe] {
            XCTAssertNil(groups.engineLabel(ofSession: row.id), row.name)
        }
        XCTAssertNil(groups.engineLabel(ofSession: UUID()), "an unknown id is the local engine's")
        XCTAssertNil(groups.engineLabel(of: MacEngines.localKey))
        XCTAssertNil(groups.engineLabel(of: server), "no group, no name")
        XCTAssertFalse(MacCreateEngines(groups: groups).showsPicker)
    }

    /// Every engine's Koe stands at the sidebar's foot: a remote one is its group's Koe and never a
    /// row of its list, in «Proyectos» nor in «Activas».
    func testARemoteKoeIsNoRowOfItsGroup() throws {
        let koe = session("Koe", running: true, koe: true)
        let groups = MacSidebarGroups(local: local(), remotes: [remote(server, name: "Server", sessions: [koe])],
                                      registry: [server])
        let group = try XCTUnwrap(groups.group(server))
        XCTAssertEqual(group.koe?.id, koe.id)
        XCTAssertTrue(group.index.orphans.isEmpty)
        XCTAssertTrue(group.index.runningOrphans.isEmpty)
    }

    /// Folded cards share a section with the card after them, so only an unfolded one's rows stand
    /// apart from what follows; folding a card never moves it to another section.
    func testFoldedCardsShareASectionUpToTheNextUnfoldedOne() {
        let ids = [MacEngines.localKey, server, studio]
        func runs(_ folded: [Bool?]) -> [[UUID]] {
            SessionListEngineRun.runs(of: zip(ids, folded).map { id, isFolded in
                SessionListEngineSection<SessionSnapshot>(
                    id: id, projects: [], index: SidebarIndex(projects: [ProjectSummary](), sessions: [], isRunning: { _ in false }),
                    header: AnyView(EmptyView()), isFolded: isFolded)
            }).map { $0.sections.map(\.id) }
        }
        XCTAssertEqual(runs([true, true, true]), [ids])
        XCTAssertEqual(runs([false, false, false]), ids.map { [$0] })
        XCTAssertEqual(runs([true, false, true]), [[ids[0], ids[1]], [ids[2]]])
        XCTAssertEqual(runs([false, true, false]), [[ids[0]], [ids[1], ids[2]]])
        XCTAssertEqual(runs([nil, nil, nil]), ids.map { [$0] }, "a section's header folds nothing")
    }

    /// A machine's card stays folded across launches, by engine, and an engine that left is let go.
    func testFoldedEnginesAreKeptByEngine() {
        var folded = FoldedEngines()
        folded.toggle(server, listed: [MacEngines.localKey, server, studio])
        folded.toggle(MacEngines.localKey, listed: [MacEngines.localKey, server, studio])
        XCTAssertEqual(FoldedEngines(rawValue: folded.rawValue).ids, [server, MacEngines.localKey])

        folded.toggle(MacEngines.localKey, listed: [MacEngines.localKey, server, studio])
        XCTAssertEqual(folded.ids, [server], "unfolded again")
        folded.toggle(studio, listed: [MacEngines.localKey, studio])
        XCTAssertEqual(folded.ids, [studio], "the forgotten engine left")
        XCTAssertEqual(FoldedEngines(rawValue: "").ids, [])
    }

    /// The one rule of an engine's symbol: this Mac a laptop or a desktop as its engine says, and a
    /// desktop while it says nothing (not connected yet) or a kind this app does
    /// not know; never a server. A remote engine as before: a Mac with the app a desktop, any
    /// other a server, whatever computer it says it runs on.
    func testThisMacsSymbolIsTheOneItsEngineSays() {
        XCTAssertEqual(EngineMachine(local: .laptop).symbol, "laptopcomputer")
        XCTAssertEqual(EngineMachine(local: .desktop).symbol, "desktopcomputer")
        XCTAssertEqual(EngineMachine(local: nil).symbol, "desktopcomputer")
        XCTAssertEqual(EngineMachine(local: .unknown("tablet")).symbol, "desktopcomputer")
        XCTAssertEqual(EngineMachine(kind: .macAppBundled).symbol, "desktopcomputer")
        XCTAssertEqual(EngineMachine(kind: .macHeadless).symbol, "server.rack")
        XCTAssertEqual(EngineMachine(kind: .linux).symbol, "server.rack")
        XCTAssertEqual(EngineMachine(kind: nil).symbol, "server.rack")
    }

    /// No motto under «Koe», before or after it exists: its engine, or why creating it failed,
    /// or nothing; and the motto's text is gone from both languages.
    func testKoesBandHasNoMotto() throws {
        let symbol = EngineMachine(local: nil).symbol
        XCTAssertNil(OrchestratorBandData(exists: false, isRunning: false, isSelected: false).subtitle)
        XCTAssertNil(OrchestratorBandData(exists: true, isRunning: true, isSelected: false).subtitle)
        XCTAssertEqual(OrchestratorBandData(exists: false, isRunning: false, isSelected: false,
                                            engineName: "Studio", engineSymbol: symbol).subtitle,
                       .engine(name: "Studio", symbol: symbol))
        XCTAssertEqual(OrchestratorBandData(exists: false, isRunning: false, isSelected: false,
                                            errorMessage: "No engine", engineName: "Studio").subtitle,
                       .error("No engine"))
        XCTAssertEqual(OrchestratorBandData(exists: true, isRunning: true, isSelected: false,
                                            errorMessage: "Old", engineName: "Server").subtitle,
                       .engine(name: "Server", symbol: EngineNameTag.serverSymbol),
                       "an error of an earlier try no longer applies once Koe exists")
        for language in ["en", "es"] {
            let path = try XCTUnwrap(Bundle.main.path(forResource: "Localizable", ofType: "strings",
                                                      inDirectory: nil, forLocalization: language))
            let strings = try XCTUnwrap(NSDictionary(contentsOfFile: path) as? [String: String])
            XCTAssertNotNil(strings["orchestrator_session_name"], language)
            XCTAssertNil(strings["orchestrator_subtitle"], language)
        }
    }

    /// One «Sin sesiones» for every engine: a group with nothing beside one with rows lists nothing
    /// on its own and the sidebar says nothing; only when no group has a row does it say it, once.
    func testTheSidebarSaysNoSessionsOnceForEveryEngine() throws {
        let api = UUID()
        func sections(_ groups: MacSidebarGroups) -> [SessionListEngineSection<SessionSnapshot>] {
            groups.groups.map {
                SessionListEngineSection(id: $0.id, projects: $0.projects, index: $0.index,
                                         header: AnyView(EmptyView()))
            }
        }
        let empty = MacSidebarGroups(local: local(), remotes: [remote(server, name: "Server")], registry: [server])
        XCTAssertTrue(SessionListEngineSection.listNothing(sections(empty), .projects))
        XCTAssertTrue(SessionListEngineSection.listNothing(sections(empty), .active))
        var offered = sections(empty)
        offered[1].koeBand = AnyView(EmptyView())
        XCTAssertFalse(SessionListEngineSection.listNothing(offered, .projects))
        XCTAssertTrue(SessionListEngineSection.listNothing(offered, .active))

        let stopped = session("stopped", project: api)
        let oneWithRows = MacSidebarGroups(local: local(),
                                           remotes: [remote(server, name: "Server", sessions: [stopped],
                                                            projects: [project(api, "api")])],
                                           registry: [server])
        let shown = sections(oneWithRows)
        XCTAssertEqual(shown.map { $0.listsNothing(.projects) }, [true, false], "the local group alone is empty")
        XCTAssertFalse(SessionListEngineSection.listNothing(shown, .projects))
        XCTAssertTrue(SessionListEngineSection.listNothing(shown, .active), "nothing runs anywhere")

        let running = session("running", project: api, running: true)
        let runningKoe = session("Koe", running: true, koe: true)
        let active = sections(MacSidebarGroups(
            local: local(), remotes: [remote(server, name: "Server", sessions: [running, runningKoe],
                                             projects: [project(api, "api")])], registry: [server]))
        XCTAssertEqual(active.map { $0.listsNothing(.active) }, [true, false])
        XCTAssertFalse(SessionListEngineSection.listNothing(active, .active))
        XCTAssertFalse(SessionListEngineSection<SessionSnapshot>.listNothing([], .projects), "no groups, no engine text")
    }

    // MARK: Order

    func testTheLocalGroupGoesFirstAndTheRemoteOnesInTheRegistrysOrderOnceEach() {
        let groups = MacSidebarGroups(local: local(),
                                      remotes: [remote(studio, name: "Mac mini"), remote(server, name: "Server")],
                                      registry: [server, studio, server])

        XCTAssertEqual(groups.groups.map(\.id), [MacEngines.localKey, server, studio])
        XCTAssertEqual(groups.groups.map(\.isLocal), [true, false, false])
    }

    func testARemoteSourceClaimingToBeLocalGetsNoGroup() {
        var impostor = remote(server, name: "Studio")
        impostor.isLocal = true
        let groups = MacSidebarGroups(local: local(), remotes: [impostor], registry: [server])

        XCTAssertEqual(groups.groups.map(\.id), [MacEngines.localKey])
    }

    // MARK: Offline

    func testAnOfflineEngineKeepsItsRowsDisabledAndTheLocalOnesStayEnabled() throws {
        let mine = session("mine")
        let theirs = session("theirs", project: sharedProject)
        let groups = MacSidebarGroups(
            local: local(sessions: [mine]),
            remotes: [remote(server, name: "Server", state: .offline("Connection refused"), sessions: [theirs],
                             projects: [project(sharedProject, "api")])],
            registry: [server])

        let group = try XCTUnwrap(groups.group(server))
        XCTAssertFalse(group.isEnabled)
        XCTAssertEqual(group.state, .offline("Connection refused"))
        XCTAssertEqual(group.projects.map(\.name), ["api"])
        XCTAssertEqual(group.index.aggregate(for: sharedProject).others.map(\.id), [theirs.id])
        XCTAssertFalse(groups.group(ofSession: theirs.id)?.isEnabled == true)
        XCTAssertTrue(groups.group(ofSession: mine.id)?.isEnabled == true)
        XCTAssertTrue(groups.group(MacEngines.localKey)?.isEnabled == true)
    }

    func testAConnectingEngineIsDisabledUntilItIsConnected() {
        let theirs = session("theirs")
        let connecting = MacSidebarGroups(local: local(),
                                          remotes: [remote(server, name: "Server", state: .connecting, sessions: [theirs])],
                                          registry: [server])
        XCTAssertFalse(connecting.group(ofSession: theirs.id)?.isEnabled == true)

        let back = MacSidebarGroups(local: local(),
                                    remotes: [remote(server, name: "Server", sessions: [theirs])],
                                    registry: [server])
        XCTAssertTrue(back.group(ofSession: theirs.id)?.isEnabled == true)
    }

    func testTheLocalEngineOfflineShowsItsStateAndKeepsItsRows() {
        let mine = session("mine")
        let groups = MacSidebarGroups(local: local(state: .offline(nil), sessions: [mine]),
                                      remotes: [remote(server, name: "Server")], registry: [server])

        XCTAssertEqual(groups.groups.first?.state, .offline(nil))
        XCTAssertTrue(groups.group(ofSession: mine.id)?.isEnabled == true)
        XCTAssertTrue(groups.group(server)?.isEnabled == true)
    }

    // MARK: The same project in two engines

    func testTheSameProjectInTwoEnginesIsTwoEntriesEachWithItsOwnSessions() throws {
        let mine = session("mine", project: sharedProject, running: true)
        let theirs = session("theirs", project: sharedProject)
        let groups = MacSidebarGroups(
            local: local(sessions: [mine], projects: [project(sharedProject, "api")]),
            remotes: [remote(server, name: "Server", sessions: [theirs], projects: [project(sharedProject, "api")])],
            registry: [server])

        let localGroup = try XCTUnwrap(groups.group(MacEngines.localKey))
        let serverGroup = try XCTUnwrap(groups.group(server))
        XCTAssertEqual(localGroup.projects.map(\.id), [sharedProject])
        XCTAssertEqual(serverGroup.projects.map(\.id), [sharedProject])
        XCTAssertEqual(localGroup.index.aggregate(for: sharedProject).others.map(\.id), [mine.id])
        XCTAssertEqual(localGroup.index.aggregate(for: sharedProject).runningIds, [mine.id])
        XCTAssertEqual(serverGroup.index.aggregate(for: sharedProject).others.map(\.id), [theirs.id])
        XCTAssertFalse(serverGroup.index.aggregate(for: sharedProject).hasRunning)
    }

    // MARK: Names

    func testARemoteEnginesNamesShowOnOneBoundedLine() throws {
        let long = String(repeating: "x", count: 500)
        let theirs = session("build\n\u{1B}[31mfake\tgroup", project: sharedProject)
        let other = session(long)
        let groups = MacSidebarGroups(
            local: local(),
            remotes: [remote(server, name: "Ser\u{0}ver\n\nEvil", sessions: [theirs, other],
                             projects: [project(sharedProject, "api\r\nStudio")])],
            registry: [server])

        let group = try XCTUnwrap(groups.group(server))
        XCTAssertEqual(group.name, "Ser ver Evil")
        XCTAssertEqual(group.projects.first?.name, "api Studio")
        XCTAssertEqual(group.projects.first?.rootDirectory, "/work/api")
        let names = group.index.aggregate(for: sharedProject).others.map(\.name) + group.index.orphans.map(\.name)
        XCTAssertEqual(names.first, "build [31mfake group")
        XCTAssertEqual(names.last?.count, MacSidebarGroups.maxRowNameLength)
        XCTAssertTrue(names.last?.hasSuffix("…") == true)
        XCTAssertFalse(names.contains { $0.contains("\n") || $0.contains("\u{1B}") })
    }

    func testTheLocalEnginesNamesStayAsTheyAre() {
        let mine = session("two\nlines")
        let groups = MacSidebarGroups(local: local(sessions: [mine]), remotes: [], registry: [])

        XCTAssertEqual(groups.groups.first?.index.orphans.first?.name, "two\nlines")
    }

    func testARemoteEngineNamedLikeTheLocalOneOrAnotherIsToldApartByItsHost() {
        let groups = MacSidebarGroups(
            local: local(name: "Studio"),
            remotes: [remote(server, name: "Studio", host: "192.0.2.10"),
                      remote(studio, name: "Box", host: "box.local"),
                      remote(sharedProject, name: "Box", host: "")],
            registry: [server, studio, sharedProject])

        XCTAssertEqual(groups.groups.map(\.name),
                       ["Studio", L10n.engineNameWithHost(name: "Studio", host: "192.0.2.10"),
                        L10n.engineNameWithHost(name: "Box", host: "box.local"), "Box"])
        XCTAssertEqual(groups.groups.filter(\.isLocal).map(\.id), [MacEngines.localKey])
    }

    /// Reached through remote access only, a remote engine named like the local one has no
    /// host to tell it apart: its group, and the labels of its sessions' notifications, say so.
    func testARemoteEngineWithTheLocalNameAndNoHostNeverReadsAsTheLocalOne() {
        let row = session("api")
        let groups = MacSidebarGroups(local: local(name: "Studio"),
                                      remotes: [remote(server, name: "Studio\n", sessions: [row])],
                                      registry: [server])

        let name = groups.group(server)?.name
        XCTAssertNotEqual(name, "Studio")
        XCTAssertEqual(name, L10n.engineNameWithHost(name: "Studio", host: L10n.enginesRemoteAccess))
        XCTAssertEqual(groups.engineLabel(of: server), name)
        XCTAssertEqual(groups.engineLabel(ofSession: row.id), name)
        XCTAssertEqual(groups.engineLabel(of: MacEngines.localKey), "Studio")
    }

    // MARK: Koe

    func testARemoteEnginesKoeIsTheFirstRowOfItsGroupOnlyWhenItHasOne() throws {
        let koeId = UUID()
        let koe = session("Koe", id: koeId, running: true, koe: true)
        let theirs = session("theirs")
        let localKoe = session("Koe", koe: true)
        let groups = MacSidebarGroups(
            local: local(sessions: [localKoe]),
            remotes: [remote(server, name: "Server", sessions: [theirs, koe]),
                      remote(studio, name: "Mac mini", sessions: [session("other")])],
            registry: [server, studio])

        let serverGroup = try XCTUnwrap(groups.group(server))
        XCTAssertEqual(serverGroup.koe?.id, koeId)
        XCTAssertFalse(serverGroup.index.orphans.contains { $0.id == koeId })
        XCTAssertTrue(serverGroup.sessionIds.contains(koeId))
        XCTAssertEqual(groups.engineLabel(ofSession: koeId), "Server")
        XCTAssertNil(groups.group(studio)?.koe)
        // The local Koe is the band at the foot, never a row of the local group.
        XCTAssertNil(groups.group(MacEngines.localKey)?.koe)
    }

    // MARK: The window's selection and shortcuts

    func testAShownRemoteSessionIsStaleOnlyWhenItsEngineIsForgottenOrNoLongerHasIt() {
        let kept = session("kept")
        let groups = MacSidebarGroups(local: local(), remotes: [remote(server, name: "Server", sessions: [kept])],
                                      registry: [server])
        XCTAssertFalse(groups.isStale(RemoteSelection(engine: server, session: kept.id)))
        XCTAssertTrue(groups.isStale(RemoteSelection(engine: server, session: UUID())), "deleted on its engine")

        let offline = MacSidebarGroups(local: local(), remotes: [remote(server, name: "Server", state: .offline(nil))],
                                       registry: [server])
        XCTAssertFalse(offline.isStale(RemoteSelection(engine: server, session: kept.id)),
                       "an offline engine's session stays shown")

        let forgotten = MacSidebarGroups(local: local(), remotes: [remote(server, name: "Server", sessions: [kept])],
                                         registry: [])
        XCTAssertTrue(forgotten.isStale(RemoteSelection(engine: server, session: kept.id)))
        XCTAssertTrue(groups.isStale(RemoteSelection(engine: MacEngines.localKey, session: kept.id)),
                      "the local engine is never a remote selection")
    }

    func testARemoteSessionsTitleKnowsItsProjectAndItsProjectsOtherRunningSessionsInItsEngineOnly() throws {
        let api = UUID()
        let main = session("main", project: api, running: true)
        let other = session("other", project: api, running: true, order: 1)
        let stopped = session("stopped", project: api, order: 2)
        let loose = session("loose", running: true)
        let projectInServer = ProjectSummary(id: api, name: "API", color: "blue", icon: "folder.fill",
                                             rootDirectory: "/srv/api", mainSessionId: main.id)
        // The same project id with a running session in the local engine never shows up.
        let localTwin = session("twin", project: api, running: true)
        let groups = MacSidebarGroups(
            local: local(sessions: [localTwin], projects: [project(api, "API")]),
            remotes: [remote(server, name: "Server", sessions: [main, other, stopped, loose],
                             projects: [projectInServer])],
            registry: [server])
        let group = try XCTUnwrap(groups.group(server))

        let title = try XCTUnwrap(MacRemoteTitle(group: group, session: main.id))
        XCTAssertEqual(title.current.name, "main")
        XCTAssertEqual(title.current.projectName, "API")
        // Its project's part makes a new session there, on that engine.
        XCTAssertEqual(title.project, EngineProjectRef(engine: server, project: api))
        XCTAssertNil(try XCTUnwrap(MacRemoteTitle(group: group, session: loose.id)).project, "a loose session has no project part")
        XCTAssertEqual(title.siblings.map(\.name), ["other"])
        XCTAssertEqual(try XCTUnwrap(MacRemoteTitle(group: group, session: loose.id)).siblings, [],
                       "a loose session's siblings are the other loose running ones")
        XCTAssertNil(MacRemoteTitle(group: group, session: localTwin.id), "not a session of that engine")
        // What the title's menu, its row's, takes: the main session goes with its project and is not deleted.
        XCTAssertEqual(title.config.id, main.id)
        XCTAssertEqual(title.mainOf, api)
        XCTAssertTrue(title.isRunning)
        XCTAssertTrue(title.isEnabled)
        let otherTitle = try XCTUnwrap(MacRemoteTitle(group: group, session: other.id))
        XCTAssertNil(otherTitle.mainOf)
        XCTAssertEqual(otherTitle.siblings.map(\.name), ["main"])

        let offline = MacSidebarGroups(
            local: local(),
            remotes: [remote(server, name: "Server", state: .offline(nil), sessions: [main, other],
                             projects: [projectInServer])],
            registry: [server])
        let offlineTitle = try XCTUnwrap(MacRemoteTitle(group: try XCTUnwrap(offline.group(server)), session: main.id))
        XCTAssertEqual(offlineTitle.current.name, "main", "the title stays while the engine is offline")
        XCTAssertEqual(offlineTitle.siblings, [], "an offline engine's sessions are not offered")
        XCTAssertFalse(offlineTitle.isEnabled, "an offline engine's menu offers nothing")
    }

    func testAShownRemoteProjectIsStaleOnlyWhenItsEngineIsForgottenOrNoLongerHasIt() {
        let api = project(sharedProject, "api")
        let groups = MacSidebarGroups(local: local(), remotes: [remote(server, name: "Server", projects: [api])],
                                      registry: [server])
        XCTAssertFalse(groups.isStale(EngineProjectRef(engine: server, project: api.id)))
        XCTAssertTrue(groups.isStale(EngineProjectRef(engine: server, project: UUID())))
        XCTAssertTrue(MacSidebarGroups(local: local(), remotes: [], registry: [])
            .isStale(EngineProjectRef(engine: server, project: api.id)))
    }

    func testLocalCycleFollowsTheSidebarAndKeepsKoeInPlace() {
        let main = session("main", project: sharedProject)
        let old = session("old", project: sharedProject)
        let newest = session("new", project: sharedProject, order: -1)
        let koe = session("Koe", koe: true)
        let attached = [main.id, koe.id, old.id, newest.id]
        let index = SidebarIndex(projects: [(id: sharedProject, mainSessionId: main.id)],
                                 sessions: [newest, old, main, koe], runningIds: Set(attached))
        XCTAssertEqual(index.localCycleOrder(attached, in: [project(sharedProject, "api")]),
                       [main.id, koe.id, newest.id, old.id])
    }

    func testCtrlTabGoesThroughTheLocalSessionsThenEachConnectedEnginesAndSkipsTheOfflineOnes() {
        let localA = UUID(), localB = UUID()
        let main = session("main", project: sharedProject, running: true)
        let other = session("other", project: sharedProject, running: true, order: 1)
        let stopped = session("stopped", project: sharedProject, order: 2)
        let koe = session("Koe", running: true, koe: true)
        let withMain = ProjectSummary(id: sharedProject, name: "api", color: "blue", icon: "folder.fill",
                                      rootDirectory: "/work/api", mainSessionId: main.id)
        let down = session("down", running: true)
        let groups = MacSidebarGroups(
            local: local(),
            remotes: [remote(server, name: "Server", sessions: [other, koe, main, stopped], projects: [withMain]),
                      remote(studio, name: "Studio 2", state: .offline("refused"), sessions: [down])],
            registry: [server, studio])
        let order = groups.cycleOrder(localRunning: [localA, localB])
        XCTAssertEqual(order, [localA, localB, koe.id, main.id, other.id])

        XCTAssertEqual(MacSidebarGroups.adjacent(in: order, from: localB, forward: true), koe.id)
        XCTAssertEqual(MacSidebarGroups.adjacent(in: order, from: other.id, forward: true), localA, "round")
        XCTAssertEqual(MacSidebarGroups.adjacent(in: order, from: localA, forward: false), other.id)
        XCTAssertNil(MacSidebarGroups.adjacent(in: [localA], from: localA, forward: true))
    }
}
