import type { CSSProperties } from "react";
import { FALLBACK_GLYPH, type IconName, SYMBOLS, isFilled, resolveSymbol } from "./symbols";

/** The stroke of each weight, in screen pixels at every size. */
export const ICON_STROKE = { regular: 1.5, semibold: 2 } as const;

export type IconWeight = keyof typeof ICON_STROKE;

/**
 * How much bigger the glyph is drawn than Lucide draws it in the same box. Callers give the SF Symbol's point size
 * the Mac uses, but an SF Symbol overflows its point size (xmark.circle at 13 pt is about 15.5 wide) while Lucide
 * keeps a 2-unit margin in its 24-unit box: side by side with the Mac's captures, every icon was about 20 % smaller
 * (the session header's xmark.circle 14 against 17). The box stays `size`, so no layout moves; the glyph fills it to
 * its edges and its stroke may reach just past them.
 */
export const ICON_OPTICAL_SCALE = 1.2;
/** The part of Lucide's 24-unit grid the box shows: its centre, 24 / ICON_OPTICAL_SCALE wide. */
const VIEW = 24 / ICON_OPTICAL_SCALE;
const VIEW_BOX = `${(24 - VIEW) / 2} ${(24 - VIEW) / 2} ${VIEW} ${VIEW}`;

export interface IconProps {
  /** The SF Symbol name. */
  name: IconName;
  /** Width and height in px; 16 unless said. */
  size?: number;
  /** `semibold` for a selected tab's icon, as the Mac's tab rail draws it. */
  weight?: IconWeight;
  className?: string;
}

/**
 * An icon by its SF Symbol name, in `currentColor`, with the same visual stroke at every size. Decorative: whoever
 * uses it gives the text (`title`, `aria-label`). A name that is not in the map (only possible at runtime) draws a
 * dashed square marked `data-missing`, and never throws.
 */
export function Icon({ name, size = 16, weight = "regular", className }: IconProps) {
  const symbol = resolveSymbol(name);
  const Glyph = symbol ? SYMBOLS[symbol] : FALLBACK_GLYPH;
  const filled = symbol !== undefined && isFilled(symbol);
  // The stroke in the glyph's units: VIEW units span `size` px, so the same screen width at every size and scale.
  // --koe-icon-stroke: the same stroke, for the parts of a composed symbol drawn at another scale (a glyph inside a
  // circle, symbols.ts).
  const units = (ICON_STROKE[weight] * VIEW) / size;
  const style = { "--koe-icon-stroke": units, overflow: "visible" } as CSSProperties;
  return (
    <Glyph
      className={className ? `koe-icon ${className}` : "koe-icon"}
      size={size}
      strokeWidth={units}
      viewBox={VIEW_BOX}
      fill={filled ? "currentColor" : "none"}
      style={style}
      aria-hidden="true"
      data-icon={symbol ?? name}
      data-missing={symbol ? undefined : "true"}
    />
  );
}
