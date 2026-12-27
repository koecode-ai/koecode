// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import Testing
import Foundation
import KoeWire
@testable import KoeCode

/// The pieces of `EngineService` that need no engine: the child's arguments and
/// environment, the relaunch back-off and the agent under the test host.
@Suite("Engine service configuration")
@MainActor
struct EngineServiceConfigurationTests {
    private func configuration(dataDir: URL? = nil, socket: String? = nil) -> EngineServiceConfiguration {
        EngineServiceConfiguration(binary: URL(fileURLWithPath: "/nonexistent/koecode"),
                                   dataDirOverride: dataDir, socketOverride: socket,
                                   agent: EngineAgentDouble())
    }

    @Test func childForcesNoPortAndKeepsTheEngineDefaults() {
        let config = configuration()
        // No `--listen` nor `--handover-listen`: the engine's default address, opened only after
        // the cut-over and while the user's setting of the local network is on.
        #expect(config.childArguments == ["serve", "--embedded"])
        #expect(config.handoverListen == nil)
        #expect(config.dataDir == EngineServiceConfiguration.defaultDataDir)
        #expect(config.dataDir.path.hasSuffix("Library/Application Support/KoeCode/engine"))
        #expect(config.socketPath == config.dataDir.appendingPathComponent("engine.sock").path)
        #expect(config.engineLogURL.path.hasSuffix("KoeCode/engine/logs/engine.log"))
    }

    @Test func overridesGoInTheArguments() {
        let config = configuration(dataDir: URL(fileURLWithPath: "/tmp/koeh-x/data"), socket: "/tmp/koeh-x/s")
        #expect(config.childArguments == ["serve", "--embedded",
                                          "--data-dir", "/tmp/koeh-x/data", "--socket", "/tmp/koeh-x/s"])
        #expect(config.socketPath == "/tmp/koeh-x/s")
        #expect(config.engineLogURL.path == "/tmp/koeh-x/data/logs/engine.log")
    }

    @Test func theTestsGiveTheirOwnDeferredAddress() {
        let config = EngineServiceConfiguration(binary: URL(fileURLWithPath: "/nonexistent/koecode"),
                                                handoverListen: "127.0.0.1:54321", agent: EngineAgentDouble())
        #expect(config.childArguments == ["serve", "--embedded", "--handover-listen", "127.0.0.1:54321"])
    }

    @Test func childEnvironmentDropsSessionAndTestVariables() {
        let env = EngineServiceConfiguration.childEnvironment(from: [
            "HOME": "/Users/demo", "PATH": "/usr/bin", "KOECODE_APP_DIR": "/x", "CLAUDE_CONFIG_DIR": "/y",
            "CLAUDECODE": "1", "XCTestConfigurationFilePath": "/z", "DYLD_INSERT_LIBRARIES": "/w",
        ])
        #expect(env == ["HOME": "/Users/demo", "PATH": "/usr/bin"])
    }

    @Test func injectedEnvironmentIsUsedAsIs() {
        var config = configuration()
        config.environment = ["HOME": "/tmp/h", "KOE_HARNESS_RUN": "r"]
        #expect(config.childEnvironment == ["HOME": "/tmp/h", "KOE_HARNESS_RUN": "r"])
    }

    @Test func relaunchDelayGrowsToItsCap() {
        let timing = EngineServiceConfiguration.Timing()
        #expect(timing.relaunchDelay(failure: 1) == .milliseconds(250))
        #expect(timing.relaunchDelay(failure: 2) == .milliseconds(500))
        #expect(timing.relaunchDelay(failure: 3) == .seconds(1))
        #expect(timing.relaunchDelay(failure: 10) == .seconds(4))
        #expect(timing.maxConsecutiveFailures == 5)
    }

    @Test func exitStatusDecodesWaitStatuses() {
        #expect(EngineExitStatus(waitStatus: 0) == .exited(0))
        #expect(EngineExitStatus(waitStatus: 75 << 8) == .exited(EngineExitStatus.restartCode))
        #expect(EngineExitStatus(waitStatus: SIGKILL) == .signaled(SIGKILL))
        #expect(EngineExitStatus.exited(0).isSuccess)
        #expect(!EngineExitStatus.exited(75).isSuccess)
    }

    /// The test host never gets the real `SMAppService` agent.
    @Test func theTestHostGetsNoRealAgent() {
        #expect(TestHost.isActive)
        let agent = EngineAgents.forThisProcess()
        #expect(agent is AbsentEngineAgent)
        #expect(agent.status == .notFound)
        #expect(EngineServiceConfiguration.forApp().agent is AbsentEngineAgent)
        #expect(EngineServiceConfiguration.forApp().binary.path.hasSuffix("Contents/Helpers/koecode"))
    }

    @Test func appClientIsTheMacApp() {
        #expect(EngineServiceConfiguration.appClient().kind == .macApp)
    }
}
