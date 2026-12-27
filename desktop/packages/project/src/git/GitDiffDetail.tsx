/*
 * The Git tab's detail: the file chosen in the list in the Mac's diff editor
 * (`monaco-diff.html`), `HEAD` on the left and the working tree on the right, as the Mac's `GitDiffDetailView`. Side by
 * side or inline at the user's choice, with the previous and next change. A new file (untracked or added) comes whole,
 * inline, with «Archivo nuevo»; a renamed one says where it comes from, and its `HEAD` version is the old path's.
 *
 * The right side is editable: Ctrl+S / ⌘S in Monaco, anywhere in the detail, or the Save button write it with
 * `git.save`, and the repository loads again (the list's `+N −M`, the diff). One page serves every file, as the Mac's.
 * A save names the version its text was typed over (`if_version`): when the file is another one by then, nothing is
 * written and the detail asks, as the Files tab.
 *
 * What is typed goes to the session's drafts ({@link GitDrafts}) and comes back with its file. When the repository moves
 * (`git.changed`), the open file is read again, unless the user has unsaved edits in it, also those typed while it is read.
 *
 * A past commit (`sha`) shows its parent's version against the commit's (`git.content` `commit_parent` and
 * `commit`), read only, as the Mac's `DiffContentSource.commit`.
 */
import { EmptyState, IconButton, type IconName, Notice, PanelHeader, Segmented, StatusDot, useApp, useStateValue } from "@koe/shell";
import { useActionProblemText } from "@koe/sessions";
import type { ActionResult } from "@koe/state";
import { useText } from "@koe/texts";
import { useCallback, useEffect, useLayoutEffect, useRef, useState } from "react";
import { ConfirmDialog } from "../common/ConfirmDialog";
import { changedOnEngine } from "../files/FilesModel";
import { isSaveShortcut } from "../files/FilesTab";
import type { DiffPosition, MonacoBridge, MonacoConfig } from "../monaco/MonacoBridge";
import { MonacoFrame, monacoTheme } from "../monaco/MonacoFrame";
import { monacoLanguageFor } from "../monaco/monacoLanguage";
import { terminalEnvironmentOf } from "../terminals/terminalEnvironment";
import { type GitFile, gitFileKey, gitFileName } from "./GitChanges";
import { GitChangeKind, addedLines, removedLines } from "./GitDiffParser";
import type { GitDraftBase, GitDrafts } from "./GitDrafts";
import type { GitTabMemory } from "./GitTabMemory";
import type { GitCalls } from "./gitCalls";

/** What the diff shows of the chosen file. */
type DiffView =
  | { readonly key: string; readonly phase: "loading" }
  | { readonly key: string; readonly phase: "ready"; readonly version: number }
  | { readonly key: string; readonly phase: "too_large" }
  | { readonly key: string; readonly phase: "failed"; readonly result: ActionResult<unknown> };

/** The two sides as last read (or saved), and whether the working tree has the file. */
interface Loaded {
  readonly key: string;
  readonly repoRoot: string;
  readonly file: GitFile;
  signature: string | GitFile;
  readonly original: string;
  readonly workingExists: boolean;
  /** The working tree's text, which what is typed goes over. */
  readonly base: GitDraftBase;
  readonly version: number;
}

/** A text to save in the working tree, over the one it was typed over. */
interface Save {
  readonly loaded: Loaded;
  readonly text: string;
}

const NO_POSITION: DiffPosition = { index: -1, total: 0 };

/** A file the diff shows whole, with nothing on the left. */
export function isNewFile(file: Pick<GitFile, "kind">): boolean {
  return file.kind === GitChangeKind.Untracked || file.kind === GitChangeKind.Added;
}

export interface GitDiffDetailProps {
  connected: boolean;
  readonly calls: GitCalls;
  readonly repoRoot: string;
  readonly file: GitFile | undefined;
  readonly memory: GitTabMemory;
  /** The session's unsaved texts. */
  readonly drafts: GitDrafts;
  /** The commit shown, read only; undefined: the working tree. The detail is made again when it changes. */
  readonly sha?: string | undefined;
  /** A save was done: the repository loads again. */
  onSaved(): void;
}

export function GitDiffDetail({ connected, calls, repoRoot, file, memory, drafts, sha, onSaved }: GitDiffDetailProps) {
  const app = useApp();
  const t = useText();
  const problemText = useActionProblemText();
  const keyboard = terminalEnvironmentOf(app.client).keyboard;
  const key = file === undefined ? undefined : `${repoRoot}\n${gitFileKey(file)}`;
  // Untracked rows have no diff. Each repository refresh supplies a new row even when only the content changed.
  const signature = file?.kind === GitChangeKind.Untracked ? file : file === undefined ? "" : `${file.kind}\n${file.oldPath ?? ""}\n${JSON.stringify(file.hunks)}`;
  const fresh = file !== undefined && isNewFile(file);

  const [view, setView] = useState<DiffView | undefined>(undefined);
  const [wanted, setWanted] = useState(false);
  const [sideBySide, setSideBySideState] = useState(memory.sideBySide);
  const [position, setPosition] = useState<DiffPosition>(NO_POSITION);
  const [saveError, setSaveError] = useState<ActionResult<unknown> | undefined>(undefined);
  const [saving, setSaving] = useState(false);
  /** The save that found another program's version and wrote nothing: the user chooses. */
  const [conflict, setConflict] = useState<Save | undefined>(undefined);
  const saves = useRef<Promise<void>>(Promise.resolve());
  const [config] = useState<MonacoConfig>(() => ({ theme: monacoTheme(), lineNumbers: true, minimap: false, readOnly: sha !== undefined, fontSize: 13 }));
  const bridge = useRef<MonacoBridge | undefined>(undefined);
  const [bridgeVersion, setBridgeVersion] = useState(0);
  const loaded = useRef<Loaded | undefined>(undefined);
  const pushed = useRef<Loaded | undefined>(undefined);
  const versions = useRef(0);
  const latest = useRef({ file, key, fresh, sideBySide });
  latest.current = { file, key, fresh, sideBySide };
  const unsaved = useStateValue(drafts.all).some((draft) => sha === undefined && draft.repoRoot === repoRoot && draft.file.path === file?.path);
  const discarded = loaded.current?.base.discarded === true;
  /** The unsaved text of `path`; a commit is read only. */
  const draftOf = useCallback((path: string) => (sha === undefined ? drafts.of(repoRoot, path) : undefined), [drafts, repoRoot, sha]);

  /** What Monaco holds of the file in it goes to the drafts (the page answers at once: same origin). */
  const keepTyped = useCallback(() => {
    const shown = pushed.current;
    const text = shown?.workingExists === true ? bridge.current?.editedModifiedContent() : undefined;
    if (shown !== undefined && text !== undefined) drafts.typed({ repoRoot: shown.repoRoot, file: shown.file, base: shown.base, text });
  }, [drafts]);
  // Leaving the tab. A layout effect, so the page is still there when it is read.
  useLayoutEffect(() => keepTyped, [keepTyped]);

  // --- reading the two sides -----------------------------------------------------------------------------------------
  useEffect(() => {
    if (file === undefined || key === undefined) return;
    let cancelled = false;
    // What was typed over discarded changes goes with them: the file is read anew.
    const before = loaded.current?.base.discarded === true ? undefined : loaded.current;
    const same = before?.key === key;
    if (same && before.signature === signature) {
      // Back to the file Monaco still holds (another one was chosen and left before it loaded).
      setView({ key, phase: "ready", version: before.version });
      return;
    }
    if (!same) {
      setView({ key, phase: "loading" });
      setSaveError(undefined);
      setPosition(NO_POSITION);
    } else {
      // Also back from another file that was chosen and did not load.
      setView({ key, phase: "ready", version: before.version });
    }
    void (async () => {
      // The repository moved under an open file: read again, or, while the user is editing it, once nothing is unsaved.
      if (same) {
        keepTyped();
        if (draftOf(file.path) !== undefined) return;
      }
      const [head, working] =
        sha === undefined
          ? await Promise.all([
              file.kind === GitChangeKind.Untracked ? undefined : calls.content(repoRoot, file.oldPath ?? file.path, "head"),
              calls.content(repoRoot, file.path, "working"),
            ])
          : await Promise.all([
              file.kind === GitChangeKind.Added ? undefined : calls.content(repoRoot, file.oldPath ?? file.path, "commit_parent", sha),
              file.kind === GitChangeKind.Deleted ? undefined : calls.content(repoRoot, file.path, "commit", sha),
            ]);
      if (cancelled) return;
      for (const result of [head, working]) {
        if (result !== undefined && result.kind !== "done") {
          if (!same) setView({ key, phase: "failed", result });
          return;
        }
      }
      const headValue = head?.kind === "done" ? head.value : undefined;
      const workingValue = working?.kind === "done" ? working.value : undefined;
      if (headValue?.tooLarge === true || workingValue?.tooLarge === true) {
        setView({ key, phase: "too_large" });
        return;
      }
      const original = headValue?.content ?? "";
      const modified = workingValue?.content ?? "";
      keepTyped();
      const draft = draftOf(file.path);
      // Typed while it was read.
      if (same && draft !== undefined) return;
      if (same && before.original === original && before.base.text === modified) {
        // Nothing new for the editor (a save of ours coming back).
        before.signature = signature;
        return;
      }
      versions.current += 1;
      const version = versions.current;
      // A commit is read only: nothing to save.
      const base = draft?.base ?? { text: modified, version: workingValue?.version, discarded: false };
      loaded.current = { key, repoRoot, file, signature, original, workingExists: sha === undefined && (draft !== undefined || workingValue?.content !== undefined), base, version };
      setView({ key, phase: "ready", version });
      setWanted(true);
    })();
    return () => {
      cancelled = true;
    };
    // `file` is read through `key` and `signature`; `unsaved` going off reads what waited for it.
  }, [key, signature, calls, repoRoot, sha, draftOf, keepTyped, discarded, unsaved]);

  // --- into Monaco -----------------------------------------------------------------------------------------------------
  useEffect(() => {
    const editor = bridge.current;
    const read = loaded.current;
    if (view?.phase !== "ready" || editor === undefined || read === undefined || read.key !== view.key || pushed.current === read) return;
    keepTyped();
    const draft = draftOf(read.file.path);
    // Typed until this moment, over the text this one would replace: it is saved over that one, not over the one just read.
    const now = draft === undefined || draft.base === read.base ? read : { ...read, base: draft.base };
    loaded.current = now;
    pushed.current = now;
    const { file: shown, fresh: isFresh, sideBySide: wide } = latest.current;
    if (shown !== undefined) editor.setLanguage(monacoLanguageFor(gitFileName(shown.path).name));
    editor.setSideBySide(isFresh ? false : wide);
    editor.setDiffContent(now.original, draft?.text ?? now.base.text);
    editor.resetDiffNavigation();
    setPosition(NO_POSITION);
  }, [view, bridgeVersion, draftOf, keepTyped]);

  const chooseLayout = (wide: boolean) => {
    memory.sideBySide = wide;
    setSideBySideState(wide);
    if (!fresh) bridge.current?.setSideBySide(wide);
  };

  const navigate = async (next: boolean) => {
    const editor = bridge.current;
    if (editor === undefined) return;
    setPosition(await (next ? editor.navigateNextDiff() : editor.navigatePrevDiff()));
  };

  // One at a time: each is over what the one before it wrote.
  const write = useCallback(
    ({ loaded: now, text }: Save, overwrite = false): Promise<void> => {
      saves.current = saves.current.then(async () => {
        // Over a version nobody knows, writing would be writing over any: the user is asked.
        if (!overwrite && now.base.version === undefined) return setConflict({ loaded: now, text });
        setSaving(true);
        const result = await calls.save(now.repoRoot, now.file.path, text, overwrite ? undefined : now.base.version);
        setSaving(false);
        if (result.kind !== "done") {
          if (changedOnEngine(result)) setConflict({ loaded: now, text });
          else setSaveError(result);
          return;
        }
        drafts.saved(now.base, text, result.value.version);
        setSaveError(undefined);
        onSaved();
      });
      return saves.current;
    },
    [calls, drafts, onSaved],
  );

  // The text, its file and its version are those of what Monaco holds: another file may be chosen, and not in it yet.
  const save = useCallback(
    async (content?: string) => {
      const now = pushed.current;
      if (now === undefined || now.key !== latest.current.key || !now.workingExists) return;
      keepTyped();
      // Nothing typed: nothing to save.
      if (draftOf(now.file.path) === undefined) return;
      const text = content ?? (await bridge.current?.currentModifiedContent());
      if (text !== undefined) await write({ loaded: now, text });
    },
    [write, keepTyped, draftOf],
  );

  const showing = file !== undefined && view !== undefined && view.key === key && view.phase === "ready";
  const editable = connected && showing && loaded.current?.workingExists === true;

  return (
    <section
      className="koe-git-detail"
      data-file={file?.path}
      onKeyDown={(event) => {
        if (!isSaveShortcut(event, keyboard)) return;
        event.preventDefault();
        if (editable) void save();
      }}
    >
      {file === undefined ? null : (
        <PanelHeader
          className="koe-git-detail-header"
          title={
            <span className="koe-git-detail-title">
              <span className="koe-git-file">
                <span className="koe-git-path" title={file.path}>
                  {file.path}
                </span>
                {unsaved ? <StatusDot tint="orange" label={t("files_modified")} className="koe-git-unsaved" /> : null}
              </span>
              {file.oldPath === undefined ? null : (
                <span className="koe-git-renamed" data-note="renamed">
                  {t("git_renamed_from", file.oldPath)}
                </span>
              )}
            </span>
          }
          actions={
            <>
              {fresh ? (
                <span className="koe-git-new-file" data-note="new-file">
                  {t("git_new_file")}
                </span>
              ) : (
                <>
                  <Segmented
                    className="koe-git-layout"
                    size="sm"
                    aria-label={t("git_diff_view")}
                    value={sideBySide ? "side-by-side" : "inline"}
                    onChange={(layout) => chooseLayout(layout === "side-by-side")}
                    items={[
                      { value: "side-by-side", label: t("git_side_by_side"), attributes: { "data-layout": "side-by-side" } },
                      { value: "inline", label: t("git_inline"), attributes: { "data-layout": "inline" } },
                    ]}
                  />
                  <span className="koe-git-navigation">
                    <IconButton icon="chevron.up" size="sm" data-action="previous-change" label={t("git_previous_change")} disabled={!showing} onClick={() => void navigate(false)} />
                    {position.total > 0 ? <span className="koe-git-position" data-note="position">{`${position.index + 1}/${position.total}`}</span> : null}
                    <IconButton icon="chevron.down" size="sm" data-action="next-change" label={t("git_next_change")} disabled={!showing} onClick={() => void navigate(true)} />
                  </span>
                </>
              )}
              <span className="koe-git-counts">
                {addedLines(file.hunks) > 0 ? <span data-count="added">{`+${addedLines(file.hunks)}`}</span> : null}
                {removedLines(file.hunks) > 0 ? <span data-count="removed">{`−${removedLines(file.hunks)}`}</span> : null}
              </span>
              {sha === undefined ? (
                <IconButton icon="square.and.arrow.down" size="sm" data-action="save" label={t("save")} disabled={!editable || saving} onClick={() => void save()} />
              ) : null}
            </>
          }
        />
      )}
      {saveError === undefined || file === undefined ? null : (
        <Notice tone="error" className="koe-git-notice" data-error="save">
          {t("git_save_failed", problemText(saveError) ?? "")}
        </Notice>
      )}
      <div className="koe-git-viewer">
        {wanted ? (
          <div className="koe-git-diff" data-hidden={!showing}>
            <MonacoFrame
              page="diff"
              config={config}
              onBridge={(b) => {
                bridge.current = b;
                pushed.current = undefined;
                setBridgeVersion((v) => v + 1);
              }}
              events={{
                onModified: keepTyped,
                onSave: (content) => {
                  if (editable) void save(content);
                },
              }}
            />
          </div>
        ) : null}
        {showing ? null : (
          <div className="koe-git-layer">
            <DiffPlaceholder file={file} view={view?.key === key ? view : undefined} />
          </div>
        )}
      </div>
      {conflict === undefined ? null : (
        <ConfirmDialog
          title={t("files_overwrite_title")}
          message={t("files_overwrite_message")}
          confirm={t("files_overwrite")}
          cancel={t("project_context_keep_editing")}
          destructive
          disabled={!connected}
          onConfirm={() => {
            setConflict(undefined);
            void write(conflict, true);
          }}
          onCancel={() => setConflict(undefined)}
        />
      )}
    </section>
  );
}

/** The diff's empty states, as the Mac's (`GitDiffSplitView.swift`): the hint, too large, unreadable, loading. */
function Placeholder({ note, symbol, headline, message, alert = false, busy = false }: { note: string; symbol: IconName; headline?: string; message: string; alert?: boolean; busy?: boolean }) {
  return (
    <EmptyState
      className="koe-git-placeholder"
      data-note={note}
      role={alert ? "alert" : undefined}
      aria-busy={busy || undefined}
      symbol={symbol}
      headline={headline ?? null}
      footer={message}
    />
  );
}

function DiffPlaceholder({ file, view }: { file: GitFile | undefined; view: DiffView | undefined }) {
  const t = useText();
  const problemText = useActionProblemText();
  if (file === undefined) return <Placeholder note="select-file" symbol="doc.text.magnifyingglass" headline={t("git_select_file")} message={t("git_select_file_hint")} />;
  switch (view?.phase) {
    case "too_large":
      return <Placeholder note="too-large" symbol="doc.text" message={t("git_content_too_large")} />;
    case "failed":
      return <Placeholder note="read-failed" symbol="exclamationmark.triangle" message={problemText(view.result) ?? ""} alert />;
    default:
      return <Placeholder note="loading" symbol="doc.text" message={t("loading")} busy />;
  }
}
