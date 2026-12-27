import { type CanCall, type SessionPhase, type SessionRef, phase, refKey } from "@koe/state";
import { useText } from "@koe/texts";
import type { Session } from "@koecode/koewire";
import { type KeyboardEvent, type MouseEvent, type ReactNode, useEffect, useLayoutEffect, useReducer, useRef, useState } from "react";
import { createPortal } from "react-dom";
import type { Composition } from "../composeApp";
import { type ContextMenuEntry, useOpenContextMenu } from "../contextMenu";
import { type AppContext, PROJECT_TABS, SESSION_TABS, type SessionTabId, type TabContribution, type TextKey } from "../feature";
import { PanelFocused } from "../focus";
import { useApp, useCanCall, useClientState, useEngine, useNavigation, useSession, useStateValue } from "../hooks";
import { Icon } from "../icons/Icon";
import { type RailMenuAction, type SessionPanels, panelCommandGesture, panelCommandOf, railMenu } from "../panelCommands";
import { type PanelDropOffer, type PanelGesture, drawnPanels, focusedTab, hiddenTabs, otherPanelTabs, panelDropOffer } from "../panelGestures";
import { type PanelLeafId, type PanelNode, panelLeaves } from "../panelLayout";
import { type PanelSize, type PlacedSplit, panelPlacement, splitPathKey } from "../panelMinimums";
import { DragAndDrop, DragItem, type DragPoint, type DropResult, useDragPointer, useDropZone } from "../ui/DragAndDrop";
import { EmptyState } from "../ui/EmptyState";
import { overlayWindowOpen, registerOverlay } from "../ui/overlayRegistry";
import { TabRail, type TabRailItem } from "../ui/TabRail";
import { SplitPanes } from "./Separator";
import { engineName, engineStatusLabel } from "./Sidebar";
import { HomeView } from "./Home";
import { noSessionPlaceholder } from "./noSessionPlaceholder";
import { ContributionGuard, Slot } from "./Slot";

/** The text key of what a session is doing, for the minimal Agent tab. */
export function sessionPhaseText(value: SessionPhase): TextKey {
  switch (value) {
    case "stopped":
      return "process_state_stopped";
    case "starting":
      return "starting";
    case "idle":
      return "ready";
    case "working":
    case "compacting":
      return "processing";
    case "waiting_for_background":
      return "waiting_for_background_work";
    case "needs_permission":
      return "waiting_permission";
    case "has_question":
      return "question";
    case "blocked":
      return "session_blocked";
    case "awaiting_reply":
      return "awaiting_reply";
    case "unknown":
      return "process_state_running";
  }
}

/**
 * The shell's minimal Agent tab, used while no feature registers the tab `agent` (`@koe/sessions` brings the chat): the session's
 * name, its project, its engine and its state. Not a registry entry, so it never clashes with a feature's.
 */
export const MINIMAL_AGENT_TAB: TabContribution = Object.freeze({
  id: "agent",
  icon: "sparkles",
  title: "agent",
  projectTab: false,
  render: ({ ref }: { ref: SessionRef }) => <SessionSummary sessionRef={ref} />,
});

function SessionSummary({ sessionRef }: { sessionRef: SessionRef }) {
  const t = useText();
  const session = useSession(sessionRef);
  const engine = useEngine(sessionRef.engineId);
  if (session === undefined || engine === undefined) return null;
  const project = session.projectId === undefined ? undefined : engine.state.projects.get(session.projectId);
  return (
    <dl className="koe-session-summary">
      <dt>{t("session")}</dt>
      <dd data-field="session">{session.name}</dd>
      {project !== undefined && (
        <>
          <dt>{t("project")}</dt>
          <dd data-field="project">{project.name}</dd>
        </>
      )}
      <dt>{t("engine")}</dt>
      <dd data-field="engine">
        {engine.snapshot.presentation.state === "connected" ? engineName(engine, t) : engineStatusLabel(engine, t)}
      </dd>
      <dt>{t("status")}</dt>
      <dd data-field="status">{t(sessionPhaseText(phase(session)))}</dd>
    </dl>
  );
}

/** Tabs never shown on a session without a project (the Mac's `hiddenTabs`): its views, and tasks, kept per project. */
const HIDDEN_WITHOUT_PROJECT: ReadonlySet<SessionTabId> = new Set([...PROJECT_TABS, "tasks"]);

/**
 * The tabs the bar of `session` shows, in the order of the Mac's `SessionTab`, hiding what its `hiddenTabs` hides
 * (apple/macOS/Views/ContentViewPieces.swift): the registered ones that are available for it (git only on a
 * repository, knowledge only on Koe's session, web only with a page: their own `available`); the project's tabs and
 * tasks only on a session with a project; Agent always (the shell's minimal one when nobody registers it).
 */
export function visibleTabs(composition: Composition, ref: SessionRef, session: Session, canCall: CanCall, app: AppContext): TabContribution[] {
  return SESSION_TABS.flatMap((id) => {
    if (id === "agent") return [composition.tab("agent") ?? MINIMAL_AGENT_TAB];
    const tab = composition.tab(id);
    if (tab === undefined) return [];
    if ((tab.projectTab || HIDDEN_WITHOUT_PROJECT.has(id)) && session.projectId === undefined) return [];
    if (tab.available !== undefined && !tab.available({ ref, canCall, app })) return [];
    return [tab];
  });
}

/** Paints again whenever a tab's {@link TabContribution.watch} says its `available` may answer differently. */
function useTabWatches(composition: Composition, context: AppContext): void {
  const [, bump] = useReducer((n: number) => n + 1, 0);
  useEffect(() => {
    const stops = SESSION_TABS.flatMap((id) => {
      const watch = composition.tab(id)?.watch;
      return watch === undefined ? [] : [watch(context, bump)];
    });
    return () => {
      for (const stop of stops) stop();
    };
  }, [composition, context]);
}

/** Runs each registered tab's {@link TabContribution.follow} for the session on screen, hidden tabs too. */
function useTabFollows(composition: Composition, ref: SessionRef | null, context: AppContext): void {
  const key = ref === null ? null : refKey(ref);
  const state = useClientState();
  // Again once its engine is reached (before, it may not be asked anything), but not when it drops: the loads
  // follow the engine back by themselves, and what they hold stays on screen meanwhile.
  const reachedKeys = useRef(new Set<string>());
  if (key !== null && state.engine(ref!.engineId)?.isConnected === true) reachedKeys.current.add(key);
  const reached = key !== null && reachedKeys.current.has(key);
  const projectId = ref === null ? undefined : state.session(ref)?.projectId;
  useEffect(() => {
    if (ref === null) return;
    const stops = SESSION_TABS.flatMap((id) => {
      const stop = composition.tab(id)?.follow?.({ ref, app: context });
      return stop === undefined ? [] : [stop];
    });
    return () => {
      for (const stop of stops) stop();
    };
    // `key` names the ref.
  }, [composition, key, context, reached, projectId]);
}

/**
 * The centre with no session open ({@link noSessionPlaceholder}): nothing while the engines still connect, the empty
 * home ({@link HomeView}) once they said there is no session, and «choose a session» when there are some.
 */
function NoSession() {
  const t = useText();
  const placeholder = noSessionPlaceholder(useClientState());
  return (
    <main className="koe-session" data-empty={placeholder}>
      {placeholder === "home" ? (
        <HomeView />
      ) : placeholder === "loading" ? null : (
        <EmptyState symbol="bubble.left.and.bubble.right" headline={t("no_session_selected")} footer={t("no_session_selected_footer")} />
      )}
    </main>
  );
}

/**
 * The size of the panels' container (`element`), from a ResizeObserver: what the panels' minimums and compact mode
 * are measured against (`panelPlacement`). Null until it is laid out. Only the observer moves it: no timers, no
 * polling.
 */
function useContainerSize(element: HTMLElement | null): PanelSize | null {
  const [size, setSize] = useState<PanelSize | null>(null);
  useLayoutEffect(() => {
    if (element === null) return undefined;
    const measure = (width: number, height: number): void =>
      setSize((last) => (last !== null && last.width === width && last.height === height ? last : { width, height }));
    const rect = element.getBoundingClientRect();
    measure(rect.width, rect.height);
    if (typeof ResizeObserver === "undefined") return undefined;
    const observer = new ResizeObserver((entries) => {
      const last = entries[entries.length - 1];
      if (last !== undefined) measure(last.contentRect.width, last.contentRect.height);
    });
    observer.observe(element);
    return () => observer.disconnect();
  }, [element]);
  return size;
}

/**
 * The centre of the window, laid out as the Mac's `sessionContentView` (apple/macOS/ContentView.swift): the vertical
 * tab rail on the left and, to its right, top to bottom, the session's panels (its `PanelLayout`, a tree of splits
 * drawn recursively: each split its children along its axis with a divider between each two, each leaf its tab), the
 * processes dock, the line above the bars, the project bar and the session's 48 px bar
 * at the very bottom, the same on every tab. While no session is selected, or the selected one is not in the state, it
 * shows an empty state. Every gesture on the panels goes to `Navigation.changePanels` (`panelGesture` decides). The
 * panels' container is measured (`useContainerSize`) and the layout drawn as `panelPlacement` places it in that size:
 * no panel below its minimum and, when the tree does not fit (compact mode), the focused panel alone, whole, without
 * dividers nor frame, the others kept mounted and hidden so their views keep their state.
 */
export function SessionView() {
  const app = useApp();
  const navigation = useNavigation();
  const canCall = useCanCall();
  const ref = navigation.selected;
  const session = useSession(ref);
  const visible = session?.dormant === true && ref !== null && canCall(ref.engineId, "session.start");
  useEffect(() => {
    if (visible && ref !== null) void app.dispatcher.wakeVisible(ref);
  }, [app, ref, visible]);
  // The rail tab being dragged: the drop target covers the panels only while there is one.
  const [dragged, setDragged] = useState<SessionTabId | null>(null);
  // The panels' container, measured: the leaves' rectangles as drawn come from it (`placement`).
  const [panelsElement, setPanelsElement] = useState<HTMLDivElement | null>(null);
  const container = useContainerSize(panelsElement);
  // The title's island reads the same size, to tell whether several panels are on screen.
  useLayoutEffect(() => app.measuredPanels(container), [app, container]);
  useDragCoversPanels(dragged !== null, panelsElement);
  const views = useTabViews();
  const shortcuts = usePanelShortcuts(panelsElement);
  useTabWatches(app.composition, app.context);
  useTabFollows(app.composition, ref, app.context);
  if (ref === null || session === undefined) {
    views.keep([]);
    shortcuts.follow(null);
    return <NoSession />;
  }

  const tabs = visibleTabs(app.composition, ref, session, canCall, app.context);
  const hidden = hiddenTabs(tabs.map((tab) => tab.id));
  const layout = drawnPanels(navigation.layouts[refKey(ref)], hidden);
  const gesture = (change: PanelGesture): void => app.navigation.changePanels(ref, hidden, change);
  const tabOf = (id: SessionTabId | undefined): TabContribution | undefined => tabs.find((tab) => tab.id === id);
  const leaves = panelLeaves(layout);
  // How the layout is drawn in the measured container: each leaf's rectangle and each split's, minimums applied.
  const placement = panelPlacement(layout, container);
  // The panels as the rail's menu and the shortcuts see them.
  const panels: SessionPanels = { layout, hidden, container };
  shortcuts.follow({ panels, gesture });
  const splits = new Map(placement.splits.map((split) => [splitPathKey(split.path), split]));
  // A divider is named after the panels on each side, by their tabs' names (the Mac's `PanelDivider.accessibilityLabel`).
  const names = (ids: readonly SessionTabId[]): string =>
    ids
      .flatMap((id) => {
        const tab = tabOf(id);
        return tab === undefined ? [] : [app.texts.t(tab.title)];
      })
      .join(", ");
  // The focused panel wears its frame only with two panels or more on screen: never with one, nor in compact mode,
  // where only the focused panel is drawn (`placement.compact`; the others stay mounted, hidden, so their views keep
  // their state, and the saved layout is not touched).
  const framed = leaves.length > 1 && !placement.compact;
  // Each drawn tab's view, by its key: mounted once and kept while the tab is drawn, whatever leaf shows it.
  const drawnTabs = leaves.flatMap((leaf) => {
    const tab = tabOf(leaf.active);
    return tab === undefined ? [] : [tab];
  });
  const viewKey = (tab: TabContribution): string => `${refKey(ref)}/${tab.id}`;
  views.keep(drawnTabs.map(viewKey));
  const draw = (node: PanelNode, path: readonly number[]): ReactNode => {
    if (node.type === "leaf") {
      const tab = tabOf(node.active);
      const index = leaves.findIndex((leaf) => leaf.id === node.id);
      return tab === undefined ? null : (
        <Panel
          key={viewKey(tab)}
          index={index}
          leaf={node.id}
          tab={tab}
          view={views.host(viewKey(tab))}
          framed={framed}
          focused={framed && node.id === placement.focus}
          onFocus={() => gesture({ kind: "focus", leaf: node.id })}
        />
      );
    }
    const split: PlacedSplit | undefined = splits.get(splitPathKey(path));
    if (split === undefined) return null;
    return (
      <SplitPanes
        split={split}
        dividerLabel={(index) => app.texts.t("panel_divider_label", names(split.tabs[index] ?? []), names(split.tabs[index + 1] ?? []))}
        dividerValue={(percent) => app.texts.t("panel_divider_value", percent)}
        onSizes={(sizes) => gesture({ kind: "resize", path, sizes })}
      >
        {node.children.map((child, index) => draw(child, [...path, index]))}
      </SplitPanes>
    );
  };

  // What dropping `tab` with the pointer at `client` (over the window) does, over the panels as drawn: `panelDropOffer`.
  const offerAt = (tab: SessionTabId, client: DragPoint | null): PanelDropOffer | undefined => {
    if (client === null || panelsElement === null || tabOf(tab) === undefined) return undefined;
    const rect = panelsElement.getBoundingClientRect();
    return panelDropOffer(layout, tab, { x: client.x - rect.left, y: client.y - rect.top }, container);
  };
  const drop = (result: DropResult) => {
    setDragged(null);
    const tab = result.item as SessionTabId;
    const offer = result.zone === PANEL_DROP_ZONE ? offerAt(tab, result.point) : undefined;
    if (offer !== undefined) gesture({ kind: "drop", tab, target: offer.target });
  };
  // The chip that follows the pointer: the tab's icon and name.
  const dragOverlay = (id: string) => {
    const tab = tabOf(id as SessionTabId);
    return tab === undefined ? null : (
      <span className="koe-tab-drag-chip" data-tab={tab.id}>
        <Icon name={tab.icon} size={16} weight="semibold" />
        <span className="koe-tab-drag-chip-name">{app.texts.t(tab.title)}</span>
      </span>
    );
  };

  // Escape, a drop outside the panels or one that would change nothing ends the drag with nothing changed.
  return (
    <main className="koe-session" data-ref={refKey(ref)}>
      <DragAndDrop onStart={(id) => setDragged(id as SessionTabId)} onDrop={drop} onCancel={() => setDragged(null)} overlay={dragOverlay}>
        <SessionRail sessionRef={ref} tabs={tabs} panels={panels} gesture={gesture} />
        <div className="koe-session-content">
          <div ref={setPanelsElement} className="koe-panels" data-compact={placement.compact ? "" : undefined}>
            {draw(layout.root, [])}
            {/* After the tree, so each panel has taken its view's host before the view's own layout effects run. */}
            {drawnTabs.map((tab) =>
              createPortal(
                <ContributionGuard what={`tab:${tab.id}`} log={app.log}>
                  <PanelFocused.Provider value={tab.id === focusedTab(layout)}>
                    <TabContent tab={tab} sessionRef={ref} />
                  </PanelFocused.Provider>
                </ContributionGuard>,
                views.host(viewKey(tab)),
                viewKey(tab),
              ),
            )}
            {dragged !== null && <PanelDropLayer offerAt={offerAt} />}
            <PanelNewsRegion sessionRef={ref} tabs={tabs} />
          </div>
          {session.projectId !== undefined && <Slot id="session.dock" ctx={{ ref, engineId: ref.engineId, projectId: session.projectId }} />}
          <Slot id="session.aboveBar" ctx={{ ref }} />
          {session.projectId !== undefined && <Slot id="session.projectBar" ctx={{ engineId: ref.engineId, projectId: session.projectId }} />}
          <Slot id="session.statusBar" ctx={{ ref }} />
        </div>
      </DragAndDrop>
    </main>
  );
}

/** Whether `tab` opens the rail's second group, after the divider: the project's views and Koe's knowledge. */
function isProjectGroup(tab: TabContribution): boolean {
  return tab.projectTab || PROJECT_TABS.has(tab.id) || tab.id === "knowledge";
}

/**
 * The tab rail (apple/Shared/Views/SharedSessionTabBar.swift): one icon per tab, the project's tabs after
 * a divider, each with its pending-work badge. The focused panel's tab is the selected one, and the other panels' tabs
 * wear the accent (the Mac's `focusedTab` and `otherPanelTabs`). A click, or Enter or Space, shows the tab (`showTab`):
 * where it is, with that panel's focus, or in the focused panel. Its context menu (right click, Shift+F10 or the Menu
 * key) splits the focused panel toward any edge with it, or closes its panel (`railMenu`). A tab can also be dragged
 * onto any panel's edge or center, or the outer edge of them all, and Ctrl+click (⌘+click on macOS) opens it on the
 * right of the focused panel or closes the other panel it is in (the Mac's `toggleBeside`); its tooltip names the three
 * gestures.
 */
function SessionRail({
  sessionRef,
  tabs,
  panels,
  gesture,
}: {
  sessionRef: SessionRef;
  tabs: readonly TabContribution[];
  panels: SessionPanels;
  gesture: (change: PanelGesture) => void;
}) {
  const app = useApp();
  const t = useText();
  const openMenu = useOpenContextMenu();

  const mac = app.windowChrome.os === "macos";
  const firstProjectTab = tabs.find(isProjectGroup);
  const { layout } = panels;
  const leaves = panelLeaves(layout);
  const focused = focusedTab(layout);
  const others = otherPanelTabs(layout);
  const items: TabRailItem[] = tabs.map((tab, index) => {
    const at = leaves.findIndex((leaf) => leaf.active === tab.id);
    const badge = tab.badge?.({ ref: sessionRef, app: app.context });
    const label = t(tab.title);
    return {
      id: tab.id,
      icon: tab.icon,
      label,
      tooltip: t(mac ? "tab_tooltip_split" : "tab_tooltip_split_ctrl", label),
      state: tab.id === focused ? "selected" : others.has(tab.id) ? "side" : undefined,
      badge: badge !== undefined && badge.count > 0 ? { ...badge, tint: badge.tint ?? (tab.id === "shell" ? "blue" : undefined) } : undefined,
      separatorBefore: index > 0 && tab === firstProjectTab,
      data: { "data-tab": tab.id, "data-panel": at < 0 ? undefined : String(at) },
    };
  });

  /** A tab's menu, as the Mac's (`SessionPanels.menu`), drawn from `railMenu`'s entries. */
  const menuItem = (entry: RailMenuAction): ContextMenuEntry => ({
    kind: "item",
    id: entry.id,
    text: t(entry.text),
    icon: entry.icon,
    enabled: entry.enabled,
    run: () => gesture(entry.gesture),
  });
  const tabMenu = (id: SessionTabId): ContextMenuEntry[] =>
    railMenu(panels, id).map((entry) =>
      "submenu" in entry ? { kind: "submenu", id: entry.id, text: t(entry.text), icon: entry.icon, items: entry.submenu.map(menuItem) } : menuItem(entry),
    );

  const select = (id: SessionTabId, event: MouseEvent<HTMLButtonElement> | KeyboardEvent<HTMLDivElement>) => {
    gesture({ kind: (mac ? event.metaKey : event.ctrlKey) ? "toggleBeside" : "show", tab: id });
  };

  return (
    <>
      <TabRail
        className="koe-session-rail"
        items={items}
        label={t("session_tabs")}
        onSelect={(id, event) => select(id as SessionTabId, event)}
        onContextMenu={(id, point) => openMenu(tabMenu(id as SessionTabId), point)}
        wrapTab={(item, tab) => (
          <DragItem item={item.id} label={item.label} className="koe-session-rail-drag">
            {tab}
          </DragItem>
        )}
        footer={<Slot id="session.railFooter" ctx={{ ref: sessionRef }} />}
      />
    </>
  );
}

/**
 * The live region of the session's panels: a split, a move or a close, from the menu, a shortcut, a drop, Ctrl+click
 * or the island, said by the screen reader in a short phrase of the catalog (`panelNews`, kept by the navigation, the
 * one place every gesture goes through). Not drawn; each news replaces the last, so the same phrase twice is said twice.
 */
function PanelNewsRegion({ sessionRef, tabs }: { sessionRef: SessionRef; tabs: readonly TabContribution[] }) {
  const app = useApp();
  const t = useText();
  const news = useStateValue(app.navigation.panelNews);
  const mine = news !== null && refKey(news.ref) === refKey(sessionRef) ? news : null;
  const tab = mine === null ? undefined : tabs.find((item) => item.id === mine.tab);
  return (
    <div className="koe-panels-news" role="status" aria-live="polite" aria-atomic="true">
      {mine !== null && tab !== undefined && <span key={mine.seq}>{t(mine.text, t(tab.title))}</span>}
    </div>
  );
}

/** The drop target's id among the zones of the session's drag and drop. */
const PANEL_DROP_ZONE = "panels";

/**
 * The drop target over the panels while a rail tab is dragged (the Mac's `PanelDropOverlay`): one zone over all of
 * them, so their outer edge and the four edges and the center of every panel are reached, and the preview of what a
 * drop where the pointer is does (`offerAt`, `panelDropOffer`): a translucent rectangle of the accent over the leaf
 * that will show the tab, half of the panel on an edge, the whole side of them all on the outer edge, the whole panel
 * on the center, none where a drop would change nothing. It is mounted only during the drag, so the panels below keep
 * their clicks and drags (the task board's cards) the rest of the time.
 */
function PanelDropLayer({ offerAt }: { offerAt: (tab: SessionTabId, client: DragPoint | null) => PanelDropOffer | undefined }) {
  const t = useText();
  const target = useDropZone(PANEL_DROP_ZONE, t("panel_drop_target"));
  const pointer = useDragPointer();
  const offer = pointer === null ? undefined : offerAt(pointer.item as SessionTabId, pointer.point);
  return (
    <div ref={target.ref} className="koe-panel-drop" aria-hidden>
      {offer !== undefined && (
        <div
          className="koe-panel-drop-preview"
          data-leaf={offer.target.leaf}
          data-zone={offer.target.zone}
          data-root={offer.target.root}
          style={{ left: offer.preview.x, top: offer.preview.y, width: offer.preview.width, height: offer.preview.height }}
        />
      )}
    </div>
  );
}

/**
 * While a tab is dragged (`dragging`), the drag counts as an overlay over the panels (`panels`), as a menu over them
 * does: the native page, which is drawn above the window's content, hides, so it neither takes the drop nor covers the
 * preview, and shows again, at its panel's place then, when the drag ends (`overlayRegistry`, which the page follows).
 */
function useDragCoversPanels(dragging: boolean, panels: HTMLElement | null): void {
  useLayoutEffect(() => {
    if (!dragging || panels === null) return undefined;
    const handle = registerOverlay(() => {
      if (!panels.isConnected) return null;
      const rect = panels.getBoundingClientRect();
      return { x: rect.left, y: rect.top, width: rect.width, height: rect.height };
    });
    return () => handle.close();
  }, [dragging, panels]);
}

/**
 * The panels' shortcuts (`PANEL_COMMANDS`) on the session shown, with the focus anywhere, the terminal included: caught
 * on the way down, as the window's own (window/Window.tsx), before a terminal or a field takes them, and never while a
 * dialog covers the window. A command that is disabled takes its keys and does nothing. Only a shortcut passes the
 * focus from the panels to the system: after one, the focused panel's view gets the keyboard (`focusPanel`), once the
 * layout it leaves is drawn; nothing else the app does takes it.
 */
function usePanelShortcuts(panelsElement: HTMLElement | null): { follow(current: { panels: SessionPanels; gesture: (change: PanelGesture) => void } | null): void } {
  const current = useRef<{ panels: SessionPanels; gesture: (change: PanelGesture) => void } | null>(null);
  const pending = useRef(false);
  useEffect(() => {
    const onKey = (event: globalThis.KeyboardEvent): void => {
      const now = current.current;
      const command = now === null ? undefined : panelCommandOf(event);
      if (now === null || command === undefined || overlayWindowOpen()) return;
      event.preventDefault();
      event.stopPropagation();
      const change = panelCommandGesture(command.id, now.panels);
      // A held arrow keeps moving the focus; a held split or close acts once.
      if (change === undefined || (event.repeat && change.kind !== "moveFocus")) return;
      pending.current = true;
      now.gesture(change);
    };
    window.addEventListener("keydown", onKey, true);
    return () => window.removeEventListener("keydown", onKey, true);
  }, []);
  useLayoutEffect(() => {
    const focus = current.current?.panels.layout.focus;
    if (!pending.current || focus === undefined || panelsElement === null) return;
    pending.current = false;
    focusPanel(panelsElement, focus);
  });
  return {
    follow(now) {
      current.current = now;
    },
  };
}

/**
 * The keyboard to the view of `leaf`: its text input (a terminal, an editor) when it has one, or else the panel itself,
 * from where Tab goes on into the view.
 */
function focusPanel(panels: HTMLElement, leaf: PanelLeafId): void {
  const panel = panels.querySelector<HTMLElement>(`.koe-panel[data-leaf="${leaf}"]`);
  if (panel === null) return;
  const input = panel.querySelector<HTMLElement>('.koe-panel-body textarea:not([disabled]), .koe-panel-body [contenteditable="true"]');
  (input ?? panel).focus({ preventScroll: true });
}

/**
 * The event the window gets when a tab's view has just been moved to another panel: what follows a place over the
 * window (the Web tab's native page) reads it again at once, as a move of an ancestor reaches no observer of its own.
 */
export const PANEL_VIEW_MOVED = "koe-panel-view-moved";

/** The views' hosts a panel has already shown: taking one of them again is a move. */
const placedViews = new WeakSet<HTMLElement>();

/**
 * The views of the tabs drawn, each in a host element of its own that lives as long as its tab is drawn (the Mac's
 * views keyed by their tab, PanelTreeView.swift): the view is rendered into its host through a portal from one place,
 * and the panel that shows the tab takes the host into its body. A tab that moves to another panel (a drop, the menu,
 * a shortcut, a panel split or closed around it) keeps its view and what it holds (its terminal, its page, a draft),
 * as React would make it again if it were rendered inside a panel whose place in the tree changed. The window hears
 * of each move (`PANEL_VIEW_MOVED`).
 */
function useTabViews(): { host(key: string): HTMLElement; keep(keys: readonly string[]): void } {
  const hosts = useRef(new Map<string, HTMLElement>());
  const kept = useRef<ReadonlySet<string>>(new Set());
  // The hosts of the tabs no longer drawn go once the render that left them out is committed.
  useEffect(() => {
    for (const key of [...hosts.current.keys()]) if (!kept.current.has(key)) hosts.current.delete(key);
  });
  return {
    host(key) {
      let host = hosts.current.get(key);
      if (host === undefined) {
        host = document.createElement("div");
        host.className = "koe-panel-view";
        hosts.current.set(key, host);
      }
      return host;
    },
    keep(keys) {
      kept.current = new Set(keys);
    },
  };
}

/**
 * One panel (a leaf) showing its tab's view (`view`, the host `useTabViews` keeps for it); `index` is its place in
 * reading order. As on the Mac (apple/macOS/ContentView.swift), a panel has no header of its own: the rail tells
 * the focused panel's tab from the others', and its menu opens, moves and closes them. The focus follows the user: a
 * click anywhere in the panel, or the keyboard's focus going into it (the terminal, the chat's field, a list, the
 * editor), gives it the focus (`onFocus`, the gesture `focus`); the navigation writes only when the focus changes.
 * Those are listened to on the panel's element itself, as the DOM carries them: the view is rendered through a portal,
 * so React's own events go from it to where the portal is, not to the panel. With two panels or more each leaves the
 * dividers' reach around its content (`framed`), and the focused one draws its frame there (`focused`, styles.css).
 */
function Panel({
  index,
  leaf,
  tab,
  view,
  framed,
  focused,
  onFocus,
}: {
  index: number;
  leaf: PanelLeafId;
  tab: TabContribution;
  view: HTMLElement;
  framed: boolean;
  focused: boolean;
  onFocus: () => void;
}) {
  const t = useText();
  const section = useRef<HTMLElement>(null);
  const body = useRef<HTMLDivElement>(null);
  const focus = useRef(onFocus);
  focus.current = onFocus;
  useLayoutEffect(() => {
    const element = section.current;
    if (element === null) return undefined;
    const enter = (): void => focus.current();
    element.addEventListener("focusin", enter);
    element.addEventListener("pointerdown", enter, true);
    return () => {
      element.removeEventListener("focusin", enter);
      element.removeEventListener("pointerdown", enter, true);
    };
  }, []);
  useLayoutEffect(() => {
    const element = body.current;
    if (element === null) return undefined;
    if (view.parentNode !== element) {
      element.appendChild(view);
      if (placedViews.has(view)) window.dispatchEvent(new Event(PANEL_VIEW_MOVED));
      placedViews.add(view);
    }
    return () => {
      if (view.parentNode === element) element.removeChild(view);
    };
  }, [view]);
  return (
    <section
      ref={section}
      className="koe-panel"
      role="group"
      aria-label={t(tab.title)}
      data-panel={index}
      data-leaf={leaf}
      data-tab={tab.id}
      data-framed={framed ? "" : undefined}
      data-focused={focused ? "" : undefined}
      // A panel without a text input takes the keyboard itself after a shortcut (`focusPanel`).
      tabIndex={-1}
    >
      <div ref={body} className="koe-panel-body" />
    </section>
  );
}

function TabContent({ tab, sessionRef }: { tab: TabContribution; sessionRef: SessionRef }): ReactNode {
  return tab.render({ ref: sessionRef });
}
