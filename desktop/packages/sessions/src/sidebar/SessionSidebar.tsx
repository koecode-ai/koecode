/*
 * The sessions of each engine in the sidebar: its `sidebar.engineGroupBody` and
 * `sidebar.sessionRow`, which replace the shell's minimal ones. Everything is addressed by `SessionRef`: the same
 * session id on two engines is two rows, and an engine that drops only marks its own rows.
 */
import type { EngineId } from "@koe/koewire-client";
import {
  DragAndDrop,
  DragItem,
  type DropResult,
  DropZone,
  Icon,
  IconButton,
  KoeFootprintMark,
  ListRow,
  Menu,
  MenuItem,
  ProjectBadge,
  ReplaceableView,
  SIDEBAR_ROW,
  SessionBell,
  SessionGroupTitle,
  type SidebarListView,
  Slot,
  isContextMenuKey,
  inSettings,
  useApp,
  useAppContext,
  useCanCall,
  useEngine,
  useContextMenu,
  useNavigation,
  useSession,
  useSessionBell,
  useStateValue,
  userOrdersOf,
  viewOverride,
} from "@koe/shell";
import { type EngineState, type ListedGroup, type ProjectSessions, type SessionRef, SessionOrder, type ManualOrder, hasKoeFootprint, isRunning, movedOnto, refKey, sameRef, sessionRef as refOf } from "@koe/state";
import { useText, useTexts } from "@koe/texts";
import { type Project, RpcMethods, type Session } from "@koecode/koewire";
import { useCallback, useEffect, useRef, useState } from "react";
import { reorderProjects } from "../manage/reorder";
import { ProjectMenu, type ProjectMenuHandle } from "../manage/ProjectMenu";
import { SessionMenu, type SessionMenuHandle } from "../manage/SessionMenu";
import { SessionDot } from "../SessionDot";
import { type StatusColor, sessionStatus, statusText } from "../sessionStatus";
import "./sidebar.css";

/** A project of the projects list with all its sessions (its main one first, then the rest in the person's order). */
export type ProjectEntry = ProjectSessions;

/**
 * The projects list of an engine, the Mac's (apple/Shared/Views/SessionList.swift): every project in the
 * engine's order, also those without sessions, then the sessions outside any project (or of a project not known
 * yet). Koe (`role: orchestrator`) is in none: its band is apart (`sidebar.engineFooter`). With `user`, the
 * person's order: a projects' order still in flight and each project's saved sessions' order.
 */
export function projectList(state: EngineState, user?: ManualOrder): { projects: readonly ProjectEntry[]; loose: readonly Session[] } {
  const { projects, loose } = SessionOrder.of(state, user).listed("projects");
  return { projects, loose };
}

/** The Mac's urgency order of the status colours (apple/Shared/Models/AppState.swift: red > orange > purple > blue > green). */
const STATUS_URGENCY: readonly StatusColor[] = ["orange", "purple", "blue", "green"];

/**
 * A project's dot, the Mac's `SessionStatusAggregator`: the most urgent colour of its running sessions, grey when
 * none of them has a known colour; none (`undefined`) when no session runs.
 */
export function aggregateStatus(sessions: readonly Session[]): StatusColor | undefined {
  const colors = sessions.filter(isRunning).map((session) => sessionStatus(session).color);
  if (colors.length === 0) return undefined;
  return STATUS_URGENCY.find((color) => colors.includes(color)) ?? "gray";
}

/**
 * A session's folder as its row's second line (the Mac's `workingDirectory.tildeAbbreviatedPath`): the engine's
 * `path`, which comes with `~` for the home folder; a path relative to the project's root becomes the absolute one.
 */
export function sessionFolder(session: Session): string {
  const shown = session.path;
  if (shown.startsWith("~") || shown.startsWith("/") || /^[A-Za-z]:[\\/]/.test(shown)) return shown;
  return session.fullPath === "" ? shown : session.fullPath;
}

/** Engine `engineId`'s own order of the sidebar (`userOrdersOf`), drawn again when it changes. */
function useManualOrder(engineId: EngineId): ManualOrder {
  const orders = userOrdersOf(useAppContext());
  useStateValue(orders.state);
  return orders.orderOf(engineId);
}

/** The drop zone of engine `engineId`'s projects: one per engine, so a project never lands on another engine. */
const projectsZone = (engineId: EngineId) => `projects:${engineId}`;

/**
 * The body of engine `engineId`'s group in list `view`: the projects list (project
 * rows, then the loose sessions), or the active list; or, with `projectId`, inside that project. What it draws is
 * `SessionOrder.listed`, the same the sidebar reads to say «Sin sesiones» once for every engine: a list with nothing
 * says nothing here.
 */
export function EngineGroupBody({ engineId, view, projectId }: { engineId: EngineId; view: SidebarListView; projectId?: string | undefined }) {
  const context = useAppContext();
  const t = useText();
  const canCall = useCanCall();
  const engine = useEngine(engineId);
  const user = useManualOrder(engineId);
  if (engine === undefined) return null;
  if (projectId !== undefined) return <ProjectBody engineId={engineId} state={engine.state} projectId={projectId} user={user} />;
  const listed = SessionOrder.of(engine.state, user).listed(view === "active" ? "active" : "projects");
  if (view === "active") return <ActiveBody engineId={engineId} listed={listed} />;
  const { projects, loose } = listed;
  // Projects move only on a connected engine.
  const reorderable = engine.isConnected && canCall(engineId, RpcMethods.ProjectReorder.name);
  // A project dropped on another takes its place: the new order shows at once and goes to the engine.
  const drop = ({ item, zone, before }: DropResult) => {
    if (!reorderable || zone !== projectsZone(engineId) || before === null) return;
    const ids = projects.map((entry) => entry.project.id);
    const next = movedOnto(ids, item, before);
    if (next.every((id, index) => id === ids[index])) return;
    void reorderProjects(context, engineId, next, t("project_reorder_failed_title"));
  };
  return (
    <>
      {projects.length > 0 && (
        <DragAndDrop onDrop={drop}>
          <DropZone zone={projectsZone(engineId)} label={t("projects")}>
            <ul className="koe-session-list koe-project-list" data-list="projects" data-reorderable={reorderable ? "true" : undefined}>
              {projects.map(({ project, sessions }) => (
                <li key={project.id} className="koe-session-item">
                  <DragItem item={project.id} label={project.name} disabled={!reorderable} className="koe-sidebar-drag">
                    <ProjectRow engineId={engineId} project={project} sessions={sessions} />
                  </DragItem>
                </li>
              ))}
            </ul>
          </DropZone>
        </DragAndDrop>
      )}
      {loose.length > 0 && <SessionList engineId={engineId} sessions={loose} className="koe-loose-sessions" />}
    </>
  );
}

/** The px size of a project's picture in its row (the Mac's ProjectRowView: 24 pt). */
export const PROJECT_ROW_ICON_SIZE = 24;

/**
 * A project's row, the Mac's `ProjectRowView` (apple/Shared/Views/ProjectRowView.swift): its picture, or its
 * symbol, or its monogram (`ProjectBadge`); its name and «N sesiones»; the bell while the row of one of its sessions
 * has it; the dot of its running sessions; a chevron.
 * Pressing it, or Enter on it, goes into the project without starting any session. Its menu opens
 * with the right button (the system's) or the context-menu key and Shift+F10 (the same entries, at the row).
 */
export function ProjectRow({ engineId, project, sessions }: { engineId: EngineId; project: Project; sessions: readonly Session[] }) {
  const app = useApp();
  const t = useText();
  const engine = useEngine(engineId);
  const bell = useSessionBell(sessions.map((session) => refOf(engineId, session.id)));
  const [menuOpen, setMenuOpen] = useState(false);
  // While the menu's icon picker is open beside it, the row is marked as the one it changes.
  const [picking, setPicking] = useState(false);
  const row = useRef<HTMLDivElement>(null);
  const menuHandle = useRef<ProjectMenuHandle>(null);
  const contextMenu = useContextMenu(useCallback(() => menuHandle.current?.entries() ?? [], []));
  const count = sessions.length;
  return (
    <ListRow
      {...SIDEBAR_ROW}
      ref={row}
      className="koe-project-row"
      data-project-id={project.id}
      data-menu-target={picking ? "" : undefined}
      onSelect={() => app.navigation.enterProject(engineId, project.id)}
      onContextMenu={contextMenu.onContextMenu}
      onKeyDown={(event) => {
        if (isContextMenuKey(event)) {
          event.preventDefault();
          setMenuOpen(true);
        }
      }}
      leading={<ProjectBadge engineId={engineId} project={project} name={project.name} size={PROJECT_ROW_ICON_SIZE} />}
      title={<span className="koe-project-row-name">{project.name}</span>}
      subtitle={<span className="koe-project-count">{t("session_count", count)}</span>}
      accessory={
        <>
          <Slot id="sidebar.projectRowAccessory" ctx={{ engineId, projectId: project.id }} />
          <span className="koe-session-status">
            {bell && <SessionBell reason={bell} />}
            <SessionDot engine={engine} className="koe-project-dot" color={aggregateStatus(sessions)} />
          </span>
          <Icon name="chevron.right" size={PROJECT_ROW_CHEVRON_SIZE} className="koe-project-chevron" />
          <ProjectMenu engineId={engineId} project={project} sessions={sessions} open={menuOpen} onOpenChange={setMenuOpen} handle={menuHandle} row={row} onPicking={setPicking} />
        </>
      }
    />
  );
}

/** The px size of the project row's chevron (the Mac's `.caption`). */
const PROJECT_ROW_CHEVRON_SIZE = 10;

/** The drop zone of project `projectId`'s sessions: one per project, so a session never lands in another one. */
const sessionsZone = (engineId: EngineId, projectId: string) => `sessions:${engineId}/${projectId}`;

/**
 * Inside a project (apple/Shared/Views/SessionList.swift): its main session first, set apart, then the
 * others in the person's order, which they change by dragging; «Sin sesiones» when it has none.
 */
function ProjectBody({ engineId, state, projectId, user }: { engineId: EngineId; state: EngineState; projectId: string; user: ManualOrder }) {
  const app = useAppContext();
  const t = useText();
  const entry = projectList(state, user).projects.find((candidate) => candidate.project.id === projectId);
  const live = entry?.sessions.map((session) => session.id).join(" ");
  const current = state.sessionsCurrent;
  // A session deleted (or moved out) leaves the saved order, once the engine's list is known.
  useEffect(() => {
    if (!current || live === undefined) return;
    userOrdersOf(app).prune(engineId, projectId, new Set(live === "" ? [] : live.split(" ")));
  }, [app, engineId, projectId, live, current]);
  if (entry === undefined) return null;
  const main = entry.sessions.find((session) => session.id === entry.project.mainSessionId);
  const others = entry.sessions.filter((session) => session !== main);
  if (main === undefined && others.length === 0) return <p className="koe-empty">{t("no_sessions")}</p>;
  const zone = sessionsZone(engineId, projectId);
  const drop = ({ item, zone: dropped, before }: DropResult) => {
    if (dropped !== zone || before === null) return;
    const ids = others.map((session) => session.id);
    const next = movedOnto(ids, item, before);
    if (next.every((id, index) => id === ids[index])) return;
    userOrdersOf(app).saveSessions(engineId, projectId, next);
  };
  return (
    <div className="koe-session-group" role="group" aria-label={entry.project.name} data-project-id={projectId} data-list="project">
      {main !== undefined && <SessionList engineId={engineId} sessions={[main]} className="koe-project-main" />}
      {others.length > 0 && (
        <DragAndDrop onDrop={drop}>
          <DropZone zone={zone} label={entry.project.name}>
            <SessionList engineId={engineId} sessions={others} draggable />
          </DropZone>
        </DragAndDrop>
      )}
    </div>
  );
}

/** A list of session rows (each one replaceable as `sidebar.sessionRow`); with `draggable`, each one moves in its zone. */
function SessionList({ engineId, sessions, className, draggable = false }: { engineId: EngineId; sessions: readonly Session[]; className?: string; draggable?: boolean }) {
  return (
    <ul className={className === undefined ? "koe-session-list" : `koe-session-list ${className}`}>
      {sessions.map((session) => {
        const ref: SessionRef = { engineId, sessionId: session.id };
        const row = (
          <ReplaceableView id="sidebar.sessionRow" props={{ ref }}>
            <SessionRow sessionRef={ref} />
          </ReplaceableView>
        );
        return (
          <li key={session.id} className="koe-session-item">
            {draggable ? (
              <DragItem item={session.id} label={session.name} className="koe-sidebar-drag">
                {row}
              </DragItem>
            ) : (
              row
            )}
          </li>
        );
      })}
    </ul>
  );
}

/** A project of the active list: its main session (running or not), its other running ones, the rest for its menu. */
export interface ActiveProject {
  readonly project: Project;
  readonly main: Session | undefined;
  readonly running: readonly Session[];
  readonly inactive: readonly Session[];
}

/**
 * The active list of an engine, the Mac's (apple/Shared/Views/SessionList.swift), from what its group lists in
 * it (`SessionOrder.listed("active", …)`): each project with a running session, in the engine's order, with its main
 * session first (running or not) and its other running sessions; then the running sessions outside any project. Koe is
 * in none (its band is apart).
 */
export function activeGroups(listed: ListedGroup): { projects: ActiveProject[]; loose: readonly Session[] } {
  const projects: ActiveProject[] = [];
  for (const { project, sessions } of listed.projects) {
    const main = sessions.find((session) => session.id === project.mainSessionId);
    const others = sessions.filter((session) => session !== main);
    projects.push({ project, main, running: others.filter(isRunning), inactive: others.filter((session) => !isRunning(session)) });
  }
  return { projects, loose: listed.loose };
}

function ActiveBody({ engineId, listed }: { engineId: EngineId; listed: ListedGroup }) {
  const { projects, loose } = activeGroups(listed);
  if (projects.length === 0 && loose.length === 0) return null;
  const row = (session: Session, inactive?: readonly Session[]) => {
    const ref: SessionRef = { engineId, sessionId: session.id };
    return (
      <li key={session.id} className="koe-session-item">
        <SessionRow sessionRef={ref} inactive={inactive} />
      </li>
    );
  };
  return (
    <>
      {projects.map(({ project, main, running, inactive }) => (
        <div key={project.id} className="koe-session-group" role="group" aria-label={project.name} data-project-id={project.id} data-list="active">
          {/* The project's row is its main session; without one, a header with the project and its inactive sessions. */}
          {main === undefined && (
            <div className="koe-active-project-header">
              <SessionGroupTitle engineId={engineId} project={project} title={project.name} />
              <InactiveSessionsMenu engineId={engineId} sessions={inactive} />
            </div>
          )}
          <ul className="koe-session-list">
            {main !== undefined && row(main, inactive)}
            {running.map((session) => row(session))}
          </ul>
        </div>
      ))}
      {loose.length > 0 && (
        <div className="koe-session-group" role="group" data-list="active">
          <ul className="koe-session-list">{loose.map((session) => row(session))}</ul>
        </div>
      )}
    </>
  );
}

/**
 * The Mac's `InactiveSessionsMenu` (SessionList.swift): a small chevron with the project's sessions that do
 * not run; choosing one opens it (without starting it). Nothing when there are none.
 */
export function InactiveSessionsMenu({ engineId, sessions }: { engineId: EngineId; sessions: readonly Session[] }) {
  const app = useApp();
  const t = useText();
  const [open, setOpen] = useState(false);
  const button = useRef<HTMLButtonElement>(null);
  if (sessions.length === 0) return null;
  return (
    <span className="koe-inactive-sessions" onClick={(event) => event.stopPropagation()} onKeyDown={(event) => event.stopPropagation()}>
      <IconButton
        ref={button}
        icon="chevron.down"
        size="sm"
        className="koe-inactive-sessions-button"
        label={t("open_inactive_session")}
        aria-haspopup="menu"
        aria-expanded={open}
        onClick={() => setOpen(!open)}
      />
      <Menu open={open} onClose={() => setOpen(false)} anchor={button} label={t("open_inactive_session")}>
        {sessions.map((session) => (
          <MenuItem
            key={session.id}
            label={session.name}
            icon="terminal"
            data={{ "data-session-id": session.id }}
            onSelect={() => {
              setOpen(false);
              app.navigation.select({ engineId, sessionId: session.id });
            }}
          />
        ))}
      </Menu>
    </span>
  );
}

/**
 * How many characters of a second line stay at its end when it does not fit: the Mac truncates it in the middle
 * (`.truncationMode(.middle)`), so its start and its end both stay in sight.
 */
export const MIDDLE_TAIL = 8;

/**
 * A line truncated in the middle: its start shrinks with an ellipsis and its last {@link MIDDLE_TAIL} characters
 * stay. Its text is the whole line, also for assistive technology and the tooltip.
 */
export function MiddleTruncated({ text, className }: { text: string; className?: string }) {
  const cut = text.length > MIDDLE_TAIL * 2 ? text.length - MIDDLE_TAIL : text.length;
  return (
    <span className={className === undefined ? "koe-middle-truncated" : `koe-middle-truncated ${className}`} title={text}>
      <span className="koe-middle-truncated-head">{text.slice(0, cut)}</span>
      {cut < text.length && <span className="koe-middle-truncated-tail">{text.slice(cut)}</span>}
    </span>
  );
}

/**
 * A session's row, the shared `ListRow` as the Mac's `SessionRowView` (apple/Shared/Views/SessionRowView.swift):
 * a project's main session wears its project's icon and the headline weight, any other is semibold while it runs;
 * the second line is its folder, truncated in the middle, or while it is blocked «Bloqueada» and why; at the end, on one
 * line at the row's mid-height, Koe's paw print when Koe looks after the session (its footprint), then the Mac's
 * `SessionStatusIndicators`: its bell (`sessionBell`), then its dot, grey
 * while it does not run. The dot keeps to the edge, with or without the paw print, so the dots line up. Pressing
 * it, or Enter on it, selects its `SessionRef`, which opens its chat without starting it. While its engine is not
 * connected the row stays readable. No «…» button: its menu opens with the context menu.
 */
export function SessionRow({ sessionRef, inactive }: { sessionRef: SessionRef; inactive?: readonly Session[] | undefined }) {
  const app = useApp();
  const { t, language } = useTexts();
  const session = useSession(sessionRef);
  const engine = useEngine(sessionRef.engineId);
  const navigation = useNavigation();
  const bell = useSessionBell([sessionRef]);
  const [menuOpen, setMenuOpen] = useState(false);
  // The right button opens the context menu with the session menu's entries.
  const menuHandle = useRef<SessionMenuHandle>(null);
  const contextMenu = useContextMenu(useCallback(() => menuHandle.current?.entries() ?? [], []));
  if (session === undefined || engine === undefined) return null;
  const project = session.projectId === undefined ? undefined : engine.state.projects.get(session.projectId);
  const selected = !inSettings(navigation) && sameRef(navigation.selected, sessionRef);
  const available = engine.isConnected;
  const status = sessionStatus(session);
  const running = isRunning(session);
  const main = project !== undefined && project.mainSessionId === session.id;
  return (
    <ListRow
      {...SIDEBAR_ROW}
      className="koe-session-row"
      data-ref={refKey(sessionRef)}
      data-status={status.kind}
      data-main={main ? "true" : undefined}
      data-strong={main || running ? "true" : undefined}
      data-unavailable={available ? undefined : "true"}
      selected={selected}
      onSelect={() => app.navigation.select(sessionRef)}
      onContextMenu={contextMenu.onContextMenu}
      onKeyDown={(event) => {
        // The keyboard's way to the row's menu: the context-menu key, or Shift+F10.
        if (isContextMenuKey(event)) {
          event.preventDefault();
          setMenuOpen(true);
        }
      }}
      leading={main ? <ProjectBadge engineId={sessionRef.engineId} project={project} name={session.name} size={MAIN_SESSION_ICON_SIZE} /> : undefined}
      title={
        <span className="koe-session-title-line">
          <span className="koe-session-name">{session.name}</span>
        </span>
      }
      subtitle={
        status.block !== undefined ? (
          <span className="koe-session-block" data-block={status.block.reason ?? "blocked"}>
            {statusText(status, t, language)}
          </span>
        ) : (
          <MiddleTruncated className="koe-session-folder" text={sessionFolder(session)} />
        )
      }
      accessory={
        <>
          {inactive !== undefined && <InactiveSessionsMenu engineId={sessionRef.engineId} sessions={inactive} />}
          <Slot id="sidebar.sessionRowAccessory" ctx={{ ref: sessionRef }} />
          {/* The indicators on the right, on one line at the row's mid-height: Koe's paw print, the bell and the dot. */}
          <span className="koe-session-status-column">
            <span className="koe-session-footprint-slot">{hasKoeFootprint(session) && <KoeFootprintMark label={t("koe_footprint_mark")} size={16} />}</span>
            <span className="koe-session-status">
              {bell && <SessionBell reason={bell} />}
              <SessionDot engine={engine}
                className="koe-session-dot"
                color={status.color}
                title={available && running ? statusText(status, t, language) : undefined}
              />
            </span>
          </span>
          {/* Its dialogs are inside the row: a click in them is theirs, not the row's. */}
          <span className="koe-session-menu-frame" onClick={(event) => event.stopPropagation()}>
            <SessionMenu sessionRef={sessionRef} open={menuOpen} onOpenChange={setMenuOpen} handle={menuHandle} trigger={false} />
          </span>
        </>
      }
    />
  );
}

/** The px size of a main session's project icon (the Mac's `ProjectIconView(size: 20)`, MacSidebarView.swift). */
const MAIN_SESSION_ICON_SIZE = 20;

/** The overrides of the shell's sidebar views. */
export const sidebarViews = [
  viewOverride("sidebar.engineGroupBody", ({ engineId, view, projectId }) => <EngineGroupBody engineId={engineId} view={view} projectId={projectId} />),
  viewOverride("sidebar.sessionRow", ({ ref }) => <SessionRow sessionRef={ref} />),
];
