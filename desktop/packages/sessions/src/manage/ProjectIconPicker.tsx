/*
 * The picker of a project's icon, which «Icono…» of the project's menu opens: the Mac's submenu «Icono»
 * (apple/macOS/Views/Rows/MacProjectContextMenu.swift, `ProjectAppearanceMenuItems`) as a grid, since a system menu
 * holds only rows. The project's icons in their order (`PROJECT_ICONS`), the current one marked; under them
 * «Imagen personalizada…» and, while the project has a picture, «Quitar imagen personalizada».
 */
import { PROJECT_ICONS, Popover, ProjectSymbol, type TextKey, projectIconName } from "@koe/shell";
import { useTexts } from "@koe/texts";
import { type CSSProperties, type KeyboardEvent as ReactKeyboardEvent, type RefObject, useRef, useState } from "react";
import "./manage.css";

/** The icons in a row of the grid: 20 icons in three rows (7, 7, 6), as wide as the entries under them. */
export const PROJECT_ICON_COLUMNS = 7;

/** An entry under the grid: what it does and its text. */
interface PickerAction {
  readonly id: string;
  readonly text: TextKey;
}

/** A place the focus can be in the picker: a cell of the grid or an entry under it, by its index. */
export type PickerSpot = { readonly kind: "cell" | "action"; readonly index: number };

/**
 * Where `key` moves the focus from `from`, or null when it stays. In the grid the arrows go to the neighbouring cell
 * (Left and Right through the order, Up and Down a row; Down on the last full row's end goes to the last icon, and
 * from the last row to the first entry under it); Home and End go to the first and last icon. Among the entries Up
 * and Down go from one to the next, and Up from the first goes back to `stop`, the grid's cell Tab stops at; Home and
 * End go to the first and last entry.
 */
export function pickerMove(key: string, from: PickerSpot, cells: number, actions: number, columns: number, stop: number): PickerSpot | null {
  const cell = (index: number): PickerSpot => ({ kind: "cell", index });
  const action = (index: number): PickerSpot => ({ kind: "action", index });
  const { index } = from;
  if (from.kind === "cell") {
    switch (key) {
      case "ArrowLeft":
        return index > 0 ? cell(index - 1) : null;
      case "ArrowRight":
        return index < cells - 1 ? cell(index + 1) : null;
      case "ArrowUp":
        return index >= columns ? cell(index - columns) : null;
      case "ArrowDown":
        if (index + columns < cells) return cell(index + columns);
        if (Math.floor(index / columns) < Math.floor((cells - 1) / columns)) return cell(cells - 1);
        return actions > 0 ? action(0) : null;
      case "Home":
        return cell(0);
      case "End":
        return cell(cells - 1);
      default:
        return null;
    }
  }
  switch (key) {
    case "ArrowUp":
      if (index > 0) return action(index - 1);
      return cells > 0 ? cell(Math.min(stop, cells - 1)) : null;
    case "ArrowDown":
      return index < actions - 1 ? action(index + 1) : null;
    case "Home":
      return action(0);
    case "End":
      return action(actions - 1);
    default:
      return null;
  }
}

export interface ProjectIconPickerProps {
  /** The row it opens beside, its top on the row's; the focus goes back to it when it closes. */
  readonly anchor: RefObject<HTMLElement | null>;
  /** What it opens clear of, past its edge: the sidebar the row is in. */
  readonly clearOf: RefObject<Element | null>;
  /** The symbol marked as the project's icon; null when a picture stands for it. */
  readonly current: string | null;
  /** The icons are offered (the engine takes `project.update`). */
  readonly icons: boolean;
  /** «Imagen personalizada…» is offered (the engine takes `project.set_image`). */
  readonly picture: boolean;
  /** The project has a picture: «Quitar imagen personalizada» is offered with «Imagen personalizada…». */
  readonly hasPicture: boolean;
  readonly onClose: () => void;
  /** The choice, after the picker has closed: `icon:<symbol>`, `picture` or `remove-picture`, the menu's ids. */
  readonly onChoose: (id: string) => void;
}

/**
 * The picker, open: a popover beside `anchor`, its top on the anchor's and past `clearOf`'s edge, with the grid, a
 * radio group named «Icono» whose radios are named by their icon and the project's checked. On opening the focus
 * goes to the project's icon (the first, without one), unpainted, so that only the project's icon shows marked; the
 * arrows, Home and End move it (`pickerMove`), the pointer too, and from then on it is painted with a menu's
 * highlight; Enter, Space or a click choose; Tab goes to the entries under the grid and back; Escape closes it and
 * the focus goes back to `anchor`.
 */
export function ProjectIconPicker({ anchor, clearOf, current, icons, picture, hasPicture, onClose, onChoose }: ProjectIconPickerProps) {
  const { t, language } = useTexts();
  const body = useRef<HTMLDivElement>(null);
  const icon = icons ? PROJECT_ICONS.findIndex((entry) => entry.symbol === current) : -1;
  // The cell Tab stops at (a roving tab stop): the project's icon, then the last one the focus was on.
  const [stop, setStop] = useState(Math.max(0, icon));
  // Whether the keyboard or the pointer has moved in it: until then the focus is not painted, so only the
  // project's icon shows marked, not the cell the focus starts on (the first, without one).
  const [moved, setMoved] = useState(false);
  const pointed = (element: HTMLElement) => {
    setMoved(true);
    if (document.activeElement !== element) element.focus({ preventScroll: true });
  };
  const actions: PickerAction[] = [];
  if (picture) actions.push({ id: "picture", text: "custom_image" });
  if (picture && hasPicture) actions.push({ id: "remove-picture", text: "remove_custom_image" });

  const choose = (id: string) => {
    onClose();
    anchor.current?.focus({ preventScroll: true });
    onChoose(id);
  };

  const onKeyDown = (event: ReactKeyboardEvent<HTMLDivElement>) => {
    const root = body.current;
    const active = document.activeElement;
    if (root === null || !(active instanceof HTMLElement) || event.altKey || event.ctrlKey || event.metaKey) return;
    const cells = Array.from(root.querySelectorAll<HTMLElement>("[data-symbol]"));
    const entries = Array.from(root.querySelectorAll<HTMLElement>("[data-action]"));
    const from: PickerSpot | null = cells.includes(active)
      ? { kind: "cell", index: cells.indexOf(active) }
      : entries.includes(active)
        ? { kind: "action", index: entries.indexOf(active) }
        : null;
    if (from === null) return;
    if (event.key === "Tab") setMoved(true);
    if (event.key === "Enter" || event.key === " ") {
      event.preventDefault();
      if (!event.repeat) active.click();
      return;
    }
    if (!["ArrowLeft", "ArrowRight", "ArrowUp", "ArrowDown", "Home", "End"].includes(event.key)) return;
    event.preventDefault();
    setMoved(true);
    const to = pickerMove(event.key, from, cells.length, entries.length, PROJECT_ICON_COLUMNS, stop);
    if (to !== null) (to.kind === "cell" ? cells : entries)[to.index]?.focus({ preventScroll: false });
  };

  return (
    <Popover open onClose={onClose} anchor={anchor} clearOf={clearOf} label={t("project_icon")} placement="right" align="start" className="koe-project-icon-picker">
      {/* The grid and its entries take their own keys; the panel keeps Tab and Escape. */}
      <div ref={body} data-moved={moved ? "" : undefined} onKeyDown={onKeyDown}>
        {icons && (
          <div
            className="koe-project-icon-grid"
            role="radiogroup"
            aria-label={t("project_icon")}
            style={{ "--koe-project-icon-columns": PROJECT_ICON_COLUMNS } as CSSProperties}
          >
            {PROJECT_ICONS.map((entry, index) => (
              <button
                key={entry.symbol}
                type="button"
                role="radio"
                aria-checked={index === icon}
                aria-label={projectIconName(entry.name, language)}
                data-symbol={entry.symbol}
                tabIndex={index === stop ? 0 : -1}
                className="koe-project-icon-cell"
                onFocus={() => setStop(index)}
                onMouseMove={(event) => pointed(event.currentTarget)}
                onClick={() => choose(`icon:${entry.symbol}`)}
              >
                <ProjectSymbol symbol={entry.symbol} />
              </button>
            ))}
          </div>
        )}
        {icons && actions.length > 0 && <div className="koe-project-icon-separator" role="separator" />}
        {actions.map((action) => (
          <button
            key={action.id}
            type="button"
            data-action={action.id}
            className="koe-project-icon-action"
            onMouseMove={(event) => pointed(event.currentTarget)}
            onClick={() => choose(action.id)}
          >
            {t(action.text)}
          </button>
        ))}
      </div>
    </Popover>
  );
}
