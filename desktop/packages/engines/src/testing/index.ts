/*
 * @koe/engines/testing: the fake engine's domains of this package, for its tests and the app's. Nothing here ships in
 * the app.
 */
export { type EngineView, FakePinPairing, type PinAnswer, type ReceivedExchange } from "./fakePinPairing";
export { FakeDevices, type FakeDevicesOptions, type FakeWindow } from "./fakeDevices";
export { FakeEngineSettings, type FakeEngineSettingsOptions, MANAGED_BY_APP } from "./fakeEngineSettings";
export { FakeLocalNetwork, type FakeLocalNetworkOptions } from "./fakeLocalNetwork";
export { FAKE_NODE_KEY, type FakeForward, FakeRemoteAccess, type FakeRemoteAccessOptions, fakeTailcatAddress } from "./fakeRemoteAccess";
