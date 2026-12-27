import type { ComponentPropsWithRef, ReactNode } from "react";
import { Icon } from "../icons/Icon";
import type { IconName } from "../icons/symbols";
import { Badge } from "./Badge";
import { classes } from "./types";
import "./PanelHeader.css";

/** The px size of a panel header's symbol and title (PanelHeaderMetrics on the Mac). */
export const PANEL_HEADER_ICON_SIZE = 12;

export interface PanelHeaderProps extends Omit<ComponentPropsWithRef<"div">, "title" | "children"> {
  /** The panel's name. In back mode it is also the back button's accessible name. */
  title: ReactNode;
  /** The leading symbol, in the accent. Not drawn in back mode. */
  icon?: IconName | undefined;
  /** A count in an orange capsule after the title; above 99 it shows 99, at zero or less nothing. */
  badge?: number | undefined;
  /** Trailing content, usually `IconButton`s. */
  actions?: ReactNode;
  /** Back mode: a `chevron.left` and the title, in the accent, in one button that runs this. */
  onBack?: (() => void) | undefined;
  /** The back button's tooltip; the title when it is plain text, unless said. */
  backTooltip?: string | undefined;
  /** A separator on the bottom edge, drawn inside the 36 px; on unless said. */
  divider?: boolean | undefined;
}

/**
 * The header of a panel (apple/Shared/Views/PanelHeader.swift): 36 px high, 12 × 6 padding, 8 px gap, on the
 * control background at 50 %. A 12 px symbol in the accent, a 12 px medium title, an optional badge and the actions
 * at the trailing edge. In back mode the symbol becomes a `chevron.left` and both go in the accent inside a button.
 *
 * The bottom separator is an inset shadow, so two headers side by side keep the same height and line up.
 * `className`, the other attributes and `ref` go on the root `<div>`.
 */
export function PanelHeader({ title, icon, badge, actions, onBack, backTooltip, divider = true, className, ...rest }: PanelHeaderProps) {
  const hasActions = actions !== undefined && actions !== null && actions !== false;
  return (
    <div {...rest} className={classes("koe-ui-panel-header", className)} data-divider={divider ? undefined : "false"}>
      {onBack ? (
        <button
          type="button"
          className="koe-ui-panel-header-back"
          onClick={onBack}
          title={backTooltip ?? (typeof title === "string" ? title : undefined)}
        >
          <Icon name="chevron.left" size={PANEL_HEADER_ICON_SIZE} weight="semibold" />
          <span className="koe-ui-panel-header-title">{title}</span>
        </button>
      ) : (
        <>
          {icon ? <Icon name={icon} size={PANEL_HEADER_ICON_SIZE} className="koe-ui-panel-header-icon" /> : null}
          <span className="koe-ui-panel-header-title">{title}</span>
        </>
      )}
      {badge !== undefined ? <Badge count={badge} /> : null}
      {hasActions ? <div className="koe-ui-panel-header-actions">{actions}</div> : null}
    </div>
  );
}
