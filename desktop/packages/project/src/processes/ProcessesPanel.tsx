/*
 * The processes dock: the Mac's `ProjectProcessesPanel`, docked in
 * the session between its content and the project bar (slot `session.dock`). Its top edge resizes it. Its first row
 * holds «Procesos», one tab per process (its dot, its name, its state as the tooltip), «Añadir proceso» and the
 * button that closes it. Under it, the selected process's column of actions and its output: the shared
 * `TerminalView` on slot `process` (`session_id` = the process's id). A tab's context menu has «Parar» and
 * «Reiniciar» while it is alive or «Arrancar» otherwise, «Abrir en el navegador» and «Abrir en la vista web» when it
 * has a URL (a remote engine's loopback page, only the second), «Editar» and «Eliminar». A process that never ran offers «Arrancar»; one that ended keeps its last
 * screen with no input (the engine closed it); a new run subscribes again and follows the screen after the
 * engine's separator.
 */
import { Button, type ContextMenuEntry, Icon, type IconName, IconButton, TabStrip, type TabStripItem, type TextKey, useOpenContextMenu } from "@koe/shell";
import { linkPlace } from "@koe/sessions";
import type { SessionRef } from "@koe/state";
import { useText } from "@koe/texts";
import type { ProjectProcess } from "@koecode/koewire";
import { Fragment, type KeyboardEvent as ReactKeyboardEvent, type MouseEvent as ReactMouseEvent, type RefObject, useEffect, useRef } from "react";
import { TerminalSlot } from "../terminals/TerminalFeed";
import { TerminalView } from "../terminals/TerminalView";
import { ProcessPhase, processPhase } from "./ProcessDraft";
import { DOCK_HEIGHT, dockHeight } from "./processDock";
import { ProcessStateDot, processStateView } from "./processState";
import { type ProcessAction } from "./processCalls";

/** What a process's menu and its action column can do; each one goes to the engine or opens something. */
export type ProcessMenuItem = ProcessAction | "open_url" | "open_webview" | "edit";

/**
 * The items of `process`'s menu, in the Mac's order; `webView` when a session of its project on `engineId` is on
 * screen and may publish a page. Its URL follows the session's links' rule (`linkPlace`): a remote engine's loopback
 * page has no «Abrir en el navegador» (only its Web tab reaches it), so without `webView` it offers neither.
 */
export function processMenuItems(process: ProjectProcess, o: { engineId: string; webView: boolean }): ProcessMenuItem[] {
  const items: ProcessMenuItem[] = ProcessPhase.isAlive(processPhase(process)) ? ["stop", "restart"] : ["start"];
  if (process.url !== undefined && process.url !== "") {
    if (linkPlace(o.engineId, process.url) !== "web_tab") items.push("open_url");
    if (o.webView) items.push("open_webview");
  }
  items.push("edit", "remove");
  return items;
}

const ITEM_TEXTS: Readonly<Record<ProcessMenuItem, TextKey>> = {
  stop: "process_stop",
  restart: "process_restart",
  start: "process_start",
  open_url: "process_open_url",
  open_webview: "process_open_webview",
  edit: "process_edit",
  remove: "delete",
};

/** The Mac's symbols of the action column (apple/Shared/Processes/ProjectProcessesPanel.swift); the web view's is the Web tab's. */
const ITEM_ICONS: Readonly<Record<ProcessMenuItem, IconName>> = {
  stop: "stop.fill",
  restart: "arrow.clockwise",
  start: "play.fill",
  open_url: "safari",
  open_webview: "globe",
  edit: "pencil",
  remove: "trash",
};

/** Whether `item` of `process` can be chosen now: an engine's action only while it is connected (opening the browser asks nothing of it, the Mac's `needsMac: false`), and none of stop / restart while it stops. */
function itemEnabled(item: ProcessMenuItem, process: ProjectProcess, enabled: boolean): boolean {
  if (!enabled && item !== "open_url") return false;
  return !(process.state === "stopping" && (item === "stop" || item === "restart"));
}

/** Which process of `processes` the dock shows: `selection` while it is there, else the first alive, else the first. */
export function shownProcess(processes: readonly ProjectProcess[], selection: string | null): ProjectProcess | undefined {
  return (
    processes.find((process) => process.id === selection) ??
    processes.find((process) => ProcessPhase.isAlive(processPhase(process))) ??
    processes[0]
  );
}

export interface ProcessesPanelProps {
  readonly engineId: string;
  readonly processes: readonly ProjectProcess[];
  readonly selected: ProjectProcess | undefined;
  /** False while the engine is not connected: nothing that asks it is offered. */
  readonly enabled: boolean;
  readonly webView: boolean;
  /** The session whose Web tab a loopback link of a remote engine's process output opens in (the one on screen). */
  readonly linkSession: SessionRef | null;
  /** The dock's height in px, between {@link DOCK_HEIGHT}'s limits. */
  readonly height: number;
  onHeight(height: number): void;
  onSelect(processId: string): void;
  onItem(item: ProcessMenuItem, process: ProjectProcess): void;
  onAdd(): void;
  onClose(): void;
}

/** The context menu of a process's tab: its actions, the editing ones after a separator (the Mac's). */
export function processMenuEntries(
  process: ProjectProcess,
  o: { engineId: string; webView: boolean; enabled: boolean; t: (key: TextKey) => string; onItem(item: ProcessMenuItem, process: ProjectProcess): void },
): ContextMenuEntry[] {
  return processMenuItems(process, { engineId: o.engineId, webView: o.webView }).flatMap((item): ContextMenuEntry[] => [
    ...(item === "edit" ? [{ kind: "separator" } as const] : []),
    {
      kind: "item",
      id: item,
      icon: ITEM_ICONS[item],
      text: o.t(ITEM_TEXTS[item]),
      destructive: item === "remove",
      enabled: itemEnabled(item, process, o.enabled),
      data: { "data-item": item },
      run: () => o.onItem(item, process),
    },
  ]);
}

export function ProcessesPanel(props: ProcessesPanelProps) {
  const { engineId, processes, selected, enabled, webView, linkSession, height, onHeight, onSelect, onItem, onAdd, onClose } = props;
  const t = useText();
  const dock = useRef<HTMLElement | null>(null);
  const openMenu = useOpenContextMenu();

  const tabs: TabStripItem[] = processes.map((process) => {
    const view = processStateView(process);
    return {
      id: process.id,
      label: process.name,
      tooltip: t(view.text, ...view.args),
      leading: <ProcessStateDot process={process} />,
      error: view.phase === "failed",
    };
  });

  return (
    <section ref={dock} className="koe-process-dock" aria-label={t("project_tab_processes")} style={{ height }}>
      <DockEdge dock={dock} height={height} onHeight={onHeight} />
      <div className="koe-process-dock-bar">
        <span className="koe-process-dock-title">
          <Icon name="play.rectangle" size={DOCK_TITLE_ICON_SIZE} />
          {t("project_tab_processes")}
        </span>
        <TabStrip
          size="small"
          className="koe-process-tabs"
          label={t("project_tab_processes")}
          items={tabs}
          selectedId={selected?.id}
          onSelect={onSelect}
          onContextMenu={(processId, point) => {
            const process = processes.find((candidate) => candidate.id === processId);
            if (process === undefined) return;
            onSelect(processId);
            openMenu(processMenuEntries(process, { engineId, webView, enabled, t, onItem }), point);
          }}
        />
        <IconButton icon="plus" size="sm" label={t("process_add")} data-action="add-process" disabled={!enabled} onClick={onAdd} />
        <span className="koe-process-dock-spacer" />
        <IconButton icon="chevron.down" size="sm" label={t("processes_close")} data-action="close-processes" onClick={onClose} />
      </div>
      <div className="koe-process-dock-main">
        {processes.length === 0 ? (
          <div className="koe-process-placeholder">
            <p className="koe-processes-empty">{t("processes_empty")}</p>
          </div>
        ) : selected === undefined ? (
          <div className="koe-process-placeholder">
            <p className="koe-processes-hint">{t("processes_select_hint")}</p>
          </div>
        ) : (
          <>
            <ProcessTools process={selected} items={processMenuItems(selected, { engineId, webView })} enabled={enabled} onItem={(item) => onItem(item, selected)} />
            {processPhase(selected) === "idle" ? (
              <div className="koe-process-placeholder">
                <Button icon="play.fill" data-action="start-selected" disabled={!enabled} onClick={() => onItem("start", selected)}>
                  {t("process_start")}
                </Button>
              </div>
            ) : (
              <div className="koe-process-output">
                <TerminalView
                  // Each run is another PTY: a new one subscribes again and gets the screen after the separator.
                  key={`${selected.id}/${selected.startedAt ?? 0}`}
                  engineId={engineId}
                  terminalKey={{ sessionId: selected.id, slot: TerminalSlot.PROCESS }}
                  linkSession={linkSession}
                />
              </div>
            )}
          </>
        )}
      </div>
    </section>
  );
}

/** The title's symbol, at the 11 px of its text. */
const DOCK_TITLE_ICON_SIZE = 12;

/** How far an arrow key moves the top edge, in px. */
const EDGE_STEP = 10;

/**
 * The most the window has for the dock: its height now plus what the session's content has above its minimum (the
 * stylesheet's `min-height` on the content while the dock is open). Unknown before layout.
 */
function roomFor(dock: HTMLElement): number | undefined {
  const content = dock.closest(".koe-slot")?.parentElement?.querySelector<HTMLElement>(":scope > .koe-panels");
  if (content === null || content === undefined) return undefined;
  const own = dock.getBoundingClientRect().height;
  const available = content.getBoundingClientRect().height;
  if (own === 0 && available === 0) return undefined;
  const minimum = Number.parseFloat(getComputedStyle(content).minHeight);
  return own + available - (Number.isFinite(minimum) ? minimum : 0);
}

/** The dock's height as drawn, which a short window may have made smaller than the one kept. */
function drawnHeight(dock: HTMLElement, kept: number): number {
  const drawn = dock.getBoundingClientRect().height;
  return drawn > 0 ? drawn : kept;
}

/**
 * The dock's top edge (apple/Shared/Processes/ProjectProcessesPanel.swift): dragged, it resizes the dock between
 * 120 and 700 px and never past what the window has; focused, the arrow keys move it.
 */
function DockEdge({ dock, height, onHeight }: { dock: RefObject<HTMLElement | null>; height: number; onHeight(height: number): void }) {
  const t = useText();
  const stopDrag = useRef<(() => void) | null>(null);
  useEffect(() => () => stopDrag.current?.(), []);

  const onMouseDown = (event: ReactMouseEvent) => {
    const element = dock.current;
    if (event.button !== 0 || element === null) return;
    event.preventDefault();
    stopDrag.current?.();
    const startY = event.clientY;
    const start = drawnHeight(element, height);
    const room = roomFor(element);
    const move = (e: MouseEvent) => onHeight(dockHeight(start, startY - e.clientY, room));
    const stop = () => {
      window.removeEventListener("mousemove", move);
      window.removeEventListener("mouseup", stop);
      stopDrag.current = null;
    };
    window.addEventListener("mousemove", move);
    window.addEventListener("mouseup", stop);
    stopDrag.current = stop;
  };

  const onKeyDown = (event: ReactKeyboardEvent) => {
    const element = dock.current;
    if (element === null) return;
    const start = drawnHeight(element, height);
    const room = roomFor(element);
    let delta: number;
    if (event.key === "ArrowUp") delta = EDGE_STEP;
    else if (event.key === "ArrowDown") delta = -EDGE_STEP;
    else if (event.key === "Home") delta = -DOCK_HEIGHT.max;
    else if (event.key === "End") delta = DOCK_HEIGHT.max;
    else return;
    event.preventDefault();
    onHeight(dockHeight(start, delta, room));
  };

  return (
    <div
      className="koe-process-dock-edge"
      role="separator"
      tabIndex={0}
      aria-orientation="horizontal"
      aria-label={t("processes_resize")}
      aria-valuenow={height}
      aria-valuemin={DOCK_HEIGHT.min}
      aria-valuemax={DOCK_HEIGHT.max}
      onMouseDown={onMouseDown}
      onKeyDown={onKeyDown}
    />
  );
}

interface ProcessToolsProps {
  readonly process: ProjectProcess;
  readonly items: readonly ProcessMenuItem[];
  readonly enabled: boolean;
  onItem(item: ProcessMenuItem): void;
}

/** The column of actions left of the output (apple/Shared/Processes/ProjectProcessesPanel.swift), with a short line before «Editar». */
function ProcessTools({ process, items, enabled, onItem }: ProcessToolsProps) {
  const t = useText();
  return (
    <div className="koe-process-tools" role="toolbar" aria-orientation="vertical" aria-label={t("process_actions")} data-process={process.id}>
      {items.map((item) => (
        <Fragment key={item}>
          {item === "edit" ? <span className="koe-process-tools-separator" role="separator" /> : null}
          <IconButton
            icon={ITEM_ICONS[item]}
            size="sm"
            className="koe-process-tool"
            label={t(ITEM_TEXTS[item])}
            data-item={item}
            disabled={!itemEnabled(item, process, enabled)}
            onClick={() => onItem(item)}
          />
        </Fragment>
      ))}
    </div>
  );
}
