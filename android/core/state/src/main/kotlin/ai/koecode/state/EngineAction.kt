// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.state

import ai.koecode.koewire.Capability
import ai.koecode.koewire.RpcMethods

/**
 * What the user can ask a host to do, each with the KoeWire method it needs and, when only some engines serve it, the
 * capability the host must announce (`welcome.capabilities`; the method's `x-capability`). Whether a host
 * offers one is [EngineState.offers]: false when the host lacks the capability.
 */
enum class EngineAction(val method: String, val capability: Capability? = null) {
    RenameEngine(RpcMethods.EngineRename.name),
    SetEngineColor(RpcMethods.EngineSetColor.name),
    EngineUpdateStatus(RpcMethods.EngineUpdateStatus.name),
    ApplyEngineUpdate(RpcMethods.EngineUpdateApply.name),
    RestartEngineWhenIdle(RpcMethods.EngineRestartWhenIdle.name),

    /** Write to the session (`session.send`). */
    Send(RpcMethods.SessionSend.name),

    /** Stop the turn in progress. */
    Cancel(RpcMethods.SessionCancel.name),

    /** Allow, allow always or deny a tool. */
    AnswerPermission(RpcMethods.PermissionAnswer.name),

    /** Choose an option of an `AskUserQuestion`. */
    AnswerQuestion(RpcMethods.QuestionAnswer.name),

    /** A new session in a project. */
    Create(RpcMethods.SessionCreate.name),

    /**
     * A new project with its root folder and its main session, made together by the engine (`project.create`): «Crear»
     * of «Nueva sesión» in the project its «Nuevo proyecto…» drafted.
     */
    CreateProject(RpcMethods.ProjectCreate.name),

    /** Stop the agent (the session stays). */
    Close(RpcMethods.SessionClose.name),

    /** Restart with an empty context. */
    Clear(RpcMethods.SessionClear.name),

    /**
     * Change an open session's permission mode, optionally telling it to go on (`session.set_permission_mode`):
     * «Approve the plan and continue».
     */
    SetPermissionMode(RpcMethods.SessionSetPermissionMode.name),

    /**
     * Show a web page next to a session's chat, or stop showing it (`session.set_web_view`): what the preview opens
     * or closes, for every client to follow in `Session.web_view`.
     */
    SetWebView(RpcMethods.SessionSetWebView.name),

    /** Delete the session. */
    Delete(RpcMethods.SessionDelete.name),

    /** Mark the answer as read (out of «Te necesitan»). */
    Dismiss(RpcMethods.SessionDismiss.name),

    /** Start a stopped session's agent. */
    Start(RpcMethods.SessionStart.name),

    /**
     * Tell the engine this device shows the session, and what it opens sessions in (`session.open_view`): the first
     * time, with the terminal, the agent's terminal nobody has becomes this device's.
     */
    OpenView(RpcMethods.SessionOpenView.name),

    /** Load a chat and page back through it. */
    History(RpcMethods.ChatHistory.name),

    /** An item of a chat with its whole input. */
    GetChatItem(RpcMethods.ChatItem.name),

    /** The user chose the chat: the agent's terminal is no longer this device's (`terminal.release`). */
    ReleaseTerminal(RpcMethods.TerminalRelease.name),

    /** Paste this device's images in a session's terminal (`terminal.paste_images`). */
    PasteTerminalImages(RpcMethods.TerminalPasteImages.name),

    /** Load a scope's tasks. */
    ListTasks(RpcMethods.TaskList.name),

    /** A task with its notes and its resolution, which a list by pages leaves out. */
    GetTask(RpcMethods.TaskGet.name),

    /** A new task. */
    CreateTask(RpcMethods.TaskCreate.name),

    /** Change a task: title, status, priority, area, notes, resolution. */
    UpdateTask(RpcMethods.TaskUpdate.name),

    /** Delete tasks. */
    DeleteTasks(RpcMethods.TaskDelete.name),

    /** Put pending tasks in a new order. */
    ReorderTasks(RpcMethods.TaskReorder.name),

    /** The repositories under a session's folder. */
    GitRepos(RpcMethods.GitRepos.name),

    /** A repository's branch. */
    GitBranch(RpcMethods.GitBranch.name),

    /** A repository's uncommitted changes. */
    GitChanges(RpcMethods.GitChanges.name),

    /** Whether a repository changed since the last look. */
    GitFingerprint(RpcMethods.GitFingerprint.name),

    /** A version of a file (an untracked file, whole). */
    GitContent(RpcMethods.GitContent.name),

    /** Stage, unstage or discard. */
    GitAction(RpcMethods.GitAction.name),

    /** Commit what is staged. */
    GitCommit(RpcMethods.GitCommit.name),

    /** Be told when a repository changes (`git.changed`). */
    GitWatch(RpcMethods.GitWatch.name),

    /** No longer be told. */
    GitUnwatch(RpcMethods.GitUnwatch.name),

    /** The git state of every changed file under a session's folder (the file explorer's colours). */
    GitStatus(RpcMethods.GitStatus.name),

    /** A folder's entries. */
    ListFiles(RpcMethods.FilesList.name),

    /** A file, for the viewer. */
    ReadFile(RpcMethods.FilesRead.name),

    /**
     * The bytes of any file of the project, a range at a time (`files.read_range`): the viewer downloads what
     * `files.read` gives as binary or too large, to show it or open it with another app.
     */
    ReadFileRange(RpcMethods.FilesReadRange.name),

    /** Be told when the file on screen changes (`files.changed`), whoever changes it. */
    WatchFile(RpcMethods.FilesWatch.name, Capability.FilesWatch),

    /** No longer be told. */
    UnwatchFile(RpcMethods.FilesUnwatch.name, Capability.FilesWatch),

    /** Save a text file from the editor. */
    WriteFile(RpcMethods.FilesWrite.name),

    /** Load a scope's knowledge entries. */
    ListKnowledge(RpcMethods.KnowledgeList.name),

    /** Search the knowledge base. */
    SearchKnowledge(RpcMethods.KnowledgeSearch.name),

    /** A knowledge entry with its body and attached files. */
    GetKnowledge(RpcMethods.KnowledgeGet.name),

    /** Mark a knowledge entry reviewed. */
    MarkKnowledgeReviewed(RpcMethods.KnowledgeMarkReviewed.name),

    /** Create a knowledge entry, or change one. */
    SaveKnowledge(RpcMethods.KnowledgeSave.name),

    /** Turn a knowledge entry into a procedure or a note. */
    SetKnowledgeKind(RpcMethods.KnowledgeSetKind.name),

    /** Delete a knowledge entry. */
    DeleteKnowledge(RpcMethods.KnowledgeDelete.name),

    /** Load a project's processes. */
    ListProcesses(RpcMethods.ProcessList.name),

    /** Create or change a process's definition. */
    DefineProcess(RpcMethods.ProcessDefine.name),

    /** Start a process. */
    StartProcess(RpcMethods.ProcessStart.name),

    /** Stop a process. */
    StopProcess(RpcMethods.ProcessStop.name),

    /** Stop a process and start it again. */
    RestartProcess(RpcMethods.ProcessRestart.name),

    /** Delete a process (stopped first). */
    RemoveProcess(RpcMethods.ProcessRemove.name),

    /** Read a session's waiting messages (`session.queue`), kept by `session.queue_changed`: its chat's queue line. */
    SessionQueue(RpcMethods.SessionQueue.name),

    /** Load a project's plans (the session list's plan cards). */
    ListPlans(RpcMethods.PlanList.name),

    /** A plan with its steps (the plan view). */
    GetPlan(RpcMethods.PlanGet.name),

    /** A step of a plan in full: its brief, contract, handoff and verdict (the step's screen). */
    GetPlanStep(RpcMethods.PlanStep.name),

    /** Whether the engine's computer runs on battery (the plan view's notice). */
    EnginePower(RpcMethods.EnginePower.name),

    /** Start a plan being defined. */
    StartPlan(RpcMethods.PlanStart.name),

    /** Pause a running plan. */
    PausePlan(RpcMethods.PlanPause.name),

    /** Resume a paused plan. */
    ResumePlan(RpcMethods.PlanResume.name),

    /** Abort a plan. */
    AbortPlan(RpcMethods.PlanAbort.name),

    /** Archive a plan: it leaves the open plans and is kept. */
    ArchivePlan(RpcMethods.PlanArchive.name),

    /** Delete a plan with its documents. */
    DeletePlan(RpcMethods.PlanDelete.name),

    /** Integrate a completed plan into its base branch. */
    IntegratePlan(RpcMethods.PlanIntegrate.name),

    /** Answer a stopped step of a plan. */
    AnswerPlanStep(RpcMethods.PlanAnswerStep.name),

    /** Skip a step of a plan. */
    SkipPlanStep(RpcMethods.PlanSkipStep.name),

    /** Load the engine's agent catalogue (`agents.list`), for «Nueva sesión». */
    ListAgents(RpcMethods.AgentsList.name),

    /** Add an ACP agent by its command (`agents.add`). */
    AddAgent(RpcMethods.AgentsAdd.name),

    /** Remove an agent the user added (`agents.remove`). */
    RemoveAgent(RpcMethods.AgentsRemove.name),

    /** Load the engine's agent settings (`agents.settings`), for Settings › Agentes and «Nueva sesión». */
    AgentSettings(RpcMethods.AgentsSettings.name),

    /** Load the agent a new session starts on in each project (`agents.starting`), for «Nueva sesión». */
    StartingAgents(RpcMethods.AgentsStarting.name),

    /** Change the agent settings (`agents.update_settings`). */
    UpdateAgentSettings(RpcMethods.AgentsUpdateSettings.name),

    /** Load the use of the agents' subscriptions (`agents.subscription_usage`), for the chat's status line. */
    SubscriptionUsage(RpcMethods.AgentsSubscriptionUsage.name),

    ParseMcp(RpcMethods.McpConfigParse.name),
    SaveMcp(RpcMethods.McpConfigSave.name),
    RemoveMcp(RpcMethods.McpConfigRemove.name),
    ToggleMcp(RpcMethods.McpConfigSetUserEnabled.name),
    UserMcpServers(RpcMethods.McpConfigUserServers.name),

    /** A project's picture, by its hash (`Project.image`). */
    ProjectImage(RpcMethods.ProjectImage.name),

    /** This device talks with Koe by voice, or no longer: the engine holds Koe's notices meanwhile. */
    VoiceExchange(RpcMethods.SessionVoiceExchange.name),

    /** Koe's session, made first when the engine has none (`koe.ensure`): the home's «Or just ask Koe». */
    EnsureKoe(RpcMethods.KoeEnsure.name),

    /** Load Koe's agent and the agents that could run it (`koe.agent`). */
    KoeAgent(RpcMethods.KoeAgent.name),

    /** Move Koe to another agent (`koe.update_agent`). */
    UpdateKoeAgent(RpcMethods.KoeUpdateAgent.name),

    /** Load the open items of Koe's inbox (`decision.list`). */
    ListDecisions(RpcMethods.DecisionList.name),

    /** Answer an inbox item: an option, the user's words, or «seen» (`decision.answer`). */
    AnswerDecision(RpcMethods.DecisionAnswer.name),

    /** Turn «Pause Koe» on or off (`decision.pause`). */
    PauseKoe(RpcMethods.DecisionPause.name),

    /** Load the alerts in force (`alert.list`). */
    ListAlerts(RpcMethods.AlertList.name),

    /** Load «What's waiting for you» (`waiting.list`). */
    ListWaiting(RpcMethods.WaitingList.name),

    /** Load the user's four switches of alerts (`alert.settings`). */
    AlertSettings(RpcMethods.AlertSettings.name),

    /** Change the user's switches of alerts (`alert.update_settings`). */
    UpdateAlertSettings(RpcMethods.AlertUpdateSettings.name),

    /** Give a running session to Koe or take it from Koe (`session.set_koe_footprint`). */
    SetKoeFootprint(RpcMethods.SessionSetKoeFootprint.name),

    /** Read a page of «What Koe did», newest first (`autonomy_log.list`). */
    AutonomyLog(RpcMethods.AutonomyLogList.name),

    /** Have the engine push its alerts to this phone through the relay (`device.register_push` with `fcm`). */
    RegisterPush(RpcMethods.DeviceRegisterPush.name, Capability.PushRelay),

    /** Stop the engine's push alerts to this phone (`device.unregister_push`). */
    UnregisterPush(RpcMethods.DeviceUnregisterPush.name, Capability.PushRelay),

    /** The ports of the engine computer's loopback a tunnel may reach now (`loopback.ports`), for the preview. */
    LoopbackPorts(RpcMethods.LoopbackPorts.name, Capability.LocalhostTunnel),
    ;

    companion object {
        private val byMethod = entries.associateBy { it.method }

        /** The action that calls [method]; every method a screen calls is one. */
        fun of(method: String): EngineAction = byMethod[method] ?: error("No EngineAction for $method")
    }
}
