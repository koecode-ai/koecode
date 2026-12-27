import { type EngineId, type ReadonlyState, StateValue } from "@koe/koewire-client";
import { type SessionRef, parseRefKey, refKey, sameRef } from "@koe/state";
import { type FeatureStore, type SessionTabId, type SettingsCategory, SETTINGS_CATEGORIES, type StoredValue } from "./feature";
import { type PanelGesture, type PanelNews, panelGesture, panelNews } from "./panelGestures";
import { type PanelLayout, encodePanelLayout, normalizePanels, panelLayoutFromJSON, panelLayoutToJSON } from "./panelLayout";

/** The id of the store the window keeps its own things in (`store/shell.json`). */
export const SHELL_STORE_ID = "shell";

/** The Mac's sidebar: 240 on a first launch, between 200 and 320 (`apple/macOS/ContentView.swift`). */
export const DEFAULT_SIDEBAR_WIDTH = 240;
export const SIDEBAR_WIDTH_RANGE = { min: 200, max: 320 } as const;

/** The sidebar's three lists, as the Mac's selector (`SharedSessionListFilter`): projects, the running sessions, «Lo que te espera». */
export type SidebarListView = "projects" | "active" | "inbox";
export const SIDEBAR_LIST_VIEWS: readonly SidebarListView[] = ["projects", "active", "inbox"];

/** The project the sidebar is inside (the Mac's `selectedProjectId`), with its engine. */
export interface OpenProject {
  readonly engineId: EngineId;
  readonly projectId: string;
}

/**
 * An entry of Settings on the navigation stack: a section, or a page inside one. The desktop opens engines' pages; an
 * agent's and a license's are the common table's (`assets/navigation/README.md`), whose rule is the same for any page.
 */
export type SettingsEntry =
  | { readonly kind: "section"; readonly id: SettingsCategory }
  | { readonly kind: "engine"; readonly id: EngineId }
  | { readonly kind: "agent"; readonly id: string }
  | { readonly kind: "license"; readonly id: string };

/** Where the window is: the one value every component reads. */
export interface NavigationState {
  /**
   * The base of the navigation stack: the selected session (Koe's is one), always with its engine; null, the home. It
   * may name one that is not loaded yet, or gone.
   */
  readonly selected: SessionRef | null;
  /** The entries of Settings over the base, the one shown last; none: the base is shown. Not kept across restarts. */
  readonly settings: readonly SettingsEntry[];
  /** The section opening Settings enters: the last one seen. */
  readonly lastSection: SettingsCategory;
  /** The engine the engine sections of Settings are about (the picker of Agents and Koe); null: the own one. */
  readonly settingsEngineId: EngineId | null;
  /** Each session's panels, by `refKey`: the layouts saved, as the common model's (`PanelLayout`). */
  readonly layouts: Readonly<Record<string, PanelLayout>>;
  readonly sidebarWidth: number;
  /** The sidebar is hidden (the collapse button, as on the Mac); its width stays for when it comes back. */
  readonly sidebarCollapsed: boolean;
  /** The sidebar's list (kept across restarts; projects on a first launch, as the Mac's `sessionListFilter`). */
  readonly sidebarList: SidebarListView;
  /** The engines whose card in the sidebar hides its projects (kept across restarts). */
  readonly foldedEngines: readonly EngineId[];
  /** The project the sidebar is inside; null at the top level. Not kept: the app opens at the top level. */
  readonly openProject: OpenProject | null;
}

/** Whether Settings is shown: the stack has something over its base. */
export function inSettings(state: NavigationState): boolean {
  return state.settings.length > 0;
}

/** The entry of Settings shown, the top of the stack; undefined with the base alone. */
export function settingsTop(state: NavigationState): SettingsEntry | undefined {
  return state.settings.at(-1);
}

/** The section `entry` is or belongs to; undefined for a page of no section of its own (a license). */
export function sectionOf(entry: SettingsEntry): SettingsCategory | undefined {
  switch (entry.kind) {
    case "section":
      return entry.id;
    case "engine":
      return "engines";
    case "agent":
      return "agent";
    case "license":
      return undefined;
  }
}

/** The section shown, or the one the page shown belongs to; undefined out of Settings. */
export function settingsSection(state: NavigationState): SettingsCategory | undefined {
  for (const entry of [...state.settings].reverse()) {
    const section = sectionOf(entry);
    if (section !== undefined) return section;
  }
  return undefined;
}

/** The engine whose page is shown, if one is. */
export function enginePage(state: NavigationState): EngineId | undefined {
  const top = settingsTop(state);
  return top?.kind === "engine" ? top.id : undefined;
}

function sameEntry(a: SettingsEntry | undefined, b: SettingsEntry): boolean {
  return a?.kind === b.kind && a.id === b.id;
}

const KEY_SELECTED = "selected";
const KEY_LAYOUTS = "layouts";
const KEY_SIDEBAR = "sidebarWidth";
const KEY_COLLAPSED = "sidebarCollapsed";
const KEY_LIST = "sidebarList";
const KEY_FOLDED = "foldedEngines";

function readListView(value: unknown): SidebarListView {
  return SIDEBAR_LIST_VIEWS.find((view) => view === value) ?? "projects";
}

function readEngineIds(value: unknown): EngineId[] {
  return Array.isArray(value) ? value.filter((id): id is EngineId => typeof id === "string") : [];
}

function clampSidebar(width: unknown): number {
  if (typeof width !== "number" || !Number.isFinite(width)) return DEFAULT_SIDEBAR_WIDTH;
  return Math.round(Math.min(SIDEBAR_WIDTH_RANGE.max, Math.max(SIDEBAR_WIDTH_RANGE.min, width)));
}

/**
 * The layouts in the store, by `refKey`, read with the common reader (`panelLayoutFromJSON`, version 1 of
 * assets/panel-layout/schema.json) and normalized. What does not read is left out: a key that names no session, and a
 * layout in another format, the older three-panel one too (`primary`, `secondary`, `tertiary` and the ratios): that
 * session starts with the agent alone, and its first change writes version 1 in its place.
 */
function readLayouts(value: unknown): Record<string, PanelLayout> {
  const out: Record<string, PanelLayout> = {};
  if (typeof value !== "object" || value === null || Array.isArray(value)) return out;
  for (const [key, raw] of Object.entries(value)) {
    const layout = panelLayoutFromJSON(raw);
    if (layout !== undefined && parseRefKey(key) !== null) out[key] = normalizePanels(layout);
  }
  return out;
}

/** A split, move or close of the panels of the session `ref` ({@link Navigation.panelNews}). */
export interface PanelNewsOf extends PanelNews {
  readonly ref: SessionRef;
  readonly seq: number;
}

/**
 * The window's navigation: one stack (the selected `SessionRef` as its base and the entries of Settings over it) and
 * each session's layout, in one store. Nothing else keeps where the window is, and every way to move (the back button,
 * its keys and its menu, the breadcrumbs, the sidebars, the links) is one of the stack's operations. Their rule is
 * common to every app: `assets/navigation/`, whose table the tests run on this class. What must survive a restart (the
 * selection, the layouts, the sidebar's width and whether it is collapsed) is kept in the window's feature store,
 * `store/shell.json`; the entries of Settings are not: the app opens on its base.
 */
export class Navigation {
  private readonly store: FeatureStore;
  private readonly mutable: StateValue<NavigationState>;
  private readonly told = new StateValue<PanelNewsOf | null>(null);

  constructor(store: FeatureStore) {
    this.store = store;
    const selected = store.get<string>(KEY_SELECTED);
    this.mutable = new StateValue<NavigationState>({
      selected: typeof selected === "string" ? parseRefKey(selected) : null,
      settings: [],
      lastSection: "general",
      settingsEngineId: null,
      layouts: readLayouts(store.get(KEY_LAYOUTS)),
      sidebarWidth: clampSidebar(store.get(KEY_SIDEBAR)),
      sidebarCollapsed: store.get(KEY_COLLAPSED) === true,
      sidebarList: readListView(store.get(KEY_LIST)),
      foldedEngines: readEngineIds(store.get(KEY_FOLDED)),
      openProject: null,
    });
  }

  get state(): ReadonlyState<NavigationState> {
    return this.mutable;
  }

  /**
   * The last split, move or close of a session's panels, for the screen reader (`panelNews`): what the session view's
   * live region says. `seq` grows with each one, so the same phrase twice is said twice. Not kept across restarts.
   */
  get panelNews(): ReadonlyState<PanelNewsOf | null> {
    return this.told;
  }

  private get current(): NavigationState {
    return this.mutable.value;
  }

  private update(changes: Partial<NavigationState>): void {
    this.mutable.set({ ...this.current, ...changes });
  }

  /** Puts `entries` over the base, and remembers the last section among them as seen (a page alone is not a section seen). */
  private stack(entries: readonly SettingsEntry[]): void {
    const seen = [...entries].reverse().find((entry) => entry.kind === "section");
    this.update({ settings: entries, ...(seen === undefined ? {} : { lastSection: seen.id }) });
  }

  /** Puts `ref` as the base, and keeps it for the next launch. */
  private keepSelected(ref: SessionRef | null): void {
    if (ref === null) this.store.delete(KEY_SELECTED);
    else this.store.set(KEY_SELECTED, refKey(ref));
  }

  /** A new base alone: selects `ref` (null: the home) and leaves Settings. */
  select(ref: SessionRef | null): void {
    const same = sameRef(ref, this.current.selected);
    if (same && !inSettings(this.current)) return;
    if (!same) this.keepSelected(ref);
    this.update({ selected: ref, settings: [] });
  }

  /** The base alone, the one there is: leaves Settings for the session that was open. */
  showSessions(): void {
    this.select(this.current.selected);
  }

  /** The base's session is gone (closed, deleted) and nobody went anywhere: the base is the home, and Settings stays. */
  dropSelected(): void {
    if (this.current.selected === null) return;
    this.keepSelected(null);
    this.update({ selected: null });
  }

  /**
   * Goes to Settings. With nothing said, it enters the last section seen, and in Settings already it does nothing. With
   * a `category`, it is a link to it ({@link push}): in Engines, `engineId`'s page if said; elsewhere, `engineId` is
   * the picker's engine.
   */
  openSettings(category?: SettingsCategory, engineId?: EngineId): void {
    if (category === "engines" && engineId !== undefined) return this.openEnginePage(engineId);
    if (engineId !== undefined) this.setSettingsEngine(engineId);
    if (category !== undefined && SETTINGS_CATEGORIES.includes(category)) this.push({ kind: "section", id: category });
    else if (!inSettings(this.current)) this.stack([{ kind: "section", id: this.current.lastSection }]);
  }

  /** Changes the section in place, as Settings' sidebar does: it does not stack, and the pages over it go. */
  showSection(category: SettingsCategory): void {
    const { settings } = this.current;
    const section: SettingsEntry = { kind: "section", id: category };
    if (settings.length !== 1 || !sameEntry(settings[0], section)) this.stack([section]);
  }

  /** Opens a page or, from a link, a section over what is shown: back returns to it. Shown already, it does nothing. */
  push(entry: SettingsEntry): void {
    if (!sameEntry(settingsTop(this.current), entry)) this.stack([...this.current.settings, entry]);
  }

  /** Opens the page of `engineId`, from its row or from a link. */
  openEnginePage(engineId: EngineId): void {
    this.push({ kind: "engine", id: engineId });
  }

  /** Back where you were, `steps` levels down (one, unless said). With the base alone it does nothing. */
  back(steps = 1): void {
    const { settings } = this.current;
    if (settings.length > 0 && steps > 0) this.stack(settings.slice(0, Math.max(0, settings.length - steps)));
  }

  /** Up to `entry`, as the breadcrumbs do: down to it if it is in the stack, or in place of the entry shown (you came by a link). */
  up(entry: SettingsEntry): void {
    const { settings } = this.current;
    const index = settings.map((each) => sameEntry(each, entry)).lastIndexOf(true);
    if (index < 0) this.stack([...settings.slice(0, -1), entry]);
    else if (index < settings.length - 1) this.stack(settings.slice(0, index + 1));
  }

  /** The engine the engine sections of Settings are about (null: the own one). */
  setSettingsEngine(engineId: EngineId | null): void {
    if (this.current.settingsEngineId !== engineId) this.update({ settingsEngineId: engineId });
  }

  /** The saved layout of `ref`, if it has one. */
  layout(ref: SessionRef): PanelLayout | undefined {
    return this.current.layouts[refKey(ref)];
  }

  /**
   * Changes the panels of `ref` as `gesture` says (`panelGesture`, the only place that decides how), with the tabs the
   * session hides now. The store is written once, and only when the layout changes (or the session had none saved).
   */
  changePanels(ref: SessionRef, hidden: ReadonlySet<SessionTabId>, gesture: PanelGesture): void {
    const saved = this.layout(ref);
    const next = panelGesture(saved, hidden, gesture);
    const news = panelNews(saved, gesture, next);
    if (news !== undefined) this.told.set({ ref, ...news, seq: (this.told.value?.seq ?? 0) + 1 });
    if (saved !== undefined && encodePanelLayout(next) === encodePanelLayout(saved)) return;
    const layouts = { ...this.current.layouts, [refKey(ref)]: next };
    const stored = Object.fromEntries(Object.entries(layouts).map(([key, layout]) => [key, panelLayoutToJSON(layout)]));
    this.store.set(KEY_LAYOUTS, stored as unknown as StoredValue);
    this.update({ layouts });
  }

  setSidebarWidth(width: number): void {
    const next = clampSidebar(width);
    if (next === this.current.sidebarWidth) return;
    this.store.set(KEY_SIDEBAR, next);
    this.update({ sidebarWidth: next });
  }

  /** Hides or shows the sidebar (kept across restarts). Its width is not touched: it comes back as it was. */
  setSidebarCollapsed(collapsed: boolean): void {
    if (collapsed === this.current.sidebarCollapsed) return;
    if (collapsed) this.store.set(KEY_COLLAPSED, true);
    else this.store.delete(KEY_COLLAPSED);
    this.update({ sidebarCollapsed: collapsed });
  }

  /** Shows list `view` in the sidebar (kept across restarts). */
  setSidebarList(view: SidebarListView): void {
    if (view === this.current.sidebarList) return;
    this.store.set(KEY_LIST, view);
    this.update({ sidebarList: view });
  }

  /** Folds `engineId`'s card in the sidebar or unfolds it, and lets go of the engines no longer in `listed`. */
  toggleEngineFolded(engineId: EngineId, listed: readonly EngineId[]): void {
    const { foldedEngines } = this.current;
    const toggled = foldedEngines.includes(engineId) ? foldedEngines.filter((id) => id !== engineId) : [...foldedEngines, engineId];
    const next = toggled.filter((id) => listed.includes(id));
    if (next.length > 0) this.store.set(KEY_FOLDED, next);
    else this.store.delete(KEY_FOLDED);
    this.update({ foldedEngines: next });
  }

  /** Goes into project `projectId` of `engineId` in the sidebar, without starting any session. */
  enterProject(engineId: EngineId, projectId: string): void {
    const open = this.current.openProject;
    if (open !== null && open.engineId === engineId && open.projectId === projectId) return;
    this.update({ openProject: { engineId, projectId } });
  }

  /** Back from a project to the sidebar's top level («‹ Proyectos»). */
  leaveProject(): void {
    if (this.current.openProject !== null) this.update({ openProject: null });
  }
}
