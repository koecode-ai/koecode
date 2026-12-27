import type { EngineId } from "@koe/koewire-client";
import type { Language } from "@koe/texts";
import type { Project } from "@koecode/koewire";
import { useEffect } from "react";
import projectIcons from "../../../../../assets/project-icons/icons.json";
import { useApp, useStateValue } from "../hooks";

/** The initials of a project's name, as the iPhone's `ProjectIconView.monogram(for:)` (Android's `ProjectMonogram`). */
export const ProjectMonogram = {
  /**
   * The first letter of the first two words («koecode app» → «KA»); with one word, its first letter and the
   * first capital after a lower-case one («KoeCode» → «KC»), or just the first letter. Words are split on
   * spaces, `-`, `_` and `/`, and only those starting with a letter or a digit count. Empty when none does.
   */
  of(name: string): string {
    const words = name.split(/[\s_/-]+/u).filter((word) => /^[\p{L}\p{N}]/u.test(word));
    const first = words[0];
    if (first === undefined) return "";
    const initial = first[0] ?? "";
    const second = words[1];
    if (second !== undefined) return (initial + (second[0] ?? "")).toUpperCase();
    for (let index = 1; index < first.length; index++) {
      if (/\p{Lu}/u.test(first[index] ?? "") && /\p{Ll}/u.test(first[index - 1] ?? "")) return initial.toUpperCase() + first[index];
    }
    return initial.toUpperCase();
  },
};

/** What a badge is drawn from: a project's fields, or what a screen has without one. */
export interface ProjectBadgeData {
  readonly name: string;
  /** The Mac's SF Symbol name (`folder.fill` by default). */
  readonly icon: string;
  /** A system colour by name (`blue`, `teal`…) or a hex. */
  readonly color: string;
  /** An emoji or an asset name. */
  readonly customIcon?: string | undefined;
}

/**
 * The iOS system colours a project's colour may name, light and dark, as Apple publishes them (Android's
 * `SystemColor`). The badge uses CSS variables of styles.css that switch with the theme.
 */
export const SYSTEM_COLORS = ["blue", "purple", "pink", "red", "orange", "yellow", "green", "teal", "gray"] as const;

/** The colours whose monogram is written dark, as on the iPhone. */
const DARK_TEXT: ReadonlySet<string> = new Set(["yellow", "teal"]);

/** The colour of a stored value: a system colour by name, or a hex; blue otherwise, as on the iPhone. */
export function badgeColor(stored: string): string {
  const named = stored.toLowerCase();
  if ((SYSTEM_COLORS as readonly string[]).includes(named)) return `var(--koe-system-${named})`;
  const hex = stored.startsWith("#") ? stored.slice(1) : stored;
  if (/^[0-9a-fA-F]{6}$/.test(hex)) return `#${hex}`;
  return "var(--koe-system-blue)";
}

/** An emoji (not an asset name): no letter or digit in it (Android's `isEmoji`). */
export function isEmoji(value: string): boolean {
  return value.trim() !== "" && value.length <= 8 && !/[\p{L}\p{N}]/u.test(value);
}

/**
 * The icons a project may choose, in the order the pickers show them, from their one source
 * (../assets/project-icons/icons.json, its README), which the engine's `update_project` tool and the Mac's
 * `ProjectIcon` read too. `name` is the icon's name for code (its text is {@link projectIconName}), `symbol` the
 * SF Symbol a project stores.
 */
export const PROJECT_ICONS: readonly { readonly name: string; readonly symbol: string }[] = projectIcons.map(({ name, symbol }) => ({ name, symbol }));

/** The source's names of each icon in every language, by the icon's `name`. */
const PROJECT_ICON_NAMES: ReadonlyMap<string, Readonly<Record<Language, string>>> = new Map(
  projectIcons.map(({ name, en, es }) => [name, { en, es }]),
);

/**
 * The name a person reads of a project icon (its `name` in {@link PROJECT_ICONS}) in a language: the source's, which
 * are not texts of the catalog. An unknown icon is named by its `name`.
 */
export function projectIconName(name: string, language: Language): string {
  return PROJECT_ICON_NAMES.get(name)?.[language] ?? name;
}

/**
 * The default project symbol, a project's that chose none: the source's first icon (`folder.fill`, which its test
 * keeps). With it the badge is the monogram.
 */
export const DEFAULT_PROJECT_SYMBOL: string = PROJECT_ICONS[0]!.symbol;

/**
 * The drawings of the project symbols: every one of {@link PROJECT_ICONS}, and others a project may store (Android's
 * table in `ProjectBadgeIcon.kt`); the folder for any other. 16 × 16 outlines.
 */
export const PROJECT_SYMBOLS: Readonly<Record<string, string>> = {
  "folder.fill": "M1.5 3.5h4l1.5 1.5h7.5v8h-13z",
  "chevron.left.forwardslash.chevron.right": "M5 4L1.5 8 5 12M11 4l3.5 4-3.5 4M9.5 2.5l-3 11",
  "terminal.fill": "M1.5 2.5h13v11h-13zM4 6l2.5 2L4 10M8 10.5h3.5",
  "app.fill": "M2.5 2.5h11v11h-11z",
  "gearshape.fill": "M8 5.5a2.5 2.5 0 100 5 2.5 2.5 0 000-5zM8 1v2M8 13v2M1 8h2M13 8h2M3 3l1.5 1.5M11.5 11.5L13 13M3 13l1.5-1.5M11.5 4.5L13 3",
  "star.fill": "M8 1.5l1.9 4.1 4.5.5-3.4 3 1 4.4L8 11.3l-4 2.2 1-4.4-3.4-3 4.5-.5z",
  "heart.fill": "M8 14S1.5 10 1.5 5.5A3 3 0 018 4a3 3 0 016.5 1.5C14.5 10 8 14 8 14z",
  "bookmark.fill": "M4 1.5h8v13L8 11.5l-4 3z",
  "flag.fill": "M3 14.5v-13M3 2h9l-2 3 2 3H3",
  "bolt.fill": "M9.5 1L3 9h4.5L6.5 15 13 7H8.5z",
  "leaf.fill": "M2.5 13.5C2.5 6 7 2.5 13.5 2.5 13.5 9 10 13.5 2.5 13.5zM2.5 13.5L9 7",
  globe: "M8 1.5a6.5 6.5 0 100 13 6.5 6.5 0 000-13zM1.5 8h13M8 1.5c-2.5 2-2.5 11 0 13M8 1.5c2.5 2 2.5 11 0 13",
  "cloud.fill": "M4.5 12.5a3 3 0 01-.4-6A4 4 0 0111.8 6a3.2 3.2 0 01-.3 6.5z",
  "server.rack": "M2 2.5h12v4H2zM2 9.5h12v4H2zM4.5 4.5h.01M4.5 11.5h.01",
  "cpu.fill": "M4 4h8v8H4zM6.5 6.5h3v3h-3zM6 1.5V4M10 1.5V4M6 12v2.5M10 12v2.5M1.5 6H4M1.5 10H4M12 6h2.5M12 10h2.5",
  "doc.fill": "M3.5 1.5h6l3 3v10h-9zM9.5 1.5v3h3",
  "cube.fill": "M8 1.5l6 3.2v6.6L8 14.5l-6-3.2V4.7zM2 4.7l6 3.3 6-3.3M8 8v6.5",
  "gamecontroller.fill": "M4.5 5h7a3 3 0 013 3.5l-.5 2.5a1.8 1.8 0 01-3.2.6L10 10.5H6l-.8 1.1A1.8 1.8 0 012 11l-.5-2.5A3 3 0 014.5 5zM5 7v2.5M3.8 8.2h2.5M11 7.5h.01M12 9h.01",
  "music.note": "M6 12.5a2 2 0 11-4 0 2 2 0 014 0zM6 12.5V2.5l7-1.5v9M13 10a2 2 0 11-4 0 2 2 0 014 0z",
  "photo.fill": "M1.5 2.5h13v11h-13zM1.5 11l4-4 3 3 2-2 4 4M10.5 6a1 1 0 100-2 1 1 0 000 2z",
  // Not in the Mac's picker, but in the engine's examples (and any SF Symbol can be stored).
  waveform: "M2 7v2M4.5 5v6M7 2.5v11M9.5 5v6M12 6.5v3M14.5 7.5v1",
};

/**
 * A project's badge, as the iPhone's `ProjectIconView` (Android's `ProjectBadgeIcon`): its `image` (the
 * project's picture, a URL from {@link ProjectImages}) when there is one; an emoji as its own icon, drawn as it
 * is; the monogram of its name on its colour when its icon is the default folder; otherwise its symbol in its
 * colour, or the folder when the app does not know the symbol. Decorative: the row says the project's name.
 */
export function ProjectBadgeIcon({ badge, size = 20, image }: { badge: ProjectBadgeData; size?: number; image?: string | undefined }) {
  const color = badgeColor(badge.color);
  const emoji = badge.customIcon !== undefined && isEmoji(badge.customIcon) ? badge.customIcon : undefined;
  const monogram = ProjectMonogram.of(badge.name);
  const initials = size < 16 ? [...monogram].slice(0, 1).join("") : monogram;
  const box = { width: size, height: size };
  if (image !== undefined) {
    return <img className="koe-badge koe-badge-image" src={image} alt="" aria-hidden="true" style={{ ...box, borderRadius: size * 0.15 }} />;
  }
  if (emoji !== undefined) {
    return (
      <span className="koe-badge koe-badge-emoji" aria-hidden="true" data-emoji="" style={{ ...box, fontSize: size * 0.7 }}>
        {emoji}
      </span>
    );
  }
  if (badge.icon === DEFAULT_PROJECT_SYMBOL && initials !== "") {
    const dark = DARK_TEXT.has(badge.color.toLowerCase());
    return (
      <span
        className="koe-badge koe-badge-monogram"
        aria-hidden="true"
        data-dark-text={dark ? "" : undefined}
        style={{ ...box, backgroundColor: color, borderRadius: size * 0.24, fontSize: size * (initials.length > 1 ? 0.42 : 0.52) }}
      >
        {initials}
      </span>
    );
  }
  const symbol = PROJECT_SYMBOLS[badge.icon] === undefined ? DEFAULT_PROJECT_SYMBOL : badge.icon;
  return (
    <span className="koe-badge koe-badge-symbol" aria-hidden="true" data-symbol={symbol} style={{ ...box, color }}>
      <ProjectSymbol symbol={symbol} size={size * 0.8} />
    </span>
  );
}

/**
 * One of the project symbols of {@link PROJECT_SYMBOLS} in `currentColor` (the folder for any other), as the badge
 * draws it: for a picker of a project's symbol. Decorative.
 */
export function ProjectSymbol({ symbol, size = 16 }: { symbol: string; size?: number }) {
  const path = PROJECT_SYMBOLS[symbol] ?? PROJECT_SYMBOLS[DEFAULT_PROJECT_SYMBOL];
  return (
    <svg width={size} height={size} viewBox="0 0 16 16" fill="none" stroke="currentColor" strokeWidth="1.4" strokeLinecap="round" strokeLinejoin="round" aria-hidden="true">
      <path d={path} />
    </svg>
  );
}

/**
 * The badge of a project of engine `engineId` anywhere in the app (the sidebar's row, the project header):
 * its picture when it has one (asked for once per hash through the app's {@link ProjectImages}), otherwise
 * {@link ProjectBadgeIcon}. Without a project, the initials of `name` on blue.
 */
export function ProjectBadge({ engineId, project, name, size }: { engineId: EngineId; project: Project | undefined; /** What to take the initials from without a project. */ name: string; size?: number }) {
  const app = useApp();
  const images = useStateValue(app.projectImages.images);
  const hash = project?.image?.hash;
  const projectId = project?.id;
  useEffect(() => {
    if (hash !== undefined && projectId !== undefined) void app.projectImages.want(engineId, projectId, hash);
  }, [app, engineId, projectId, hash]);
  const badge: ProjectBadgeData = project ?? { name, icon: DEFAULT_PROJECT_SYMBOL, color: "blue" };
  return (
    <span className="koe-badge-frame" data-project={project?.id}>
      <ProjectBadgeIcon badge={badge} {...(size === undefined ? {} : { size })} image={hash === undefined ? undefined : images.get(hash)} />
    </span>
  );
}
