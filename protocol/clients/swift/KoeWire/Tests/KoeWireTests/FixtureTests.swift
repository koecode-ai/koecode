// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: MIT

import Foundation
import XCTest

import KoeWire

/// The reference frames of `schema/koewire/fixtures`: each `<name>.msgpack` (the
/// canonical Go encoding) must decode to the same frame as its `<name>.json`,
/// and survive re-encoding as MessagePack and as JSON. Equality is semantic,
/// not byte for byte.
///
/// Names are `<type>.json` or `<type>@<variant>.json`: the frame type is what
/// comes before `@` (types contain dots, so a name is never split on `.`).
/// `rpc@<method>` and `rpc_result@<method>`, or `rpc@<method>@<case>` and
/// `rpc_result@<method>@<case>` for a second fixture of a method, are read with
/// the typed helpers of that method; `rpc_result@error` and
/// `rpc_result@error_<case>` carry an error.
final class FixtureTests: XCTestCase {
    /// `schema/koewire/fixtures`, found from this file: Tests/KoeWireTests →
    /// KoeWire → swift → clients → the engine module root.
    static let fixturesDir: URL = {
        var url = URL(fileURLWithPath: #filePath)
        for _ in 0..<6 { url.deleteLastPathComponent() }
        return url.appendingPathComponent("schema/koewire/fixtures", isDirectory: true)
    }()

    // MARK: typed rpc helpers, by method name

    /// Reads typed params / result of one method, and compares two of them.
    private struct TypedRPC {
        let params: (RPC) throws -> Any
        let result: (RPCResult) throws -> Any
        let paramsEqual: (RPC, RPC) throws -> Bool
        let resultEqual: (RPCResult, RPCResult) throws -> Bool

        init<M: RPCMethod>(_: M.Type) where M.Params: Equatable, M.Result: Equatable {
            params = { try $0.params(M.self) }
            result = { try $0.result(M.self) }
            paramsEqual = { try $0.params(M.self) == $1.params(M.self) }
            resultEqual = { try $0.result(M.self) == $1.result(M.self) }
        }
    }

    private static let typed: [String: TypedRPC] = {
        let all: [(String, TypedRPC)] = [
            (RPCMethods.AgentsAdd.name, TypedRPC(RPCMethods.AgentsAdd.self)),
            (RPCMethods.AgentsList.name, TypedRPC(RPCMethods.AgentsList.self)),
            (RPCMethods.AgentsRemove.name, TypedRPC(RPCMethods.AgentsRemove.self)),
            (RPCMethods.AgentsSettings.name, TypedRPC(RPCMethods.AgentsSettings.self)),
            (RPCMethods.AgentsStarting.name, TypedRPC(RPCMethods.AgentsStarting.self)),
            (RPCMethods.AgentsSubscriptionUsage.name, TypedRPC(RPCMethods.AgentsSubscriptionUsage.self)),
            (RPCMethods.AgentsUpdateSettings.name, TypedRPC(RPCMethods.AgentsUpdateSettings.self)),
            (RPCMethods.AgentsImportSettings.name, TypedRPC(RPCMethods.AgentsImportSettings.self)),
            (RPCMethods.AlertList.name, TypedRPC(RPCMethods.AlertList.self)),
            (RPCMethods.AlertSettings.name, TypedRPC(RPCMethods.AlertSettings.self)),
            (RPCMethods.AlertStatus.name, TypedRPC(RPCMethods.AlertStatus.self)),
            (RPCMethods.AlertUpdateSettings.name, TypedRPC(RPCMethods.AlertUpdateSettings.self)),
            (RPCMethods.AlertTest.name, TypedRPC(RPCMethods.AlertTest.self)),
            (RPCMethods.AppSelectSession.name, TypedRPC(RPCMethods.AppSelectSession.self)),
            (RPCMethods.VoiceEnd.name, TypedRPC(RPCMethods.VoiceEnd.self)),
            (RPCMethods.AutonomyLogDisagree.name, TypedRPC(RPCMethods.AutonomyLogDisagree.self)),
            (RPCMethods.AutonomyLogList.name, TypedRPC(RPCMethods.AutonomyLogList.self)),
            (RPCMethods.BrowserOpenURL.name, TypedRPC(RPCMethods.BrowserOpenURL.self)),
            (RPCMethods.ChatHistory.name, TypedRPC(RPCMethods.ChatHistory.self)),
            (RPCMethods.ChatItem.name, TypedRPC(RPCMethods.ChatItem.self)),
            (RPCMethods.ChatImage.name, TypedRPC(RPCMethods.ChatImage.self)),
            (RPCMethods.ChatWatch.name, TypedRPC(RPCMethods.ChatWatch.self)),
            (RPCMethods.ClipboardCopy.name, TypedRPC(RPCMethods.ClipboardCopy.self)),
            (RPCMethods.DecisionAnswer.name, TypedRPC(RPCMethods.DecisionAnswer.self)),
            (RPCMethods.DecisionList.name, TypedRPC(RPCMethods.DecisionList.self)),
            (RPCMethods.DecisionPause.name, TypedRPC(RPCMethods.DecisionPause.self)),
            (RPCMethods.DeviceRegisterPush.name, TypedRPC(RPCMethods.DeviceRegisterPush.self)),
            (RPCMethods.DeviceUnpair.name, TypedRPC(RPCMethods.DeviceUnpair.self)),
            (RPCMethods.DeviceUnregisterPush.name, TypedRPC(RPCMethods.DeviceUnregisterPush.self)),
            (RPCMethods.DeviceList.name, TypedRPC(RPCMethods.DeviceList.self)),
            (RPCMethods.DeviceRevoke.name, TypedRPC(RPCMethods.DeviceRevoke.self)),
            (RPCMethods.EditorOpenFile.name, TypedRPC(RPCMethods.EditorOpenFile.self)),
            (RPCMethods.EditorState.name, TypedRPC(RPCMethods.EditorState.self)),
            (RPCMethods.EngineInfo.name, TypedRPC(RPCMethods.EngineInfo.self)),
            (RPCMethods.EngineRename.name, TypedRPC(RPCMethods.EngineRename.self)),
            (RPCMethods.EngineSetColor.name, TypedRPC(RPCMethods.EngineSetColor.self)),
            (RPCMethods.EnginePing.name, TypedRPC(RPCMethods.EnginePing.self)),
            (RPCMethods.EngineRestartWhenIdle.name, TypedRPC(RPCMethods.EngineRestartWhenIdle.self)),
            (RPCMethods.EngineUpdateApply.name, TypedRPC(RPCMethods.EngineUpdateApply.self)),
            (RPCMethods.EnginePower.name, TypedRPC(RPCMethods.EnginePower.self)),
            (RPCMethods.EngineUpdateStatus.name, TypedRPC(RPCMethods.EngineUpdateStatus.self)),
            (RPCMethods.EngineShutdown.name, TypedRPC(RPCMethods.EngineShutdown.self)),
            (RPCMethods.EngineTcpStatus.name, TypedRPC(RPCMethods.EngineTcpStatus.self)),
            (RPCMethods.FilesList.name, TypedRPC(RPCMethods.FilesList.self)),
            (RPCMethods.FilesRead.name, TypedRPC(RPCMethods.FilesRead.self)),
            (RPCMethods.FilesReadRange.name, TypedRPC(RPCMethods.FilesReadRange.self)),
            (RPCMethods.FilesUnwatch.name, TypedRPC(RPCMethods.FilesUnwatch.self)),
            (RPCMethods.FilesWatch.name, TypedRPC(RPCMethods.FilesWatch.self)),
            (RPCMethods.FilesWrite.name, TypedRPC(RPCMethods.FilesWrite.self)),
            (RPCMethods.FolderTrustSet.name, TypedRPC(RPCMethods.FolderTrustSet.self)),
            (RPCMethods.FolderTrustStatus.name, TypedRPC(RPCMethods.FolderTrustStatus.self)),
            (RPCMethods.GitAction.name, TypedRPC(RPCMethods.GitAction.self)),
            (RPCMethods.GitBranch.name, TypedRPC(RPCMethods.GitBranch.self)),
            (RPCMethods.GitChanges.name, TypedRPC(RPCMethods.GitChanges.self)),
            (RPCMethods.GitCommit.name, TypedRPC(RPCMethods.GitCommit.self)),
            (RPCMethods.GitCommitDiff.name, TypedRPC(RPCMethods.GitCommitDiff.self)),
            (RPCMethods.GitCommitSubject.name, TypedRPC(RPCMethods.GitCommitSubject.self)),
            (RPCMethods.GitContent.name, TypedRPC(RPCMethods.GitContent.self)),
            (RPCMethods.GitFingerprint.name, TypedRPC(RPCMethods.GitFingerprint.self)),
            (RPCMethods.GitRepos.name, TypedRPC(RPCMethods.GitRepos.self)),
            (RPCMethods.GitSave.name, TypedRPC(RPCMethods.GitSave.self)),
            (RPCMethods.GitStatus.name, TypedRPC(RPCMethods.GitStatus.self)),
            (RPCMethods.IdentityImport.name, TypedRPC(RPCMethods.IdentityImport.self)),
            (RPCMethods.GitUnwatch.name, TypedRPC(RPCMethods.GitUnwatch.self)),
            (RPCMethods.GitWatch.name, TypedRPC(RPCMethods.GitWatch.self)),
            (RPCMethods.KnowledgeDelete.name, TypedRPC(RPCMethods.KnowledgeDelete.self)),
            (RPCMethods.KnowledgeGet.name, TypedRPC(RPCMethods.KnowledgeGet.self)),
            (RPCMethods.KnowledgeList.name, TypedRPC(RPCMethods.KnowledgeList.self)),
            (RPCMethods.KnowledgeMarkReviewed.name, TypedRPC(RPCMethods.KnowledgeMarkReviewed.self)),
            (RPCMethods.KnowledgeSave.name, TypedRPC(RPCMethods.KnowledgeSave.self)),
            (RPCMethods.KnowledgeSearch.name, TypedRPC(RPCMethods.KnowledgeSearch.self)),
            (RPCMethods.KnowledgeSetKind.name, TypedRPC(RPCMethods.KnowledgeSetKind.self)),
            (RPCMethods.KoeAgent.name, TypedRPC(RPCMethods.KoeAgent.self)),
            (RPCMethods.KoeEnsure.name, TypedRPC(RPCMethods.KoeEnsure.self)),
            (RPCMethods.KoeUpdateAgent.name, TypedRPC(RPCMethods.KoeUpdateAgent.self)),
            (RPCMethods.LegacyImport.name, TypedRPC(RPCMethods.LegacyImport.self)),
            (RPCMethods.LocalNetworkSet.name, TypedRPC(RPCMethods.LocalNetworkSet.self)),
            (RPCMethods.LocalNetworkStatus.name, TypedRPC(RPCMethods.LocalNetworkStatus.self)),
            (RPCMethods.LoopbackPorts.name, TypedRPC(RPCMethods.LoopbackPorts.self)),
            (RPCMethods.McpCall.name, TypedRPC(RPCMethods.McpCall.self)),
            (RPCMethods.McpConfigCustomize.name, TypedRPC(RPCMethods.McpConfigCustomize.self)),
            (RPCMethods.McpConfigGet.name, TypedRPC(RPCMethods.McpConfigGet.self)),
            (RPCMethods.McpConfigListTools.name, TypedRPC(RPCMethods.McpConfigListTools.self)),
            (RPCMethods.McpConfigRemove.name, TypedRPC(RPCMethods.McpConfigRemove.self)),
            (RPCMethods.McpConfigRevert.name, TypedRPC(RPCMethods.McpConfigRevert.self)),
            (RPCMethods.McpConfigParse.name, TypedRPC(RPCMethods.McpConfigParse.self)),
            (RPCMethods.McpConfigSave.name, TypedRPC(RPCMethods.McpConfigSave.self)),
            (RPCMethods.McpConfigSetUserEnabled.name, TypedRPC(RPCMethods.McpConfigSetUserEnabled.self)),
            (RPCMethods.McpConfigSaveToProject.name, TypedRPC(RPCMethods.McpConfigSaveToProject.self)),
            (RPCMethods.McpConfigSetEnabled.name, TypedRPC(RPCMethods.McpConfigSetEnabled.self)),
            (RPCMethods.McpConfigSetToolDenied.name, TypedRPC(RPCMethods.McpConfigSetToolDenied.self)),
            (RPCMethods.McpConfigUserServers.name, TypedRPC(RPCMethods.McpConfigUserServers.self)),
            (RPCMethods.PairingClaim.name, TypedRPC(RPCMethods.PairingClaim.self)),
            (RPCMethods.PairingClose.name, TypedRPC(RPCMethods.PairingClose.self)),
            (RPCMethods.PairingOpen.name, TypedRPC(RPCMethods.PairingOpen.self)),
            (RPCMethods.PairingPinConfirm.name, TypedRPC(RPCMethods.PairingPinConfirm.self)),
            (RPCMethods.PairingPinExchange.name, TypedRPC(RPCMethods.PairingPinExchange.self)),
            (RPCMethods.PermissionAnswer.name, TypedRPC(RPCMethods.PermissionAnswer.self)),
            (RPCMethods.PlanAbort.name, TypedRPC(RPCMethods.PlanAbort.self)),
            (RPCMethods.PlanArchive.name, TypedRPC(RPCMethods.PlanArchive.self)),
            (RPCMethods.PlanDelete.name, TypedRPC(RPCMethods.PlanDelete.self)),
            (RPCMethods.PlanGet.name, TypedRPC(RPCMethods.PlanGet.self)),
            (RPCMethods.PlanStep.name, TypedRPC(RPCMethods.PlanStep.self)),
            (RPCMethods.PlanAnswerStep.name, TypedRPC(RPCMethods.PlanAnswerStep.self)),
            (RPCMethods.PlanSkipStep.name, TypedRPC(RPCMethods.PlanSkipStep.self)),
            (RPCMethods.PlanIntegrate.name, TypedRPC(RPCMethods.PlanIntegrate.self)),
            (RPCMethods.PlanList.name, TypedRPC(RPCMethods.PlanList.self)),
            (RPCMethods.PlanPause.name, TypedRPC(RPCMethods.PlanPause.self)),
            (RPCMethods.PlanResume.name, TypedRPC(RPCMethods.PlanResume.self)),
            (RPCMethods.PlanStart.name, TypedRPC(RPCMethods.PlanStart.self)),
            (RPCMethods.ProcessDefine.name, TypedRPC(RPCMethods.ProcessDefine.self)),
            (RPCMethods.ProcessList.name, TypedRPC(RPCMethods.ProcessList.self)),
            (RPCMethods.ProcessOutput.name, TypedRPC(RPCMethods.ProcessOutput.self)),
            (RPCMethods.ProcessRemove.name, TypedRPC(RPCMethods.ProcessRemove.self)),
            (RPCMethods.ProcessRestart.name, TypedRPC(RPCMethods.ProcessRestart.self)),
            (RPCMethods.ProcessStart.name, TypedRPC(RPCMethods.ProcessStart.self)),
            (RPCMethods.ProcessStop.name, TypedRPC(RPCMethods.ProcessStop.self)),
            (RPCMethods.FoldersList.name, TypedRPC(RPCMethods.FoldersList.self)),
            (RPCMethods.ProjectCreate.name, TypedRPC(RPCMethods.ProjectCreate.self)),
            (RPCMethods.ProjectList.name, TypedRPC(RPCMethods.ProjectList.self)),
            (RPCMethods.ProjectSetContext.name, TypedRPC(RPCMethods.ProjectSetContext.self)),
            (RPCMethods.ProjectImage.name, TypedRPC(RPCMethods.ProjectImage.self)),
            (RPCMethods.ProjectSetImage.name, TypedRPC(RPCMethods.ProjectSetImage.self)),
            (RPCMethods.ProjectUpdate.name, TypedRPC(RPCMethods.ProjectUpdate.self)),
            (RPCMethods.ProjectDelete.name, TypedRPC(RPCMethods.ProjectDelete.self)),
            (RPCMethods.ProjectReorder.name, TypedRPC(RPCMethods.ProjectReorder.self)),
            (RPCMethods.QuestionAnswer.name, TypedRPC(RPCMethods.QuestionAnswer.self)),
            (RPCMethods.RemoteForward.name, TypedRPC(RPCMethods.RemoteForward.self)),
            (RPCMethods.RemoteForwardClose.name, TypedRPC(RPCMethods.RemoteForwardClose.self)),
            (RPCMethods.RemoteForwardRoute.name, TypedRPC(RPCMethods.RemoteForwardRoute.self)),
            (RPCMethods.RemoteForwardKey.name, TypedRPC(RPCMethods.RemoteForwardKey.self)),
            (RPCMethods.RemoteRotate.name, TypedRPC(RPCMethods.RemoteRotate.self)),
            (RPCMethods.RemoteSet.name, TypedRPC(RPCMethods.RemoteSet.self)),
            (RPCMethods.RemoteStatus.name, TypedRPC(RPCMethods.RemoteStatus.self)),
            (RPCMethods.RemoteTailcat.name, TypedRPC(RPCMethods.RemoteTailcat.self)),
            (RPCMethods.SessionCancel.name, TypedRPC(RPCMethods.SessionCancel.self)),
            (RPCMethods.SessionClear.name, TypedRPC(RPCMethods.SessionClear.self)),
            (RPCMethods.SessionSetPermissionMode.name, TypedRPC(RPCMethods.SessionSetPermissionMode.self)),
            (RPCMethods.SessionClose.name, TypedRPC(RPCMethods.SessionClose.self)),
            (RPCMethods.SessionCreate.name, TypedRPC(RPCMethods.SessionCreate.self)),
            (RPCMethods.SessionDelete.name, TypedRPC(RPCMethods.SessionDelete.self)),
            (RPCMethods.SessionDismiss.name, TypedRPC(RPCMethods.SessionDismiss.self)),
            (RPCMethods.SessionList.name, TypedRPC(RPCMethods.SessionList.self)),
            (RPCMethods.SessionMove.name, TypedRPC(RPCMethods.SessionMove.self)),
            (RPCMethods.SessionRename.name, TypedRPC(RPCMethods.SessionRename.self)),
            (RPCMethods.SessionSend.name, TypedRPC(RPCMethods.SessionSend.self)),
            (RPCMethods.SessionSetKoeFootprint.name, TypedRPC(RPCMethods.SessionSetKoeFootprint.self)),
            (RPCMethods.SessionSetWebView.name, TypedRPC(RPCMethods.SessionSetWebView.self)),
            (RPCMethods.SessionStart.name, TypedRPC(RPCMethods.SessionStart.self)),
            (RPCMethods.SessionVoiceExchange.name, TypedRPC(RPCMethods.SessionVoiceExchange.self)),
            (RPCMethods.SessionQueue.name, TypedRPC(RPCMethods.SessionQueue.self)),
            (RPCMethods.TaskCreate.name, TypedRPC(RPCMethods.TaskCreate.self)),
            (RPCMethods.TaskDelete.name, TypedRPC(RPCMethods.TaskDelete.self)),
            (RPCMethods.TaskGet.name, TypedRPC(RPCMethods.TaskGet.self)),
            (RPCMethods.TaskList.name, TypedRPC(RPCMethods.TaskList.self)),
            (RPCMethods.TaskReorder.name, TypedRPC(RPCMethods.TaskReorder.self)),
            (RPCMethods.TaskUpdate.name, TypedRPC(RPCMethods.TaskUpdate.self)),
            (RPCMethods.TerminalClose.name, TypedRPC(RPCMethods.TerminalClose.self)),
            (RPCMethods.TerminalDrive.name, TypedRPC(RPCMethods.TerminalDrive.self)),
            (RPCMethods.TerminalPasteImages.name, TypedRPC(RPCMethods.TerminalPasteImages.self)),
            (RPCMethods.TerminalRelease.name, TypedRPC(RPCMethods.TerminalRelease.self)),
            (RPCMethods.SessionOpenView.name, TypedRPC(RPCMethods.SessionOpenView.self)),
            (RPCMethods.TerminalResize.name, TypedRPC(RPCMethods.TerminalResize.self)),
            (RPCMethods.TerminalSubscribe.name, TypedRPC(RPCMethods.TerminalSubscribe.self)),
            (RPCMethods.TerminalUnsubscribe.name, TypedRPC(RPCMethods.TerminalUnsubscribe.self)),
            (RPCMethods.WaitingList.name, TypedRPC(RPCMethods.WaitingList.self)),
            (RPCMethods.WebviewConsoleLogs.name, TypedRPC(RPCMethods.WebviewConsoleLogs.self)),
            (RPCMethods.WebviewNavigate.name, TypedRPC(RPCMethods.WebviewNavigate.self)),
            (RPCMethods.WebviewOpen.name, TypedRPC(RPCMethods.WebviewOpen.self)),
            (RPCMethods.WebviewScreenshot.name, TypedRPC(RPCMethods.WebviewScreenshot.self)),
        ]
        return Dictionary(uniqueKeysWithValues: all)
    }()

    func testTypedTableCoversEveryMethod() {
        XCTAssertEqual(Set(Self.typed.keys), Set(RPCMethods.all), "update FixtureTests.typed")
    }

    // MARK: fixtures

    func testFixtures() throws {
        let fm = FileManager.default
        var isDir: ObjCBool = false
        guard fm.fileExists(atPath: Self.fixturesDir.path, isDirectory: &isDir) else {
            // The folder does not exist yet: nothing to check.
            throw XCTSkip("no \(Self.fixturesDir.path) yet")
        }
        XCTAssertTrue(isDir.boolValue, "\(Self.fixturesDir.path) is not a folder")

        let files = try fm.contentsOfDirectory(atPath: Self.fixturesDir.path).filter { !$0.hasPrefix(".") }
        var jsonNames = Set<String>()
        var msgpackNames = Set<String>()
        for f in files {
            if f.hasSuffix(".json") {
                jsonNames.insert(String(f.dropLast(".json".count)))
            } else if f.hasSuffix(".msgpack") {
                msgpackNames.insert(String(f.dropLast(".msgpack".count)))
            } else {
                XCTFail("\(f): not a .json or .msgpack fixture")
            }
        }
        for n in jsonNames.subtracting(msgpackNames).sorted() { XCTFail("\(n).json has no .msgpack") }
        for n in msgpackNames.subtracting(jsonNames).sorted() { XCTFail("\(n).msgpack has no .json") }

        let names = jsonNames.intersection(msgpackNames).sorted()
        XCTAssertFalse(names.isEmpty, "the fixtures folder exists but holds no fixture pair")
        for name in names {
            do {
                try check(name)
            } catch {
                XCTFail("\(name): \(error)")
            }
        }
    }

    private func decode(_ data: Data, _ what: String, type: String) throws -> Frame {
        let frame = try Frame.decode(data)
        XCTAssertNil(frame.decodeError, "\(what): \(String(describing: frame.decodeError))")
        XCTAssertEqual(frame.type, type, what)
        if case .unknown = frame.message { XCTFail("\(what): decoded as unknown") }
        return frame
    }

    private func check(_ name: String) throws {
        let type: String
        let variant: String?
        if let at = name.firstIndex(of: "@") {
            type = String(name[..<at])
            variant = String(name[name.index(after: at)...])
        } else {
            type = name
            variant = nil
        }
        let messageType = MessageType(rawValue: type)
        guard let info = messageType.info else { return XCTFail("\(name): unknown frame type \(type)") }

        let mp = try Data(contentsOf: Self.fixturesDir.appendingPathComponent(name + ".msgpack"))
        let js = try Data(contentsOf: Self.fixturesDir.appendingPathComponent(name + ".json"))
        XCTAssertTrue(KoeProtocol.isMessagePack(mp), "\(name).msgpack does not start with a map")

        let got = try decode(mp, "\(name).msgpack", type: type)
        let want = try decode(js, "\(name).json", type: type)
        try assertSame(got, want, name: name, "msgpack and json differ")

        // Only events carry seq (>= 1, checked by decode).
        if info.ephemeral {
            XCTAssertNil(got.seq, "\(name): a non-event frame carries seq")
        } else {
            XCTAssertNotNil(got.seq, "\(name): an event without seq")
        }

        let again = try decode(got.encode(), "\(name) re-encoded msgpack", type: type)
        try assertSame(again, got, name: name, "msgpack round trip differs")
        let againJSON = try decode(got.encodeJSON(), "\(name) re-encoded json", type: type)
        try assertSame(againJSON, got, name: name, "json round trip differs")
        let fromJSON = try decode(want.encode(), "\(name).json re-encoded msgpack", type: type)
        try assertSame(fromJSON, got, name: name, "json → msgpack differs")

        try checkRPC(got, json: want, name: name, variant: variant)
    }

    /// Frames compare structurally. The free `params` / `result` of rpc
    /// frames hold bin from MessagePack but base64 strings from JSON, so those
    /// compare in their JSON form (and typed, in `checkRPC`).
    private func assertSame(_ a: Frame, _ b: Frame, name: String, _ what: String) throws {
        switch a.message {
        case .rpc, .rpcResult:
            XCTAssertEqual(a.seq, b.seq, "\(name): \(what)")
            XCTAssertEqual(try KoeJSON.read(a.encodeJSON()), try KoeJSON.read(b.encodeJSON()), "\(name): \(what)")
        default:
            XCTAssertEqual(a, b, "\(name): \(what)")
        }
    }

    /// The method an rpc or rpc_result variant names: `<method>` or
    /// `<method>@<case>`.
    private func variantMethod(_ variant: String) -> String {
        String(variant.prefix { $0 != "@" })
    }

    private func checkRPC(_ frame: Frame, json: Frame, name: String, variant: String?) throws {
        switch (frame.message, json.message) {
        case (.rpc(let call), .rpc(let callJSON)):
            guard let variant else { return XCTFail("\(name): an rpc fixture names its method: rpc@<method>[@<case>]") }
            XCTAssertEqual(call.method, variantMethod(variant), "\(name): the variant is the method")
            guard let t = Self.typed[call.method] else { return XCTFail("\(name): unknown method \(call.method)") }
            _ = try t.params(call)
            XCTAssertTrue(try t.paramsEqual(call, callJSON), "\(name): typed params differ (msgpack/json)")
            let viaJSON = try Frame.decode(frame.encodeJSON())
            guard case .rpc(let callAgain) = viaJSON.message else { return XCTFail("\(name)") }
            XCTAssertTrue(try t.paramsEqual(call, callAgain), "\(name): typed params differ after a json round trip")
        case (.rpcResult(let result), .rpcResult(let resultJSON)):
            guard let variant else { return XCTFail("\(name): an rpc_result fixture names its method or error") }
            if variant == "error" || variant.hasPrefix("error_") {
                XCTAssertNotNil(result.error, "\(name): an error answer carries no error")
                XCTAssertNil(result.result, "\(name): an error answer also carries a result")
                XCTAssertEqual(result.error, resultJSON.error, name)
                XCTAssertThrowsError(try result.result(RPCMethods.EnginePing.self), name)
                return
            }
            XCTAssertNil(result.error, "\(name): a method result carries an error")
            let method = variantMethod(variant)
            guard let t = Self.typed[method] else { return XCTFail("\(name): unknown method \(method)") }
            _ = try t.result(result)
            XCTAssertTrue(try t.resultEqual(result, resultJSON), "\(name): typed results differ (msgpack/json)")
            let viaJSON = try Frame.decode(frame.encodeJSON())
            guard case .rpcResult(let again) = viaJSON.message else { return XCTFail("\(name)") }
            XCTAssertTrue(try t.resultEqual(result, again), "\(name): typed results differ after a json round trip")
        case (.rpc, _), (.rpcResult, _):
            XCTFail("\(name): msgpack and json are different messages")
        default:
            break
        }
    }
}
