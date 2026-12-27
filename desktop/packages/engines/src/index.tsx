/*
 * @koe/engines: the engines and devices of the desktop app. The client identity in the system's secret store (the
 * crate koe-engines), pairing remote engines, the list of engines, linking phones to the own engine and its paired
 * devices, each engine's settings, and the welcome's steps. Everything about an engine goes over KoeWire; only the
 * identity asks the system, through the crate.
 */
import { type EngineId, StateValue } from "@koe/koewire-client";
import { OWN_ENGINE_ID } from "@koe/koewire-client";
import { EngineAlertsPart } from "./engine/EngineSettingsSection";
import { type Feature, slot } from "@koe/shell";
import { DeviceIndicator } from "./devices/DevicesSection";
import { homePhoneSlot } from "./devices/HomePhoneCard";
import { EngineNames } from "./engines/EngineRename";
import { EngineOfflineExplanation } from "./engines/EngineOfflineExplanation";
import { EnginesSection, ForgottenEngineGroups } from "./engines/EnginesSection";
import { AddEngineDialogHost } from "./pairing/AddEngineDialog";
import { type EngineServices, engineServices } from "./services";
import { WELCOME_STEPS } from "./welcome/WelcomeSteps";

export { ENGINES_PLUGIN, type EnginesIpc, type IdentityState, type IdentityStatus, type IdentityStorage, identityStatus, identityWarning, tauriEnginesIpc } from "./identity";
export { type CertificateProbe, probeErrorOf, tauriCertificateProbe } from "./pairing/CertificateProbe";
export { EnginePairing, type EnginePairingOptions, type LinkPreview, type PairingResult, PinPairing } from "./pairing/EnginePairing";
export { PinClaim, type PinClaimOptions, type PinExchangeFactory } from "./pairing/PinClaim";
export { AddEngineButton, AddEngineDialog, AddEngineDialogHost, type AddEnginePrefill, addEngineOpen, closeAddEngine, openAddEngine } from "./pairing/AddEngineDialog";
export {
  FORGOTTEN_KEY,
  ForgottenEngines,
  type RemovedEngine,
  fullFingerprint,
  removeEngine,
  shortFingerprint,
} from "./engines/EngineList";
export { pairAgain } from "./engines/EngineOfflineExplanation";
export { EnginesSection, ForgottenEngineGroups, RemoveEngineDialog } from "./engines/EnginesSection";
export { EngineOfflineExplanation } from "./engines/EngineOfflineExplanation";
export {
  DEFAULT_ENGINE_PORT,
  PAIRING_PORTS,
  type Pairer,
  type PairingStep,
  PairingViewModel,
  type PinSession,
  enginePairer,
} from "./pairing/PairingViewModel";
export {
  PAIRING_ACTION_LABELS,
  SeveralEnginesArePro,
  type PairingErrorAction,
  type PairingErrorText,
  isNoClientCertificate,
  isWrongPin,
  pairingErrorText,
} from "./pairing/pairingErrors";
export { EngineServices, type EngineServicesOptions, bindEngines, engineServices, useEngineServices } from "./services";
export {
  type OpenPairingWindow,
  type OwnEngineCalls,
  PairingWindowModel,
  type PairingWindowOptions,
  type PairingWindowPhase,
  newDevice,
  ownEngineCalls,
} from "./devices/PairingWindow";
export {
  type LinkDevice,
  type LinkDeviceOptions,
  LinkDeviceSheet,
  LinkDeviceSheetHost,
  PairingQr,
  closeLinkDevice,
  countdownText,
  failureText,
  linkDeviceFor,
  linkDeviceOpen,
  openLinkDevice,
} from "./devices/LinkDeviceSheet";
export {
  type DeviceConnectionState,
  type DevicesLoad,
  type DevicesView,
  PairedDevicesModel,
  type PairedDevicesOptions,
  type PairedSummary,
  type RevokeFailure,
  clientKindText,
  connectedDevices,
  connectionState,
  deviceRouteText,
  indicatorOpensPairing,
  pairedSummary,
  revokeFailureText,
} from "./devices/PairedDevices";
export { DeviceIndicator, DeviceIndicatorRow, DevicesSection, indicatorText, pairedDevicesFor } from "./devices/DevicesSection";
export {
  type CallFailure,
  type KeyText,
  type Load,
  callFailureText,
  channelText,
  osText,
  pushResultText,
  restartOutcomeText,
  rollbackReasonText,
  updateDisabledText,
  updateErrorText,
  updateOutcomeText,
} from "./engine/EngineSettings";
export { EngineAlertsPart, EngineInfo, useEngineRestart } from "./engine/EngineSettingsSection";
export { localNetworkPortText } from "./localNetwork/LocalNetwork";
export {
  remoteStateText,
} from "./remote/RemoteAccessSection";
export { type AgentsView, WELCOME_STEP_ORDER, type WelcomeAgent, agentsView, welcomeAgent } from "./welcome/agents";
export { AgentsStep, LinkPhoneStep, WELCOME_AGENT_ICON_SIZE, WELCOME_STEPS } from "./welcome/WelcomeSteps";
export { DevicesArt, MOBILE_STORES, STORE_BADGE_HEIGHT, StoreBadges } from "./welcome/mobileApps";
export { CONFIRMATION_SIZE, InvalidShareError, PIN_PROTOCOL, PinExchangeUsedError, PinInitiator, PinResponder, SHARE_SIZE, SID_SIZE, channelId } from "./pairing/PinExchange";

export { ENGINE_NAME_MAX, EngineNames, EngineRename, mayRename } from "./engines/EngineRename";
export { EngineColorPicker, mayChooseColor } from "./engines/EngineColorPicker";

/** The names of the engines with a page in Settings › Engines that the app's state does not list: kept without Pro, or forgotten. */
const unlistedNames = new StateValue<ReadonlyMap<EngineId, string>>(new Map());

/** Keeps {@link unlistedNames} as `services` have them (none without services), until the function returned is called. */
function followUnlisted(services: EngineServices | null): () => void {
  const lists = services === null ? [] : [services.registry.hidden, services.forgotten.shown];
  const read = (): void => unlistedNames.set(new Map(lists.flatMap((list) => list.value.map((engine) => [engine.id, engine.name] as const))));
  read();
  const stops = lists.map((list) => list.subscribe(read));
  return () => {
    for (const stop of stops) stop();
  };
}

export const enginesFeature: Feature = {
  id: "engines",
  slots: [
    // The devices indicator, a full row over «Ajustes». «Añadir motor» is in Settings › Motores only: the Mac's
    // foot holds Koe, the devices and Settings (SidebarBottomView.swift).
    slot("sidebar.footer", { id: "devices", order: 10, render: () => <DeviceIndicator /> }),
    // «Añadir motor» and «Volver a emparejar», wherever they are asked from (Settings › Motores, a forgotten engine's
    // group, the explanation of an engine without connection): one window host even with the sidebar collapsed.
    slot("window.watchers", { id: "add-engine-dialog", order: 1000, render: () => <AddEngineDialogHost /> }),
    // Why an engine is without connection and what to do: the sidebar's and the new session's and project's forms.
    slot("engine.offlineExplanation", { id: "explanation", order: 10, render: ctx => <EngineOfflineExplanation {...ctx} /> }),
    // Where an engine that no longer recognizes this computer had its group, after what needs the user.
    slot("sidebar.top", { id: "forgotten-engines", order: 90, render: () => <ForgottenEngineGroups /> }),
    // «Pair your phone» in the empty home, with what the own engine's paired devices say.
    homePhoneSlot,
    slot("settings.notificationTest", { id: "engine-alerts", order: 20, render: () => <EngineAlertsPart engineId={OWN_ENGINE_ID} /> }),
  ],
  settingsSections: [
    // The list of engines and, in place of it, the page of one: the section brings its own headers.
    { id: "engines", category: "engines", order: 10, title: "settings_engines", icon: "cpu", scope: "app", titledGroups: true, render: () => <EnginesSection /> },
  ],
  // «Tus agentes» and linking the phone; the voice test goes between them (WELCOME_STEP_ORDER).
  onboardingSteps: WELCOME_STEPS,
  unlistedEngineNames: unlistedNames,
  // The engines that no longer recognize this computer are kept between launches, in this feature's store.
  start: (app) => {
    const store = app.store("engines");
    let stopNames = (): void => {};
    let names: EngineNames | null = null;
    const bind = (services: EngineServices | null) => {
      services?.forgotten.keepIn(store);
      stopNames();
      const unlist = followUnlisted(services);
      const unfollow = services?.forgotten.followHistory(app.client);
      stopNames = () => { unlist(); unfollow?.(); };
      names?.dispose();
      names = services === null ? null : new EngineNames(services.registry, (engineId, handler) => app.onEvent(engineId, handler), services.logger);
    };
    bind(engineServices.value);
    const stop = engineServices.subscribe(bind);
    return () => {
      stop();
      stopNames();
      names?.dispose();
      names = null;
    };
  },
};
export { connectionLabel, connectionPath, explainConnection } from "./engines/connectionNotice";
