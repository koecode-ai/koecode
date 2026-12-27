/**
 * The Mac's Monaco pages as the window reaches them. They are not in `desktop/`: the build takes them from
 * `../apple/Shared/Monaco/Resources` and puts them in its output under {@link MONACO_PATH} (vite/monacoResources.ts),
 * so they are served from the window's own origin and the frames that hold them are same-origin.
 *
 * The names below are the pages' contract, as their HTML declares it; `test/MonacoBridgeTest` reads the Mac's
 * files and fails if one of them is no longer there.
 */

/** Where the build puts the Mac's resources, relative to the window's root. */
export const MONACO_PATH = "monaco/";

/** The two pages: the editor (`monaco-editor.html`) and the diff (`monaco-diff.html`). */
export type MonacoPage = "editor" | "diff";

/** The file of each page inside the Mac's resources. */
export const MONACO_PAGE_FILES: Readonly<Record<MonacoPage, string>> = {
  editor: "monaco-editor.html",
  diff: "monaco-diff.html",
};

/** The page's URL in the window: `/monaco/monaco-editor.html`, `/monaco/monaco-diff.html`. */
export function monacoPageUrl(page: MonacoPage, base = "/"): string {
  return `${base}${MONACO_PATH}${MONACO_PAGE_FILES[page]}`;
}

/** The `window.webkit.messageHandlers` the pages post to. */
export const MONACO_HANDLERS = ["monacoReady", "monacoSave", "monacoModified"] as const;
export type MonacoHandler = (typeof MONACO_HANDLERS)[number];

/** The functions each page exposes, that the bridge calls. */
export const MONACO_PAGE_FUNCTIONS: Readonly<Record<MonacoPage, readonly string[]>> = {
  editor: [
    "initEditor",
    "setContent",
    "getViewState",
    "setLanguage",
    "setTheme",
    "revealLine",
    "revealRange",
    "getEditorState",
  ],
  diff: [
    "initEditor",
    "setDiffContent",
    "setLanguage",
    "setTheme",
    "setSideBySide",
    "navigateNextDiff",
    "navigatePrevDiff",
    "resetDiffNavigation",
  ],
};
