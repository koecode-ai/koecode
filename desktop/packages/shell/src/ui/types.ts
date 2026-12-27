// Every primitive imports its stylesheet; this brings the `*.css` module declaration along to any package that
// compiles these sources through @koe/shell without one of its own.
/// <reference path="../css.d.ts" />
/*
 * What the shared controls of `ui/` have in common: their sizes, colours and tones, and the two helpers that put a
 * caller's class and tint on a control.
 */
import type { CSSProperties, Ref } from "react";
import { SYSTEM_COLORS } from "../window/ProjectBadge";

/** A control's size: `sm` is the Mac's `.controlSize(.small)` (--koe-control-h-sm), `md` the regular one (--koe-control-h). */
export type ControlSize = "sm" | "md";

/** A system colour by name (NSColor.systemBlue … systemGray), drawn with its `--koe-system-…` token. */
export type SystemColor = (typeof SYSTEM_COLORS)[number];

/**
 * A colour a caller gives a control: a system colour by name, or a custom property (a token or a feature's own,
 * such as `var(--koe-plan-tint)`). Never a literal: the control's stylesheet only sees it through a custom property.
 */
export type Tint = SystemColor | `var(--${string})`;

/** The meaning of a notice or a chip, each drawn in its system colour (see {@link TONE_COLORS}). */
export type Tone = "neutral" | "info" | "warning" | "error" | "success";

/** The system colour of each tone. */
export const TONE_COLORS: Readonly<Record<Tone, SystemColor>> = {
  neutral: "gray",
  info: "blue",
  warning: "orange",
  error: "red",
  success: "green",
};

/** The CSS value of a tint: the `--koe-system-…` token for a system colour, the custom property itself otherwise. */
export function tintValue(tint: Tint): string {
  return (SYSTEM_COLORS as readonly string[]).includes(tint) ? `var(--koe-system-${tint})` : tint;
}

/** The inline style that hands a tint to a control's stylesheet, as `--koe-ui-tint`, merged with the caller's style. */
export function tintStyle(tint: Tint | undefined, style: CSSProperties | undefined): CSSProperties | undefined {
  if (tint === undefined) return style;
  return { ...style, ["--koe-ui-tint" as string]: tintValue(tint) };
}

/** A control's own class followed by the caller's, if any. */
export function classes(own: string, extra: string | undefined): string {
  return extra ? `${own} ${extra}` : own;
}

/** Hands a node to the caller's ref, whichever kind it is. */
export function assignRef<T>(ref: Ref<T> | undefined, node: T | null): void {
  if (typeof ref === "function") ref(node);
  else if (ref) ref.current = node;
}
