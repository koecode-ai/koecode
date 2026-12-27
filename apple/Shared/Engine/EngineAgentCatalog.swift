// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import Foundation
import KoeWire
import Observation

// The agents an engine can run as sessions: the catalogue
// `agents.list` gives, replaced whole by each `agents.changed`, and the choices «New session»
// draws from it. The app keeps no list of its own.

/// One engine's catalogue as last read; until then `isLoaded` is false and `agents` empty.
nonisolated struct EngineAgentCatalogList: EngineMirrorRules {
    static let eventTypes: Set<KoeWire.MessageType> = [.agentsChanged]

    private(set) var isLoaded = false
    /// In the catalogue's order: the native agents, the included ACP agents, then the user's.
    private(set) var agents: [CatalogAgent] = []

    init() {}

    init(agents: [CatalogAgent]) {
        isLoaded = true
        self.agents = agents
    }

    func follow(_ client: EngineClient) async throws -> (loaded: EngineAgentCatalogList, events: AsyncStream<EngineEvent>) {
        let events = await client.events(Self.eventTypes)
        let result = try await client.call(RPCMethods.AgentsList.self, .init())
        return (EngineAgentCatalogList(agents: result.agents), events)
    }

    mutating func apply(_ event: EngineEvent) -> EngineMirrorOutcome {
        guard case .agentsChanged(let changed) = event.message, isLoaded, changed.agents != agents else {
            return .unchanged
        }
        agents = changed.agents
        return .changed
    }

    /// The choices of «New session»: the catalogue's agents.
    var choices: [AgentChoice] { agents.map(AgentChoice.init(catalog:)) }

    /// The name a session's agent shows: the catalogue's, else the native agent's own, else the
    /// id as the engine gives it. `agent` is `Session.agent` (only `acp` sessions have it).
    func displayName(provider: AgentProvider, agent: String?) -> String {
        let id = provider.catalogId(agent: agent)
        if let entry = agents.first(where: { $0.id == id }) { return entry.name }
        return provider.nativeName ?? id
    }

    /// The name of the agent with catalogue id `catalogID` (the subscription use is keyed by
    /// it): the catalogue's, else the native agent's own, else the id.
    func displayName(catalogID: String) -> String {
        if let entry = agents.first(where: { $0.id == catalogID }) { return entry.name }
        return AgentProvider(rawValue: catalogID).nativeName ?? catalogID
    }
}

/// The icon an agent is drawn with: the one of its catalogue id. The icons come from one
/// source for every app (`../assets/agents`, generated into `Shared/Assets.xcassets/AgentIcons`);
/// which ids have one of their own is only the asset catalogue's to say, so an id without one
/// (the user's ACP agents, a brand drawn generic) falls back to the generic icon when drawn
/// (`AgentIconView`).
nonisolated struct AgentIcon: Hashable, Sendable {
    /// The id of the generic icon, which the engine never gives an agent.
    static let genericID = "generic"
    static let generic = AgentIcon(catalogID: nil)

    /// The catalogue id; `genericID` when there is none.
    let id: String

    init(catalogID: String?) {
        id = catalogID ?? Self.genericID
    }

    /// The icon of a provider's agent: `agent` is `Session.agent` (only `acp` sessions have it).
    init(provider: AgentProvider, agent: String? = nil) {
        self.init(catalogID: provider.catalogId(agent: agent))
    }
}

/// The agent of an existing session, as the engine describes it: what only some agents have
/// (Claude Code's MCP configuration, the agent's terminal) is decided here, by the provider
/// being `claude_code` or by the capabilities the engine announces, never by «it is not some
/// other agent». A provider this app does not know is never taken for Claude Code.
nonisolated struct SessionAgent: Equatable, Sendable {
    /// nil for a shell session.
    let provider: AgentProvider?
    /// `Session.agent`: the catalogue id of an `acp` session's agent.
    let catalogId: String?
    /// nil when the engine announces none.
    let capabilities: [ProviderCapability]?

    init(provider: AgentProvider?, catalogId: String? = nil, capabilities: [ProviderCapability]? = nil) {
        self.provider = provider
        self.catalogId = catalogId
        self.capabilities = capabilities
    }

    init(session: KoeWire.Session) {
        self.init(provider: session.provider, catalogId: session.agent, capabilities: session.providerCapabilities)
    }

    var isClaudeCode: Bool { provider == .claudeCode }
    var usesACPToolTitles: Bool { provider == .acp }

    /// Whether the agent supports `capability`, as the engine announces. Without the list,
    /// only Claude Code is taken to support its own.
    func supports(_ capability: ProviderCapability) -> Bool {
        capabilities.map { $0.contains(capability) } ?? isClaudeCode
    }

    /// Whether the session has an agent's terminal to show; without one it opens in its chat
    /// and offers no chat ⇄ terminal switch. `agent_terminal` is the engine's signal: it
    /// marks every session that has the agent's terminal (also an OpenCode session, which has no
    /// `pty_terminal`), and only Claude Code has `pty_terminal`.
    var hasTerminal: Bool { supports(.agentTerminal) || supports(.ptyTerminal) }

    /// Whether the session switches its permission mode while open
    /// (`session.set_permission_mode`). Only the engine says so: never assumed for Claude Code.
    var switchesPermissionMode: Bool { capabilities?.contains(.permissionModeSwitch) ?? false }

    var icon: AgentIcon { provider.map { AgentIcon(provider: $0, agent: catalogId) } ?? .generic }

    /// The agent's name: the catalogue's, else the native agent's, else the id as the engine
    /// gives it. nil for a shell session.
    func displayName(in catalog: EngineAgentCatalogList) -> String? {
        provider.map { catalog.displayName(provider: $0, agent: catalogId) }
    }
}

nonisolated extension SessionSnapshot {
    /// The session's agent from the engine's listing (`applyAgent(engine:)`).
    var agent: SessionAgent {
        SessionAgent(provider: agentProvider.map(AgentProvider.init(rawValue:)),
                     catalogId: agentCatalogId,
                     capabilities: agentCapabilities?.map(ProviderCapability.init(rawValue:)))
    }

    /// Whether the session shows an agent's terminal. A session without a provider (a shell,
    /// whose terminal is its content, or one the engine has not described yet) keeps it.
    var hasAgentTerminal: Bool {
        agentProvider == nil || agent.hasTerminal
    }
}

nonisolated extension AgentProvider {
    /// The catalogue id of an agent: `Session.agent` for an `acp` agent (only those carry
    /// it), else the provider's value, which is the id the native agents have.
    func catalogId(agent: String?) -> String {
        agent ?? rawValue
    }

    /// The native agents' product names, never translated; nil for an agent only the catalogue
    /// can name.
    var nativeName: String? {
        switch self {
        case .claudeCode: return "Claude Code"
        case .codex: return "Codex"
        case .opencode: return "OpenCode"
        case .acp, .unknown: return nil
        }
    }
}

/// One agent of «New session», and of Koe's agent picker.
nonisolated struct AgentChoice: Identifiable, Equatable, Sendable {
    enum State: Hashable, Sendable {
        case available
        case notInstalled
        /// Installed, but the engine says it cannot run it now (too old…).
        case unavailable
        /// It asked the user to sign in with its own CLI.
        case signedOut
        /// It cannot run Koe (Koe's agent picker only).
        case notEligible

        /// A catalogue entry's state: not installed, unavailable or signed out, in that order.
        init(catalog agent: CatalogAgent) {
            if !agent.installed {
                self = .notInstalled
            } else if agent.unavailable != nil {
                self = .unavailable
            } else if agent.login == .required {
                self = .signedOut
            } else {
                // `unchecked` (and a value this app does not know): the engine cannot tell, so
                // the user may try.
                self = .available
            }
        }

        /// The state `koe.agent` gives; one this app does not know cannot run Koe either.
        init(koe state: KoeWire.KoeAgentState) {
            switch state {
            case .available: self = .available
            case .notInstalled: self = .notInstalled
            case .signedOut: self = .signedOut
            case .notEligible, .unknown: self = .notEligible
            }
        }

        /// The short mark next to an agent's name; nil when it can be chosen. The one wording
        /// of the states, for the pickers and the rows of Settings › Agents.
        var label: String? {
            switch self {
            case .available: return nil
            case .notInstalled: return L10n.agentStateNotInstalled
            case .unavailable: return L10n.agentStateUnavailable
            case .signedOut: return L10n.agentStateSignedOut
            case .notEligible: return L10n.koeAgentStateNotEligible
            }
        }
    }

    /// The catalogue's id, sent as `session.create.agent`.
    let id: String
    let provider: AgentProvider
    /// The catalogue's name, never translated.
    let name: String
    let state: State
    /// The engine's own words on why it cannot run it, already readable.
    let engineReason: String?

    init(id: String, provider: AgentProvider, name: String, state: State = .available,
         engineReason: String? = nil) {
        self.id = id
        self.provider = provider
        self.name = name
        self.state = state
        self.engineReason = engineReason
    }

    init(catalog agent: CatalogAgent) {
        self.init(id: agent.id, provider: agent.provider, name: agent.name, state: State(catalog: agent),
                  engineReason: agent.unavailable.map(EngineText.display))
    }

    /// An agent `koe.agent` lists as one that could run Koe.
    init(koe option: KoeAgentOption) {
        self.init(id: option.agent, provider: option.provider, name: option.name,
                  state: State(koe: option.state))
    }

    /// `id` is already the catalogue id, the one an `acp` agent's icon is chosen by.
    var icon: AgentIcon { AgentIcon(provider: provider, agent: id) }
    var isSelectable: Bool { state == .available }
    /// «New session» lists only installed agents (`SessionAgentForm.offered`); Settings ›
    /// Agents lists them all, with how to install the others.
    /// An installed one may still not run (`isSelectable`).
    var isInstalled: Bool { state != .notInstalled }

    /// The short mark next to its name; nil when it can be chosen.
    var stateLabel: String? { state.label }

    /// Why a session of it cannot be created, and what to do; nil when it can.
    var blockReason: String? {
        switch state {
        case .available: return nil
        case .notInstalled: return engineReason ?? L10n.agentNotInstalledHint(agent: name)
        case .unavailable: return engineReason ?? L10n.agentStateUnavailable
        case .signedOut: return L10n.agentSignInHint(agent: name)
        case .notEligible: return L10n.koeAgentStateNotEligible
        }
    }

    /// Its line in the picker: its name and, when it cannot be chosen, its state.
    var title: String {
        stateLabel.map { L10n.agentChoiceWithState(agent: name, state: $0) } ?? name
    }

    /// What VoiceOver reads: its name and, when it cannot be chosen, its state.
    var accessibilityLabel: String {
        stateLabel.map { "\(name), \($0)" } ?? name
    }
}

/// One engine's catalogue, kept loaded and followed for the views while `start` runs it.
@MainActor @Observable
final class EngineAgentCatalog {
    private(set) var list = EngineAgentCatalogList()
    private(set) var status: EngineDataStatus = .loading
    /// «Check again» is waiting for the engine's `agents.list`.
    private(set) var isChecking = false
    @ObservationIgnored private let worker = EngineMirrorWorker()
    @ObservationIgnored private var engine: EngineClientProvider?

    init() {}

    /// For tests and previews: a catalogue already read.
    init(list: EngineAgentCatalogList) {
        self.list = list
        status = .ready
    }

    var choices: [AgentChoice] { list.choices }

    func start(engine: @escaping EngineClientProvider) {
        self.engine = engine
        worker.start { [weak self] in
            await EngineMirrorLoop.run(EngineAgentCatalogList(), engine: engine,
                                       reloads: AsyncStream { _ in }) { [weak self] update in
                await self?.apply(update)
            }
        }
    }

    func stop() {
        worker.cancel()
    }

    func apply(_ update: EngineMirrorUpdate<EngineAgentCatalogList>) {
        switch update {
        case .list(let fresh):
            if list != fresh { list = fresh }
        case .status(let fresh):
            if status != fresh { status = fresh }
        }
    }

    // MARK: Changes («Check again», the user's ACP agents)

    /// «Check again»: the engine reads its agents again (`agents.list` looks for the CLIs and
    /// their sign-in each time) and the answer replaces the list. Nil when it went through,
    /// else the reason, localized. Nothing goes while a check is in flight.
    @discardableResult
    func checkAgain() async -> String? {
        guard !isChecking, list.isLoaded, let engine else { return nil }
        isChecking = true
        defer { isChecking = false }
        do {
            let result = try await engine().call(RPCMethods.AgentsList.self, .init())
            let fresh = EngineAgentCatalogList(agents: result.agents)
            if list != fresh { list = fresh }
            return nil
        } catch {
            return EngineDataError.message(error)
        }
    }

    /// Adds the user's ACP agent: `commandLine` is split into the executable and its
    /// arguments, and the engine checks the rest. Nil when it was added (the list shows it
    /// at once, before `agents.changed`), else the engine's reason as it came.
    func add(name: String, commandLine: String) async -> String? {
        guard list.isLoaded, let engine else { return L10n.engineDataOffline }
        let words = AgentCommandLine.split(commandLine)
        let params = AgentsAddParams(name: name.trimmingCharacters(in: .whitespacesAndNewlines),
                                     command: words.first ?? "",
                                     args: words.count > 1 ? Array(words.dropFirst()) : nil)
        do {
            // Allow the engine's full minute for ACP startup plus transport and cleanup.
            let result = try await engine().call(RPCMethods.AgentsAdd.self, params, timeout: .seconds(90))
            if !list.agents.contains(where: { $0.id == result.agent.id }) {
                list = EngineAgentCatalogList(agents: list.agents + [result.agent])
            }
            return nil
        } catch {
            return EngineDataError.message(error)
        }
    }

    /// Removes an agent the user added. Nil when it went, else the engine's reason.
    func remove(id: String) async -> String? {
        guard list.isLoaded, let engine else { return L10n.engineDataOffline }
        do {
            _ = try await engine().call(RPCMethods.AgentsRemove.self, .init(id: id))
            if list.agents.contains(where: { $0.id == id }) {
                list = EngineAgentCatalogList(agents: list.agents.filter { $0.id != id })
            }
            return nil
        } catch {
            return EngineDataError.message(error)
        }
    }
}

/// How «Add agent» reads the command the user typed: words split by blanks, with single or
/// double quotes keeping blanks inside one word. No shell runs it: the engine gets the
/// executable and its arguments apart.
nonisolated enum AgentCommandLine {
    static func split(_ line: String) -> [String] {
        var words: [String] = []
        var word = ""
        var inWord = false
        var quote: Character?
        for character in line {
            if let open = quote {
                if character == open { quote = nil } else { word.append(character) }
            } else if character == "\"" || character == "'" {
                quote = character
                inWord = true
            } else if character.isWhitespace {
                if inWord { words.append(word) }
                word = ""
                inWord = false
            } else {
                word.append(character)
                inWord = true
            }
        }
        if inWord { words.append(word) }
        return words
    }

    /// The words as one line `split` reads back: a word that is empty or has blanks or quotes
    /// goes in quotes (single ones when it has double quotes).
    static func join(_ words: [String]) -> String {
        words.map { word in
            guard word.isEmpty || word.contains(where: { $0.isWhitespace || $0 == "\"" || $0 == "'" }) else {
                return word
            }
            return word.contains("\"") ? "'\(word)'" : "\"\(word)\""
        }.joined(separator: " ")
    }
}

extension EngineAgentCatalogList {
    func modelName(_ value: String, agent: String?) -> String {
        (agents.first { $0.id == agent }?.models ?? []).modelName(value)
    }
}

extension Array where Element == PlanModelOption {
    nonisolated func modelName(_ value: String) -> String {
        first { $0.value == value }?.displayName ?? value
    }
}
