/*
 * @koe/testing: what the tests of the desktop app share. Nothing here ships in the app.
 * The part that needs Node (the bridge to the Rust core, a WebSocket server for the fake engine) is in
 * `@koe/testing/bridge`.
 */

export {
  type EngineListener,
  type EngineSocket,
  FramePipe,
  type ListenOptions,
} from "./FramePipe";
export {
  FakeConnection,
  type FakeDomain,
  FakeEngine,
  type FakeEngineContext,
  type FakeEngineOptions,
  FakeEngineState,
  type FakeMethodHandler,
  MAX_FRAME_BYTES,
  NO_ANSWER,
  type PairingWindow,
  fakeMethod,
  watchCovers,
} from "./FakeEngine";
export { KoeWire, KoeWireFixtures, defined, page, requestIdOf } from "./builders";
export { FakeRpcError, type RpcFields, paramsFields, readParams, resultFields } from "./rpc";
export { Call, FakeHost, Gate, THIS_DESKTOP_DEVICE } from "./state/FakeHost";
export { FakeLink, FakeSession, StoreRig, clientOf, fakeHostInfo, settle, storeRig } from "./state/FakeLink";
