import type { EngineView } from "@koe/state";

/**
 * The colours an engine may have (`EngineColor`), in picker order: system colours the window already has
 * (`--koe-system-*`), light and dark as Apple publishes them, as the Mac and the iPhone draw them.
 */
export const ENGINE_COLORS = ["blue", "teal", "purple", "orange", "pink", "indigo", "mint", "brown"] as const;

/** One of {@link ENGINE_COLORS}. */
export type EngineColorName = (typeof ENGINE_COLORS)[number];

/** Whether `color` is one of {@link ENGINE_COLORS}. */
export function isEngineColor(color: string | undefined): color is EngineColorName {
  return color !== undefined && (ENGINE_COLORS as readonly string[]).includes(color);
}

/**
 * The CSS colour of an engine (`engine_color`, the one the engine says, the same on every device); undefined for an
 * engine without colours, one never connected or a value this app does not know, whose tag stays neutral.
 */
export function engineTint(engine: Pick<EngineView, "color">): string | undefined {
  return isEngineColor(engine.color) ? `var(--koe-system-${engine.color})` : undefined;
}
