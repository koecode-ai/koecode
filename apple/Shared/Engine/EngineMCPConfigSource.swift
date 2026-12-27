// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import Foundation
import KoeWire
import Observation

/// The MCP servers of a project on the engine: what the project's MCP tab
/// shows and does, through the engine's `mcp_config.*` methods. KoeWire has no event for it:
/// the state is read when the tab opens and again after each write. The user scope is
/// `EngineUserMCPServers` below.
@MainActor @Observable
final class EngineMCPConfigSource {
    let projectId: UUID
    /// The state as the tab draws it; nil until the first `mcp_config.get` answered.
    private(set) var state: ProjectMCPState?
    /// The engine's own answer, kept for the tab's tests and diagnostics.
    private(set) var servers: [KoeWire.McpServer] = []
    private(set) var status: EngineDataStatus = .loading
    /// A write in flight: the tab disables its rows meanwhile.
    private(set) var isWorking = false
    private(set) var toolListings: [MCPServerDefinition: MCPToolListing] = [:]
    private(set) var loadingTools: Set<MCPServerDefinition> = []

    @ObservationIgnored private let engine: EngineClientProvider

    init(projectId: UUID, engine: @escaping EngineClientProvider) {
        self.projectId = projectId
        self.engine = engine
    }

    private var projectID: String { EngineID.wire(projectId) }

    // MARK: Reading

    /// `mcp_config.get` of the project. A failure leaves the status saying why; the state of
    /// the app is never shown in its place.
    func load() async {
        #if DEBUG
        if isDemo { return }
        #endif
        do {
            try await reload()
        } catch {
            status = EngineDataStatus.from(error)
        }
    }

    private func reload() async throws {
        // The tab has no loop behind it: without the limit a first read that waits for the
        // engine would say «Conectando…» for as long as the engine takes.
        let client = try await EngineWait.client(engine) { [weak self] in
            if self?.status == .loading { self?.status = .offline }
        }
        let result = try await client.call(RPCMethods.McpConfigGet.self, .init(projectID: projectID))
        servers = result.servers
        state = EngineMCPConfigWire.state(result)
        status = .ready
    }

    #if DEBUG
    /// The screenshot demo's state, with no engine behind it: `load` keeps it.
    @ObservationIgnored private var isDemo = false

    func showForDemo(_ result: McpConfigGetResult) {
        isDemo = true
        servers = result.servers
        state = EngineMCPConfigWire.state(result)
        status = .ready
    }
    #endif

    func parse(_ text: String) async throws -> [McpServer] {
        try await EngineMCPConfigWire.parse(text, client: engine())
    }

    // MARK: Writing (each one reads the state again: there is no event)

    func setEnabled(_ server: MCPEffectiveServer, enabled: Bool) async throws {
        try await write { client, project in
            _ = try await client.call(RPCMethods.McpConfigSetEnabled.self,
                                      .init(projectID: project, name: server.name, enabled: enabled))
        }
    }

    /// A local copy of a user or project server, which replaces it in the project's folders.
    func customize(_ server: MCPEffectiveServer) async throws {
        try await write { client, project in
            _ = try await client.call(RPCMethods.McpConfigCustomize.self, .init(projectID: project, name: server.name),
                                      timeout: Self.cliTimeout)
        }
    }

    /// Removes the local copy: the user or project server applies again.
    func revert(_ server: MCPEffectiveServer) async throws {
        try await write { client, project in
            _ = try await client.call(RPCMethods.McpConfigRevert.self, .init(projectID: project, name: server.name),
                                      timeout: Self.cliTimeout)
        }
    }

    /// A local server (from every folder) or a project server (from its `.mcp.json`); a
    /// local copy of a global server goes back to the global one, as in the app.
    func remove(_ server: MCPEffectiveServer) async throws {
        if server.isOverride {
            try await revert(server)
            return
        }
        guard let scope = EngineMCPConfigWire.origin(server.scope) else { return }
        try await write { client, project in
            _ = try await client.call(RPCMethods.McpConfigRemove.self,
                                      .init(projectID: project, scope: scope, name: server.name),
                                      timeout: Self.cliTimeout)
        }
    }

    /// «Guardar en el proyecto», one call: the engine saves the local server among the project's own,
    /// with its name, definition and switch, and removes its local copies. The project's own wins over
    /// it already, so the project's sessions get the same server all the while. When the copies cannot
    /// be removed the server comes back marked (`hasLocalCopy`), and the same call removes them.
    func saveToProject(_ server: MCPEffectiveServer) async throws {
        guard server.isInClaudeCodeConfig else { return }
        try await write(name: server.name) { client, project in
            _ = try await client.call(RPCMethods.McpConfigSaveToProject.self,
                                      .init(projectID: project, name: server.name),
                                      timeout: Self.cliTimeout)
        }
    }

    /// Adds or changes one of the project's own servers, or a local or project server;
    /// `original` is the name it had when the editor opened (nil for a new one).
    func save(scope: MCPScope, name: String, definition: MCPServerDefinition, original: String?) async throws {
        guard let origin = EngineMCPConfigWire.origin(scope), origin != .user else { return }
        // The engine reads an absent `original_name` as `name` and overwrites, so a new server
        // with a name the scope has is refused here.
        if original == nil, EngineMCPConfigWire.hasServer(named: name, in: origin, servers) {
            throw MCPConfigError.nameTaken(name)
        }
        try await write(name: name) { client, project in
            _ = try await client.call(RPCMethods.McpConfigSave.self, .init(
                projectID: project, scope: origin, name: name, originalName: original,
                definition: EngineMCPConfigWire.definition(definition)), timeout: Self.cliTimeout)
        }
    }

    /// Denies or allows one tool of a server in every folder of the project.
    func setTool(_ tool: String, of server: MCPEffectiveServer, denied: Bool) async throws {
        try await write { client, project in
            _ = try await client.call(RPCMethods.McpConfigSetToolDenied.self,
                                      .init(projectID: project, server: server.name, tool: tool, denied: denied))
        }
    }

    private func write(name: String? = nil,
                       _ change: @escaping (EngineClient, String) async throws -> Void) async throws {
        isWorking = true
        defer { isWorking = false }
        do {
            let client = try await engine()
            try await change(client, projectID)
        } catch {
            // What the engine did before failing is shown, as the app does after a failed write.
            try? await reload()
            throw EngineMCPConfigWire.appError(error, name: name)
        }
        do {
            try await reload()
        } catch {
            status = EngineDataStatus.from(error)
            throw EngineMCPConfigWire.appError(error, name: name)
        }
    }

    /// `claude mcp` commands the engine runs for these methods take their time.
    private static let cliTimeout: Duration = .seconds(30)

    // MARK: Tools

    /// `mcp_config.list_tools` of a server in effect at the project's root.
    func listTools(_ server: MCPEffectiveServer, refresh: Bool = false) async {
        let definition = server.definition
        if !refresh, toolListings[definition] != nil { return }
        guard !loadingTools.contains(definition) else { return }
        loadingTools.insert(definition)
        defer { loadingTools.remove(definition) }
        do {
            let client = try await engine()
            let result = try await client.call(RPCMethods.McpConfigListTools.self,
                                               .init(projectID: projectID, name: server.name, refresh: refresh),
                                               timeout: .seconds(20))
            toolListings[definition] = EngineMCPConfigWire.listing(result)
        } catch {
            toolListings[definition] = .failed(EngineDataError.message(error))
        }
    }
}

/// The user's MCP servers on the engine (`mcp_config.user_servers`, and `mcp_config.save` /
/// `mcp_config.remove` with `scope: user`): what Settings › MCP Servers shows, so the servers reach every agent and the app runs no `claude mcp` and reads
/// no `~/.claude.json`. Like a project's, it has no event: it is read when the section opens and
/// again after each write.
@MainActor @Observable
final class EngineUserMCPServers {
    #if DEBUG
    private var isPreview = false

    func showForDemo(_ rows: [McpServer], pending: Bool) {
        isPreview = true
        self.rows = rows
        self.pending = pending ? ["idle", "busy"] : []
        readyToRestart = pending ? ["idle"] : []
        status = .ready
    }
    #endif

    private(set) var rows: [McpServer] = []
    private(set) var pending: [String] = []
    private(set) var readyToRestart: Set<String> = []

    func parse(_ text: String) async throws -> [McpServer] {
        try await EngineMCPConfigWire.parse(text, client: engine())
    }

    func toggle(_ server: McpServer) async throws {
        try await write { client in
            _ = try await client.call(RPCMethods.McpConfigSetUserEnabled.self,
                                      .init(name: server.name, enabled: !server.enabled))
        }
    }

    private static func idle(_ client: EngineClient) async throws -> Set<String> {
        let result = try await client.call(RPCMethods.SessionList.self, .init())
        return Set(result.sessions.filter {
            $0.status == .running && $0.activity == .idle && $0.pendingPermission == nil &&
            $0.activeSubagentIDs.isEmpty && $0.awaitingReplySince == nil
        }.map(\.id))
    }

    func restart() async throws {
        let candidates = readyToRestart
        try await write { client in
            let current = try await client.call(RPCMethods.McpConfigUserServers.self, .init())
            for id in (current.pendingSessionIDs ?? []) where candidates.contains(id) {
                guard try await Self.idle(client).contains(id) else { continue }
                _ = try await client.call(RPCMethods.SessionClose.self, .init(sessionID: id))
                _ = try await client.call(RPCMethods.SessionStart.self, .init(sessionID: id))
            }
        }
    }

    var servers: [String: MCPServerDefinition] {
        Dictionary(uniqueKeysWithValues: rows.map { ($0.name, EngineMCPConfigWire.definition($0.definition)) })
    }
    private(set) var status: EngineDataStatus = .loading
    /// A write in flight: the section disables its rows meanwhile.
    private(set) var isWorking = false
    @ObservationIgnored private let engine: EngineClientProvider

    init(engine: @escaping EngineClientProvider) {
        self.engine = engine
    }

    /// `mcp_config.user_servers`. A failure leaves the status saying why and throws it for the
    /// section's error line; the servers of `~/.claude.json` are never shown in their place.
    func load() async throws {
        #if DEBUG
        if isPreview { return }
        #endif
        do {
            try await reload()
        } catch {
            status = EngineDataStatus.from(error)
            throw EngineMCPConfigWire.appError(error, name: nil)
        }
    }

    private func reload() async throws {
        let client = try await EngineWait.client(engine) { [weak self] in
            if self?.status == .loading { self?.status = .offline }
        }
        let result = try await client.call(RPCMethods.McpConfigUserServers.self, .init())
        rows = result.servers
        pending = result.pendingSessionIDs ?? []
        readyToRestart = []
        if !pending.isEmpty {
            let idle = try await Self.idle(client)
            readyToRestart = idle.intersection(pending)
        }
        status = .ready
    }

    /// Adds or changes a server; `original` is the name it had when the editor opened (nil for
    /// a new one).
    func save(name: String, definition: MCPServerDefinition, original: String?) async throws {
        // The engine reads an absent `original_name` as `name` and overwrites: a new server (or
        // a rename) onto a name the user already has is refused here.
        if original != name, servers[name] != nil {
            throw MCPConfigError.nameTaken(name)
        }
        try await write(name: name) { client in
            _ = try await client.call(RPCMethods.McpConfigSave.self, .init(
                scope: .user, name: name, originalName: original == name ? nil : original,
                definition: EngineMCPConfigWire.definition(definition)), timeout: Self.cliTimeout)
        }
    }

    func remove(_ name: String) async throws {
        try await write { client in
            _ = try await client.call(RPCMethods.McpConfigRemove.self, .init(scope: .user, name: name),
                                      timeout: Self.cliTimeout)
        }
    }

    private func write(name: String? = nil, _ change: @escaping (EngineClient) async throws -> Void) async throws {
        isWorking = true
        defer { isWorking = false }
        do {
            let client = try await engine()
            try await change(client)
        } catch {
            // What the engine did before failing is shown.
            try? await reload()
            throw EngineMCPConfigWire.appError(error, name: name)
        }
        do {
            try await reload()
        } catch {
            status = EngineDataStatus.from(error)
            throw EngineMCPConfigWire.appError(error, name: name)
        }
    }

    /// The engine runs `claude mcp` for the user's servers: it takes its time.
    private static let cliTimeout: Duration = .seconds(30)
}

/// An engine error the app has no `MCPConfigError` for, worded for the editor's error line.
struct EngineMCPConfigFailure: LocalizedError, Equatable {
    let message: String
    var errorDescription: String? { message }
}

/// The conversions between the engine's MCP configuration values and the editor's types.
nonisolated enum EngineMCPConfigWire {
    static func parse(_ text: String, client: EngineClient) async throws -> [McpServer] {
        do {
            return try await client.call(RPCMethods.McpConfigParse.self, .init(text: text)).servers
        } catch {
            throw appError(error, name: nil)
        }
    }

    static func state(_ result: McpConfigGetResult) -> ProjectMCPState {
        let folders = result.folders.map { MCPFolderConfig(folder: URL(fileURLWithPath: $0, isDirectory: true),
                                                           configKey: $0) }
        var root = folders.first ?? MCPFolderConfig(folder: URL(fileURLWithPath: "/", isDirectory: true), configKey: "")
        root.localDenyRules = Set(result.servers.flatMap { server in
            (server.deniedTools ?? []).map { MCPPermissionRule.tool($0, of: server.name) }
        })
        var differing: [String: [String]] = [:]
        for server in result.servers {
            if let paths = server.differingFolders, !paths.isEmpty {
                differing[server.name] = paths.map { URL(fileURLWithPath: $0).lastPathComponent }
            }
        }
        return ProjectMCPState(root: root, folders: [root] + folders.dropFirst(),
                               scope: MCPProjectScope(folders: result.folders),
                               servers: result.servers.compactMap(server), differingFolders: differing)
    }

    static func server(_ wire: KoeWire.McpServer) -> MCPEffectiveServer? {
        guard let scope = scope(wire.origin) else { return nil }
        let definition = definition(wire.definition)
        let projectFile = wire.projectFile.map { URL(fileURLWithPath: $0) }
        // The engine says whether a local server covers a global one, not which: the tab only
        // needs to know there is one (`isOverride`).
        let covered = wire.overrides ? definition : nil
        return MCPEffectiveServer(
            name: wire.name,
            scope: scope,
            definition: definition,
            isDisabled: wire.disabled,
            approval: wire.approval.flatMap(approval),
            userDefinition: scope == .user ? definition : (projectFile == nil ? covered : nil),
            projectDefinition: scope == .project ? definition : (projectFile != nil ? covered : nil),
            projectFile: projectFile,
            missingValues: wire.missingValues ?? [],
            agentsSkipping: wire.agentsSkipping ?? [],
            hasLocalCopy: wire.localCopy ?? false, disabledByUser: wire.disabledByUser ?? false)
    }

    /// Whether the project's root has a server of that name in that scope: a local one is
    /// always the one in effect; a project one has its `.mcp.json`.
    static func hasServer(named name: String, in origin: McpServerOrigin, _ servers: [KoeWire.McpServer]) -> Bool {
        guard let server = servers.first(where: { $0.name == name }) else { return false }
        switch origin {
        case .engine: return server.origin == .engine
        case .local: return server.origin == .local
        case .project: return server.projectFile != nil
        default: return false
        }
    }

    static func scope(_ origin: McpServerOrigin) -> MCPScope? {
        switch origin {
        case .user: return .user
        case .project: return .project
        case .local: return .local
        case .engine: return .engine
        case .unknown: return nil
        }
    }

    static func origin(_ scope: MCPScope) -> McpServerOrigin? {
        switch scope {
        case .engine: return .engine
        case .user: return .user
        case .project: return .project
        case .local: return .local
        case .builtIn: return nil
        }
    }

    static func approval(_ approval: McpApproval) -> MCPProjectApproval? {
        switch approval {
        case .approved: return .approved
        case .pending: return .pending
        case .rejected: return .rejected
        case .unknown: return nil
        }
    }

    static func definition(_ wire: McpServerDefinition) -> MCPServerDefinition {
        let transport: MCPTransport
        switch wire.type {
        case .http: transport = .http
        case .sse: transport = .sse
        default: transport = .stdio
        }
        return MCPServerDefinition(
            transport: transport,
            command: wire.command ?? "",
            args: wire.args ?? [],
            env: pairs(wire.env),
            url: wire.url ?? "",
            headers: pairs(wire.headers),
            extra: (wire.extra ?? [:]).mapValues(json))
    }

    static func definition(_ app: MCPServerDefinition) -> McpServerDefinition {
        let dict = { (pairs: [MCPKeyValue]) -> [String: String]? in
            let kept = pairs.filter { !$0.key.isEmpty }
            guard !kept.isEmpty else { return nil }
            return Dictionary(kept.map { ($0.key, $0.value) }, uniquingKeysWith: { _, last in last })
        }
        var wire = McpServerDefinition(type: McpTransport(rawValue: app.transport.rawValue))
        switch app.transport {
        case .stdio:
            wire.command = app.command
            wire.args = app.args
            wire.env = dict(app.env)
        case .http, .sse:
            wire.url = app.url
            wire.headers = dict(app.headers)
        }
        // Absent keeps the extra keys of the server being changed.
        wire.extra = app.extra.isEmpty ? nil : app.extra.mapValues(koe)
        return wire
    }

    private static func pairs(_ dict: [String: String]?) -> [MCPKeyValue] {
        (dict ?? [:]).keys.sorted().map { MCPKeyValue(key: $0, value: dict?[$0] ?? "") }
    }

    static func json(_ value: KoeValue) -> JSONValue {
        switch value {
        case .nil: return .null
        case .bool(let bool): return .bool(bool)
        case .int(let int): return .int(Int(int))
        case .uint(let uint): return uint <= UInt64(Int.max) ? .int(Int(uint)) : .double(Double(uint))
        case .double(let double): return .double(double)
        case .string(let string): return .string(string)
        case .binary(let data): return .string(data.base64EncodedString())
        case .array(let values): return .array(values.map(json))
        case .map(let dict): return .object(dict.mapValues(json))
        }
    }

    static func koe(_ value: JSONValue) -> KoeValue {
        switch value {
        case .null: return .nil
        case .bool(let bool): return .bool(bool)
        case .int(let int): return .int(Int64(int))
        case .double(let double): return .double(double)
        case .string(let string): return .string(string)
        case .array(let values): return .array(values.map(koe))
        case .object(let dict): return .map(dict.mapValues(koe))
        }
    }

    static func listing(_ result: McpConfigListToolsResult) -> MCPToolListing {
        switch result.status {
        case .listed:
            return .tools((result.tools ?? []).map { MCPToolInfo(name: $0.name, description: $0.description ?? "") })
        case .needsAuth: return .needsAuth
        case .notListable: return .unsupported
        case .failed, .unknown: return .failed(result.message ?? "")
        }
    }

    /// An engine error as the editor's own errors: a name another server has is
    /// `nameTaken`; the rest keep the engine's reason.
    static func appError(_ error: Error, name: String?) -> Error {
        if case .engine(let engine) = error as? EngineRPCError, engine.code == .conflict, let name {
            return MCPConfigError.nameTaken(name)
        }
        return EngineMCPConfigFailure(message: EngineDataError.message(error))
    }
}
