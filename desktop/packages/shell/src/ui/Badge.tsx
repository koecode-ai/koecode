import type { Translate } from "@koe/texts";
import type { ComponentPropsWithRef } from "react";
import { type Tint, classes, tintStyle } from "./types";
import "./Badge.css";

/**
 * Where a count of pending things sits, each as the Mac draws it:
 * - `tab`: under a tab's symbol (`SharedSessionTabBar`, apple/Shared/Views/SharedSessionTabBar.swift): .caption2
 *   bold on a capsule of the tint, orange unless the caller gives one; above 99 it shows 99.
 * - `corner`: on a symbol's top-trailing corner, 5 px out of it (`WaitingCountBadge` on «Lo que te espera»,
 *   apple/Shared/Views/WaitingViews.swift and SessionListFilterViews.swift): 9 px bold, a 14 px red circle
 *   that widens into a capsule; above 99 it shows «99+».
 */
export type BadgePlacement = "tab" | "corner";

export interface BadgeProps extends Omit<ComponentPropsWithRef<"span">, "children"> {
  /** How many things are pending. At zero or less there is no badge. */
  count: number;
  /** The fill: orange on a tab and red on a corner unless the caller gives one (`"blue"` for the terminal's tab). */
  tint?: Tint | undefined;
  /** Where it sits; `tab` by default. A `corner` badge places itself on its parent, which must be positioned. */
  placement?: BadgePlacement | undefined;
}

/** The highest count a badge shows as it is: above it the tab's shows 99 and the corner's «99+». */
export const BADGE_MAX = 99;

/** What a badge shows for `count`, or `undefined` when nothing is pending (no badge). */
export function badgeText(count: number, placement: BadgePlacement = "tab"): string | undefined {
  const whole = Math.floor(count);
  if (!(whole > 0)) return undefined;
  if (whole <= BADGE_MAX) return String(whole);
  return placement === "corner" ? `${BADGE_MAX}+` : String(BADGE_MAX);
}

/**
 * The accessible name of what a badge sits on: its name and the count, «Lo que te espera, 4» (the Mac's
 * `accessibilityTitle(count:)` with `waiting_accessibility_count`, apple/Shared/Views/WaitingViews.swift), or
 * just its name when nothing is pending. The count is the whole one, never the badge's 99 or «99+».
 */
export function badgeLabel(t: Translate, label: string, count: number): string {
  const whole = Math.floor(count);
  return whole > 0 ? t("waiting_accessibility_count", label, whole) : label;
}

/**
 * A count of pending things in a capsule (see {@link BadgePlacement}); nothing for a count of zero or less. Assistive
 * technologies skip it, as on the Mac: the control it sits on says the count in its name ({@link badgeLabel}).
 *
 * `className`, the other attributes and `ref` go on the `<span>`.
 */
export function Badge({ count, tint, placement = "tab", className, style, ...rest }: BadgeProps) {
  const text = badgeText(count, placement);
  if (text === undefined) return null;
  return (
    <span
      {...rest}
      aria-hidden="true"
      className={classes("koe-ui-badge", className)}
      data-placement={placement}
      style={tintStyle(tint ?? (placement === "corner" ? "red" : "orange"), style)}
    >
      {text}
    </span>
  );
}
