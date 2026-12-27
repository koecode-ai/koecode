/*
 * The KoeCode guide of the desktop app. Its one source is the monorepo's assets/guide/source, the same as the Apple
 * and Android apps'; the build generates the desktop's pages from it (vite/guide.ts, module `virtual:koe-guide`), so
 * nothing of the guide is written here and the guide works offline. Sections, their order, titles and symbols come
 * from the generated index; each page's body is its Markdown in the app's language. «Novedades» (`body: false`) is
 * the release notes (whatsNew.ts) instead of a page body.
 */
/// <reference path="./guideModule.d.ts" />
import { StateValue, type ReadonlyState } from "@koe/koewire-client";
import { type SymbolName, resolveSymbol } from "@koe/shell";
import { index, pages } from "virtual:koe-guide";

/** A page's id, as the guide's index names it. */
export type GuidePage = string;

/** The pages the app's code names (the rest only the index does): the first, and the empty home's voice and Koe. */
export const GUIDE_QUICKSTART: GuidePage = "quickstart";
export const GUIDE_VOICE: GuidePage = "voice";
export const GUIDE_KOE: GuidePage = "koe";

/** A page of the index, in a language. */
export interface GuideEntry {
  readonly id: GuidePage;
  readonly title: string;
  /** The desktop's icon for the page's SF Symbol (a test checks every one has it). */
  readonly symbol: SymbolName | undefined;
  /** False for «Novedades», which the app builds from its release notes. */
  readonly hasBody: boolean;
}

/** A section of the index, in a language. */
export interface GuideSection {
  readonly id: string;
  readonly title: string;
  readonly pages: readonly GuideEntry[];
}

/** The languages the guide is written in; any other shows the first (English). */
export const GUIDE_LANGUAGES: readonly string[] = index.languages;

/** The guide's language for the app's: its own if the guide has it, else the first. */
export function guideLanguage(language: string): string {
  const base = language.split(/[-_]/)[0]!.toLowerCase();
  return GUIDE_LANGUAGES.includes(base) ? base : GUIDE_LANGUAGES[0]!;
}

function localized(text: Readonly<Record<string, string>>, language: string): string {
  return text[guideLanguage(language)] ?? text[GUIDE_LANGUAGES[0]!] ?? "";
}

/** The sections in their order, with their pages, titled in `language`. */
export function guideSections(language: string): readonly GuideSection[] {
  return index.sections.map((section) => ({
    id: section.id,
    title: localized(section.title, language),
    pages: section.pages.map((page) => ({
      id: page.id,
      title: localized(page.title, language),
      symbol: resolveSymbol(page.symbol),
      hasBody: page.body !== false,
    })),
  }));
}

/** Every page, in the guide's order. */
export const GUIDE_PAGES: readonly GuidePage[] = index.sections.flatMap((section) => section.pages.map((page) => page.id));

/** Whether `id` is a page of the guide. */
export function isGuidePage(id: unknown): id is GuidePage {
  return typeof id === "string" && GUIDE_PAGES.includes(id);
}

/** A page of the index in `language`, or undefined if the guide has no such page. */
export function guideEntry(page: GuidePage, language: string): GuideEntry | undefined {
  for (const section of guideSections(language)) {
    const entry = section.pages.find((candidate) => candidate.id === page);
    if (entry !== undefined) return entry;
  }
  return undefined;
}

/**
 * The Mac's page illustrations, used as they are from its asset catalog (apple/Shared/Assets.xcassets/Guide,
 * `guide-<page>.imageset/guide-<page>-<light|dark>.svg`): Vite bundles them, nothing is copied into desktop/.
 */
const art: Readonly<Record<string, string>> = import.meta.glob<string>("../../../../apple/Shared/Assets.xcassets/Guide/*.imageset/*.svg", {
  query: "?url",
  import: "default",
  eager: true,
});

const ART_FILE = /guide-([a-z-]+)-(light|dark)\.svg$/;

/** A page's illustration, in the light and the dark appearance. */
export interface GuideIllustration {
  readonly light: string;
  readonly dark: string;
}

function indexArt(files: Readonly<Record<string, string>>): ReadonlyMap<string, GuideIllustration> {
  const found = new Map<string, Partial<Record<"light" | "dark", string>>>();
  for (const [path, url] of Object.entries(files)) {
    const match = ART_FILE.exec(path);
    if (match === null) continue;
    found.set(match[1]!, { ...found.get(match[1]!), [match[2]!]: url });
  }
  const drawn = new Map<string, GuideIllustration>();
  for (const [page, { light, dark }] of found) if (light !== undefined && dark !== undefined) drawn.set(page, { light, dark });
  return drawn;
}

const PAGE_ART = indexArt(art);

/** The illustration over a page, as the Mac shows it; none for a page without a drawing (or without a body). */
export function guideIllustration(page: GuidePage): GuideIllustration | undefined {
  return PAGE_ART.get(page);
}

/** The page's Markdown in `language` (the first language's for any other), or null for «Novedades» and a missing page. */
export function guidePageBody(page: GuidePage, language: string): string | null {
  return pages[`${page}.${guideLanguage(language)}`] ?? null;
}

/** The page a `koe-guide:<page>` link points to, as the Mac's links between pages. */
export function guideLinkTarget(href: string): GuidePage | undefined {
  if (!href.startsWith("koe-guide:")) return undefined;
  const page = href.slice("koe-guide:".length);
  return isGuidePage(page) ? page : undefined;
}

const shownPage = new StateValue<GuidePage>(GUIDE_QUICKSTART);

/** The page the guide shows. */
export const guidePage: ReadonlyState<GuidePage> = shownPage;

/** Shows `page` in the guide (it does not open the guide). */
export function selectGuidePage(page: GuidePage): void {
  shownPage.set(page);
}
