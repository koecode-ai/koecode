/*
 * @koe/testing/bridge: the part of the shared tests that needs Node. The transport over the test bridge of
 * the Rust core (`koe-conn-bridge`), and a WebSocket server to put a fake engine behind it.
 */

export { type BridgeOptions, BridgeTransport, type BridgeTunnelProxy, type ProxyDials } from "./BridgeTransport";
export { WsEngineServer } from "./WsEngineServer";
export { bridgeBinary, cargoTargetDir } from "./bridgeBinary";
