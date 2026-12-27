/*
 * `Feature`: the only way a function of the app plugs into it. Each feature package (sessions, project,
 * organization, engines, voice, distribution) exports one from its package and adds one line to
 * `app/src/features.ts`; `composeApp` builds every registry from them.
 */
import type { DeviceMethodHandler, EngineId, ReadonlyState } from "@koe/koewire-client";
import type { CanCall, ClientDispatcher, ClientStore, DesktopOs, EngineEventHandler, HeldListKind, SessionRef } from "@koe/state";
import type { Language, TextKey, Translate } from "@koe/texts";
import type { Capability, DeviceCapability } from "@koecode/koewire";
import type { ReactNode } from "react";
import type { IconName } from "./icons/symbols";
import type { SidebarListView } from "./navigation";
import type { IslandTabAction } from "./panelIsland";
import type { Tint } from "./ui/types";
import type { UnsavedFiles } from "./unsaved";
import type { Shortcut } from "./windowActions";

/** A key of the app's texts (`t(key)`): one of the catalog that reaches the desktop app (@koe/texts). */
export type { TextKey };

// ---------------------------------------------------------------------------------------------- tabs

/** The tabs of a session: the Mac's `SessionTab`, in its order. The bar shows them in this order. */
export const SESSION_TABS = ["agent", "files", "tasks", "shell", "git", "web", "plan", "sessions", "context", "mcp", "knowledge"] as const;
export type SessionTabId = (typeof SESSION_TABS)[number];

/** The project's own views (the Mac's `isProjectTab`): never on a session without a project. */
export const PROJECT_TABS: ReadonlySet<SessionTabId> = new Set(["plan", "sessions", "context", "mcp"]);

export function isSessionTabId(value: unknown): value is SessionTabId {
  return typeof value === "string" && (SESSION_TABS as readonly string[]).includes(value);
}

/** A tab of the session view. Its place in the bar is its id's place in {@link SESSION_TABS}: it declares no order. */
export interface TabContribution {
  readonly id: SessionTabId;
  readonly icon: IconName;
  readonly title: TextKey;
  /** A view of the project rather than of the session: hidden on a session without a project. */
  readonly projectTab: boolean;
  /** Whether the tab is shown for this session (every one, unless said). */
  available?(ctx: { ref: SessionRef; canCall: CanCall; app: AppContext }): boolean;
  /**
   * When {@link available} reads more than the engines' state (a feature's own store): calls `changed` whenever its
   * answer may change, so the tab bar asks again. What it returns stops it.
   */
  watch?(app: AppContext, changed: () => void): () => void;
  /**
   * While `ref` is the session on screen, loads what {@link available} and {@link badge} read of it (its
   * repositories, its project's tasks), whether the tab is shown or not. Asked again when the session or what its
   * engines may be called changes; what it returns, if anything, stops it.
   */
  follow?(ctx: { ref: SessionRef; app: AppContext }): (() => void) | undefined;
  /**
   * Pending work to show on the tab's rail button (the Mac's `badgeCounts` / `badgeColors`,
   * apple/macOS/Views/ContentViewPieces.swift): a count, capped at 99 by the rail, in `tint` (orange unless
   * said; the shell tab defaults to blue). Nothing, or a count of 0, shows no badge; the focused panel's tab shows
   * one only when the badge says so ({@link TabBadge.whileOpen}).
   * When it reads more than the engines' state, {@link watch} repaints it.
   */
  badge?(ctx: { ref: SessionRef; app: AppContext }): TabBadge | undefined;
  render(ctx: { ref: SessionRef }): ReactNode;
}

/** A tab's pending work on the rail: how many, and in which colour (a system colour or a token). */
export interface TabBadge {
  readonly count: number;
  readonly tint?: Tint | undefined;
  /** It also shows while the tab is the focused panel's, where the work it counts may not be what the tab shows. */
  readonly whileOpen?: boolean | undefined;
}

// --------------------------------------------------------------------------------------------- slots

/** What each named slot gives its contributions. */
export interface SlotContexts {
  /** The sidebar's header, after its title: the new session's `plus` (sessions), as the Mac's header. */
  "sidebar.header": Record<never, never>;
  /** Above the engine groups, in every list: the chat guard's notices (sessions), forgotten engines (engines). */
  "sidebar.top": Record<never, never>;
  /** The sidebar's third list, «Lo que te espera»: what the engines list as waiting for the user (sessions). */
  "sidebar.inbox": Record<never, never>;
  /**
   * An engine's foot, pinned under the session list outside its scroll: its Koe's band (sessions). The foot engine's
   * (`footEngine`) comes first.
   */
  "sidebar.engineFooter": { readonly engineId: EngineId };
  /** At the end of a session's row: the git summary (project). */
  "sidebar.sessionRowAccessory": { readonly ref: SessionRef };
  /** At the end of a project's row, before its dot: how many of its processes run (project). */
  "sidebar.projectRowAccessory": { readonly engineId: EngineId; readonly projectId: string };
  /** The foot of the sidebar, beside the Settings button: devices, «Añadir motor» (engines). */
  "sidebar.footer": Record<never, never>;
  /**
   * The page of the engine of this computer in Settings › Engines, after its information: what other features know
   * of it, each a `FormSection` of its own: the supervisor's state (the shell), how the engine runs (distribution).
   */
  "settings.ownEngine": Record<never, never>;
  /** The test sent from the local engine, beside the local notification test. */
  "settings.notificationTest": Record<never, never>;
  /**
   * Settings › Notifications, after local sounds and the test button. The engine's four switches (sessions).
   */
  "settings.notifications": Record<never, never>;
  /** The project's bar over the session's bar: processes (project), plans (organization). */
  "session.projectBar": { readonly engineId: EngineId; readonly projectId: string };
  /**
   * The session's bar, at the very bottom of its column on every tab, under the project's bar: the chat bar (sessions), with the field while the session's chat is on screen.
   */
  "session.statusBar": { readonly ref: SessionRef };
  /**
   * Over the project's bar and the session's bar, on every tab: one line about the session that belongs next to the
   * bar (its waiting messages). Takes no space while nothing is contributed.
   */
  "session.aboveBar": { readonly ref: SessionRef };
  /**
   * The chat bar's main button while its field is empty, beside the field or the agent's last line: the wave that
   * starts voice mode (voice), which says it shows (`barWave(dispatcher).hold(ref)`). Until a wave shows (nothing here,
   * or voice not running yet), the field keeps send, disabled until there is text.
   */
  "session.barButton": { readonly ref: SessionRef };
  /**
   * Voice's parts of the chat bar while voice mode holds it (`barVoice(dispatcher).has(ref)`), on both sides of
   * the field: `start`, at the bar's left, mic and speaker; `skip`, after the turn's stop, «Saltar» while a reply is
   * read; `end`, at its right, «Finalizar» with the meter.
   */
  "session.barVoice": { readonly ref: SessionRef; readonly part: "start" | "skip" | "end" };
  /**
   * What floats above the chat bar, over the session, without moving it: voice's notes and, where the chat is
   * not on screen, what the user is saying. Always painted while the bar is.
   */
  "session.barNotes": { readonly ref: SessionRef };
  /** The end of the chat, after its last entry: what the user is saying in voice mode, as a provisional message of theirs (voice). */
  "session.chatTail": { readonly ref: SessionRef };
  /**
   * The thin bar heading the Agent tab (the Mac's `AgentStatusHeader`): the session's state at the leading edge (sessions,
   * the first contribution), then the tool in progress and the token usage (sessions), its repositories' branches
   * (project) and «Modo voz» (voice) at the trailing edge.
   */
  "session.agentStatus": { readonly ref: SessionRef };
  /** Beside a terminal; the project package's terminal places it. Filled by voice. */
  "session.terminalAccessory": { readonly ref: SessionRef; readonly terminalId: string };
  /**
   * The agent's terminal, in place of the chat in the Agent tab (project; the tab and the header's Chat and Terminal are
   * the sessions package's, Terminal enabled only when something is contributed here). It is on screen while the session's terminal is
   * this device's (`EngineState.showsAgentTerminal`); it takes the terminal when the user's Terminal waits for the engine
   * (`EngineState.agentTerminalChoice`). `ended` says, with a notice already in the app's language, that the terminal
   * closed or could not be opened (`ended`, the default: a Terminal still waiting is let go), or that the agent has
   * none (`unavailable`: chat only, Terminal disabled from then on).
   */
  "session.image": { url: string; path: string; bytes: number };
  "session.agentTerminal": {
    readonly ref: SessionRef;
    ended(notice: string, why?: "unavailable" | "ended"): void;
  };
  /**
   * The session's title in its header, centred: «Project › Session», a button that opens the session's menu (the
   * other running sessions at its level to switch to, then its actions, its row's own). Without a contribution the
   * header paints the title alone.
   */
  "session.title": { readonly ref: SessionRef };
  /**
   * In the capsule after the session's title in its header (the island, `panelIsland`): the focused panel's tab's own
   * actions, `actions`, in their order, each drawn by the feature that owns it as a button of the capsule (separators
   * between them are theirs too): the agent's view and clear context (sessions), «Cerrar terminal» and «Cerrar la
   * página» (project). `closeView` closes the panel of a tab whose view ended (the gesture `closeView`). The header draws
   * the panel's mark before them and «Cerrar panel» after them.
   */
  "session.islandActions": { readonly ref: SessionRef; readonly actions: readonly IslandTabAction[]; closeView(tab: SessionTabId): void };
  /**
   * Always present while a session is shown, whatever its focused tab: what answers the Window menu's «Close session»
   * (`App.windowActions.closeRequests`) as the title's menu does, its confirmation included (sessions). Paints only that
   * confirmation.
   */
  "session.closer": { readonly ref: SessionRef };
  /** The foot of the session's tab rail, under the tabs: the «?» that opens the guide (the Mac's). */
  "session.railFooter": { readonly ref: SessionRef };
  /**
   * Under the session's panels, for sessions with a project: the processes dock. It does not grow; what it holds
   * sets its height and pushes the panels up.
   */
  "session.dock": { readonly ref: SessionRef; readonly engineId: EngineId; readonly projectId: string };
  /**
   * Why an engine without connection is so and what can be done about it, with «Reintentar» or «Volver a emparejar»
   * and «Detalles del motor» (engines): in the sidebar under the engine's header once pressed, and in «Nueva sesión»
   * and «Nuevo proyecto» in place of their fields. Paints nothing while the engine is connected.
   */
  "engine.offlineExplanation": { readonly engineId: EngineId; dismiss?(): void };
  /**
   * The ways in of the empty home, the window's centre once the engines said there is no session yet: each a
   * `HomeCard`, side by side in their order (one per row in a narrow window). «Create your first project» (sessions),
   * the voice (distribution: the guide's page) and «Pair your phone» (engines).
   */
  "window.homeCards": Record<never, never>;
  /**
   * What follows the window whatever it shows (a session, Settings, the sidebar collapsed) and paints nothing: the
   * guard of a session that goes while it is the window's (sessions).
   */
  "window.watchers": Record<never, never>;
  /** Under the empty home's cards: «Or just ask Koe» (sessions), then the guide's links (distribution). */
  "window.homeFoot": Record<never, never>;
}

export type SlotId = keyof SlotContexts;
export type SlotContext<S extends SlotId> = SlotContexts[S];

export const SLOT_IDS: readonly SlotId[] = [
  "sidebar.header",
  "sidebar.top",
  "sidebar.inbox",
  "sidebar.engineFooter",
  "sidebar.sessionRowAccessory",
  "sidebar.projectRowAccessory",
  "sidebar.footer",
  "settings.ownEngine",
  "settings.notificationTest",
  "settings.notifications",
  "session.projectBar",
  "session.statusBar",
  "session.aboveBar",
  "session.barButton",
  "session.barVoice",
  "session.barNotes",
  "session.chatTail",
  "session.agentStatus",
  "session.terminalAccessory",
  "session.image",
  "session.agentTerminal",
  "session.title",
  "session.islandActions",
  "session.closer",
  "session.railFooter",
  "session.dock",
  "engine.offlineExplanation",
  "window.homeCards",
  "window.homeFoot",
  "window.watchers",
];

/** One thing a feature puts in a slot. `id` is unique within the slot; lower `order` comes first. */
export interface SlotContribution<S extends SlotId = SlotId> {
  readonly slot: S;
  readonly id: string;
  readonly order: number;
  render(ctx: SlotContext<S>): ReactNode;
}

/** Builds a contribution with its context typed by the slot: `slot("session.statusBar", { id, order, render: ({ ref }) => … })`. */
export function slot<S extends SlotId>(slotId: S, contribution: Omit<SlotContribution<S>, "slot">): SlotContribution {
  return { slot: slotId, ...contribution } as unknown as SlotContribution;
}

// --------------------------------------------------------------------------------------------- views

/** What each replaceable view of the shell receives. */
export interface ViewProps {
  /** The sessions of an engine's group in the sidebar, in the projects or the active list. */
  /** `projectId`: the project the sidebar is inside (`view` is then the list it came from). */
  "sidebar.engineGroupBody": { readonly engineId: EngineId; readonly view: SidebarListView; readonly projectId?: string | undefined };
  /** A session's row in the sidebar. */
  "sidebar.sessionRow": { readonly ref: SessionRef };
}

export type ViewId = keyof ViewProps;
export const VIEW_IDS: readonly ViewId[] = ["sidebar.engineGroupBody", "sidebar.sessionRow"];

/** Replaces one of the shell's minimal views (the sessions package brings the Mac's full row). One override per view at most. */
export interface ViewOverride<V extends ViewId = ViewId> {
  readonly view: V;
  render(props: ViewProps[V]): ReactNode;
}

/** Builds an override with its props typed by the view. */
export function viewOverride<V extends ViewId>(view: V, render: (props: ViewProps[V]) => ReactNode): ViewOverride {
  return { view, render } as unknown as ViewOverride;
}

// ------------------------------------------------------------------------------------------ settings

export const SETTINGS_GROUPS = [
  ["general", "account", "conversation", "notifications"],
  ["engines", "agent", "mcp"],
  ["help"],
] as const;
export const SETTINGS_CATEGORIES = SETTINGS_GROUPS.flat();
export type SettingsCategory = (typeof SETTINGS_CATEGORIES)[number];

/** The text key of each category's name. */
export const SETTINGS_CATEGORY_TITLES: Readonly<Record<SettingsCategory, TextKey>> = {
  general: "settings_general",
  account: "account_pro_title",
  conversation: "settings_conversation",
  notifications: "settings_notifications",
  engines: "settings_engines",
  agent: "agents_settings_title",
  mcp: "mcp_servers_title",
  help: "settings_help_about",
};

/** The SF Symbol of each category, as the Mac's sidebar shows it (apple/Shared/Models/SettingsCategory.swift, macOS). */
export const SETTINGS_CATEGORY_ICONS: Readonly<Record<SettingsCategory, IconName>> = {
  general: "gearshape",
  account: "star",
  conversation: "bubble.left.and.bubble.right",
  notifications: "bell.badge",
  engines: "server.rack",
  agent: "sparkles",
  mcp: "powerplug",
  help: "questionmark.circle",
};

export const SETTINGS_CATEGORY_GUIDE_PAGES: Readonly<Record<SettingsCategory, string>> = {
  general: "general",
  account: "account",
  conversation: "conversation",
  notifications: "notifications",
  engines: "engines",
  agent: "agents",
  mcp: "mcp",
  help: "help",
};

/**
 * A section of the Settings area. `scope: 'engine'`: it goes under the common engine picker and gets its `engineId`.
 *
 * The area draws the section's header, its symbol and its title, as the header of a grouped form's section, and
 * the section renders its rows under it as untitled `FormGroup`s and `FormFooter`s.
 */
export interface SettingsSection {
  readonly id: string;
  readonly category: SettingsCategory;
  readonly order: number;
  readonly title: TextKey;
  readonly scope: "app" | "engine";
  /** The symbol of the section's header; without it, the header shows its category's ({@link SETTINGS_CATEGORY_ICONS}). */
  readonly icon?: IconName;
  /**
   * The section is several groups, each with its own header (titled `FormGroup`s, as Settings › Conversation): the
   * area draws no header of its own over them and only names the section for assistive technology.
   */
  readonly titledGroups?: boolean;
  render(ctx: { engineId?: EngineId }): ReactNode;
}

/** The symbol of a section's header: its own, or its category's. */
export function settingsSectionIcon(section: Pick<SettingsSection, "icon" | "category">): IconName {
  return section.icon ?? SETTINGS_CATEGORY_ICONS[section.category];
}

// ---------------------------------------------------------------------------------------- onboarding

/**
 * A step of the welcome, between its first and last pages. `setReady(false)` holds «Siguiente».
 * `setForwardProminent(false)` makes «Siguiente» a default button while the page shows a primary action of its own,
 * so the page has one primary button.
 */
export interface OnboardingStep {
  /** Starts pending and allows skipping until the step reports success. */
  readonly skippable?: boolean;
  /** Optional catalogue contributions to the first and last pages. */
  renderCompatibility?(): ReactNode;
  renderSummary?(complete: boolean, render: (available: boolean, content: ReactNode) => ReactNode): ReactNode;
  readonly id: string;
  readonly order: number;
  render(ctx: { setReady(ready: boolean): void; setForwardProminent(prominent: boolean): void }): ReactNode;
}

// ------------------------------------------------------------------------- navigation, notifications

/** Where the window can go. `app.navigate(target)` is the only way to move. */
export type NavTarget =
  /**
   * `tab` shows as a click on the rail does (`showTab`): where it is, with that panel's focus, or in the focused panel.
   * With `webPage`, it is the page an agent opened, and goes
   * where the common rule for it says (`placeWebPage`, with the page's `presentation`).
   */
  | {
      readonly kind: "session";
      readonly ref: SessionRef;
      readonly tab?: SessionTabId;
      readonly webPage?: { readonly presentation?: string | null | undefined };
    }
  /**
   * The session's page went (closed here, or cleared by another client): its tab leaves the session's panels, so the
   * next page an agent opens goes where the common rule puts a page not on screen. The window does not move: the
   * selection stays as it is. False when the session is not in the state.
   */
  | { readonly kind: "web_page_closed"; readonly ref: SessionRef }
  /**
   * The user pressed inside a view drawn outside the window's page (the native page of the Web tab): the panel that
   * shows `tab` takes the focus, as a press inside any panel does (`focusTab`). Neither the selection nor the keyboard
   * moves. False when the session is not in the state.
   */
  | { readonly kind: "panel_focused"; readonly ref: SessionRef; readonly tab: SessionTabId }
  | { readonly kind: "settings"; readonly category?: SettingsCategory; readonly engineId?: EngineId }
  /** The sidebar's «Lo que te espera», out of Settings and of any open project. */
  | { readonly kind: "needs_you" }
  /** A destination of the registry of targets (`Feature.notificationTargets`). */
  | { readonly kind: "target"; readonly targetId: string; readonly data: unknown };

/** A destination a feature knows how to open («plan X on engine Y»). `open` returns false when it no longer exists. */
export interface NotificationTarget {
  readonly id: string;
  open(data: unknown, app: AppContext): boolean;
  /** Whether `open` would go somewhere now; without it, a registered target is taken to exist. */
  exists?(data: unknown, app: AppContext): boolean;
}

/**
 * The id of the destination «the guide on a page»: its data is the page's id (`plans`, `knowledge`, `mcp`…).
 * Registered by the feature that has the guide; the project screens' «?» opens it (`ScreenHeader`).
 */
export const GUIDE_TARGET_ID = "distribution.guide";

/** The id of the destination «plan»: the Plan tab of a project on one plan, registered by the plans' feature. */
export const PLAN_TARGET_ID = "organization.plan";

/** Where the destination «plan» leads. */
export interface PlanTargetData {
  readonly engineId: string;
  readonly projectId: string;
  readonly planId: string;
}

/**
 * The id of the destination «a file in Files»: the session's Files tab on one file, at its line, registered by the
 * project feature with the same code `editor.open_file` uses. The chat's «Abrir en Archivos» opens it.
 */
export const OPEN_FILE_TARGET_ID = "project.open_file";

/** Where the destination «a file in Files» leads: `path` absolute, or relative to the session's folder. */
export interface OpenFileTargetData {
  readonly engineId: string;
  readonly sessionId: string;
  readonly path: string;
  /** From 1. */
  readonly line?: number;
}

/** A system notification. Its texts come already resolved with `t()`. */
export interface AppNotification {
  readonly id: string;
  readonly title: string;
  readonly body: string;
  readonly target: NavTarget;
  /** It only updates one already shown: no sound this time, whatever Settings says. */
  readonly silent?: boolean;
  readonly informational?: boolean;
  /**
   * Its buttons, in order, where the system's notification server has them (elsewhere it only opens). Pressing one
   * runs it, without bringing the window up nor going to `target`.
   */
  readonly actions?: readonly AppNotificationAction[];
}

/** A button of a notification: its id (unique in the notification), its text, resolved, and what it does. */
export interface AppNotificationAction {
  readonly id: string;
  readonly label: string;
  readonly run: () => void;
}

/** Whether the system lets the app show notifications: Linux has nothing to ask, so it is always `allowed` there. */
export type NotificationPermission = "allowed" | "denied";

/** The system notifications service. The real one and its double are in `@koe/platform`. */
export interface Notifications {
  previewSound?(sound: string): Promise<void>;
  show(notification: AppNotification): void;
  withdraw(id: string): void;
  /** The system's permission (Settings › Notifications); a service without one is always allowed. */
  permission?(): Promise<NotificationPermission>;
  /** Shows a notification and settles when the system took it, or fails with why (Settings' test button). */
  send?(notification: AppNotification): Promise<void>;
  /** Opens the system's notification settings. */
  openSettings?(): Promise<void>;
}

// ---------------------------------------------------------------------------------------------- menu

/** An item of the Help menu (distribution: «Acerca de», Licencias; the guide, What's new). */
export interface MenuItem {
  readonly id: string;
  readonly order: number;
  readonly title: TextKey;
  /**
   * Where it goes in the main menu of Linux and Windows (the button over the sidebar, `mainMenuModel`): `help` with
   * Settings and the keyboard shortcuts, `app` with what is about the app (its news, updates, «Acerca de»). Without
   * it, only the macOS Help menu has it.
   */
  readonly mainMenu?: "help" | "app";
  /** Its symbol in the main menu, where the system's menus show icons (ui/Menu). */
  readonly icon?: IconName;
  /**
   * Its shortcut on `os`, if it has one: the menu shows `accelerator`, and the window runs the item on `shortcut`
   * with the focus anywhere (a terminal included), as the Window menu's.
   */
  shortcut?(os: DesktopOs): { readonly accelerator: string; readonly shortcut: Shortcut } | undefined;
  run(app: AppContext): void;
}

// --------------------------------------------------------------------------------------- app context

/** JSON a feature keeps between launches. */
export type StoredValue = null | boolean | number | string | readonly StoredValue[] | { readonly [key: string]: StoredValue };

/** A feature's own persisted key-value store (`store/<featureId>.json` in the app's data). */
export interface FeatureStore {
  /** Opt into restoring the last saved snapshot on write failure. Owners reload their cached settings then. */
  onSave?(listener: (saved: boolean) => void): () => void;
  get<T extends StoredValue>(key: string): T | undefined;
  set(key: string, value: StoredValue): void;
  delete(key: string): void;
}

/** What a feature's `start` receives, and what the components reach through the hooks of `@koe/shell`. */
export interface AppContext {
  /** Every engine: `client.state` (subscribe, selectors), `client.store(engineId)`. */
  readonly client: ClientStore;
  readonly dispatcher: ClientDispatcher;
  /** Whether `method` may be called on `engineId`. */
  readonly canCall: CanCall;
  /** Hears the events of an engine, or of all (`*`), each after its store applied it and in order. */
  onEvent(engineId: EngineId | "*", handler: EngineEventHandler): () => void;
  /**
   * Moves the window. False when there is nowhere to go (a session that is gone, a target nobody
   * registered): the window then only comes to the front.
   */
  navigate(target: NavTarget): boolean;
  /** Whether {@link navigate} would go to `target` now: a link to it is offered only then. */
  canNavigate(target: NavTarget): boolean;
  /** The session the window shows (or would, from Settings); null when none. */
  selectedSession(): SessionRef | null;
  /**
   * Hears each time the session on screen changes to another (`ref`): the user switched sessions, opened a new one, or
   * followed a link to one. Never the session the window opened on, nor the same session again (back from Settings).
   */
  onSessionSelected(listener: (ref: SessionRef) => void): () => void;
  readonly notifications: Notifications;
  /** The persisted store of feature `featureId`, with its own namespace. */
  store(featureId: string): FeatureStore;
  /** The unsaved files: who keeps them says which, and whoever closes the app asks first (`mayClose`). */
  readonly unsaved: UnsavedFiles;
  readonly t: Translate;
  /** The language of {@link t}: engine texts (`Text`) outside a component are rendered in it. */
  readonly language: Language;
}

// ------------------------------------------------------------------------------------------- feature

export interface Feature {
  /** `core`, `sessions`, `project`… Unique. */
  readonly id: string;
  /** Capabilities every `hello` announces. */
  readonly capabilities?: readonly Capability[];
  readonly deviceCapabilities?: readonly DeviceCapability[];
  /** The engine's calls to the device this feature answers (`x-callee: client`). */
  readonly deviceMethods?: readonly DeviceMethodHandler[];
  /** Lists of an engine's state a screen loads and its events keep. */
  readonly heldLists?: readonly HeldListKind[];
  readonly tabs?: readonly TabContribution[];
  readonly views?: readonly ViewOverride[];
  readonly slots?: readonly SlotContribution[];
  readonly settingsSections?: readonly SettingsSection[];
  readonly onboardingSteps?: readonly OnboardingStep[];
  readonly notificationTargets?: readonly NotificationTarget[];
  readonly helpMenu?: readonly MenuItem[];
  /** The names of the engines with a page in Settings that the app's state does not list (kept without Pro, forgotten); one feature gives them. */
  readonly unlistedEngineNames?: ReadonlyState<ReadonlyMap<EngineId, string>>;
  /** Runs once the app is composed: notification rules, event taps… What it returns runs when the app closes. */
  start?(app: AppContext): void | (() => void);
}
