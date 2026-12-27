/*
 * @koe/project: the work in the project in the desktop app. The agent's, shell and process terminals with
 * a terminal open on one device, the files and the editor (the Mac's Monaco), git, the project's processes, the web view
 * and the engine's `webview.*` and `editor.*` calls. Everything goes over KoeWire to each session's engine: the app
 * reads no disk and runs neither git nor processes by itself. It plugs into the window with one `Feature`.
 */
import { setSessionWebOpener } from "@koe/sessions";
import { followUnsaved } from "./common/unsaved";
import { ImageView } from "./files/ImageView";
import { slot, type Feature } from "@koe/shell";
import { EditorCalls } from "./files/EditorCalls";
import { filesTab } from "./files/FilesTab";
import { openFileTarget } from "./files/openSessionFile";
import { gitStatusBarSlot } from "./git/GitStatusSummary";
import { gitTab } from "./git/GitTab";
import { gitTarget } from "./git/openGitTab";
import { processChipsSlot, processDockSlot } from "./processes/ProcessBar";
import { processLists } from "./processes/ProcessList";
import { processesBadgeSlot } from "./processes/ProcessesBadge";
import { agentTerminalSlot } from "./tabs/AgentTerminal";
import { islandActionsSlot } from "./tabs/islandActions";
import { shellTab } from "./tabs/ShellTab";
import { terminalsOf } from "./terminals/Terminals";
import { WebViewCalls } from "./web/WebViewCalls";
import { followClosedPages, followFocusedPages, openInWebTab, webPagesOf } from "./web/WebPages";
import { webTab } from "./web/WebTab";

export {
  TerminalSlot,
  type TerminalDriverInfo,
  type TerminalFeed,
  type TerminalFrame,
  type TerminalKey,
  terminalKeyText,
} from "./terminals/TerminalFeed";
export {
  MAX_INPUT_CHUNK_BYTES,
  MAX_QUEUED_TERMINAL_BYTES,
  type OpenTerminalOptions,
  TerminalRegistry,
  type TerminalRegistryOptions,
} from "./terminals/TerminalRegistry";
export { type TerminalHandle, type TerminalSink, Terminals, terminalsOf } from "./terminals/Terminals";
export {
  type KeyboardStyle,
  RESIZE_SETTLE_MS,
  TerminalController,
  type TerminalControllerOptions,
  type TerminalPhase,
  type TerminalSystem,
  type TerminalViewState,
  shortcutOf,
} from "./terminals/TerminalController";
export type { TerminalEmulator, TerminalEmulatorFactory, TerminalSize } from "./terminals/TerminalEmulator";
export {
  SYSTEM_TERMINAL,
  SYSTEM_TIMERS,
  type TerminalEnvironment,
  type TerminalTimers,
  setTerminalEnvironment,
  systemKeyboard,
  terminalEnvironmentOf,
} from "./terminals/terminalEnvironment";
export { TerminalView, type TerminalViewProps } from "./terminals/TerminalView";
export { TERMINAL_SCROLLBACK, XtermEmulator } from "./terminals/XtermEmulator";
export { AgentTerminal, type AgentTerminalProps, agentTerminalFailure, agentTerminalSlot } from "./tabs/AgentTerminal";
export { CloseTerminalAction, ShellTab, shellTab } from "./tabs/ShellTab";
export { ConfirmDialog, type ConfirmDialogProps } from "./common/ConfirmDialog";
export { ProcessList, ProcessScopeRef, processLists } from "./processes/ProcessList";
export { ProjectProcessesBadge, runningProcesses } from "./processes/ProcessesBadge";
export { ProcessDraft, ProcessDraftError, ProcessPhase, processDraftErrorText, processPhase } from "./processes/ProcessDraft";
export { PROCESS_CHIPS_ORDER, ProcessBar, ProcessDock, processChipsSlot, processDockSlot } from "./processes/ProcessBar";
export { DOCK_HEIGHT, ProcessDocks, type ProjectDock, dockHeight, processDocksOf, useProcessDock } from "./processes/processDock";
export { type ProcessMenuItem, ProcessesPanel, processMenuItems, shownProcess } from "./processes/ProcessesPanel";
export {
  type DiffPosition,
  type MonacoConfig,
  MonacoBridge,
  type MonacoEditorState,
  type MonacoEvents,
  type MonacoFrame as MonacoPageFrame,
  type MonacoHost,
  type MonacoMessage,
  iframeFrame,
  messageHandlersSource,
} from "./monaco/MonacoBridge";
export { MonacoFrame, type MonacoFrameProps, monacoTheme } from "./monaco/MonacoFrame";
export { monacoLanguageFor } from "./monaco/monacoLanguage";
export {
  MONACO_HANDLERS,
  MONACO_PAGE_FILES,
  MONACO_PAGE_FUNCTIONS,
  MONACO_PATH,
  type MonacoHandler,
  type MonacoPage,
  monacoPageUrl,
} from "./monaco/monacoPages";
export { FilesSystem, PROJECT_PLUGIN } from "./files/filesSystem";
export {
  type EditorRange,
  type FileView,
  type FilePreview,
  type FilesCalls,
  FilesModel,
  type FilesSnapshot,
  type FolderState,
  type OpenFile,
  type PreviewPlace,
  type PreviewProblem,
  type PreviewSource,
  REMOTE_PREVIEWS,
  childPath,
  fileName,
} from "./files/FilesModel";
export { FilesMemory, filesMemoryOf } from "./files/FilesMemory";
export { type EditorView, EditorViews, editorViewsOf } from "./files/EditorViews";
export { EditorCalls, MISSING_PATH as EDITOR_MISSING_PATH, relativePath } from "./files/EditorCalls";
export {
  type OpenFileRange,
  type OpenSessionFileResult,
  SESSION_NOT_FOUND as EDITOR_SESSION_NOT_FOUND,
  normalizePath,
  openFileTarget,
  openSessionFile,
  resolvePath,
} from "./files/openSessionFile";
export { filesCalls, formatBytes } from "./files/filesCalls";
export { CHUNK_BYTES, type ChunkReader, DOWNLOAD_RESTARTS, type DownloadOptions, type DownloadResult, type FileVersion, downloadCopy, fileVersion } from "./files/fileDownload";
export { PREVIEW_PROGRESS_THRESHOLD, type PreviewMode, type PreviewShow, previewOf, previewShowsProgress } from "./files/filePreview";
export { PreviewFolder, type PreviewFolderApi, type PreviewFile } from "./files/previewFolder";
export { type ChangedListener, ClientWatches, EngineWatches, type Following, type WatchKind, type WatchScope, watchesByClient } from "./common/EngineWatches";
export { fileWatchesOf } from "./files/FileWatches";
export { type GitScope, type GitWatches, gitWatchesOf } from "./git/GitWatches";
export {
  type ConsoleEntry,
  type ConsoleReadOptions,
  PATTERN_WORKER_SOURCE,
  type PatternMatcher,
  PatternTooSlow,
  type PatternWorker,
  WebConsole,
  browserPatternWorker,
  inlinePatternMatcher,
  workerPatternMatcher,
} from "./web/WebConsole";
export {
  MAX_PAGE_ID_LENGTH,
  type PageBounds,
  type PageHistoryAction,
  type PageWebViewCapabilities,
  PageWebViewError,
  type PageWebViewIpc,
  type PageWebViews,
  type WebEvent,
  corePageWebViews,
  loadFailureMessage,
  pageIdOf,
  recordInConsole,
  tauriPageWebViewIpc,
} from "./web/PageWebViews";
export {
  type WebHistoryOutcome,
  type WebPage,
  type WebPageOrigin,
  WebPages,
  type WebPresentation,
  hostOf,
  isWebUrl,
  openInWebTab,
  setPageWebViews,
  webPageTitle,
  webPagesOf,
  webPresentation,
} from "./web/WebPages";
export {
  ENGINE_WITHOUT_TUNNEL as WEBVIEW_ENGINE_WITHOUT_TUNNEL,
  INVALID_URL as WEBVIEW_INVALID_URL,
  MISSING_SESSION as WEBVIEW_MISSING_SESSION,
  NOT_OPEN as WEBVIEW_NOT_OPEN,
  NOT_OPEN_OR_VISIBLE as WEBVIEW_NOT_OPEN_OR_VISIBLE,
  NOT_READY as WEBVIEW_NOT_READY,
  NO_NEXT_PAGE as WEBVIEW_NO_NEXT_PAGE,
  NO_PREVIOUS_PAGE as WEBVIEW_NO_PREVIOUS_PAGE,
  PATTERN_TOO_SLOW as WEBVIEW_PATTERN_TOO_SLOW,
  URL_OR_NAV_ACTION as WEBVIEW_URL_OR_NAV_ACTION,
  WebViewCalls,
  show as showWebTab,
} from "./web/WebViewCalls";
export { CloseWebPageAction, WebTab, webTab } from "./web/WebTab";
export { GitChangeKind, GitDiffParser, type GitFileDiff, addedLines, hunkHeader, parseGitDiff, removedLines } from "./git/GitDiffParser";
export { type GitFile, type GitSections, type GitSummary, gitFileKey, gitFileName, gitSections, gitSummary } from "./git/GitChanges";
export {
  type GitProblem,
  type GitRepoPhase,
  type GitRepoState,
  GitRepositories,
  type GitRequest,
  LOADING_GIT_REPO,
  gitRepositoriesOf,
} from "./git/GitRepositories";
export { type GitRepoSummary, GitSummaries, type SessionGitSummaries, gitSummariesOf } from "./git/GitSummaries";
export { useGitRepository, useGitSummaries } from "./git/useGitRepository";
export { type GitCalls, gitCalls, gitRefusalMessage } from "./git/gitCalls";
export { GitTabMemory, type GitTabRequest, type GitTabSession, gitTabMemoryOf } from "./git/GitTabMemory";
export { GitDiffDetail, type GitDiffDetailProps, isNewFile } from "./git/GitDiffDetail";
export { GitTab, chosenFile, commitFiles, gitLetterColor, gitTab } from "./git/GitTab";
export { gitScopePrefix, inGitScope, scopePathspec, scopedPath, scopedSections } from "./git/GitScope";
export { GIT_TARGET_ID, type GitTargetData, gitTarget, isCommitSha, openGitTab } from "./git/openGitTab";
export { GitStatusBar, type GitSummaryLine, gitStatusBarSlot, gitSummaryLines } from "./git/GitStatusSummary";
export { FileTree, gitColorOf } from "./files/FileTree";
export { FilesTab, filesTab, isSaveShortcut } from "./files/FilesTab";
export { ImageView, type ImageSource, MAX_ZOOM, MIN_ZOOM, ZOOM_STEP } from "./files/ImageView";
export { type PdfDocument, PdfDocuments, type PdfPage, type PdfRangeReader } from "./files/pdfDocuments";
export { ProcessEditor } from "./processes/ProcessEditor";
export { type ProcessAction, ProcessCalls } from "./processes/processCalls";
export {
  type ProcessDotColor,
  ProcessStateDot,
  ProcessStateLabel,
  type ProcessStateView,
  processStateView,
} from "./processes/processState";

/**
 * The project feature for a system whose page webview captures (`screenshot`) or not: `screenshot` is announced and
 * `webview.screenshot` registered only then. The app gives what the core says (`web_capabilities`, its
 * `native::SCREENSHOT`), read before the features are composed (app/src/main.tsx).
 */
export function createProjectFeature(o: { screenshot: boolean }): Feature {
  /** The engine's `webview.*` and `editor.*` calls: one value for every app, bound to the app that starts. */
  const webViewCalls = new WebViewCalls({ screenshot: o.screenshot });
  const editorCalls = new EditorCalls();
  return {
    id: "project",
    deviceCapabilities: ["webview", "console_logs", "editor", ...(o.screenshot ? (["screenshot"] as const) : [])],
    // The Mac's Shell, Files, Git and Web tabs.
    tabs: [shellTab, filesTab, gitTab, webTab],
    // The engine's calls to this computer about the session's page and editor.
    deviceMethods: [...webViewCalls.handlers, ...editorCalls.handlers],
    // The agent's terminal in the Agent tab, behind the header's Chat or Terminal.
    // The processes' chips in the project bar, after the plans, and their dock above it.
    // The git summary in the Agent tab's status bar.
    slots: [slot("session.image", { id: "image", order: 0, render: ({url, path, bytes}) => <ImageView path={path} source={{url}} bytes={bytes} chat /> }), agentTerminalSlot, processChipsSlot, processDockSlot, processesBadgeSlot, gitStatusBarSlot, islandActionsSlot],
    // The Git tab on a repository or a commit, and the Files tab on a file at its line (the chat's «Abrir en
    // Archivos»), for the packages that do not depend on this one.
    notificationTargets: [gitTarget, openFileTarget],
    // A project's processes, kept by `process.upsert` / `process.removed`.
    heldLists: [processLists],
    start(app) {
      // These, and every other per-app piece (watches, summaries, the tabs' memories), forget the engines that
      // leave the registry as they are made.
      const terminals = terminalsOf(app.client);
      const pages = webPagesOf(app);
      const unbindWeb = webViewCalls.bind(app);
      const unbindEditor = editorCalls.bind(app);
      // A remote engine's loopback link of a session (its terminal, chat, `browser.open_url`) opens in its Web tab.
      const unsetLinks = setSessionWebOpener(app.client, (ref, url) => openInWebTab(app, ref, url));
      // A page that goes leaves its session's panels.
      const unfollowPages = followClosedPages(app);
      const unfollowFocus = followFocusedPages(app);
      const unfollowUnsaved = followUnsaved(app);
      return () => {
        unfollowUnsaved();
        unfollowFocus();
        unfollowPages();
        unsetLinks();
        unbindEditor();
        unbindWeb();
        pages.stop();
        terminals.close();
      };
    },
  };
}

/** The project feature over a page webview that captures, as on every system the app runs on: the package's tests. */
export const projectFeature: Feature = createProjectFeature({ screenshot: true });
