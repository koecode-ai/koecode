/// <reference path="./css.d.ts" />
/*
 * The agents' icons, by catalogue id: the files the generator of the monorepo's common source writes
 * (`go -C assets/agents run ./cmd/generate`, from assets/agents/icons), `<id>.light.svg` and `<id>.dark.svg` each.
 * The app keeps no list of which agents have one: a new icon is a new pair of files. The logos are third-party marks,
 * not under the GPL (desktop/TRADEMARKS.md, assets/agents/icons/attributions.json). The reference above declares
 * Vite's glob import for every package that compiles this one.
 */
import type { ImageIcon } from "@koe/shell";

const files: Readonly<Record<string, string>> = import.meta.glob<string>("../assets/agents/*.svg", { query: "?url", import: "default", eager: true });

const FILE = /\/([^/]+)\.(light|dark)\.svg$/;

/** The id of the icon of an agent the source has none of its own for (a `user-…` agent, one this app does not know). */
export const GENERIC_AGENT_ID = "generic";

/** The icons in `files` (a path → its URL), by id: only the ids with both variants. */
export function indexAgentIcons(found: Readonly<Record<string, string>>): ReadonlyMap<string, ImageIcon> {
  const variants = new Map<string, Partial<Record<"light" | "dark", string>>>();
  for (const [path, url] of Object.entries(found)) {
    const match = FILE.exec(path);
    if (match === null) continue;
    const id = match[1]!;
    variants.set(id, { ...variants.get(id), [match[2] as "light" | "dark"]: url });
  }
  const icons = new Map<string, ImageIcon>();
  for (const [id, { light, dark }] of variants) if (light !== undefined && dark !== undefined) icons.set(id, { image: light, dark });
  return icons;
}

/** Every icon of the source, by catalogue id, the generic one included. */
export const AGENT_ICONS: ReadonlyMap<string, ImageIcon> = indexAgentIcons(files);

const GENERIC = AGENT_ICONS.get(GENERIC_AGENT_ID);
if (GENERIC === undefined) throw new Error(`assets/agents has no ${GENERIC_AGENT_ID}.light.svg and ${GENERIC_AGENT_ID}.dark.svg: run the generator`);

/** The icon of the agent `id` (a catalogue id, or a native agent's provider): its own, else the generic one. */
export function agentLogo(id: string): ImageIcon {
  return AGENT_ICONS.get(id) ?? GENERIC!;
}
