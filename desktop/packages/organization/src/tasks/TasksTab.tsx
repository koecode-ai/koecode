import {
  Button,
  Dialog,
  DragAndDrop,
  DragItem,
  type DropResult,
  DropZone,
  Icon,
  IconButton,
  type IconName,
  Menu,
  type ContextMenuEntry,
  type MenuAnchor,
  contextMenuItems,
  Notice,
  Pill,
  Popover,
  ScreenHeader,
  Segmented,
  Select,
  Spinner,
  TextArea,
  TextField,
  type Tint,
  tintValue,
  useAppContext,
  useContextMenu,
  useEngine,
  useDropZone,
  useStateValue,
} from "@koe/shell";
import { type ActionProblem, type SessionRef, refKey } from "@koe/state";
import { type Translate, useText, useTexts } from "@koe/texts";
import type { Task, TaskPriority } from "@koecode/koewire";
import { type KeyboardEvent, type MouseEvent, type RefCallback, type RefObject, useCallback, useEffect, useLayoutEffect, useMemo, useRef, useState } from "react";
import { TASKS_GUIDE_PAGE } from "../common/guidePages";
import { problemText } from "../common/problems";
import { useNarrow } from "../common/useNarrow";
import { areaColor } from "./areaColor";
import { AreaFilter, sameArea } from "./AreaFilter";
import { COLUMN_TITLES, TASK_COLUMNS, type TaskBoard, TaskColumn } from "./TaskBoard";
import { hasNotes } from "./TaskList";
import { TasksModel } from "./TasksModel";
import "../common/organization.css";
import "./tasks.css";

/** Below this width the board shows one column at a time, with a selector. */
export const NARROW_BOARD_PX = 640;

/**
 * The narrow selector's segments are drop zones of their own, apart from the column on screen (which has the same
 * column): their zone ids carry this prefix.
 */
const PICKER_ZONE = "picker:";

const PRIORITIES: readonly TaskPriority[] = ["high", "medium", "none"];

/**
 * The Tareas tab of a session (the Mac's `TaskBoardView`): the board of
 * its project with the area filter, opened on the session's area, or the session's own board without a
 * project. Every change goes to the engine and shows with its event.
 */
export function TasksTab({ sessionRef }: { sessionRef: SessionRef }) {
  const app = useAppContext();
  const [model, setModel] = useState<TasksModel | null>(null);
  const key = refKey(sessionRef);
  useEffect(() => {
    const created = new TasksModel(app.client, app.dispatcher, sessionRef);
    setModel(created);
    return () => created.dispose();
    // `key` stands for `sessionRef`.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [app, key]);
  const connected = useEngine(sessionRef.engineId)?.snapshot.presentation.state === "connected";
  return model === null ? null : <Board model={model} connected={connected} />;
}

/** Each column's symbol and colour (the Mac's `TaskStatus.icon` and `.color`, apple/Shared/Tasks/Models/TaskItem.swift). */
const COLUMN_SYMBOLS: Readonly<Record<TaskColumn, { readonly icon: IconName; readonly tint: Tint }>> = {
  pending: { icon: "circle", tint: "var(--koe-text-secondary)" },
  in_progress: { icon: "circle.lefthalf.filled", tint: "purple" },
  done: { icon: "checkmark.circle.fill", tint: "green" },
};

/** The px size of a column header's symbol (the Mac's `.caption` symbol). */
const COLUMN_ICON_SIZE = 12;

/** The px size of the card's notes sign and of the quick-add `plus` (the Mac's `.caption2` and `.caption` symbols). */
const SMALL_ICON_SIZE = 11;

/** `connected`: without its engine the board shows the last it had, readable and without actions. */
function Board({ model, connected }: { model: TasksModel; connected: boolean }) {
  const t = useText();
  const board = useStateValue(model.board);
  const problem = useStateValue(model.problem);
  const failed = useStateValue(model.loadFailed);
  const detail = useStateValue(model.detail);
  const [naming, setNaming] = useState<Task | null>(null);
  const root = useRef<HTMLDivElement>(null);
  const narrow = useNarrow(root, NARROW_BOARD_PX);

  const taskOf = (id: string) => TASK_COLUMNS.flatMap((c) => board.columns[c]).find((item) => item.id === id);
  // A card dropped on a column (or a selector's segment) goes there; in Pendiente, dropped on another card, right
  // above it (apple/Shared/Tasks/Views/TaskBoardView.swift). On its own column, outside a card, nothing.
  const drop = ({ item, zone, before }: DropResult) => {
    const task = taskOf(item);
    if (task === undefined || !board.canEdit) return;
    const column = (zone.startsWith(PICKER_ZONE) ? zone.slice(PICKER_ZONE.length) : zone) as TaskColumn;
    if (!TASK_COLUMNS.includes(column)) return;
    if (TaskColumn.of(task.status) !== column) void model.move(task, column);
    else if (column === "pending" && before !== null && before !== item && !zone.startsWith(PICKER_ZONE)) void model.reorder(item, before);
  };
  // What follows the pointer: the card's face, the original stays dimmed in its column.
  const overlay = (id: string) => {
    const task = taskOf(id);
    return task === undefined ? null : <CardFace task={task} />;
  };

  return (
    <div ref={root} className="koe-tasks" data-scope={board.scope?.scope} data-editable={board.canEdit} data-layout={narrow ? "narrow" : "wide"} data-offline={connected ? undefined : "true"}>
      <ScreenHeader icon="checklist" title={t("tasks")} subtitle={t("tasks_subtitle")} guidePage={TASKS_GUIDE_PAGE} />
      {board.hasAreas && <AreaFilterBar board={board} onSelect={(filter) => model.selectFilter(filter)} />}
      <DataStatusBanner connected={connected} problem={problem} onDismiss={() => model.dismissProblem()} />
      {!board.loaded ? (
        <div className="koe-tasks-state">
          {failed ? (
            <>
              <span>{t("tasks_load_failed")}</span>
              <Button size="sm" onClick={() => model.retryLoad()}>
                {t("retry")}
              </Button>
            </>
          ) : (
            <>
              <Spinner />
              <span>{t("loading")}</span>
            </>
          )}
        </div>
      ) : (
        <DragAndDrop onDrop={drop} overlay={overlay}>
          {narrow ? (
            <>
              <ColumnPicker board={board} onSelect={(column) => model.selectColumn(column)} />
              <div className="koe-task-columns" data-layout="narrow">
                <Column column={board.column} board={board} model={model} narrow onNewArea={setNaming} />
              </div>
            </>
          ) : (
            <div className="koe-task-columns">
              {TASK_COLUMNS.map((column) => (
                <Column key={column} column={column} board={board} model={model} narrow={false} onNewArea={setNaming} />
              ))}
            </div>
          )}
        </DragAndDrop>
      )}
      {detail !== undefined && <TaskDetail key={detail.id} task={detail} board={board} model={model} root={root} sheet={narrow} />}
      {naming !== null && (
        <NewAreaDialog
          onCancel={() => setNaming(null)}
          onCreate={(typed) => {
            const area = model.resolveArea(typed);
            if (area !== undefined) model.setArea(naming, area);
            setNaming(null);
          }}
        />
      )}
    </div>
  );
}

/** Todas · General · each area (the Mac's `TaskAreaFilterBar`). */
/**
 * The strip above the board while its data is not to be trusted (the Mac's `EngineDataStatusBanner`): the engine is
 * not connected, so what shows is the last the board had and may not be up to date; and a write the engine did not
 * take, with its reason, until it is closed or another write is done (the card or the field is back as the engine has
 * it). Nothing when all is well.
 */
function DataStatusBanner({ connected, problem, onDismiss }: { connected: boolean; problem: ActionProblem | null; onDismiss: () => void }) {
  const t = useText();
  const texts = useTexts();
  return (
    <>
      {connected ? null : (
        <Notice tone="warning" role="note" data-data-status="offline" title={t("engine_data_offline")}>
          {t("engine_data_stale")}
        </Notice>
      )}
      {problem === null ? null : (
        <Notice
          tone="error"
          role="alert"
          data-problem=""
          actions={
            <Button variant="link" size="sm" onClick={onDismiss}>
              {t("close")}
            </Button>
          }
        >
          <span data-problem-text="">{t("engine_data_write_failed", problemText(texts, problem))}</span>
        </Notice>
      )}
    </>
  );
}

function AreaFilterBar({ board, onSelect }: { board: TaskBoard; onSelect: (filter: AreaFilter) => void }) {
  const t = useText();
  const chip = (filter: AreaFilter, title: string, color: Tint | undefined) => {
    const selected = AreaFilter.same(board.filter, filter);
    return (
      <button
        key={filter.kind === "area" ? `area:${filter.name.toLowerCase()}` : filter.kind}
        type="button"
        className="koe-area-filter-chip"
        aria-pressed={selected}
        data-filter={filter.kind}
        style={color === undefined ? undefined : { ["--koe-area-color" as string]: tintValue(color) }}
        onClick={() => onSelect(filter)}
      >
        {title}
      </button>
    );
  };
  return (
    <div className="koe-area-filter" role="group" aria-label={t("task_board_area")}>
      {chip(AreaFilter.all, t("task_board_filter_all"), undefined)}
      {chip(AreaFilter.general, t("task_board_filter_general"), undefined)}
      {board.areas.map((area) => chip(AreaFilter.area(area), area, areaColor(area)))}
    </div>
  );
}

/**
 * The narrow board's selector (apple/Shared/Tasks/Views/TaskBoardView.swift): each column with its count, in
 * the column's colour while selected; a card dropped on a segment goes to that column.
 */
function ColumnPicker({ board, onSelect }: { board: TaskBoard; onSelect: (column: TaskColumn) => void }) {
  const t = useText();
  const counts = board.counts;
  // One drop zone per segment; the columns are fixed, so the hooks run in the same order every time.
  const zones: Record<TaskColumn, ReturnType<typeof useDropZone>> = {
    pending: useDropZone(`${PICKER_ZONE}pending`, t(COLUMN_TITLES.pending)),
    in_progress: useDropZone(`${PICKER_ZONE}in_progress`, t(COLUMN_TITLES.in_progress)),
    done: useDropZone(`${PICKER_ZONE}done`, t(COLUMN_TITLES.done)),
  };
  return (
    <Segmented
      className="koe-task-columns-picker"
      aria-label={t("task_board_columns")}
      value={board.column}
      onChange={onSelect}
      items={TASK_COLUMNS.map((column) => ({
        value: column,
        label: t(COLUMN_TITLES[column]),
        count: counts[column],
        countTint: board.column === column ? COLUMN_SYMBOLS[column].tint : undefined,
        attributes: {
          ref: zones[column].ref,
          "data-column": column,
          "data-targeted": zones[column].over,
        },
      }))}
    />
  );
}

function Column(props: {
  column: TaskColumn;
  board: TaskBoard;
  model: TasksModel;
  narrow: boolean;
  onNewArea: (task: Task) => void;
}) {
  const { column, board, model, narrow, onNewArea } = props;
  const t = useText();
  const tasks = board.columns[column];
  const title = t(COLUMN_TITLES[column]);
  const symbol = COLUMN_SYMBOLS[column];
  const loadingMore = useStateValue(model.loadingMore);
  return (
    <DropZone zone={column} label={title} className="koe-task-column" data-column={column} role="region" aria-label={title}>
      {!narrow && (
        <header className="koe-task-column-header">
          <span className="koe-task-column-symbol" style={{ color: tintValue(symbol.tint) }}>
            <Icon name={symbol.icon} size={COLUMN_ICON_SIZE} />
          </span>
          <span className="koe-task-column-title">{title}</span>
          <span className="koe-task-column-count">{board.counts[column]}</span>
        </header>
      )}
      <ol className="koe-task-list">
        {tasks.map((task) => (
          <li key={task.id}>
            <TaskCard task={task} board={board} model={model} onNewArea={onNewArea} />
          </li>
        ))}
        {column === "done" && board.moreFinished > 0 && (
          <li className="koe-task-more">
            {loadingMore ? (
              <Spinner />
            ) : (
              <Button variant="link" size="sm" data-action="show-more" disabled={!board.canEdit} onClick={() => void model.showMore()}>
                {t("task_board_show_more")}
              </Button>
            )}
          </li>
        )}
      </ol>
      {column === "pending" && board.canEdit && <AddField model={model} />}
    </DropZone>
  );
}

/**
 * A task on the board (apple/Shared/Tasks/Views/TaskCardView.swift): priority, title, the resolution's start in
 * «Finalizado», area chip, notes sign, and its menu. It is dragged with the pointer (the shared
 * dnd-kit piece, not HTML5 drag, which the app's window does not deliver) to another column, or, in Pendiente, onto
 * another card to go right above it. A click anywhere on it but its buttons opens the detail (TaskCardView.swift);
 * the title is the button that opens it from the keyboard. It takes the focus back when the detail closes.
 */
function TaskCard({ task, board, model, onNewArea }: { task: Task; board: TaskBoard; model: TasksModel; onNewArea: (task: Task) => void }) {
  const t = useText();
  const column = TaskColumn.of(task.status);
  const area = task.area !== undefined && task.area.trim() !== "" && AreaFilter.showsChip(board.filter, task.area) ? task.area : undefined;
  const notes = hasNotes(task);
  const resolution = column === "done" ? (task.resolution ?? task.resolutionExcerpt)?.trim() : undefined;
  const menuButton = useRef<HTMLButtonElement>(null);
  const [menu, setMenu] = useState<MenuAnchor | null>(null);

  const openMenu = (event: MouseEvent, anchor: MenuAnchor) => {
    if (!board.canEdit) return;
    event.preventDefault();
    event.stopPropagation();
    setMenu(anchor);
  };
  // The right button and the keyboard open the context menu, with the same entries as the «…» button's.
  const contextMenu = useContextMenu(() => (board.canEdit ? taskMenuEntries(t, { task, board, model, onNewArea: () => onNewArea(task) }) : []));
  // A click that fell on one of its buttons (or in its menu, rendered inside it) is theirs.
  const openDetail = (event: MouseEvent<HTMLElement>) => {
    const target = event.target instanceof Element ? event.target : null;
    if (target === null || !event.currentTarget.contains(target)) return;
    if (target.closest("button, a, input, textarea, [role='menu'], [role='menuitem']") !== null) return;
    model.open(task);
  };

  return (
    <DragItem
      item={task.id}
      label={task.title}
      disabled={!board.canEdit}
      role="article"
      className="koe-task-card"
      data-task-id={task.id}
      data-column={column}
      tabIndex={-1}
      onClick={openDetail}
      onContextMenu={contextMenu.onContextMenu}
    >
      <div className="koe-task-card-title-row">
        <PriorityMark priority={task.priority} />
        <button type="button" className="koe-task-title" onClick={() => model.open(task)}>
          {task.title}
        </button>
        {board.canEdit && (
          <IconButton
            ref={menuButton}
            icon="ellipsis"
            size="sm"
            label={t("task_board_task_menu")}
            data-action="task-menu"
            aria-haspopup="menu"
            aria-expanded={menu !== null}
            onClick={(event) => openMenu(event, menuButton)}
          />
        )}
      </div>
      {resolution !== undefined && resolution !== "" && <p className="koe-task-resolution">{resolution}</p>}
      {(area !== undefined || notes) && (
        <div className="koe-task-card-footer">
          {area !== undefined && (
            <Pill tint={areaColor(area)} data-area-chip="">
              {area}
            </Pill>
          )}
          {notes && (
            <span className="koe-task-notes" role="img" title={t("task_board_has_notes")} aria-label={t("task_board_has_notes")}>
              <Icon name="note.text" size={SMALL_ICON_SIZE} />
            </span>
          )}
        </div>
      )}
      {menu !== null && <TaskMenu task={task} board={board} model={model} anchor={menu} onClose={() => setMenu(null)} onNewArea={() => onNewArea(task)} />}
    </DragItem>
  );
}

/** The card as it follows the pointer during a drag: its priority and title, at the dragged card's size. */
function CardFace({ task }: { task: Task }) {
  return (
    <div className="koe-task-card" data-column={TaskColumn.of(task.status)} data-drag-face="">
      <div className="koe-task-card-title-row">
        <PriorityMark priority={task.priority} />
        <span className="koe-task-title">{task.title}</span>
      </div>
    </div>
  );
}

/**
 * The card's menu (apple/Shared/Tasks/Views/TaskCardView.swift): the columns to move to, the priorities, the
 * areas and «Eliminar tarea». The shared menu has no submenus, so the Mac's three submenus are three groups between
 * separators; the current column, priority and area carry the checkmark.
 */
function taskMenuEntries(t: ReturnType<typeof useText>, o: { task: Task; board: TaskBoard; model: TasksModel; onNewArea: () => void }): ContextMenuEntry[] {
  const { task, board, model, onNewArea } = o;
  const column = TaskColumn.of(task.status);
  const current = task.area?.trim() === "" ? undefined : task.area;
  const entries: ContextMenuEntry[] = TASK_COLUMNS.map((to) => ({
    kind: "item",
    id: `move:${to}`,
    text: t(COLUMN_TITLES[to]),
    icon: "arrow.right.square",
    ...(to === column ? { checked: true, enabled: false } : {}),
    data: { "data-group": "move", "data-value": to },
    run: () => void model.move(task, to),
  }));
  entries.push({ kind: "separator" });
  for (const priority of PRIORITIES) {
    entries.push({
      kind: "item",
      id: `priority:${priority}`,
      text: priorityLabel(t, priority),
      icon: priority === "none" ? "flag.slash" : "flag.fill",
      checked: task.priority === priority,
      data: { "data-group": "priority", "data-value": priority },
      run: () => model.setPriority(task, priority),
    });
  }
  if (board.hasAreas) {
    entries.push({ kind: "separator" });
    entries.push({ kind: "item", id: "area:", text: t("task_board_no_area"), icon: "tag", checked: current === undefined, data: { "data-group": "area" }, run: () => model.setArea(task, undefined) });
    for (const area of board.areas) {
      entries.push({
        kind: "item",
        id: `area:${area}`,
        text: area,
        icon: "tag",
        checked: current !== undefined && sameArea(current, area),
        data: { "data-group": "area", "data-value": area },
        run: () => model.setArea(task, area),
      });
    }
    entries.push({ kind: "item", id: "new-area", text: t("task_board_new_area"), icon: "plus", data: { "data-action": "new-area" }, run: onNewArea });
  }
  entries.push({ kind: "separator" });
  entries.push({ kind: "item", id: "delete", text: t("tasks_delete_task"), icon: "trash", destructive: true, data: { "data-action": "delete" }, run: () => void model.delete(task) });
  return entries;
}

/** The card's «…» menu: the same entries as its context menu, as a web menu. */
function TaskMenu(props: { task: Task; board: TaskBoard; model: TasksModel; anchor: MenuAnchor; onClose: () => void; onNewArea: () => void }) {
  const { task, anchor, onClose } = props;
  const t = useText();
  return (
    <Menu open onClose={onClose} anchor={anchor} label={task.title} data-menu="task">
      {contextMenuItems(taskMenuEntries(t, props))}
    </Menu>
  );
}

/** The detail's width at 1×, as the Mac's popover (apple/Shared/Tasks/Views/TaskCardView.swift). */
const DETAIL_WIDTH = 380;

/** The lines the detail's title grows to before it scrolls (TaskCardView.swift, `.lineLimit(1...4)`). */
const DETAIL_TITLE_LINES = 4;

/**
 * The height the notes and the resolution grow to before they scroll, at 1× (TaskCardView.swift,
 * `.frame(minHeight:, maxHeight: 200)`); their minimum heights (80 and 60) are in tasks.css.
 */
const DETAIL_FIELD_MOST = 200;

/**
 * Sizes a text field to its text, from its CSS minimum height up to `most`, past which it scrolls inside. The height
 * goes back to `auto` first so the field also shrinks when text goes; `scrollHeight` holds the padding but not the
 * border, which the border box adds.
 */
function fitToText(field: HTMLTextAreaElement | null, most: (field: HTMLTextAreaElement) => number): void {
  if (field === null) return;
  field.style.height = "auto";
  const style = getComputedStyle(field);
  const border = Number.parseFloat(style.borderTopWidth) + Number.parseFloat(style.borderBottomWidth);
  const height = field.scrollHeight + (Number.isFinite(border) ? border : 0);
  field.style.height = `${Math.min(height, most(field))}px`;
}

/** The title's limit: 4 of its lines. */
function titleMost(field: HTMLTextAreaElement): number {
  const lineHeight = Number.parseFloat(getComputedStyle(field).lineHeight);
  return Number.isFinite(lineHeight) ? lineHeight * DETAIL_TITLE_LINES : Number.POSITIVE_INFINITY;
}

/** The notes' and the resolution's limit. */
const fieldMost = () => DETAIL_FIELD_MOST;

/**
 * A ref for a text field that keeps it the size of `value` (`fitToText`): when the field appears, which in the popover
 * comes after the detail's first layout, and on each change of its text.
 */
function useFitToText(value: string, most: (field: HTMLTextAreaElement) => number): RefCallback<HTMLTextAreaElement> {
  const field = useRef<HTMLTextAreaElement | null>(null);
  useLayoutEffect(() => fitToText(field.current, most), [value, most]);
  return useCallback(
    (element: HTMLTextAreaElement | null) => {
      field.current = element;
      fitToText(element, most);
    },
    [most],
  );
}

/** Each priority's colour in the detail's menu (the card's P1 red and P2 orange). */
function priorityTint(priority: TaskPriority): Tint {
  return priority === "high" ? "red" : priority === "medium" ? "orange" : "var(--koe-text-secondary)";
}

/**
 * The card a task's detail hangs from, looked up when the popover reads it: a card that moves to another column is
 * a new element, so the reference is made again for each column (`useMemo` below) and the popover follows it.
 */
function cardOf(root: RefObject<HTMLElement | null>, id: string): { readonly current: HTMLElement | null } {
  return {
    get current() {
      return root.current?.querySelector<HTMLElement>(`.koe-task-card[data-task-id="${CSS.escape(id)}"]`) ?? null;
    },
  };
}

/**
 * Everything editable of a task (apple/Shared/Tasks/Views/TaskCardView.swift), in a popover beside its card
 * (`arrowEdge: .trailing`): 380 wide with 16 of padding, as tall as its content and never taller than the
 * window, scrolling inside. In the Mac's order: the title (up to 4 lines), the column, priority and area pop-up
 * buttons with their symbol inside, the notes, the resolution when the task is finished or has one, and
 * the quiet «Eliminar tarea» in the last row. There is no close button: Escape and a
 * press outside close it, and closing saves the texts (`onDisappear(perform: commit)`); the focus goes back to the
 * card. Each change goes in a `task.update` with only what changed; the texts when a field is left or the detail
 * closes, the menus at once. Without its engine it is read only, without delete.
 *
 * `sheet`: the narrow board shows it as a sheet instead (the Mac's rule for compact width, TaskCardView.swift),
 * the shared Dialog with the same content, 380 wide and as tall as its content; Escape and a press outside close it
 * and save, as the popover.
 */
function TaskDetail(props: { task: Task; board: TaskBoard; model: TasksModel; root: RefObject<HTMLElement | null>; sheet: boolean }) {
  const { task, board, model, root, sheet } = props;
  const t = useText();
  const { whole, failed } = useStateValue(model.opened);
  const [title, setTitle] = useState(task.title);
  const [notes, setNotes] = useState(whole?.notes ?? "");
  const [resolution, setResolution] = useState(whole?.resolution ?? "");
  // The texts the list left out, when they arrive.
  const loaded = whole !== null;
  useEffect(() => {
    if (!loaded) return;
    setNotes(model.opened.value.whole?.notes ?? "");
    setResolution(model.opened.value.whole?.resolution ?? "");
  }, [loaded, model]);
  const [naming, setNaming] = useState<string | null>(null);
  // The title grows with its text up to 4 lines, the notes and the resolution up to 200 px; then they scroll.
  const titleField = useFitToText(title, titleMost);
  const notesField = useFitToText(notes, fieldMost);
  const resolutionField = useFitToText(resolution, fieldMost);
  const column = TaskColumn.of(task.status);
  // `column` makes a new reference when the card moves, so the popover looks its element up again.
  // eslint-disable-next-line react-hooks/exhaustive-deps
  const anchor = useMemo(() => cardOf(root, task.id), [root, task.id, column]);
  // Once closed, nothing more is saved: the focus going back to the card blurs the field being edited after the
  // closing has already saved it.
  const closed = useRef(false);
  // The task as the list has it now, for the fields to go back to when the engine does not take a change.
  const latest = useRef(task);
  latest.current = task;
  const commit = () => {
    if (closed.current) return;
    void model.save(task, { title, notes, resolution }).then((result) => {
      if (result === null || result.kind === "done" || closed.current) return;
      setTitle(latest.current.title);
      setNotes(model.opened.value.whole?.notes ?? "");
      setResolution(model.opened.value.whole?.resolution ?? "");
    });
  };
  const close = () => {
    commit();
    closed.current = true;
    model.closeDetail();
  };
  const current = task.area === undefined || task.area.trim() === "" ? undefined : task.area;
  const areas = current === undefined || board.areas.some((area) => sameArea(area, current)) ? board.areas : [...board.areas, current];
  const areaValue = current === undefined ? "" : (areas.find((area) => sameArea(area, current)) ?? current);
  const showsResolution = column === "done" || resolution.trim() !== "";
  const editable = board.canEdit;
  const priority = PRIORITIES.includes(task.priority) ? task.priority : "none";
  const symbol = COLUMN_SYMBOLS[column];

  // Its card left the board (another filter, a move another client made out of sight): it closes, saving, rather
  // than float over a gap. The sheet hangs from no card: it stays while its task is on the board, also in a column
  // the narrow board does not show.
  useLayoutEffect(() => {
    const gone = sheet ? !TASK_COLUMNS.some((other) => board.columns[other].some((item) => item.id === task.id)) : anchor.current === null;
    if (gone) close();
  });

  const onAreaName = (event: KeyboardEvent<HTMLInputElement>) => {
    if (event.key === "Escape") {
      event.stopPropagation();
      setNaming(null);
      return;
    }
    if (event.key !== "Enter" || event.nativeEvent.isComposing) return;
    event.preventDefault();
    const area = model.resolveArea(naming ?? "");
    if (area !== undefined) model.setArea(task, area);
    setNaming(null);
  };

  const content = (
    <>
      <textarea
        ref={titleField}
        className="koe-task-detail-title"
        rows={1}
        value={title}
        readOnly={!editable}
        placeholder={t("task_board_title_placeholder")}
        aria-label={t("task_board_title_placeholder")}
        onChange={(event) => setTitle(event.target.value)}
        onBlur={commit}
        onKeyDown={(event) => {
          // Return saves, as the Mac's `onSubmit`; the title is one paragraph.
          if (event.key !== "Enter" || event.nativeEvent.isComposing) return;
          event.preventDefault();
          commit();
        }}
      />
      <div className="koe-task-detail-menus">
        <Select
          size="sm"
          icon={symbol.icon}
          iconColor={tintValue(symbol.tint)}
          aria-label={t("task_board_move_to")}
          title={t("task_board_move_to")}
          value={column}
          disabled={!editable}
          options={TASK_COLUMNS.map((to) => ({ value: to, label: t(COLUMN_TITLES[to]) }))}
          onChange={(to) => void model.move(task, to)}
        />
        <Select
          size="sm"
          icon={priority === "none" ? "flag.slash" : "flag.fill"}
          iconColor={tintValue(priorityTint(priority))}
          aria-label={t("tasks_priority")}
          title={t("tasks_priority")}
          value={priority}
          disabled={!editable}
          options={PRIORITIES.map((value) => ({ value, label: priorityLabel(t, value) }))}
          onChange={(value) => model.setPriority(task, value)}
        />
        {board.hasAreas && (
          <Select
            size="sm"
            icon="tag"
            aria-label={t("task_board_area")}
            title={t("task_board_area")}
            value={naming === null ? areaValue : NEW_AREA}
            disabled={!editable}
            options={[
              { value: "", label: t("task_board_no_area") },
              ...areas.map((area) => ({ value: area, label: area })),
              { value: NEW_AREA, label: t("task_board_new_area") },
            ]}
            onChange={(value) => {
              if (value === NEW_AREA) setNaming("");
              else model.setArea(task, value === "" ? undefined : value);
            }}
          />
        )}
      </div>
      {naming !== null && (
        // The new area's name: Return sets it (with the spelling the project has), Escape leaves it.
        // eslint-disable-next-line jsx-a11y/no-autofocus
        <TextField autoFocus value={naming} placeholder={t("task_board_new_area_placeholder")} aria-label={t("task_board_new_area_placeholder")} onChange={setNaming} onKeyDown={onAreaName} />
      )}
      {!loaded && (
        <div className="koe-tasks-state" data-task-texts={failed ? "failed" : "loading"}>
          {failed ? (
            <>
              <span>{t("task_board_texts_failed")}</span>
              <Button size="sm" onClick={() => void model.loadOpened()}>
                {t("retry")}
              </Button>
            </>
          ) : (
            <Spinner />
          )}
        </div>
      )}
      {loaded && (
        <label className="koe-task-detail-field" data-field="notes">
          <span>{t("task_board_notes")}</span>
          <TextArea ref={notesField} value={notes} readOnly={!editable} rows={1} onChange={setNotes} onBlur={commit} />
        </label>
      )}
      {loaded && showsResolution && (
        <label className="koe-task-detail-field" data-field="resolution" data-column={column}>
          <span>{t("tasks_resolution")}</span>
          <TextArea ref={resolutionField} value={resolution} readOnly={!editable} rows={1} onChange={setResolution} onBlur={commit} />
        </label>
      )}
      {editable && (
        <div className="koe-task-detail-actions">
          <span className="koe-tasks-spacer" />
          <Button icon="trash" data-action="delete" className="koe-task-detail-delete" onClick={() => model.delete(task)}>
            {t("tasks_delete_task")}
          </Button>
        </div>
      )}
    </>
  );

  return sheet ? (
    <Dialog open title={task.title} titleHidden width={DETAIL_WIDTH} cancel={{ onAction: close, buttonless: true }} onBackdropPress={close} data-task-sheet="">
      <div className="koe-task-detail" data-presentation="sheet" data-task-id={task.id}>
        {content}
      </div>
    </Dialog>
  ) : (
    <Popover open onClose={close} anchor={anchor} label={task.title} width={DETAIL_WIDTH} placement="right" className="koe-task-detail" data-presentation="popover" data-task-id={task.id}>
      {content}
    </Popover>
  );
}

/** The area select's «Nueva…» value: not an area name (those are trimmed and never start with a NUL). */
const NEW_AREA = "\u0000new";

function priorityLabel(t: Translate, priority: TaskPriority): string {
  switch (priority) {
    case "high":
      return t("task_board_priority_high");
    case "medium":
      return t("task_board_priority_medium");
    default:
      return t("tasks_no_priority");
  }
}

function PriorityMark({ priority }: { priority: TaskPriority }) {
  const t = useText();
  if (priority !== "high" && priority !== "medium") return null;
  return (
    <span className="koe-task-priority" data-priority={priority}>
      {priorityLabel(t, priority)}
    </span>
  );
}

/** «Nueva…» from a card's menu: the area's name (the Mac's alert). */
function NewAreaDialog({ onCancel, onCreate }: { onCancel: () => void; onCreate: (name: string) => void }) {
  const t = useText();
  const [name, setName] = useState("");
  return (
    <Dialog
      open
      title={t("task_board_new_area_title")}
      data-dialog="new-area"
      primary={{ label: t("create"), disabled: name.trim() === "", onAction: () => onCreate(name) }}
      cancel={{ onAction: onCancel }}
    >
      <p className="koe-tasks-dialog-text">{t("task_board_new_area_message")}</p>
      <TextField value={name} placeholder={t("task_board_new_area_placeholder")} aria-label={t("task_board_new_area_placeholder")} onChange={setName} />
    </Dialog>
  );
}

/** «Nueva tarea...» at the foot of Pendiente (apple/Shared/Tasks/Views/TaskBoardView.swift): Return adds it in the board's area. */
function AddField({ model }: { model: TasksModel }) {
  const t = useText();
  const [title, setTitle] = useState("");
  const add = (event: KeyboardEvent<HTMLInputElement>) => {
    if (event.key !== "Enter" || event.nativeEvent.isComposing) return;
    event.preventDefault();
    if (model.create(title)) setTitle("");
  };
  return (
    <div className="koe-task-add">
      <span className="koe-task-add-plus">
        <Icon name="plus" size={SMALL_ICON_SIZE} weight="semibold" />
      </span>
      <input type="text" value={title} placeholder={t("tasks_new_placeholder")} aria-label={t("tasks_new_placeholder")} onChange={(event) => setTitle(event.target.value)} onKeyDown={add} />
    </div>
  );
}
