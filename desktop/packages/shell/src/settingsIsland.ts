/*
 * The island of Settings, read from the navigation stack: the breadcrumbs («Ajustes › Motores › studio»), where the
 * back button leads, and the stack's menu that holding it down or a right click on it shows. Pure: the window draws
 * it (window/SettingsIsland.tsx). The Mac's is the same (apple/Shared/Models/SettingsIsland.swift).
 */
import { type NavigationState, type SettingsEntry, sectionOf, settingsTop } from "./navigation";

/** The names of the places of the stack, which the stack does not know. */
export interface PlaceNames {
  /** «Ajustes», over every section. */
  readonly settings: string;
  /** The base: the session's name (Koe's is Koe), or the home's. */
  readonly base: string;
  entry(entry: SettingsEntry): string;
}

/** One breadcrumb; with `up`, a button that goes up to it. */
export interface Crumb {
  readonly title: string;
  readonly up?: SettingsEntry;
  /** The last one: where you are. */
  readonly current: boolean;
}

/** A place below the one shown, and how many levels back it is. */
export interface PlaceBelow {
  readonly title: string;
  readonly steps: number;
}

export interface SettingsIslandModel {
  readonly crumbs: readonly Crumb[];
  /** The places below, the nearest first and the base last; the first is where back leads. None out of Settings. */
  readonly below: readonly PlaceBelow[];
}

/** The levels between «Ajustes» and the page shown, the outermost first: its section, also when it is not in the stack. */
function parentsOf(top: SettingsEntry, stack: readonly SettingsEntry[]): readonly SettingsEntry[] {
  if (top.kind === "section") return [];
  const section = sectionOf(top);
  if (section !== undefined) return [{ kind: "section", id: section }];
  // A page of no section of its own (a license): what it was opened from, down to its section.
  const under = stack.slice(0, -1);
  const from = under.map((entry) => entry.kind).lastIndexOf("section");
  return from < 0 ? [] : under.slice(from);
}

/** The island of `state`. */
export function settingsIsland(state: NavigationState, names: PlaceNames): SettingsIslandModel {
  const top = settingsTop(state);
  if (top === undefined) return { crumbs: [], below: [] };
  const below = [...state.settings.slice(0, -1).reverse().map((entry) => names.entry(entry)), names.base];
  return {
    crumbs: [
      { title: names.settings, current: false },
      ...parentsOf(top, state.settings).map((entry) => ({ title: names.entry(entry), up: entry, current: false })),
      { title: names.entry(top), current: true },
    ],
    below: below.map((title, index) => ({ title, steps: index + 1 })),
  };
}
