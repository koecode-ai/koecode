/*
 * @koe/koewire-client: the KoeWire client of the desktop app. Everything of protocol KoeWire lives in TypeScript, over
 * the generated package koewire; the Rust core is only the pipe (`EngineTransport`).
 */

export {
  type CandidateHandle,
  type CandidateRoute,
  type CandidateTarget,
  type TransportTarget,
  type CloseReason,
  type EngineId,
  type EngineTarget,
  type EngineTransport,
  type OpenOptions,
  OWN_ENGINE_ID,
  type PeerCertificates,
  type TransportEvent,
  type TransportKind,
  TransportError,
  closeReason,
  closeReasonKinds,
  noticeEvent,
  peerCertificatesFromJson,
} from "./transport";
export {
  CONNECTIONS_PLUGIN,
  type ChannelMessage,
  ENGINE_ID_HEADER,
  type TauriIpc,
  TauriTransport,
} from "./tauriTransport";
export { type ConnectionLogger, NO_LOGGER, monotonicMs } from "./ConnectionLogger";
export { Deferred, Emitter, EventQueue, type ReadonlyState, StateValue } from "./observable";
export { ConnectionError, type ConnectionErrorKind, connectionNotice, type ConnectionNotice } from "./ConnectionError";
export {
  CallError,
  type CallErrorKind,
  type HostInfo,
  type Answer,
  type ProtocolSession,
  type RpcFields,
  SESSION_OPEN,
  type SessionEvent,
  type SessionState,
  ask,
  call,
  chatWatchCovers,
  watchChats,
} from "./ProtocolSession";
export {
  type ClientDescription,
  type DeviceAnswer,
  type DeviceRpcResponder,
  NO_DEVICE_RPC,
  Outbox,
  ProtocolTimeouts,
  type SeqPosition,
  type SessionContext,
  SessionContinuity,
  type SessionMode,
  isUnset,
  toClientInfo,
} from "./SessionContext";
export {
  DEVICE_RPC_TIMEOUT_MESSAGE,
  DEVICE_RPC_TIMEOUT_MS,
  type DeviceCall,
  type DeviceMethodHandler,
  DeviceRpcDispatcher,
  DeviceRpcError,
  answerSafely,
  deviceMethod,
} from "./DeviceRpc";
export { CORE_PROTOCOL, type ProtocolContribution, ProtocolRegistry } from "./ProtocolRegistry";
export { type CandidateAttempt, type DialOptions, type FrameChannel, type FrameChannelHandler, TransportDialer } from "./FrameChannel";
export { KoeWireSession, type SessionCandidate } from "./KoeWireSession";
export { SessionDiff, patched } from "./SessionPatches";
export { Spki, hexToBytes, toHex } from "./Spki";
export { PairingClaim, type PairingCredential, type PairingOutcome } from "./PairingClaim";
export { Backoff, type ReconnectPolicy, reconnectPolicy } from "./host/Backoff";
export {
  type EngineEntry,
  EngineRegistry,
  type EngineStore,
  type HostRemoved,
  InMemoryEngineStore,
  JsonEngineStore,
  type OwnEngine,
  type PairedEngine,
  type PairedEngineInput,
  type StoredEngines,
  type TextFile,
  dialsDifferently,
  pairedEngine,
} from "./host/EngineRegistry";
export { DESKTOP_APP_HEADERS, HostConnection, type HostConnectionOptions, type HostState } from "./host/HostConnection";
export { EngineConnections } from "./host/EngineConnections";
export { type TunnelCore, TunnelRoutes } from "./host/TunnelRoutes";
export { LOCALHOST_TUNNEL, NO_TUNNELS, type TunnelDemand, type TunnelLease, opensTunnels } from "./tunnels";
export {
  type ForwardSource,
  type PairingForward,
  type PairingForwards,
  RemoteForwards,
  type RemoteForwardsOptions,
} from "./host/RemoteForwards";
export { type MethodRef, type OfferedMethods, offers } from "./offers";
export { PairingCoordinator, type PairingCoordinatorOptions } from "./host/PairingCoordinator";
export { PairingLink, PairingLinkError } from "./host/PairingLink";
export { type EngineRoutes, type Endpoint, directSnapshot } from "./host/EngineRoutes";
export type { RemoteSettings, SessionSettings, SettingsSnapshot, SettingRead } from "./host/RouteLearning";

export { promptBytes, requestBytes } from "./promptImages";
