import type { ComponentPropsWithRef, KeyboardEvent, MouseEvent, ReactNode } from "react";
import { type IconSource, SourceIcon } from "../icons/IconSource";
import { classes } from "./types";
import "./ListRow.css";

/** `regular` is the Mac's sidebar row (8 × 10 padding); `compact` the popover row (4 px vertical). */
export type ListRowDensity = "regular" | "compact";

/** The roles whose selected state is `aria-selected`; any other row exposes it as `aria-current`. */
export const LIST_ROW_SELECTABLE_ROLES: readonly string[] = ["option", "treeitem", "row", "gridcell", "tab"];

/** The px size of a row's leading symbol. */
export const LIST_ROW_ICON_SIZE = 16;

export interface ListRowProps extends Omit<ComponentPropsWithRef<"div">, "title" | "children" | "onSelect"> {
  /** The main line. It stays on one line and ends in an ellipsis. */
  title: ReactNode;
  /** A secondary line under the title, in caption size, also on one line. */
  subtitle?: ReactNode;
  /** A leading SF Symbol, or a logo. */
  icon?: IconSource | undefined;
  /** Leading content of the caller's (a project badge, a file icon); it wins over `icon`. */
  leading?: ReactNode;
  /** Keeps the leading column when the row has no icon, so it lines up with rows that have one. */
  iconSlot?: boolean | undefined;
  /** Trailing content: a status dot, a `Badge`, or buttons of its own. */
  accessory?: ReactNode;
  selected?: boolean | undefined;
  /** Click, Enter or Space on the row. With it, the row is focusable and, unless `role` says otherwise, a button. */
  onSelect?: ((event: MouseEvent<HTMLDivElement> | KeyboardEvent<HTMLDivElement>) => void) | undefined;
  density?: ListRowDensity | undefined;
  /** The row's tooltip (the HTML `title`, since `title` is the main line here). */
  tooltip?: string | undefined;
}

const present = (node: ReactNode) => node !== undefined && node !== null && node !== false;

/** Whether a click landed on something interactive of the accessory (its own button, link or field). */
function fromAccessoryControl(target: EventTarget, row: HTMLElement): boolean {
  if (!(target instanceof Element)) return false;
  const accessory = target.closest(".koe-ui-list-row-accessory");
  if (!accessory || !row.contains(accessory)) return false;
  const control = target.closest("button, a[href], input, select, textarea, [role='button'], [tabindex]");
  return control !== null && accessory.contains(control);
}

/**
 * A row of a list: the Mac's session row (apple/Shared/Views/SessionRowView.swift). An optional leading
 * symbol, the title with a caption secondary subtitle 2 px below it, and a trailing accessory, 8 px apart. Hover is
 * the primary colour at 6 %; selection the accent at 15 %.
 *
 * With `onSelect` the row is focusable and runs it once on click, Enter or Space; keys and clicks on the accessory's
 * own controls do not. Its selected state is `aria-selected` for the roles of {@link LIST_ROW_SELECTABLE_ROLES} and
 * `aria-current` otherwise. Arrow-key movement across rows is the list's own.
 *
 * `className`, the other attributes and `ref` go on the root `<div>`; the caller's `onClick` and `onKeyDown` run
 * first, and a `preventDefault()` in them skips `onSelect`.
 */
export function ListRow({
  title,
  subtitle,
  icon,
  leading,
  iconSlot,
  accessory,
  selected = false,
  onSelect,
  density = "regular",
  tooltip,
  role,
  tabIndex,
  className,
  onClick,
  onKeyDown,
  ...rest
}: ListRowProps) {
  const effectiveRole = role ?? (onSelect ? "button" : undefined);
  const usesSelected = effectiveRole !== undefined && LIST_ROW_SELECTABLE_ROLES.includes(effectiveRole);

  const handleClick = (event: MouseEvent<HTMLDivElement>) => {
    onClick?.(event);
    if (event.defaultPrevented || !onSelect) return;
    if (fromAccessoryControl(event.target, event.currentTarget)) return;
    onSelect(event);
  };

  const handleKeyDown = (event: KeyboardEvent<HTMLDivElement>) => {
    onKeyDown?.(event);
    if (event.defaultPrevented || !onSelect) return;
    if (event.target !== event.currentTarget || event.repeat) return;
    if (event.key !== "Enter" && event.key !== " ") return;
    event.preventDefault();
    onSelect(event);
  };

  const leadingNode = present(leading) ? (
    leading
  ) : icon ? (
    <SourceIcon source={icon} size={LIST_ROW_ICON_SIZE} />
  ) : null;

  return (
    <div
      {...rest}
      className={classes("koe-ui-list-row", className)}
      data-density={density}
      data-selected={selected || undefined}
      data-interactive={onSelect ? true : undefined}
      role={effectiveRole}
      tabIndex={tabIndex ?? (onSelect ? 0 : undefined)}
      title={tooltip}
      aria-selected={usesSelected ? selected : undefined}
      aria-current={!usesSelected && selected ? "true" : undefined}
      onClick={handleClick}
      onKeyDown={handleKeyDown}
    >
      {leadingNode !== null || iconSlot ? <span className="koe-ui-list-row-leading">{leadingNode}</span> : null}
      <span className="koe-ui-list-row-text">
        <span className="koe-ui-list-row-title">{title}</span>
        {present(subtitle) ? <span className="koe-ui-list-row-subtitle">{subtitle}</span> : null}
      </span>
      {present(accessory) ? <span className="koe-ui-list-row-accessory">{accessory}</span> : null}
    </div>
  );
}
