/*
 * @koe/state: the state of the desktop app, translated from Android's `core:state` with the same names.
 * One store per engine with pure reducers, the lists a screen holds (a registry), the state of
 * every engine combined and the dispatcher of the user's actions. No React here: `@koe/shell` gives the hooks.
 */

export { type SessionRef, parseRefKey, refKey, sameRef, sessionRef } from "./SessionRef";
export { CreationId } from "./CreationId";
export { isLoopbackHost, isLoopbackUrl } from "./EngineUrl";
export { ASK_USER_QUESTION_TOOL, currentQuestion, isQuestion, isRoutedToKoe, koeNoteOf } from "./PendingPermissions";
export {
  type AssistantEntry,
  ChatEntry,
  type Delivery,
  type ErrorEntry,
  type FilesEntry,
  type PeerEntry,
  type PermissionEntry,
  type PlanEntry,
  type StatusEntry,
  type SubagentEntry,
  type ThoughtEntry,
  type ToolEntry,
  type UnknownEntry,
  type UserEntry,
} from "./chat/ChatEntry";
export { type HistoryDirection, SessionChat } from "./chat/SessionChat";
export { WholeChats, intersectWatch } from "./chat/WholeChats";
export {
  type Attention,
  type EngineSessionState,
  type GeneralList,
  type ListedGroup,
  type ProjectSessions,
  SessionOrder,
  type SessionWaitShown,
  type SessionBlock,
  type BlockReasonShown,
  BLOCK_REASONS,
  sessionBlock,
  type SessionPhase,
  type ManualOrder,
  inManualOrder,
  movedOnto,
  projectsInOrder,
  attention,
  engineState,
  engineWait,
  hasKoeFootprint,
  isInTurn,
  isKoe,
  isProcessing,
  isRunning,
  lastMessage,
  messageText,
  phase,
  waitingSince,
} from "./SessionFacts";
export { WAITING_LIST, type WaitingAlerts, type WaitingItem, isPlanAlert, waitingCount, waitingItems, waitingSession, waitingSessions } from "./WaitingList";
export { type SessionBellReason, UnseenFinishes, sessionBell } from "./SessionBell";
export { type HeldEntry, type HeldListKind, HeldListRegistry, type HeldLists } from "./HeldList";
export { SessionQueue, sessionQueues } from "./SessionQueue";
export { HostAction, type MethodRef } from "./HostAction";
export { type ConnectionRole, type DesktopOs, connectionRole, hostOs, roleMayCall } from "./ConnectionRole";
export { EngineState } from "./EngineState";
export { type EngineLink, type EngineStatus, EngineStore, type EngineStoreOptions, engineStatusOf } from "./EngineStore";
export {
  ClientState,
  ClientStore,
  type EngineEventHandler,
  type EngineKind,
  type EngineLinkEntry,
  type EnginePairings,
  EngineView,
  type SessionItem,
} from "./ClientState";
export { ActionResult, type CanCall, ClientDispatcher, type ClientDispatcherOptions, type CreatedProject, type PermissionDecision, type SessionCreateOptions, decisionOfOption } from "./ClientDispatcher";

import type { EngineId } from "@koe/koewire-client";
import type { ClientStore } from "./ClientState";
import type { MethodRef } from "./HostAction";

/**
 * Whether the app may call `method` on engine `engineId`: the only place that says so, from the
 * connection's role against the method's `x-auth` and the capability the method needs. The dispatcher answers `unavailable` without sending when it
 * is false; the screens ask it (`useCanCall` in `@koe/shell`) instead of working it out.
 */
export function canCall(client: ClientStore, engineId: EngineId, method: MethodRef): boolean {
  return client.canCall(engineId, method);
}
export * from "./ConnectionPresentation";
export type { ConnectionSettings, ConnectionSettingsState, ConnectionEdit, SettingsFailure } from "./ConnectionSettings";
export { promptBytes, requestBytes } from "@koe/koewire-client";
export { type ActionProblem, actionProblem } from "./ActionProblem";
