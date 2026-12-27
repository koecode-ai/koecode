import type { ComponentPropsWithRef } from "react";
import { Icon } from "../icons/Icon";
import type { IconName } from "../icons/symbols";
import { TONE_COLORS, type Tint, type Tone, classes, tintStyle } from "./types";
import "./Pill.css";

export interface PillProps extends ComponentPropsWithRef<"span"> {
  /** What it means, drawn in the tone's system colour; `neutral` (grey) by default. */
  tone?: Tone | undefined;
  /** A colour of its own, such as an area's or a status's; it wins over `tone`. */
  tint?: Tint | undefined;
  /** A leading symbol. */
  icon?: IconName;
}

/** The px size of a pill's symbol. */
export const PILL_ICON_SIZE = 10;

/**
 * A short label in a capsule: the Mac's status chips (apple/Shared/Views/Plans/PlanTabView.swift), caption
 * text in the tint over the same colour at 12 %. Its label is `children` and truncates with an ellipsis.
 *
 * `className`, the other attributes and `ref` go on the `<span>`.
 */
export function Pill({ tone = "neutral", tint, icon, className, style, children, ...rest }: PillProps) {
  return (
    <span {...rest} className={classes("koe-ui-pill", className)} data-tone={tint ? undefined : tone} style={tintStyle(tint ?? TONE_COLORS[tone], style)}>
      {icon ? <Icon name={icon} size={PILL_ICON_SIZE} className="koe-ui-pill-icon" /> : null}
      {children === undefined || children === null || children === false ? null : <span className="koe-ui-pill-label">{children}</span>}
    </span>
  );
}
