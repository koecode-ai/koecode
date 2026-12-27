import type { EngineId } from "@koe/koewire-client";
import { type ClientState, type EngineStatus, type EngineView, type GeneralList, type SessionRef, SessionOrder, type SessionBellReason, isKoe, isRunning, refKey, sameRef, sessionRef as refOf } from "@koe/state";
import { type Translate, useText } from "@koe/texts";
import { type Project, type Session } from "@koecode/koewire";
import { type CSSProperties, type KeyboardEvent, useEffect, useId, useLayoutEffect, useRef, useState } from "react";
import type { TextKey } from "../feature";
import { useApp, useClientState, useEngine, useNavigation, useSession, useSessionBell } from "../hooks";
import { Icon } from "../icons/Icon";
import { type SidebarListView, inSettings } from "../navigation";
import { engineTint } from "../engineColor";
import { engineName, engineSymbol, isOwnEngine } from "../engineName";
import { ListRow } from "../ui/ListRow";
import { StatusDot } from "../ui/StatusDot";
import { connectionLabel } from "../connectionLabel";
import { IconButton } from "../ui/IconButton";
import { Spinner } from "../ui/Spinner";
import { ProjectBadge } from "./ProjectBadge";
import { SidebarListSelector } from "./SidebarListSelector";
import { ReplaceableView, Slot } from "./Slot";

/** The text key of an engine's connection state, as the sidebar says it. */
export function engineStatusText(status: EngineStatus): TextKey {
  switch (status) {
    case "connected":
      return "connected";
    case "connecting":
      return "connecting";
    case "reconnecting":
      return "reconnecting";
    case "unreachable":
      return "engine_status_unreachable";
    case "incompatible":
      return "engine_status_incompatible";
    case "disconnected":
      return "disconnected";
  }
}

/** What an engine's dot says to a screen reader and under the pointer: its name and its state in words. */
export function engineStatusLabel(engine: Pick<EngineView, "engineId" | "name" | "kind" | "snapshot">, t: Translate): string {
  return connectionLabel(engineName(engine, t), engine.snapshot.presentation, t);
}

export { engineName, engineSymbol };

/**
 * Marks a row of the sidebar (a session's, Koe's band) for the arrow keys: Up and Down move the focus between the
 * rows that carry it, in the order they are drawn, and Enter selects the focused one (the row's own `ListRow`).
 */
export const SIDEBAR_ROW = { "data-sidebar-row": "" } as const;

/** Up/Down on a sidebar row: the focus goes to the row above or below, without wrapping. */
function moveBetweenRows(event: KeyboardEvent<HTMLElement>): void {
  if (event.key !== "ArrowDown" && event.key !== "ArrowUp") return;
  const target = event.target;
  if (!(target instanceof HTMLElement) || !target.hasAttribute("data-sidebar-row")) return;
  const rows = [...event.currentTarget.querySelectorAll<HTMLElement>("[data-sidebar-row]")];
  const next = rows[rows.indexOf(target) + (event.key === "ArrowDown" ? 1 : -1)];
  event.preventDefault();
  next?.focus();
}

/**
 * The sidebar, as the Mac's (apple/macOS/Views/Sidebar/MacSidebarView.swift): a header (`SidebarHeader`) with its title
 * or the way back out of a project, the list selector and the `sidebar.header` actions (the new session's `plus`);
 * the `sidebar.top` contributions (notices only: nothing else sits between the header and the list); the list chosen
 * in the selector, in the one scrolling area: the projects or the running sessions of every engine, one group per
 * engine in the registry's order (the own one first), with one «Sin sesiones» when none of them has anything to list,
 * or «Lo que te espera» (`sidebar.inbox`); every engine's foot (`sidebar.engineFooter`: its Koe band), the foot
 * engine's first ({@link footEngine}), pinned under the list, outside its scroll; and the footer, the Mac's
 * `SidebarBottomView`: the `sidebar.footer` rows (the devices indicator) and «Ajustes», nothing else. With no
 * engine at all, a localized empty state. There is no engine filter: the Mac has none, and the headers already say
 * whose each group is.
 */
export function Sidebar() {
  const app = useApp();
  const t = useText();
  const state = useClientState();
  const { sidebarList, openProject } = useNavigation();
  const foot = footEngine(state);
  const inside = openProject === null ? undefined : state.engines.find((engine) => engine.engineId === openProject.engineId);
  const insideGone = openProject !== null && (inside === undefined || (inside.state.projectsSeq !== null && !inside.state.projects.has(openProject.projectId)));
  // The open project was deleted (here or from another device), or its engine left: back to the projects (edge cases).
  useEffect(() => {
    if (insideGone) app.navigation.leaveProject();
  }, [app, insideGone]);
  const groups = useRef<HTMLDivElement>(null);
  const listKey = openProject === null ? sidebarList : `project:${openProject.engineId}:${openProject.projectId}`;
  useListScroll(groups, listKey);
  const scroller = useScrollerWidth(groups);
  const footEngines = foot === undefined ? [] : [foot, ...state.engines.filter((engine) => engine !== foot)];
  return (
    <nav className="koe-sidebar" aria-label={t("sessions")} onKeyDown={moveBetweenRows}>
      <SidebarHeader />
      <Slot id="sidebar.top" ctx={{}} />
      <div ref={groups} className="koe-sidebar-groups" data-list={openProject === null ? sidebarList : "project"}>
        {state.isEmpty ? (
          <p className="koe-empty">{t("no_engines")}</p>
        ) : openProject !== null ? (
          inside !== undefined && <EngineGroup key={inside.engineId} engine={inside} view={sidebarList} projectId={openProject.projectId} heading="none" />
        ) : sidebarList === "inbox" ? (
          <Slot id="sidebar.inbox" ctx={{}} />
        ) : (
          <EngineGroups view={sidebarList} />
        )}
      </div>
      {footEngines.length > 0 && (
        <div className="koe-sidebar-pinned" style={{ "--koe-list-scroller": `${scroller}px` } as CSSProperties}>
          {footEngines.map(({ engineId }) => (
            <Slot key={engineId} id="sidebar.engineFooter" ctx={{ engineId }} />
          ))}
        </div>
      )}
      <SidebarFooter />
    </nav>
  );
}

/**
 * How an engine's group is headed: `card`, its machine's, which folds, among several engines; `plain`, a section's
 * header, for an engine alone that is not connected; `none`.
 */
export type SidebarGroupHeading = "card" | "plain" | "none";

/** One engine's group in the sidebar's lists, and its heading. */
export interface SidebarGroup {
  readonly engine: EngineView;
  readonly heading: SidebarGroupHeading;
}

/**
 * The groups the sidebar's general lists show, in the registry's order. When the lists hold several engines' things
 * (`ClientState.listsSeveralEngines`, the iPhone's count) every engine has its group under its card. Otherwise no
 * engine is told apart: the one that counts shows without a header while connected and keeps it while not, which is
 * where its state is said; one that does not count paints nothing, but the registry's first one when none counts, so
 * that the sidebar never stays empty without saying why.
 */
export function sidebarGroups(state: ClientState): SidebarGroup[] {
  if (state.listsSeveralEngines) return state.engines.map((engine) => ({ engine, heading: "card" }));
  const noneCounts = state.listedEngines.length === 0;
  return state.engines.flatMap((engine, index): SidebarGroup[] => {
    if (engine.isListed) return [{ engine, heading: explainsOffline(engine) ? "plain" : "none" }];
    return noneCounts && index === 0 ? [{ engine, heading: "plain" }] : [];
  });
}

/**
 * The engine whose Koe band is the first at the sidebar's foot, as on the Mac: this computer's engine, else the
 * registry's first. The other engines' follow in the registry's order.
 */
export function footEngine(state: ClientState): EngineView | undefined {
  return state.engines.find((engine) => engine.kind === "own") ?? state.engines[0];
}

/**
 * The general lists' groups ({@link sidebarGroups}) and, when not one of them has anything to list once their sessions
 * came, one «Sin sesiones» (or «Sin sesiones activas») under them all: never one per engine.
 */
function EngineGroups({ view }: { view: GeneralList }) {
  const t = useText();
  const state = useClientState();
  const groups = sidebarGroups(state);
  // What each group lists is the sessions feature's too (`SessionOrder.listed`): the one source of «nothing to list».
  const empty =
    groups.length > 0 &&
    groups.every(({ engine }) => engine.state.sessionsLoaded && SessionOrder.of(engine.state).listed(view).isEmpty);
  return (
    <>
      {groups.map(({ engine, heading }) => (
        <EngineGroup key={engine.engineId} engine={engine} view={view} heading={heading} />
      ))}
      {empty && <p className="koe-empty koe-sidebar-empty">{t(view === "active" ? "no_active_sessions" : "no_sessions")}</p>}
    </>
  );
}

/**
 * What tints an engine's header with the engine's colour (`engine_color`), as the Mac's sidebar does: `data-color` and
 * the colour in `--koe-engine-tint`, which colours its icon. Nothing for an engine without one.
 */
function tinted(engine: EngineView): { "data-color"?: string; style?: CSSProperties } {
  const tint = engineTint(engine);
  if (tint === undefined || engine.color === undefined) return {};
  return { "data-color": engine.color, style: { "--koe-engine-tint": tint } as CSSProperties };
}

/**
 * The foot of the sidebar, the Mac's `SidebarBottomView`, always in sight (also in Settings, MacSidebarView.swift
 * 94-101): the `sidebar.footer` rows (the devices indicator) and «Ajustes», full-width, nothing else.
 */
export function SidebarFooter() {
  return (
    <footer className="koe-sidebar-footer">
      <Slot id="sidebar.footer" ctx={{}} />
      <SidebarSettingsRow />
    </footer>
  );
}

/**
 * «Ajustes» at the foot of the sidebar, the Mac's full row (SidebarBottomView.swift): the gear and the
 * word, highlighted (the accent at 20 %) while Settings is open.
 */
export function SidebarSettingsRow() {
  const app = useApp();
  const t = useText();
  const open = inSettings(useNavigation());
  return (
    <button type="button" className="koe-sidebar-settings" data-action="settings" data-selected={open ? "true" : undefined} aria-current={open ? "page" : undefined} onClick={() => app.navigation.openSettings()}>
      <Icon name="gearshape" size={SIDEBAR_FOOTER_ICON_SIZE} />
      <span className="koe-sidebar-settings-text">{t("settings")}</span>
    </button>
  );
}

/** The px size of the footer rows' symbols (the Mac's body-size SF Symbols). */
export const SIDEBAR_FOOTER_ICON_SIZE = 14;

/**
 * Keeps the scroll position of each list the sidebar shows (`key`): back from a project, the projects list is where
 * the user left it; a list shown for the first time starts at the top.
 */
function useListScroll(element: { readonly current: HTMLElement | null }, key: string): void {
  const positions = useRef(new Map<string, number>());
  const shown = useRef(key);
  useLayoutEffect(() => {
    const node = element.current;
    if (node === null) return;
    const remember = () => positions.current.set(shown.current, node.scrollTop);
    node.addEventListener("scroll", remember, { passive: true });
    return () => node.removeEventListener("scroll", remember);
  }, [element]);
  useLayoutEffect(() => {
    const node = element.current;
    if (node === null || shown.current === key) return;
    shown.current = key;
    node.scrollTop = positions.current.get(key) ?? 0;
  }, [element, key]);
}

/**
 * The width the list's scrollbar takes from its rows (0 where it floats over them): what is pinned under the list
 * leaves the same, so the dots of both stay on one vertical.
 */
function useScrollerWidth(element: { readonly current: HTMLElement | null }): number {
  const [width, setWidth] = useState(0);
  useLayoutEffect(() => {
    const node = element.current;
    if (node === null || typeof ResizeObserver === "undefined") return;
    // Its content box narrows when the scrollbar appears.
    const observer = new ResizeObserver(() => setWidth(node.offsetWidth - node.clientWidth));
    observer.observe(node);
    return () => observer.disconnect();
  }, [element]);
  return width;
}

/**
 * The sidebar's header, the Mac's `SessionListHeader` (apple/Shared/Views/SessionList.swift): «Sesiones» at the
 * top level, with the three-list selector; inside a project, «‹ Proyectos» to go back and no selector. The
 * `sidebar.header` actions («+») stay in both.
 */
export function SidebarHeader() {
  const app = useApp();
  const t = useText();
  const { sidebarList, openProject } = useNavigation();
  return (
    <header className="koe-sidebar-header" data-in-project={openProject === null ? undefined : "true"}>
      {openProject === null ? (
        <h2 className="koe-sidebar-title">{t("sessions")}</h2>
      ) : (
        <button type="button" className="koe-sidebar-back" data-action="leave-project" onClick={() => app.navigation.leaveProject()}>
          <Icon name="chevron.left" size={SIDEBAR_BACK_ICON_SIZE} weight="semibold" />
          <span className="koe-sidebar-title">{t("projects")}</span>
        </button>
      )}
      {openProject === null && <SidebarListSelector value={sidebarList} onChange={(view) => app.navigation.setSidebarList(view)} />}
      <Slot id="sidebar.header" ctx={{}} />
    </header>
  );
}

/** The px size of the back chevron (the Mac's `.headline` semibold). */
const SIDEBAR_BACK_ICON_SIZE = 13;

/** The px size of the computer's symbol in an engine's header (the Mac's, at the header's subheadline). */
const ENGINE_HEADER_ICON_SIZE = 12;

/** The same in a machine's card, whose name is a row's. */
const ENGINE_CARD_ICON_SIZE = 16;

/** Whether an engine has its offline explanation to give (`engine.offlineExplanation`): one without connection. */
function explainsOffline(engine: EngineView): boolean {
  return engine.snapshot.presentation.state !== "connected";
}

/**
 * One engine's group: its sessions, under the heading {@link sidebarGroups} gives it: the icon of its computer
 * ({@link engineSymbol}; the own engine's says «Este equipo» under the pointer), its name and its state's dot (never the
 * state in words: the dot's name and its text under the pointer say it), as the Mac's `MacEngineGroupHeader`. An
 * engine that is not connected keeps its sessions in sight; nothing of the other groups changes. Pressing its
 * header or its dot (click, Enter or Space) shows under it why and what can be done (the `engine.offlineExplanation`
 * slot), and pressing it again hides it; once the engine connects the explanation goes. A click anywhere on a card
 * folds the group's rows (`NavigationState.foldedEngines`), but on the icon and name of an engine that is not
 * connected, which explain it. The arrow it ends in is the one control of the keyboard and of a screen reader for it.
 * Folded, it carries the bell of a session it hides that needs the user.
 */
function EngineGroup({ engine, view, projectId, heading }: { engine: EngineView; view: SidebarListView; projectId?: string | undefined; heading: SidebarGroupHeading }) {
  const app = useApp();
  const t = useText();
  const client = useClientState();
  const { foldedEngines } = useNavigation();
  const name = engineName(engine, t);
  const card = heading === "card";
  const folded = card && foldedEngines.includes(engine.engineId);
  const bodyId = useId();
  // Koe's own band is always in sight.
  const hidden = folded ? [...engine.state.sessions.values()].filter((session) => !isKoe(session)) : [];
  const bellReason = useSessionBell(hidden.map((session) => refOf(engine.engineId, session.id)));
  const status = engineStatusLabel(engine, t);
  const label = bellReason ? `${status}, ${t(BELL_TEXTS[bellReason])}` : status;
  const offline = explainsOffline(engine);
  const [explained, setExplained] = useState(false);
  const explanationId = useId();
  // Connected again (on its own or by «Reintentar»): the explanation goes, and does not come back by itself.
  useEffect(() => {
    if (!offline) setExplained(false);
  }, [offline]);
  const shown = heading !== "none" && offline && explained;
  const toggle = () => setExplained((open) => !open);
  const fold = () => app.navigation.toggleEngineFolded(engine.engineId, client.engines.map(({ engineId }) => engineId));
  const phase = engine.snapshot.presentation.state;
  const dot = phase === "connecting" || phase === "reconnecting" ? (
    <span className="koe-engine-dot" role="img" aria-label={status} title={status} data-status={phase}><Spinner /></span>
  ) : (
    <StatusDot className="koe-engine-dot" tint={phase === "failed" ? "red" : "green"} label={status} title={status} data-status={phase} />
  );
  const own = isOwnEngine(engine);
  const icon = (
    <span className="koe-engine-icon" title={own ? t("engines_this_computer") : undefined}>
      <Icon name={engineSymbol(engine)} size={card ? ENGINE_CARD_ICON_SIZE : ENGINE_HEADER_ICON_SIZE} />
    </span>
  );
  const tint = tinted(engine);
  const bell = bellReason && <SessionBell reason={bellReason} />;
  return (
    <section
      className="koe-engine-group"
      aria-label={name}
      data-engine-id={engine.engineId}
      data-status={phase}
      data-folded={folded && !shown ? "" : undefined}
    >
      {heading !== "none" && (
        <header className="koe-engine-header" data-status={phase} data-card={card ? "" : undefined} onClick={card ? fold : undefined}>
          <h2 className="koe-engine-heading">
            {offline ? (
              <span
                role="button"
                tabIndex={0}
                className="koe-engine-toggle"
                aria-label={label}
                aria-expanded={shown}
                aria-controls={shown ? explanationId : undefined}
                title={label}
                data-action="explain-engine"
                {...tint}
                onClick={(event) => {
                  event.stopPropagation();
                  toggle();
                }}
                onKeyDown={(event) => {
                  if (event.key !== "Enter" && event.key !== " ") return;
                  event.preventDefault();
                  toggle();
                }}
              >
                {icon}
                <span className="koe-engine-name">{name}</span>
                {!card && dot}
              </span>
            ) : (
              <span className="koe-engine-tag" {...tint}>
                {icon}
                <span className="koe-engine-name">{name}</span>
                {bell}
                {dot}
              </span>
            )}
            {card && offline && <>{bell}{dot}</>}
          </h2>
          {card && (
            // Its click is the card's.
            <IconButton
              icon={folded ? "chevron.right" : "chevron.down"}
              size="sm"
              className="koe-engine-fold"
              label={t(folded ? "engine_group_unfold" : "engine_group_fold", name)}
              aria-expanded={!folded}
              aria-controls={folded ? undefined : bodyId}
              data-action="fold-engine"
            />
          )}
        </header>
      )}
      {shown && (
        <div id={explanationId} className="koe-engine-explanation-host">
          <Slot id="engine.offlineExplanation" ctx={{ engineId: engine.engineId }} />
        </div>
      )}
      {!folded && (
        <div id={bodyId} className="koe-engine-body">
          <ReplaceableView id="sidebar.engineGroupBody" props={{ engineId: engine.engineId, view, projectId }}>
            <EngineGroupBody engineId={engine.engineId} view={view} projectId={projectId} />
          </ReplaceableView>
        </div>
      )}
    </section>
  );
}

/**
 * The shell's minimal body of a group: the sessions by project as the Mac lists them (each project's, its main session
 * first; then the ones outside any project; Koe last), only the running ones in the active list. `@koe/sessions` replaces it
 * (`views`).
 */
export function EngineGroupBody({ engineId, view, projectId }: { engineId: EngineId; view: SidebarListView; projectId?: string | undefined }) {
  const t = useText();
  const engine = useEngine(engineId);
  if (engine === undefined) return null;
  const all = SessionOrder.of(engine.state);
  const order = projectId === undefined ? all : { projects: all.projects.filter((group) => group.project.id === projectId), loose: [], koe: undefined };
  const shown = (sessions: readonly Session[]) => (view === "active" ? sessions.filter(isRunning) : sessions);
  const projects = order.projects.map((group) => ({ project: group.project, sessions: shown(group.sessions) })).filter((group) => group.sessions.length > 0);
  const loose = shown([...order.loose, ...(order.koe === undefined ? [] : [order.koe])]);
  if (projects.length === 0 && loose.length === 0) {
    // Before the first list arrives there is nothing to say yet; in the general lists the sidebar says it once for every
    // engine.
    return projectId !== undefined && engine.state.sessionsLoaded ? <p className="koe-empty">{t("no_sessions")}</p> : null;
  }
  return (
    <>
      {projects.map(({ project, sessions }) => (
        <SessionGroup key={project.id} engineId={engineId} title={project.name} project={project} sessions={sessions} />
      ))}
      {loose.length > 0 && <SessionGroup engineId={engineId} title={projects.length > 0 ? t("other_sessions") : undefined} project={undefined} sessions={loose} />}
    </>
  );
}

/** The px size of a project's icon in its group's header (the Mac's 22 pt, SessionListView). */
export const PROJECT_HEADER_ICON_SIZE = 22;

/** A group's header as the Mac's: the project's icon and its name in the headline style; a plain title otherwise. */
export function SessionGroupTitle({ engineId, project, title }: { engineId: EngineId; project: Project | undefined; title: string }) {
  return (
    <h3 className="koe-session-group-title">
      {project !== undefined && <ProjectBadge engineId={engineId} project={project} name={project.name} size={PROJECT_HEADER_ICON_SIZE} />}
      <span className="koe-session-group-name">{title}</span>
    </h3>
  );
}

function SessionGroup({ engineId, title, project, sessions }: { engineId: EngineId; title: string | undefined; project: Project | undefined; sessions: readonly Session[] }) {
  return (
    <div className="koe-session-group" role="group" aria-label={title} data-project-id={project?.id}>
      {title !== undefined && <SessionGroupTitle engineId={engineId} project={project} title={title} />}
      <ul className="koe-session-list">
        {sessions.map((session) => {
          const ref: SessionRef = { engineId, sessionId: session.id };
          return (
            <li key={session.id} className="koe-session-item">
              <ReplaceableView id="sidebar.sessionRow" props={{ ref }}>
                <SessionRow sessionRef={ref} />
              </ReplaceableView>
            </li>
          );
        })}
      </ul>
    </div>
  );
}

/**
 * The shell's minimal row, a `ListRow`: the project's badge, the session's name, whether it needs the user and whether it
 * runs, and the row's accessory slot. Selecting it selects its `SessionRef`: the same session id on another engine
 * is another row. `@koe/sessions` replaces it with the Mac's full row (`views`).
 */
export function SessionRow({ sessionRef }: { sessionRef: SessionRef }) {
  const app = useApp();
  const t = useText();
  const session = useSession(sessionRef);
  const engine = useEngine(sessionRef.engineId);
  const bell = useSessionBell([sessionRef]);
  const navigation = useNavigation();
  if (session === undefined) return null;
  const project: Project | undefined = session.projectId === undefined ? undefined : engine?.state.projects.get(session.projectId);
  const selected = !inSettings(navigation) && sameRef(navigation.selected, sessionRef);
  const running = isRunning(session);
  const offline = engine && explainsOffline(engine);
  const runText = engine && offline ? engineStatusLabel(engine, t) : t(running ? "process_state_running" : "process_state_stopped");
  return (
    <ListRow
      {...SIDEBAR_ROW}
      className="koe-session-row"
      data-ref={refKey(sessionRef)}
      data-strong={running || project?.mainSessionId === session.id ? "true" : undefined}
      selected={selected}
      onSelect={() => app.navigation.select(sessionRef)}
      leading={<ProjectBadge engineId={sessionRef.engineId} project={project} name={session.name} />}
      title={<span className="koe-session-name">{session.name}</span>}
      accessory={
        <>
          <Slot id="sidebar.sessionRowAccessory" ctx={{ ref: sessionRef }} />
          {bell && <SessionBell reason={bell} />}
          <StatusDot className="koe-session-run" tint={offline ? engine?.snapshot.presentation.state === "failed" ? "red" : "gray" : undefined} state={running ? "running" : "stopped"} label={runText} data-running={running ? "true" : "false"} title={runText} />
        </>
      }
    />
  );
}

/** The bell of a row that needs the user: the Mac's `bell.badge.fill` in an orange circle at 18 % (SessionRowView). */
export function SessionBell({ reason }: { reason: SessionBellReason }) {
  const label = useText()(BELL_TEXTS[reason]);
  return (
    <span className="koe-session-bell" role="img" aria-label={label} title={label}>
      <Icon name="bell.badge.fill" size={SESSION_BELL_ICON_SIZE} />
    </span>
  );
}

/** What the bell says. */
const BELL_TEXTS = { waiting: "attention_waiting", finished: "session_finished_while_away" } as const;

/** The px size of the bell's symbol (the Mac's `.caption`). */
const SESSION_BELL_ICON_SIZE = 10;
