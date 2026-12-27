/**
 * The guide as the window gets it: the module `virtual:koe-guide` of vite/guide.ts (`guidePages()`), which runs the
 * guide's generator for the desktop (assets/guide, target `desktop`) on every build. Its shape is the generator's
 * `guide-index.json` (assets/guide/README.md).
 */
declare module "virtual:koe-guide" {
  /** A text in each language of the guide. */
  export type GuideText = Readonly<Record<string, string>>;

  export interface GeneratedGuidePage {
    readonly id: string;
    readonly title: GuideText;
    /** An SF Symbol name, drawn with the desktop's icon of that name (@koe/shell's SYMBOLS). */
    readonly symbol: string;
    /** False for the page the app builds itself («Novedades»); true when absent. */
    readonly body?: boolean;
  }

  export interface GeneratedGuideSection {
    readonly id: string;
    readonly title: GuideText;
    readonly pages: readonly GeneratedGuidePage[];
  }

  export interface GeneratedGuideIndex {
    readonly schema: number;
    readonly target: string;
    /** The guide's languages; the first is the one shown for any other. */
    readonly languages: readonly string[];
    readonly sections: readonly GeneratedGuideSection[];
  }

  export const index: GeneratedGuideIndex;
  /** Every page's Markdown, by `<page>.<language>`. */
  export const pages: Readonly<Record<string, string>>;
}
