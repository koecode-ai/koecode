import { type ConnectionLogger, type EngineId, type ReadonlyState, StateValue } from "@koe/koewire-client";
import { type ClientDispatcher, type ClientStore, UnseenFinishes, refKey } from "@koe/state";
import type { Texts } from "@koe/texts";
import type { Composition } from "./composeApp";
import { type ContextMenuStore, FakeContextMenu } from "./contextMenu";
import type { AppContext, FeatureStore, NavTarget, Notifications, SessionTabId } from "./feature";
import { Navigation, SHELL_STORE_ID } from "./navigation";
import type { PanelGesture } from "./panelGestures";
import type { PanelSize } from "./panelMinimums";
import type { EngineSupervisor } from "./ownEngine";
import { type ByteFiles, MemoryByteFiles, ProjectImages } from "./projectImages";
import { SYSTEM_WINDOW_CHROME, type WindowChrome, type WindowControls, inertWindowControls } from "./window/chrome";
import { WindowActions } from "./windowActions";
import { userOrdersOf } from "./userOrder";
import { UnsavedFiles } from "./unsaved";
import { type QuitChoice, type QuitResult, quitChoices, quitWith } from "./quit";

/** What `navigate` opens in a session moves its saved layout as it is: no tab is left out of it. */
const NOTHING_HIDDEN: ReadonlySet<SessionTabId> = new Set();

/** Notifications that go nowhere: until `@koe/platform` gives the system's, and in tests that do not look at them. */
export const NO_NOTIFICATIONS: Notifications = Object.freeze({ show: () => {}, withdraw: () => {} });

type QuitPrompt = readonly QuitChoice[] | "stopping" | "failed" | null;

type HiddenEngines = readonly { readonly id: EngineId; readonly name: string }[];

export interface AppOptions {
  readonly hiddenEngines?: ReadonlyState<HiddenEngines>;
  /** The registries, from `composeApp(features)`. */
  readonly composition: Composition;
  readonly client: ClientStore;
  readonly dispatcher: ClientDispatcher;
  /** The persisted store of each feature (`FeatureStores`). */
  readonly stores: { store(featureId: string): FeatureStore };
  /** The app's texts in the system's language (`createTexts(language)`). */
  readonly texts: Texts;
  readonly notifications?: Notifications;
  /** Closes the app (Tauri's exit). Without it «Salir» does nothing, as in the tests. */
  readonly exit?: () => void | Promise<void>;
  /** The app's log: a contribution that fails to paint ends here. `console.error` unless said. */
  readonly logger?: ConnectionLogger;
  /** The app's cache, where the projects' pictures are kept (`@koe/platform`'s); in memory unless said. */
  readonly imageCache?: ByteFiles;
  /** The supervisor of the engine of this computer, for Settings › Advanced. Without it the section says so. */
  readonly supervisor?: EngineSupervisor;
  /**
   * Whether the welcome may show on a first launch (the app: yes). The tests of other things leave it out, so
   * their empty profiles open on the window.
   */
  readonly welcome?: boolean;
  /** The window's chrome the core reports (the system's traffic lights and no effect unless said). */
  readonly windowChrome?: WindowChrome;
  /** What the page's own window buttons and edges do (nothing unless said: the tests). */
  readonly windowControls?: WindowControls;
  /** The window's context menu: the app's boot gives a `ContextMenuStore`; a `FakeContextMenu` unless said (the tests). */
  readonly contextMenu?: ContextMenuStore;
}

/** The key of the window's store that says the welcome was completed. */
export const WELCOME_COMPLETED_KEY = "welcomeCompleted";

/**
 * The app once composed: its registries, its state, its navigation and the {@link AppContext} the features
 * receive. `<AppProvider app>` gives it to the components; the tests build the same thing.
 */
export class App {
  readonly composition: Composition;
  readonly client: ClientStore;
  readonly dispatcher: ClientDispatcher;
  readonly navigation: Navigation;
  readonly texts: Texts;
  readonly context: AppContext;
  readonly log: ConnectionLogger;
  /** The projects' pictures, by hash (the project's badge). */
  readonly projectImages: ProjectImages;
  readonly supervisor: EngineSupervisor | undefined;
  /** The window's chrome: which buttons the page draws, and the effect behind the sidebar card. */
  readonly windowChrome: WindowChrome;
  readonly windowControls: WindowControls;
  /** The window's context menu (`useContextMenu`, `openContextMenu`), drawn by `ContextMenuHost`. */
  readonly contextMenu: ContextMenuStore;
  /** The Window menu's actions (next, previous, next needing you, close session), for the menu and the keyboard. */
  readonly windowActions: WindowActions;
  /** The sessions that finished unseen, for the bell of their rows (`useSessionBell`). */
  readonly unseenFinishes: UnseenFinishes;
  /** The unsaved files, and the question before the app closes with any. */
  readonly unsaved = new UnsavedFiles();

  private readonly exit: () => void | Promise<void>;
  private readonly quitQuestion = new StateValue<QuitPrompt>(null);
  private readonly shortcutsShown = new StateValue(false);
  private readonly panelsMeasured = new StateValue<PanelSize | null>(null);
  private stops: (() => void)[] | null = null;
  private readonly welcomePending: StateValue<boolean>;
  private readonly shellStore: FeatureStore;

  readonly hiddenEngines: ReadonlyState<HiddenEngines>;

  constructor(options: AppOptions) {
    this.hiddenEngines = options.hiddenEngines ?? new StateValue<HiddenEngines>([]);
    this.composition = options.composition;
    this.client = options.client;
    this.dispatcher = options.dispatcher;
    this.texts = options.texts;
    this.shellStore = options.stores.store(SHELL_STORE_ID);
    this.navigation = new Navigation(this.shellStore);
    this.windowActions = new WindowActions(options.client, this.navigation);
    this.unseenFinishes = new UnseenFinishes(options.client.state, this.navigation.state);
    this.windowActions.userOrder = (engineId) => userOrdersOf(this.context).orderOf(engineId);
    this.exit = options.exit ?? (() => {});
    this.log = options.logger ?? ((event, fields) => console.error(`[koe] ${event}`, fields ?? {}));
    this.projectImages = ProjectImages.of(options.imageCache ?? new MemoryByteFiles(), options.dispatcher, this.log);
    this.supervisor = options.supervisor;
    this.windowChrome = options.windowChrome ?? SYSTEM_WINDOW_CHROME;
    this.windowControls = options.windowControls ?? inertWindowControls;
    this.contextMenu = options.contextMenu ?? new FakeContextMenu();
    this.welcomePending = new StateValue(options.welcome === true && this.shellStore.get<boolean>(WELCOME_COMPLETED_KEY) !== true);
    const { client } = this;
    this.context = Object.freeze<AppContext>({
      client,
      dispatcher: options.dispatcher,
      canCall: (engineId: EngineId, method: string) => client.canCall(engineId, method),
      onEvent: (engineId, handler) => client.onEvent(engineId, handler),
      navigate: (target) => this.navigate(target),
      canNavigate: (target) => this.canNavigate(target),
      selectedSession: () => this.navigation.state.value.selected,
      onSessionSelected: (listener) => {
        let shown = this.navigation.state.value.selected;
        return this.navigation.state.subscribe((state) => {
          const selected = state.selected;
          const changed = selected !== null && (shown === null || refKey(selected) !== refKey(shown));
          shown = selected;
          if (changed) listener(selected);
        });
      },
      notifications: options.notifications ?? NO_NOTIFICATIONS,
      store: (featureId) => options.stores.store(featureId),
      unsaved: this.unsaved,
      t: options.texts.t,
      language: options.texts.language,
    });
  }

  /**
   * Moves the window to `target`: the only way to move. False when there is nowhere to go (the session is
   * not in the state, nobody registered the target, or its owner says it is gone): nothing changes, and
   * whoever called (a notification's click) only brings the window to the front.
   */
  navigate(target: NavTarget): boolean {
    switch (target.kind) {
      case "session": {
        if (this.client.state.value.session(target.ref) === undefined) return false;
        this.navigation.select(target.ref);
        // The tab is the session view's to resolve: one it cannot show opens Agent. The layout changes as saved.
        if (target.tab !== undefined) {
          const gesture: PanelGesture =
            target.webPage === undefined ? { kind: "show", tab: target.tab } : { kind: "webPage", presentation: target.webPage.presentation };
          this.navigation.changePanels(target.ref, NOTHING_HIDDEN, gesture);
        }
        return true;
      }
      case "web_page_closed":
        if (this.client.state.value.session(target.ref) === undefined) return false;
        // A session with nothing saved shows the agent alone already: nothing to take the page out of.
        if (this.navigation.layout(target.ref) !== undefined) this.navigation.changePanels(target.ref, NOTHING_HIDDEN, { kind: "closeWebPage" });
        return true;
      case "panel_focused":
        if (this.client.state.value.session(target.ref) === undefined) return false;
        this.navigation.changePanels(target.ref, NOTHING_HIDDEN, { kind: "focusTab", tab: target.tab });
        return true;
      case "settings":
        this.navigation.openSettings(target.category, target.engineId);
        return true;
      case "needs_you":
        this.navigation.showSessions();
        this.navigation.leaveProject();
        this.navigation.setSidebarList("inbox");
        this.navigation.setSidebarCollapsed(false);
        return true;
      case "target": {
        const owner = this.composition.notificationTarget(target.targetId);
        if (owner === undefined) return false;
        try {
          return owner.open(target.data, this.context) === true;
        } catch (e) {
          this.log("notification_target_failed", { target: target.targetId, error: String(e) });
          return false;
        }
      }
    }
  }

  /** Whether {@link navigate} would go to `target` now. */
  canNavigate(target: NavTarget): boolean {
    switch (target.kind) {
      case "session":
      case "web_page_closed":
      case "panel_focused":
        return this.client.state.value.session(target.ref) !== undefined;
      case "settings":
      case "needs_you":
        return true;
      case "target": {
        const owner = this.composition.notificationTarget(target.targetId);
        if (owner === undefined) return false;
        try {
          return owner.exists?.(target.data, this.context) ?? true;
        } catch {
          return false;
        }
      }
    }
  }

  /** Runs every feature's `start`, in the features' order. What it returns stops them (in reverse). */
  start(): () => void {
    if (this.stops !== null) throw new Error("the app is already started");
    const stops: (() => void)[] = [];
    this.stops = stops;
    for (const feature of this.composition.features) {
      try {
        const stop = feature.start?.(this.context);
        if (typeof stop === "function") stops.push(stop);
      } catch (e) {
        // One feature that fails to start does not keep the others from starting.
        this.log("feature_start_failed", { feature: feature.id, error: String(e) });
      }
    }
    return () => {
      if (this.stops !== stops) return;
      this.stops = null;
      for (const stop of stops.reverse()) {
        try {
          stop();
        } catch (e) {
          this.log("feature_stop_failed", { error: String(e) });
        }
      }
    };
  }

  /**
   * Whether the welcome is to be shown: a first launch (nothing in the window's store says it was completed)
   * of an app that shows it.
   */
  get welcome(): ReadonlyState<boolean> {
    return this.welcomePending;
  }

  /** The welcome was gone through to its end: it does not show again on later launches. */
  completeWelcome(): void {
    this.shellStore.set(WELCOME_COMPLETED_KEY, true);
    this.welcomePending.set(false);
  }

  /** Whether the keyboard shortcuts window is open (the main menu's «Atajos de teclado», Ctrl+?). */
  get keyboardShortcuts(): ReadonlyState<boolean> {
    return this.shortcutsShown;
  }

  /** Opens the keyboard shortcuts window. */
  showKeyboardShortcuts(): void {
    this.shortcutsShown.set(true);
  }

  /** Closes the keyboard shortcuts window. */
  hideKeyboardShortcuts(): void {
    this.shortcutsShown.set(false);
  }

  /**
   * The size of the session's panels' container as last measured (the session view's ResizeObserver), null before it
   * is laid out: what the title's island reads to know whether several panels are on screen (`panelIsland`, compact
   * mode), the same size the panels are drawn in.
   */
  get panelsSize(): ReadonlyState<PanelSize | null> {
    return this.panelsMeasured;
  }

  /** The session view's measure of its panels' container (`panelsSize`). */
  measuredPanels(size: PanelSize | null): void {
    this.panelsMeasured.set(size);
  }

  /** The choices, shutdown progress or failure shown in the quit dialog. */
  get quitPrompt(): ReadonlyState<QuitPrompt> {
    return this.quitQuestion;
  }

  /**
   * «Salir» (the menu's): first, with unsaved files, the question about them. Then, with the own engine stoppable (`canCall('own', 'engine.shutdown')`) the window
   * asks between «Salir» and «Salir y detener las sesiones»; otherwise the app just quits and its engine
   * goes on.
   */
  requestQuit(): Promise<QuitResult | null> {
    if (this.unsaved.files.value.length === 0) return this.askHowToQuit();
    return this.unsaved.mayClose().then((close) => (close ? this.askHowToQuit() : null));
  }

  /** The window closes and the app with it (no tray): only unsaved files are asked about. The engine goes on. */
  async requestClose(): Promise<QuitResult | null> {
    return (await this.unsaved.mayClose()) ? this.answerQuit("quit") : null;
  }

  private askHowToQuit(): Promise<QuitResult | null> {
    if (this.quitQuestion.value === "stopping") return Promise.resolve(null);
    const choices = quitChoices(this.client);
    if (choices.length > 1) {
      this.quitQuestion.set(choices);
      return Promise.resolve(null);
    }
    return this.answerQuit("quit");
  }

  /** The answer to the quit question; null: cancelled, the app stays open. */
  async answerQuit(choice: QuitChoice | null): Promise<QuitResult | null> {
    if (this.quitQuestion.value === "stopping" && choice !== "quit") return null;
    this.quitQuestion.set(choice === "quit_and_stop_sessions" ? "stopping" : null);
    if (choice === null) return null;
    if (choice === "quit_and_stop_sessions") this.log("quit_engine_requested", {});
    const result = await quitWith(choice, {
      waitForStop: () => this.supervisor?.waitForStop?.() ?? Promise.resolve(true),
      client: this.client,
      dispatcher: this.dispatcher,
      exit: () => {
        // The user may already have chosen Quit while the request was pending.
        if (choice === "quit_and_stop_sessions" && this.quitQuestion.value !== "stopping") return;
        this.quitQuestion.set(null);
        return this.exit();
      },
    });
    if (result.kind === "not_stopped") {
      if (this.quitQuestion.value === "stopping") this.quitQuestion.set("failed");
      this.log("quit_engine_not_stopped", { result: result.result.kind === "failed" ? result.result.error.kind : result.result.kind });
    }
    return result;
  }
}
