/** Which tasks the board shows: every area, the general ones (no area), or one area. Android's `AreaFilter`. */
export type AreaFilter = { readonly kind: "all" } | { readonly kind: "general" } | { readonly kind: "area"; readonly name: string };

const ALL: AreaFilter = Object.freeze({ kind: "all" });
const GENERAL: AreaFilter = Object.freeze({ kind: "general" });

export const AreaFilter = {
  all: ALL,
  general: GENERAL,
  area(name: string): AreaFilter {
    return { kind: "area", name };
  },
  /** Whether a task of `area` passes `filter` (an area compared ignoring case, as the engine does). */
  shows(filter: AreaFilter, area: string | undefined): boolean {
    switch (filter.kind) {
      case "all":
        return true;
      case "general":
        return isBlank(area);
      case "area":
        return area !== undefined && !isBlank(area) && sameArea(area, filter.name);
    }
  },
  /** Whether two filters select the same tasks (an area's spelling aside). */
  same(a: AreaFilter, b: AreaFilter): boolean {
    if (a.kind === "area" && b.kind === "area") return sameArea(a.name, b.name);
    return a.kind === b.kind;
  },
  /** Whether a card's area chip would repeat what the filter says (the Mac's `showsChip`). */
  showsChip(filter: AreaFilter, area: string): boolean {
    return !(filter.kind === "area" && sameArea(filter.name, area));
  },
};

/** Whether two spellings name the same area (the engine's rule: case ignored). */
export function sameArea(a: string, b: string): boolean {
  return a.toLowerCase() === b.toLowerCase();
}

/** Whether an area is none: a general task's. */
export function isBlank(area: string | undefined | null): boolean {
  return area === undefined || area === null || area.trim() === "";
}
