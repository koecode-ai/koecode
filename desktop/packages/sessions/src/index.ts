/*
 * @koe/sessions: the sessions and the chat of the desktop app. The session list, the chat with its prompts,
 * permissions and questions, Koe's band, «Lo que te espera», Koe's settings and log, the notifications and the
 * engine's calls to this computer. Everything plugs in through the shell's pieces with one `Feature`.
 */
import type { Feature } from "@koe/shell";
import { WAITING_LIST, sessionQueues } from "@koe/state";
import { chatGuardSlot, noticesSlot } from "./chat/ChatGuard";
import { chatTab } from "./chat/ChatView";
import { sessionCloserSlot, sessionTitleSlot, viewActionsSlot } from "./chat/AgentActions";
import { agentChipSlot, statusBarSlot, toolChipSlot, usageSlot } from "./chat/StatusBar";
import { chatBarSlot } from "./chat/ChatBar";
import { subscriptionUsageHeld } from "./chat/usage";
import { newSessionSlot } from "./manage/NewSessionDialog";
import { homeProjectSlot } from "./manage/HomeProjectCard";
import { askKoeSlot } from "./koe/AskKoe";
import { agentCatalogs } from "./manage/newSession";
import { agentDefaultsSection, coAuthorshipSection } from "./agents/AgentsCommon";
import { agentsSettingsSection } from "./agents/AgentsSettings";
import { sessionSettingsSection } from "./SessionSettings";
import { agentSettingsHeld } from "./agents/agentSettings";
import { startingAgents } from "./manage/startingAgents";
import { openViewOnSelection } from "./chat/AgentTab";
import { AgentSettingsKeeper, HeldListKeeper, SubscriptionUsageKeeper } from "./agents/agentSettingsKeeper";
import { sidebarViews } from "./sidebar/SessionSidebar";
import { koeBandSlot } from "./koe/KoeBand";
import { waitingSlot } from "./inbox/Waiting";
import { KOE_LISTS, KoeStateKeeper } from "./koe/koeState";
import { DeviceCalls, WINDOW_TARGET_ID } from "./device/deviceCalls";
import { showEngineNotices } from "./notices/engineNotices";
import { showEngineAlerts } from "./notifications/engineAlerts";
import { AlertSettingsKeeper } from "./notifications/alertSettings";
import { alertSwitchesSlot } from "./notifications/AlertSwitches";
import { escalationTarget } from "./inbox/escalationFocus";

export * from "./agents/agentSettings";
export { AGENTS_SECTION_ID, AgentsSettingsSection, agentsSettingsSection } from "./agents/AgentsSettings";
export { AGENT_DEFAULTS_SECTION_ID, CO_AUTHORSHIP_SECTION_ID, agentDefaultsSection, coAuthorshipSection } from "./agents/AgentsCommon";
export {
  type EngineTextCatalog,
  EngineTextRenderer,
  GENERATED_ENGINE_TEXTS,
  type TemplateSegment,
  engineText,
  textOf,
  useEngineText,
} from "./engineText";
export {
  type SessionStatusKind,
  type SessionStatusView,
  type StatusColor,
  isBackgroundTurn,
  sessionStatus,
  sessionStatusKind,
  turnEnded,
} from "./sessionStatus";
export {
  type ChatQueue,
  ChatPageModel,
  ChatScope,
  ChatScreenModel,
  DeliveryMark,
  type PermissionCard,
  type QuestionCard,
  type QuestionKoe,
  questionKoe,
  type TerminalPrompt,
  ToolText,
  chatPages,
  terminalPrompt,
} from "./chatModel";
export { actionProblemText, problemText, useActionProblemText } from "./actionProblem";
export { QUEUE_LINE_SENDERS, type QueueRow, type QueueSummary, chatQueueSummary, queueSender, queueSummary, queueWaitsFor, shownQueueEntries } from "./chat/queueModel";
export { QueueLine } from "./chat/QueueLine";
export { type PromptTap, promptTaps } from "./chat/promptTaps";
export { ChatPrompts, type PromptDensity, QuestionPromptCard, TerminalPromptNote } from "./chat/PromptCards";
export { CHAT_ICON_SIZE, ChatEntryView, DiffCard, messageTime, peerName, statusText, statusTextKey, toolApprovalKey } from "./chat/ChatEntries";
export { COLLAPSED_LINE_THRESHOLD, type ChatDiffModel, type DiffLine, type DiffLineKind, PREVIEW_LINE_COUNT, chatDiffModel } from "./chat/chatDiff";
export { DEFAULT_TOOL_ICON, MCP_TOOL_ICON, TOOL_ICONS, iconForTool, isMcpTool } from "./chat/toolIcons";
export { MAX_IMAGES, prepareAll } from "./chat/Images";
export { ChatGuard, chatGuardSlot, goneReason, noticesSlot } from "./chat/ChatGuard";
export {
  BOTTOM_SLACK,
  BottomFollower,
  type ChatScrollAction,
  type ChatScrollEvent,
  type ChatScrollState,
  type Scroller,
  chatScroll,
  distanceFromBottom,
  useBottomFollower,
} from "./chat/BottomFollower";
export { type OpenInFiles, openInFiles, useOpenInFiles } from "./chat/openInFiles";
export { CHAT_FIELD_MAX_LINES, ChatDrafts, chatDrafts, sendableText } from "./chat/ChatField";
export { ChatBar, chatBarSlot } from "./chat/ChatBar";
export { barVoice, barWave, shownAgentTerminals, shownChats, useHeld } from "./chat/barState";
export { type StopTurn, StopHandlers, StopTurnButton, stopHandlers, useStopTurn } from "./chat/StopTurn";
export { ChatView, LOAD_OLDER_MARGIN, ProcessingLine, chatTab, useChatOnScreen } from "./chat/ChatView";
export { ThreadBlockView, ThreadSteps } from "./chat/ThreadViews";
export { SessionCloser, SessionTitleMenu, SessionViewActions, type SessionViewChoice, sessionCloserSlot, sessionTitleSlot, useCloseSession, viewActionsSlot } from "./chat/AgentActions";
export { AgentTab, agentsWithoutTerminal, openViewOnSelection, useAgentTerminal } from "./chat/AgentTab";
export {
  ContextGaugeChip,
  SessionAgentChip,
  SessionAgentChipView,
  SessionStatusBar,
  SessionToolChip,
  SessionUsageButton,
  SessionUsageDetail,
  type SessionUsageView,
  SubscriptionCompactChip,
  SubscriptionLineChip,
  agentChipSlot,
  statusBarSlot,
  toolChipSlot,
  toolDisplayName,
  usageSlot,
} from "./chat/StatusBar";
export {
  type ContextGauge,
  SUBSCRIPTION_USAGE,
  SUBSCRIPTION_WARNING_PERCENT,
  type SubscriptionLevel,
  type SubscriptionLine,
  type SubscriptionMeter,
  type SubscriptionWindowView,
  type TokenRow,
  type TokenRowKind,
  checkedTime,
  compactText,
  compactionNote,
  contextGauge,
  contextGaugeHelp,
  contextGaugeText,
  percentText,
  reportsUsage,
  resetTime,
  sessionTokenUsage,
  subscriptionLine,
  subscriptionLineOf,
  subscriptionSummary,
  subscriptionUsageHeld,
  timeLeft,
  tokenCount,
  tokenRows,
  usageModel,
  warningApplies,
} from "./chat/usage";
export { AgentSettingsKeeper, HeldListKeeper, SubscriptionUsageKeeper } from "./agents/agentSettingsKeeper";
export { Markdown, type MarkdownBlock, openableHref, parseMarkdown, renderInline, safeHref } from "./chat/Markdown";
export { OnScreenChats, onScreenChats } from "./chat/onScreen";
export {
  type EngineNoticeInput,
  NOTICE_MS,
  type Notice,
  type NoticeContent,
  type NoticeLevel,
  NoticeStack,
  Notices,
  noticeLevel,
  noticesOf,
} from "./notices/Notices";
export { showEngineNotices } from "./notices/engineNotices";
export {
  DeviceCalls,
  INVALID_URL,
  MISSING_TARGET_SESSION,
  MISSING_TEXT,
  NO_BROWSER,
  NO_CLIPBOARD,
  WINDOW_TARGET_ID,
  sessionAskedId,
} from "./device/deviceCalls";
export {
  ALERT_REPLY_MAX_OPTIONS,
  ENGINE_ALERTS,
  type EngineAlertAnswer,
  type EngineAlertButton,
  type EngineAlertChange,
  type EngineAlertList,
  EngineAlerts,
  engineAlertButtons,
  engineAlertId,
  engineAlertReplyFailedId,
  engineAlertTarget,
  engineAlertTexts,
  reduceEngineAlerts,
  showEngineAlerts,
} from "./notifications/engineAlerts";
export {
  ALERT_SETTINGS,
  ALERT_SWITCHES,
  AlertSettingsKeeper,
  type AlertSwitch,
  type AlertSwitchesView,
  type SwitchValue,
  alertSwitchesView,
  changeAlertSwitch,
  latestSwitch,
  switchChange,
} from "./notifications/alertSettings";
export { ALERT_SWITCHES_ID, AlertSwitches, alertSwitchesSlot } from "./notifications/AlertSwitches";
export { ESCALATION_TARGET_ID, type EscalationFocus, escalationFocusOf, escalationTarget } from "./inbox/escalationFocus";
export { type DeviceFailure, type DeviceSystem, SYSTEM_DEVICE, deviceFailure, deviceSystemOf, setDeviceSystem } from "./device/deviceSystem";
export {
  type LinkOpened,
  type LinkPlace,
  type SessionWebOpener,
  linkPlace,
  openSessionLink,
  sessionWebOpenerOf,
  setSessionWebOpener,
} from "./links/sessionLinks";
export { type CopyMenuHandlers, selectionWithin, useCopyMenu } from "./chat/copyMenu";
export { WindowForeground, foregroundOf, setForeground } from "./device/foreground";
export { EngineGroupBody, ProjectRow, type ProjectEntry, SessionRow, aggregateStatus, projectList, sessionFolder, sidebarViews } from "./sidebar/SessionSidebar";
export { type FolderPicker, SYSTEM_FOLDER_PICKER, folderPickerOf, setFolderPicker } from "./manage/folderPicker";
export {
  type CreationResult,
  FormState,
  type NewProjectDraft,
  NewProjectForm,
  type NewProjectPreset,
  type NewSessionDraft,
  NewSessionForm,
  type NewSessionPreset,
  type ProjectCreation,
  type ProjectProgress,
  AGENT_CATALOG,
  type AgentCatalog,
  type AgentOption,
  type AgentStatus,
  agentCatalogs,
  agentIcon,
  agentOptions,
  agentStatus,
  agentStatusKey,
  canCreate,
  canCreateProject,
  createBlocker,
  createProject,
  createSession,
  creatableEngines,
  defaultSessionName,
  duplicatePreset,
  folderProject,
  folderRefusalKey,
  initialDraft,
  initialProjectDraft,
  newProjectForm,
  newSessionForm,
  projectEngines,
  projectFormEngines,
  projectOfFolder,
  sessionCreateOptions,
  sessionFormEngines,
  startingEngine,
  takenBy,
} from "./manage/newSession";
export { folderAncestry, folderInside, folderName, isAbsolutePath, isFolderName, relativeTo } from "./manage/folderPath";
export { type BrowsedFolder, FolderBrowser, type FolderBrowserState, type FolderCrumb, type FolderListing, type FolderUse, type NewFolder } from "./manage/folderBrowser";
export {
  type AgentSelection,
  type ModelChoice,
  NO_AGENT_CHOICE,
  type ProjectAgent,
  type SentAgent,
  type SessionAgentForm,
  type ProjectAgentMenu,
  inAnotherProject,
  projectAgentMenu,
  sessionAgentForm,
  shownAgents,
  withAgent,
  withModel,
} from "./manage/agentForm";
export { type SessionAgent, hasAgentTerminal, isClaudeCode, sessionAgent, sessionAgentId, shownAgent } from "./sessionAgent";
export {
  ACTION_METHODS,
  SESSION_ACTIONS,
  type SessionAction,
  applies,
  asksFirst,
  canBecomeMain,
  isEnabled,
  isMainSession,
  runAction,
  sessionActions,
} from "./manage/sessionActions";
export { PROJECT_PICTURE_TYPES, ProjectMenu, type ProjectMenuAbilities, type ProjectMenuHandle, type ProjectDeletion, deleteProject, projectMenuEntries } from "./manage/ProjectMenu";
export { ConfirmDialog } from "./manage/ConfirmDialog";
export { SessionMenu } from "./manage/SessionMenu";
export { NewSessionButton, NewSessionDialog, newSessionSlot } from "./manage/NewSessionDialog";
export { NewProjectDialog } from "./manage/NewProjectDialog";
export { ProjectSessions, projectSessions, projectSessionsTab } from "./manage/ProjectSessions";
export {
  DECISION_INBOX,
  type DecisionInbox,
  KOE_AGENT,
  KOE_LISTS,
  type KoeAgentChoice,
  type KoeState,
  KoeStateKeeper,
  inboxOrder,
  koeState,
  reduceInbox,
  reduceKoeAgent,
  useKoeState,
} from "./koe/koeState";
export { KOE_SESSION_ACTIONS, KoeBand, ensureKoe, koeActions, koeBandSlot } from "./koe/KoeBand";
export { AboutKoeDialog } from "./koe/AboutKoe";
export { KoeLogDialog } from "./koe/KoeLog";
export {
  type ContextChange,
  type ContextLine,
  type LogDay,
  contextChange,
  dayTitle,
  logDays,
  logOrigin,
  logOutcome,
  logProjects,
  logText,
  logTitle,
  mergePages,
  nextBefore,
  timeOf,
} from "./koe/autonomyLog";
export { isUnauthorized, koeAgentStateText, pauseChange } from "./koe/koeSettingsModel";
export {
  type InboxDecision,
  dateTime,
  decisionOrigin,
  escalationOf,
  relativeAge,
} from "./inbox/inboxModel";
export { AGE_TICK_MS, DecisionDialog, WaitingView, waitingSlot } from "./inbox/Waiting";

/** The engine's calls to this computer that the feature answers, bound to the app when it starts. */
const deviceCalls = new DeviceCalls();

/** The feature of the sessions and the chat, one line in `app/src/features.ts`. */
export const sessionsFeature: Feature = {
  id: "sessions",
  // What the engine may ask this computer: the clipboard, the browser and showing a session. The
  // engine decides every alert and sends it itself (`alert.upsert`): it never asks this computer to notify.
  // The registry adds `device_rpc` because there are device methods.
  deviceCapabilities: ["clipboard", "open_url", "select_session"],
  // `clipboard.copy`, `browser.open_url` and `app.select_session`.
  deviceMethods: deviceCalls.handlers,
  // A notification that names no session, plan or escalation only brings the window up; one about an escalation
  // opens it in the sidebar's list.
  notificationTargets: [{ id: WINDOW_TARGET_ID, open: () => true }, escalationTarget],
  // Koe's escalations and agent of each engine: one state, kept by its events; the agent catalogue «Nueva
  // sesión» offers, the agent settings of Settings › Agentes, and the subscription meter
  // of the status bar.
  heldLists: [...KOE_LISTS, agentCatalogs, agentSettingsHeld, startingAgents, subscriptionUsageHeld, sessionQueues, WAITING_LIST],
  // The session list of each engine and its rows.
  views: sidebarViews,
  // The chat of each session: its history, every kind of item, watched while on screen; its
  // input with the ticks, the stop button and the bottom anchor; the permission and question cards.
  // The project's Sesiones tab is not registered, as on the Mac: the
  // sidebar already lists the project's sessions with the main one, their state, the running count and their
  // menu; `projectSessionsTab` stays exported to bring it back.
  tabs: [chatTab],
  // A chat whose session or engine goes closes with a notice; the session's state heads the status bar;
  // the session header's title with its menu, and after it Chat or Terminal and clear context.
  // «Nueva sesión» and its form over the list. Koe's band at the foot of each engine's group.
  // «Lo que te espera»: the engine's list of what waits for the user, newest first, with its count on the selector.
  // The engine's four switches in Settings › Notificaciones.
  slots: [chatGuardSlot, noticesSlot, newSessionSlot, homeProjectSlot, askKoeSlot, waitingSlot, chatBarSlot, statusBarSlot, agentChipSlot, toolChipSlot, usageSlot, sessionTitleSlot, viewActionsSlot, sessionCloserSlot, koeBandSlot, alertSwitchesSlot],
  // The selected engine's catalogue, defaults (including Koe) and co-authorship.
  settingsSections: [
    sessionSettingsSection,
    agentsSettingsSection,
    agentDefaultsSection,
    coAuthorshipSection,
  ],
  // Koe's escalations and agent are held on every engine for as long as the app runs; the engine's
  // calls to this computer are answered for this app, and its notices shown; the engine's alerts are
  // shown and withdrawn (`showEngineAlerts`); «Lo que te espera» is held on every engine
  // (the sidebar's list and count, the tray and the Window menu read it); the engine's four switches are held, and
  // the latest change carried to every engine (`AlertSettingsKeeper`); a session the user brings on screen tells its
  // engine the view this device opens sessions in (`openViewOnSelection`).
  start: (app) => {
    const stops = [
      new KoeStateKeeper(app.client, app.dispatcher).start(),
      new AgentSettingsKeeper(app.client, app.dispatcher).start(),
      new SubscriptionUsageKeeper(app.client, app.dispatcher).start(),
      deviceCalls.bind(app),
      showEngineNotices(app),
      showEngineAlerts(app),
      new HeldListKeeper(app.client, app.dispatcher, WAITING_LIST, null).start(),
      new AlertSettingsKeeper(app.client, app.dispatcher).start(),
      openViewOnSelection(app),
    ];
    return () => {
      for (const stop of stops.reverse()) stop();
    };
  },
};
