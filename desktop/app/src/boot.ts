import { ACCOUNT_FEATURE_ID, Account, type AccountCore, HiddenEnginesNotice, allowsSeveralEngines, bindAccount, bindHiddenEnginesNotice, tauriAccountCore } from "@koe/account";
import { bindEngines } from "@koe/engines";
import {
  type ConnectionLogger,
  type ReconnectPolicy,
  EngineConnections,
  type EngineTransport,
  EngineRegistry,
  OWN_ENGINE_ID,
  TransportDialer,
} from "@koe/koewire-client";
import {
  type NotificationSystem,
  NotificationService,
  PlatformFiles,
  type PlatformIpc,
  engineStoreOf,
  followNetwork,
  openUrl,
  systemInfo,
  windowCorners,
} from "@koe/platform";
import {
  App,
  type EngineSupervisor,
  ContextMenuStore,
  type Feature,
  FeatureStores,
  type MenuBackend,
  SHELL_STORE_IDS,
  type TrayBackend,
  type WindowControls,
  composeApp,
  installMenu,
  installCloseQuestion,
  installTray,
  type WindowClosing,
  notificationPreferencesOf,
  tauriWindowControls,
} from "@koe/shell";
import { foregroundOf } from "@koe/sessions";
import { ClientDispatcher, ClientStore } from "@koe/state";
import { createTexts } from "@koe/texts";

/** What the app is built over: Tauri's in the app (main.tsx), doubles in the tests. */
export interface BootDependencies {
  /** The core's connections (`TauriTransport`). */
  readonly transport: EngineTransport;
  /** Optional backoff for deterministic transport tests. */
  readonly policy?: ReconnectPolicy;
  /** The engine of this computer (`TauriEngineSupervisor`). */
  readonly supervisor: EngineSupervisor;
  /** koe-platform's commands (system, files). */
  readonly platform?: PlatformIpc;
  /** koe-account's commands (the installation key, the record, the accounts service); Tauri's unless said. */
  readonly account?: AccountCore;
  readonly notifications: NotificationSystem;
  /** The native menu; Tauri's unless said. */
  readonly menu?: MenuBackend;
  /** The system's tray (`TauriTray`); without it the app has no icon and closing the window quits. */
  readonly tray?: TrayBackend;
  /** What the page's own window buttons and edges do; Tauri's window unless said. */
  readonly windowControls?: WindowControls;
  /** The window's context menu; a new one unless said (the tests). */
  readonly contextMenu?: ContextMenuStore;
  /** The window's close button; without it the window closes without asking. */
  readonly closing?: WindowClosing;
  /** Quits the app (koe-platform's `exit`). */
  readonly exit: () => void | Promise<void>;
  /** The app's version, for the `hello`. */
  readonly appVersion: string;
  readonly logger?: ConnectionLogger;
}

/** The app once booted, and what stops it. */
export interface Booted {
  readonly app: App;
  readonly registry: EngineRegistry;
  /** The KoeCode account: its Pro decides which engines are shown. */
  readonly account: Account;
  /** The notice of engines hidden without Pro that it had not told of. */
  readonly hiddenEngines: HiddenEnginesNotice;
  readonly connections: EngineConnections;
  readonly stores: FeatureStores;
  /** Stops the features, the connections and the state (a page that reloads). */
  stop(): void;
}

const consoleLogger: ConnectionLogger = (event, fields) => console.info(`[koe] ${event}`, fields ?? {});

/**
 * Builds the app from `features` (app/src/features.ts): the system's language and OS from the core, the
 * registry of engines in `engines.json`, one connection per engine through the core, the state of every engine,
 * the features' stores, notifications, the welcome on a first launch, the menu and the tray (when the desktop
 * has one). Then it asks the supervisor for the engine of this computer (adopted or started) and dials it on the
 * socket it gives.
 */
export async function bootApp(features: readonly Feature[], deps: BootDependencies): Promise<Booted> {
  const logger = deps.logger ?? consoleLogger;
  const system = await systemInfo(deps.platform);
  const composition = composeApp(features);
  const texts = createTexts(system.language);
  const data = new PlatformFiles("data", deps.platform);
  const cache = new PlatformFiles("cache", deps.platform);

  const registry = await EngineRegistry.load(engineStoreOf(data, logger), logger);
  const dialer = new TransportDialer(deps.transport);
  const describe = () => composition.protocol.describe({ deviceName: system.hostname, appVersion: deps.appVersion });
  const connections = EngineConnections.create({ ...(deps.policy && { policy: deps.policy }), registry, dialer, client: describe, deviceRpc: composition.protocol.deviceRpc.answer, logger });
  const unbindEngines = bindEngines({ openUrl: url => openUrl(url, deps.platform), registry, connections, dialer, client: describe, logger });
  const client = ClientStore.following(connections, registry, { logger, os: system.os });
  const dispatcher = new ClientDispatcher(client, { logger });
  const stores = await FeatureStores.open(data.asText(), [...SHELL_STORE_IDS, ...composition.features.map((feature) => feature.id)], { logger });
  const notifications = new NotificationService(deps.notifications, { logger });

  const app = new App({
    hiddenEngines: registry.hidden,
    composition,
    client,
    dispatcher,
    stores,
    texts,
    notifications,
    exit: deps.exit,
    logger,
    imageCache: cache.asBytes(),
    supervisor: deps.supervisor,
    welcome: true,
    windowChrome: { os: system.os, effect: system.windowEffect, buttons: system.windowButtons, resizeEdges: system.windowResizeEdges },
    windowControls: deps.windowControls ?? tauriWindowControls(windowCorners(deps.platform)),
    contextMenu: deps.contextMenu ?? new ContextMenuStore(),
  });
  const preferences = notificationPreferencesOf(app.context);
  const detach = notifications.attach((target) => app.navigate(target), { sound: (informational) => informational ? preferences.value.otherSound : preferences.value.sound });
  // The account: with Pro every engine is shown, without it the own one. It starts from
  // its record, without the service, and the own engine never waits for it.
  const account = new Account({
    core: deps.account ?? tauriAccountCore,
    label: system.hostname,
    locale: () => system.language,
    openUrl: (url) => openUrl(url, deps.platform),
    logger,
  });
  const stopFollowingPro = account.state.subscribe((state) => registry.allowSeveral(allowsSeveralEngines(state)));
  const unbindAccount = bindAccount(account);
  // Engines hidden without Pro that it had not told of: one notice, whatever hid them.
  const hiddenEngines = new HiddenEnginesNotice({ state: account.state, entries: registry.entries, store: stores.store(ACCOUNT_FEATURE_ID) });
  const unbindHiddenEngines = bindHiddenEnginesNotice(hiddenEngines);
  let stopAccount: () => void = () => {};
  let stopHiddenEngines: () => void = () => {};
  const stopFeatures = app.start();
  void installMenu(app, ...(deps.menu === undefined ? [] : [deps.menu])).catch((e: unknown) => logger("menu_not_installed", { error: String(e) }));
  const stopClosing = deps.closing === undefined ? () => {} : installCloseQuestion(app, deps.closing);
  let stopped = false;
  let removeTray: () => void = () => {};
  if (deps.tray !== undefined) {
    void installTray(app, deps.tray).then((remove) => {
      if (stopped) remove();
      else removeTray = remove;
    });
  }

  void account.load().then(() => {
    if (stopped) return;
    stopAccount = account.start(foregroundOf(client).state);
    stopHiddenEngines = hiddenEngines.start();
  });

  // Starting includes the socket path before anything listens there. Wait for started or adopted.
  let latest: string | undefined;
  const applyOwn = (status: Awaited<ReturnType<typeof deps.supervisor.ensure>>) => {
    if (stopped) return;
    latest = status.state;
    if (status.state === "starting") return;
    registry.setOwnSocket(status.state === "error" ? null : status.socket ?? null);
    if (status.state === "error") client.store(OWN_ENGINE_ID)?.startupFailed(status);
  };
  const stopOwn = deps.supervisor.onChange(applyOwn);
  const stopFollowingNetwork = await followNetwork(connections, deps.platform);
  connections.start();
  void deps.supervisor.ensure().then((status) => {
    if (latest === undefined || latest === "starting") applyOwn(status);
    if (status.state === "error") logger("own_engine_unavailable", { kind: status.reason.kind, message: status.reason.message });
  });

  return {
    app,
    registry,
    account,
    hiddenEngines,
    connections,
    stores,
    stop: () => {
      stopped = true;
      stopClosing();
      stopAccount();
      stopHiddenEngines();
      stopFollowingPro();
      unbindAccount();
      unbindHiddenEngines();
      removeTray();
      stopOwn();
      stopFollowingNetwork();
      stopFeatures();
      unbindEngines();
      detach();
      notifications.close();
      connections.stop();
      client.close();
      void stores.flush();
    },
  };
}
