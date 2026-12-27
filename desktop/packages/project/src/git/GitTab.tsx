/*
 * The Git tab: the Mac's `GitDiffSplitView` over KoeWire, with Android's commit. On the left the
 * repository (`git.repos`, with a picker when the folder holds several), its branch, «Preparados» and «Cambios»
 * (unstaged, then untracked) with the Mac's letters and colours, and the commit box; on the right the chosen file's
 * diff ({@link GitDiffDetail}).
 *
 * The changes come from the app's shared state of the repository ({@link useGitRepository}: one `git.watch`, loads
 * only when the fingerprint moves). Staging, unstaging and discarding are `git.action`; what loses changes (discard a
 * file, discard everything, delete an untracked file) asks first, and «Cancelar» sends nothing. «Commit» is
 * `git.commit`, active only with something staged and a message that is not blank; it empties the field when the
 * engine accepts, and keeps it with git's reason when it refuses. After each of them the repository loads again.
 *
 * Without a repository, or when the engine does not answer (`unavailable`, not connected), the tab says so with
 * «Reintentar» instead of loading for ever.
 *
 * The tab also shows a past commit by its sha, read only (`git.commit_diff`, titled with `git.commit_subject`),
 * with «Copia de trabajo» back to the working tree; the rest of the app opens it there through {@link openGitTab}. When
 * the session's folder is inside the repository, the Mac's scope («esta carpeta» / «Todo el repo») limits the list
 * and the «… todo» actions to the folder, and says how many staged files lie outside it (the index is the whole
 * repository's: a commit takes them too).
 */
import {
  Badge,
  Button,
  EmptyState,
  Icon,
  IconButton,
  type IconName,
  ListRow,
  Menu,
  MenuItem,
  Notice,
  PanelHeader,
  type TabContribution,
  TextArea,
  useApp,
  useEngine,
  useSession,
  useStateValue,
} from "@koe/shell";
import { useActionProblemText } from "@koe/sessions";
import { type ActionResult, type SessionRef, refKey } from "@koe/state";
import { useText } from "@koe/texts";
import { type GitActionKind, type GitRepo, RpcMethods } from "@koecode/koewire";
import { type KeyboardEvent, type ReactNode, createContext, useContext, useCallback, useEffect, useId, useMemo, useRef, useState } from "react";
import { ConfirmDialog } from "../common/ConfirmDialog";
import { type GitFile, type GitSections, gitFileKey, gitFileName } from "./GitChanges";
import { GitDiffDetail } from "./GitDiffDetail";
import { GitChangeKind, parseGitDiff } from "./GitDiffParser";
import { gitRepositoriesOf } from "./GitRepositories";
import { type SessionGitSummaries, gitSummariesOf } from "./GitSummaries";
import { gitScopePrefix, inGitScope, scopePathspec, scopedPath, scopedSections } from "./GitScope";
import { gitTabMemoryOf } from "./GitTabMemory";
import { type GitCalls, gitCalls, gitRefusalMessage } from "./gitCalls";
import { useGitRepository } from "./useGitRepository";
import "../common/panes.css";
import "./git.css";

/** The px sizes of the header pickers' symbols: the Mac's 10 pt folder and 8 pt chevron (`GitDiffSplitView.swift`). */
const GIT_PICKER_ICON_SIZE = 10;
const GIT_PICKER_CHEVRON_SIZE = 8;
/** The px size of the past commit banner's symbol: the Mac's .caption2 (`GitDiffSplitView.swift`). */
const GIT_BANNER_ICON_SIZE = 11;

const GitConnected = createContext(false);

/** «Ver todo el repo»: the scope's way out, an accent link as the Mac's (`GitDiffSplitView.swift`). */
function ShowAllButton({ onClick }: { onClick(): void }) {
  const t = useText();
  return (
    <Button variant="link" size="sm" className="koe-git-link" data-action="show-all" onClick={onClick}>
      {t("git_scope_show_all")}
    </Button>
  );
}

/** The Mac's colour of each letter (`GitFileStatus.color`; an untracked file's U is green). */
export function gitLetterColor(kind: GitChangeKind): "green" | "blue" | "red" | "orange" | "purple" {
  switch (kind) {
    case GitChangeKind.Added:
    case GitChangeKind.Untracked:
      return "green";
    case GitChangeKind.Modified:
      return "blue";
    case GitChangeKind.Deleted:
      return "red";
    case GitChangeKind.Renamed:
      return "orange";
    case GitChangeKind.Copied:
      return "purple";
  }
}

/** The repositories of the session's folder, as `git.repos` gave them. */
type Repos = { readonly phase: "loading" } | { readonly phase: "none" } | { readonly phase: "ready"; readonly repos: readonly GitRepo[] };

/** What waits for the user's yes. */
type Pending = { readonly kind: "discard"; readonly file: GitFile } | { readonly kind: "delete"; readonly file: GitFile } | { readonly kind: "discard_all" };

/** The file of `sections` the diff shows: the one chosen, or the same path in the other section (it was just staged or unstaged). */
export function chosenFile(sections: GitSections, key: string | undefined): GitFile | undefined {
  if (key === undefined) return undefined;
  const files = [...sections.staged, ...sections.changes];
  const exact = files.find((file) => gitFileKey(file) === key);
  if (exact !== undefined) return exact;
  const path = key.slice(key.indexOf(":") + 1);
  return files.find((file) => file.path === path);
}

/** `sections` with the files of unsaved texts git no longer lists (committed elsewhere…), so that they can be reached. */
export function withDrafts(sections: GitSections, files: readonly GitFile[]): GitSections {
  const listed = new Set([...sections.staged, ...sections.changes].map((file) => file.path));
  const missing = files.filter((file) => !listed.has(file.path));
  return missing.length === 0 ? sections : { ...sections, changes: [...sections.changes, ...missing.map((file) => ({ ...file, staged: false, hunks: [] }))] };
}

/** A past commit as the tab shows it: its files from `git.commit_diff`, and its title. */
type CommitView =
  | { readonly phase: "loading" }
  | { readonly phase: "ready"; readonly files: readonly GitFile[]; readonly subject: string | undefined; readonly truncated: boolean }
  | { readonly phase: "failed"; readonly result: ActionResult<unknown> };

/** A commit's files as the list shows them (one section, no actions). */
export function commitFiles(diff: string): GitFile[] {
  return parseGitDiff(diff).map((f) => ({ path: f.path, oldPath: f.oldPath, kind: f.kind, staged: false, hunks: f.diff.hunks }));
}

/** `sha`'s files and subject, loaded again when `asked` moves. */
function useCommit(calls: GitCalls, root: string | undefined, sha: string | undefined, asked: number): CommitView | undefined {
  const [view, setView] = useState<{ key: string; view: CommitView } | undefined>(undefined);
  const key = `${root ?? ""}\n${sha ?? ""}`;
  useEffect(() => {
    if (root === undefined || sha === undefined) return;
    let cancelled = false;
    setView((now) => (now?.key === key && now.view.phase === "ready" ? now : { key, view: { phase: "loading" } }));
    void Promise.all([calls.commitDiff(root, sha), calls.commitSubject(root, sha)]).then(([diff, subject]) => {
      if (cancelled) return;
      if (diff.kind !== "done") {
        setView({ key, view: { phase: "failed", result: diff } });
        return;
      }
      const title = subject.kind === "done" ? subject.value.subject?.trim() : undefined;
      setView({ key, view: { phase: "ready", files: commitFiles(diff.value.diff), subject: title === "" ? undefined : title, truncated: diff.value.truncated === true } });
    });
    return () => {
      cancelled = true;
    };
  }, [calls, key, asked]);
  return sha === undefined ? undefined : view?.key === key ? view.view : { phase: "loading" };
}

function GitPanel({ sessionRef, folder }: { sessionRef: SessionRef; folder: string }) {
  const app = useApp();
  const t = useText();
  const problemText = useActionProblemText();
  const sessionKey = refKey(sessionRef);
  // `sessionKey` names the ref.
  const calls = useMemo(() => gitCalls(app.context, sessionRef), [app, sessionKey]);
  const memory = gitTabMemoryOf(app.client);
  const remembered = memory.of(sessionRef);
  const connected = useContext(GitConnected);

  // --- the repositories --------------------------------------------------------------------------------------------
  const [repos, setRepos] = useState<Repos>({ phase: "loading" });
  const reposNow = useRef(repos);
  reposNow.current = repos;
  const [asked, setAsked] = useState(0);
  const loadRepos = useCallback(() => setAsked((n) => n + 1), []);
  useEffect(() => {
    let cancelled = false;
    setRepos((now) => (now.phase === "ready" ? now : { phase: "loading" }));
    void calls.repos().then((result) => {
      if (cancelled) return;
      if (result.kind === "done" && result.value.repos.length > 0) setRepos({ phase: "ready", repos: result.value.repos });
      else setRepos({ phase: "none" });
    });
    return () => {
      cancelled = true;
    };
  }, [calls, asked]);
  // An engine that comes back answers what it could not.
  useEffect(() => {
    if (connected && reposNow.current.phase === "none") loadRepos();
  }, [connected, loadRepos]);

  const [chosenRoot, setChosenRoot] = useState(remembered.repoRoot);
  const repo = repos.phase === "ready" ? (repos.repos.find((r) => r.root === chosenRoot) ?? repos.repos[0]) : undefined;
  const root = repo?.root;
  const state = useGitRepository(sessionRef, root);

  // --- what the tab shows: the working tree (with its scope) or a commit -------------------------------------------
  const [commit, setCommit] = useState(remembered.commit);
  const [commitAsked, setCommitAsked] = useState(0);
  const commitView = useCommit(calls, root, commit, commitAsked);
  const [wholeRepo, setWholeRepoState] = useState(remembered.wholeRepo);
  const prefix = root === undefined ? undefined : gitScopePrefix(root, folder);
  const scope = commit === undefined && !wholeRepo ? prefix : undefined;

  const reload = useCallback(() => {
    if (root !== undefined) void gitRepositoriesOf(app).reload(sessionRef.engineId, { sessionId: sessionRef.sessionId }, root);
  }, [app, sessionKey, root]);
  const retry = () => {
    loadRepos();
    reload();
    setCommitAsked((n) => n + 1);
  };

  // --- the list and the actions ------------------------------------------------------------------------------------
  const [selected, setSelectedState] = useState(remembered.selected);
  const select = (key: string | undefined) => {
    remembered.selected = key;
    setSelectedState(key);
  };
  const [actionError, setActionError] = useState<string | undefined>(undefined);
  const [pending, setPending] = useState<Pending | undefined>(undefined);
  if (!connected && pending) setPending(undefined);

  // Another part of the app opens the tab on a repository or a commit (the status bar, a link).
  useEffect(
    () =>
      memory.onRequest(sessionRef, () => {
        setChosenRoot(remembered.repoRoot);
        setCommit(remembered.commit);
        setSelectedState(remembered.selected);
        setActionError(undefined);
        if (reposNow.current.phase === "none") loadRepos();
      }),
    [memory, sessionKey, loadRepos],
  );

  const drafts = useStateValue(remembered.drafts.all);
  const all = state?.phase === "ready" ? withDrafts(state.sections, drafts.filter((draft) => draft.repoRoot === root).map((draft) => draft.file)) : undefined;
  const sections = all === undefined ? undefined : scopedSections(all, scope);
  const outside = all === undefined || scope === undefined ? 0 : all.staged.filter((f) => !inGitScope(f.path, scope)).length;
  const commitList: GitSections | undefined = commitView?.phase === "ready" ? { staged: [], changes: commitView.files } : undefined;
  const file = commit !== undefined ? (commitList === undefined ? undefined : chosenFile(commitList, selected)) : sections === undefined ? undefined : chosenFile(sections, selected);

  // A commit opens on its first file, as the Mac's.
  useEffect(() => {
    if (commitList !== undefined && selected === undefined && commitList.changes.length > 0) select(gitFileKey(commitList.changes[0]!));
  });

  const act = async (action: GitActionKind, target?: { readonly path?: string; readonly pathspec?: string }) => {
    if (root === undefined) return;
    setActionError(undefined);
    const result = await calls.action(root, action, target);
    if (result.kind !== "done") setActionError(t("git_action_failed", gitRefusalMessage(result) ?? problemText(result) ?? ""));
    // What was typed over discarded changes goes with them.
    else if (action === "discard" || action === "remove_untracked") remembered.drafts.discard(root, target?.path === undefined ? [] : [target.path]);
    else if (action === "discard_all")
      remembered.drafts.discard(
        root,
        remembered.drafts.all.value.map((draft) => draft.file.path).filter((path) => scope === undefined || inGitScope(path, scope)),
      );
    // As the iPad: loaded again after every action, whatever came of it.
    reload();
  };
  // «Añadir todo», «Quitar todo» and «Descartar todo» keep to the scope, as the Mac's.
  const pathspec = scopePathspec(scope);
  const allTarget = pathspec === undefined ? undefined : { pathspec };

  const confirmPending = () => {
    const what = pending;
    setPending(undefined);
    if (what === undefined) return;
    if (what.kind === "discard_all") void act("discard_all", allTarget);
    else if (what.kind === "delete") void act("remove_untracked", { path: what.file.path });
    else void act("discard", { path: what.file.path });
  };

  const chooseRepo = (next: string) => {
    remembered.repoRoot = next;
    setChosenRoot(next);
    showWorkingTree();
  };

  const showWorkingTree = () => {
    remembered.commit = undefined;
    setCommit(undefined);
    select(undefined);
    setActionError(undefined);
  };

  const setWholeRepo = (whole: boolean) => {
    remembered.wholeRepo = whole;
    setWholeRepoState(whole);
  };

  // --- the view ------------------------------------------------------------------------------------------------------
  if (repos.phase === "none" || (commit === undefined && state?.phase === "failed")) {
    return (
      <div className="koe-git">
        <EmptyState
          data-state="no-repository"
          symbol="folder.badge.questionmark"
          headline={t("git_no_repository")}
          action={
            <Button data-action="retry" disabled={!connected} onClick={retry}>
              {t("retry")}
            </Button>
          }
        />
      </div>
    );
  }
  if (repos.phase === "loading" || repo === undefined || (commit === undefined && (state === undefined || state.phase === "loading" || sections === undefined))) {
    return (
      <div className="koe-git">
        <EmptyState data-state="loading" aria-busy="true" symbol="arrow.triangle.branch" headline={null} footer={t("loading")} />
      </div>
    );
  }
  const several = repos.phase === "ready" && repos.repos.length > 1;

  return (
    <div className="koe-git" data-ref={refKey(sessionRef)} data-repo={repo.root} data-mode={commit === undefined ? "working-tree" : "commit"}>
      <aside className="koe-git-sidebar">
        <PanelHeader
          className="koe-git-header"
          icon="arrow.triangle.branch"
          title={
            <span className="koe-git-title" title={repo.root}>
              {several ? <span className="koe-git-repo">{`${repo.name} · `}</span> : null}
              <span className="koe-git-branch" data-note="branch">
                {state?.phase === "ready" ? (state.branch ?? t("git_unknown_branch")) : ""}
              </span>
            </span>
          }
          actions={
            <>
              {several ? <RepositoryPicker repos={repos.repos} current={repo.root} onChoose={chooseRepo} /> : null}
              {prefix === undefined || commit !== undefined ? null : <ScopePicker prefix={prefix} wholeRepo={wholeRepo} onChoose={setWholeRepo} />}
              <IconButton icon="arrow.clockwise" size="sm" data-action="reload" disabled={!connected} label={t("git_reload")} onClick={retry} />
            </>
          }
        />
        {commit === undefined ? (
          <WorkingTreeList
            sections={sections!}
            whole={all!}
            truncated={state?.phase === "ready" && state.truncated}
            outside={outside}
            scope={scope}
            file={file}
            actionError={actionError}
            onSelect={(f) => select(gitFileKey(f))}
            onShowAll={() => setWholeRepo(true)}
            act={act}
            allTarget={allTarget}
            ask={setPending}
          />
        ) : (
          <CommitList sha={commit} view={commitView ?? { phase: "loading" }} file={file} onSelect={(f) => select(gitFileKey(f))} onBack={showWorkingTree} />
        )}
        {commit === undefined ? <CommitBox calls={calls} repoRoot={repo.root} canCommit={connected && (all?.staged.length ?? 0) > 0} remembered={remembered} onCommitted={reload} /> : null}
      </aside>
      <GitDiffDetail connected={connected} key={commit ?? ""} calls={calls} repoRoot={repo.root} file={file} memory={memory} drafts={remembered.drafts} sha={commit} onSaved={reload} />
      {pending === undefined ? null : <PendingDialog pending={pending} onConfirm={confirmPending} onCancel={() => setPending(undefined)} />}
    </div>
  );
}

/** The working tree's «Preparados» and «Cambios», under the scope when there is one. */
function WorkingTreeList(props: {
  sections: GitSections;
  whole: GitSections;
  truncated: boolean;
  outside: number;
  scope: string | undefined;
  file: GitFile | undefined;
  actionError: string | undefined;
  onSelect(file: GitFile): void;
  onShowAll(): void;
  act(action: GitActionKind, target?: { readonly path?: string; readonly pathspec?: string }): Promise<void>;
  allTarget: { readonly pathspec: string } | undefined;
  ask(pending: Pending): void;
}) {
  const t = useText();
  const { sections, whole, scope, file, act, allTarget } = props;
  const empty = sections.staged.length === 0 && sections.changes.length === 0;
  const clean = whole.staged.length === 0 && whole.changes.length === 0;
  const visible = [...sections.staged, ...sections.changes];
  const focusable = focusableKey(visible, file);
  return (
    <>
      {props.truncated ? (
        <Notice tone="warning" className="koe-git-notice" data-note="truncated">
          {t("git_truncated")}
        </Notice>
      ) : null}
      {props.outside > 0 ? (
        <Notice
          tone="warning"
          className="koe-git-notice"
          data-note="staged-outside"
          actions={<ShowAllButton onClick={props.onShowAll} />}
        >
          {t("git_scope_staged_outside", props.outside)}
        </Notice>
      ) : null}
      {props.actionError === undefined ? null : (
        <Notice tone="error" className="koe-git-notice" data-error="action">
          {props.actionError}
        </Notice>
      )}
      {clean ? (
        <EmptyState className="koe-git-empty" data-state="clean" symbol="checkmark.circle" headline={t("git_no_changes")} footer={t("git_directory_clean")} />
      ) : empty ? (
        <EmptyState
          className="koe-git-empty"
          data-state="clean-folder"
          symbol="folder"
          headline={t("git_scope_no_changes_in_folder")}
          footer={t("git_scope_hint_check_repo")}
          action={<ShowAllButton onClick={props.onShowAll} />}
        />
      ) : (
        <GitList files={visible} onSelect={props.onSelect}>
          {sections.staged.length === 0 ? null : (
            <GitSection
              section="staged"
              color="green"
              title={t("git_staged_changes")}
              files={sections.staged}
              scope={scope}
              selected={file}
              focusable={focusable}
              onSelect={props.onSelect}
              actions={
                <ActionButton action="unstage-all" label={t("git_unstage_all")} color="red" onClick={() => void act("unstage_all", allTarget)} icon="minus" />
              }
              rowActions={(f) => (
                <ActionButton action="unstage" label={t("git_unstage")} color="red" onClick={() => void act("unstage", { path: f.path })} icon="minus" />
              )}
            />
          )}
          {sections.changes.length === 0 ? null : (
            <GitSection
              section="changes"
              color="orange"
              title={t("git_changes")}
              files={sections.changes}
              scope={scope}
              selected={file}
              focusable={focusable}
              onSelect={props.onSelect}
              actions={
                <>
                  <ActionButton action="discard-all" label={t("git_discard_all_changes")} color="orange" onClick={() => props.ask({ kind: "discard_all" })} icon="arrow.uturn.backward" />
                  <ActionButton action="stage-all" label={t("git_stage_all")} color="green" onClick={() => void act("stage_all", allTarget)} icon="plus" />
                </>
              }
              rowActions={(f) => {
                const untracked = f.kind === GitChangeKind.Untracked;
                return (
                  <>
                    <ActionButton
                      action={untracked ? "delete" : "discard"}
                      label={t(untracked ? "git_delete_file" : "git_discard_changes")}
                      color="orange"
                      onClick={() => props.ask(untracked ? { kind: "delete", file: f } : { kind: "discard", file: f })}
                     icon="arrow.uturn.backward" />
                    <ActionButton action="stage" label={t("git_add_to_stage")} color="green" onClick={() => void act("stage", { path: f.path })} icon="plus" />
                  </>
                );
              }}
            />
          )}
        </GitList>
      )}
    </>
  );
}

/** A past commit's banner («Commit abc1234», its subject, «Working tree») and its files, read only. */
function CommitList({ sha, view, file, onSelect, onBack }: { sha: string; view: CommitView; file: GitFile | undefined; onSelect(file: GitFile): void; onBack(): void }) {
  const t = useText();
  const problemText = useActionProblemText();
  return (
    <>
      <div className="koe-git-commit-banner" data-note="commit" data-sha={sha}>
        <Icon name="clock.arrow.circlepath" size={GIT_BANNER_ICON_SIZE} className="koe-git-commit-icon" />
        <span className="koe-git-commit-heading">
          <span className="koe-git-commit-title">{t("git_commit_title", sha.slice(0, 7))}</span>
          {view.phase === "ready" && view.subject !== undefined ? <span className="koe-git-commit-subject">{view.subject}</span> : null}
        </span>
        <Button variant="link" size="sm" icon="arrow.uturn.left" className="koe-git-link" data-action="working-tree" title={t("git_back_to_working_tree")} onClick={onBack}>
          {t("git_working_tree")}
        </Button>
      </div>
      {view.phase === "ready" && view.truncated ? (
        <Notice tone="warning" className="koe-git-notice" data-note="truncated">
          {t("git_truncated")}
        </Notice>
      ) : null}
      {view.phase === "loading" ? (
        <EmptyState className="koe-git-empty" data-state="loading" aria-busy="true" symbol="clock.arrow.circlepath" headline={null} footer={t("loading")} />
      ) : view.phase === "failed" || view.files.length === 0 ? (
        <EmptyState
          className="koe-git-empty"
          data-state="empty-commit"
          symbol="questionmark.circle"
          headline={t("git_commit_no_visible_changes")}
          footer={
            <>
              {t("git_commit_no_visible_changes_hint")}
              {view.phase === "failed" && !(view.result.kind === "failed" && view.result.error.kind === "remote") ? <span className="koe-git-commit-load-error" data-error="commit-load">{problemText(view.result)}</span> : null}
            </>
          }
        />
      ) : (
        <GitList files={view.files} onSelect={onSelect}>
          <GitSection
            section="commit"
            color="accent"
            title={t("git_commit_files")}
            files={view.files}
            scope={undefined}
            selected={file}
            focusable={focusableKey(view.files, file)}
            onSelect={onSelect}
            actions={null}
            rowActions={() => null}
          />
        </GitList>
      )}
    </>
  );
}

/** The Mac's repository picker (`GitDiffSplitView.swift`): a folder and a chevron that open the repositories, the current one checked. */
function RepositoryPicker({ repos, current, onChoose }: { repos: readonly GitRepo[]; current: string; onChoose(root: string): void }) {
  const connected = useContext(GitConnected);
  const t = useText();
  const trigger = useRef<HTMLButtonElement | null>(null);
  const [open, setOpen] = useState(false);
  return (
    <>
      <Button
        ref={trigger}
        variant="plain"
        size="sm"
        className="koe-git-picker koe-git-repos"
        data-action="switch-repository"
        disabled={!connected}
        aria-label={t("git_switch_repository")}
        title={t("git_switch_repository")}
        aria-haspopup="menu"
        aria-expanded={open}
        onClick={() => setOpen((now) => !now)}
      >
        <Icon name="folder" size={GIT_PICKER_ICON_SIZE} />
        <Icon name="chevron.down" size={GIT_PICKER_CHEVRON_SIZE} weight="semibold" />
      </Button>
      <Menu open={connected && open} onClose={() => setOpen(false)} anchor={trigger} label={t("git_switch_repository")} className="koe-git-repos-menu">
        {repos.map((r) => (
          <MenuItem key={r.root} label={r.name} checked={r.root === current} onSelect={() => onChoose(r.root)} />
        ))}
      </Menu>
    </>
  );
}

/**
 * The Mac's scope capsule (`GitDiffSplitView.swift`): the folder, or «Todo el repo», on the accent at 12 %
 * while filtered and on the secondary colour at 10 % otherwise, with a menu of both, the current one checked.
 */
function ScopePicker({ prefix, wholeRepo, onChoose }: { prefix: string; wholeRepo: boolean; onChoose(whole: boolean): void }) {
  const t = useText();
  const trigger = useRef<HTMLButtonElement | null>(null);
  const [open, setOpen] = useState(false);
  return (
    <>
      <Button
        ref={trigger}
        variant="plain"
        size="sm"
        className="koe-git-scope"
        data-action="scope"
        data-scope={wholeRepo ? "repo" : "folder"}
        aria-label={t("git_scope_menu_header")}
        title={t("git_scope_menu_header")}
        aria-haspopup="menu"
        aria-expanded={open}
        onClick={() => setOpen((now) => !now)}
      >
        <Icon name={wholeRepo ? "folder" : "folder.fill"} size={GIT_PICKER_ICON_SIZE} weight="semibold" />
        <span className="koe-git-scope-label">{wholeRepo ? t("git_scope_all_repo") : prefix}</span>
        <Icon name="chevron.down" size={GIT_PICKER_CHEVRON_SIZE} weight="semibold" />
      </Button>
      <Menu open={open} onClose={() => setOpen(false)} anchor={trigger} label={t("git_scope_menu_header")} className="koe-git-scope-menu">
        <MenuItem label={prefix} checked={!wholeRepo} onSelect={() => onChoose(false)} />
        <MenuItem label={t("git_scope_all_repo")} checked={wholeRepo} onSelect={() => onChoose(true)} />
      </Menu>
    </>
  );
}

/** A stage, unstage or discard button: the Mac's 22 px plain symbol in its colour, shown on hover or keyboard focus. */
function ActionButton({ action, label, color, icon, onClick }: { action: string; label: string; color: "green" | "red" | "orange"; icon: IconName; onClick(): void }) {
  const connected = useContext(GitConnected);
  return (
    <IconButton
      icon={icon}
      size="sm"
      className="koe-git-action"
      disabled={!connected}
      data-action={action}
      data-color={color}
      label={label}
      onClick={(event) => {
        event.stopPropagation();
        onClick();
      }}
    />
  );
}

/** The next file Up or Down moves to from `key`, among the rows the list shows (folded sections show none). */
export function gitNeighbour(keys: readonly string[], key: string, step: 1 | -1): string | undefined {
  const at = keys.indexOf(key);
  return at < 0 ? undefined : keys[at + step];
}

/**
 * The list of a working tree's or a commit's sections. Its rows take the keyboard as one list: one of them is in
 * the tab order (the selected file, else the first), and Up/Down select the previous or next file and show its diff.
 */
function GitList({ files, onSelect, children }: { files: readonly GitFile[]; onSelect(file: GitFile): void; children: ReactNode }) {
  const connected = useContext(GitConnected);
  const list = useRef<HTMLDivElement | null>(null);
  const onKeyDown = (event: KeyboardEvent<HTMLDivElement>) => {
    if (event.key !== "ArrowDown" && event.key !== "ArrowUp") return;
    const row = event.target instanceof HTMLElement ? event.target : null;
    if (row === null || !row.classList.contains("koe-git-row")) return;
    event.preventDefault();
    const keys = Array.from(list.current?.querySelectorAll<HTMLElement>(".koe-git-row") ?? [], (element) => element.dataset["key"] ?? "");
    const next = gitNeighbour(keys, row.dataset["key"] ?? "", event.key === "ArrowDown" ? 1 : -1);
    const file = next === undefined ? undefined : files.find((f) => gitFileKey(f) === next);
    if (file === undefined || next === undefined) return;
    if (connected) onSelect(file);
    list.current?.querySelector<HTMLElement>(`.koe-git-row[data-key="${CSS.escape(next)}"]`)?.focus();
  };
  return (
    <div ref={list} className="koe-git-list" onKeyDown={onKeyDown}>
      {children}
    </div>
  );
}

/** The key of the row in the tab order: the selected file when the list shows it, else the first file. */
function focusableKey(files: readonly GitFile[], selected: GitFile | undefined): string | undefined {
  const key = selected === undefined ? undefined : gitFileKey(selected);
  if (key !== undefined && files.some((f) => gitFileKey(f) === key)) return key;
  const first = files[0];
  return first === undefined ? undefined : gitFileKey(first);
}

function GitSection(props: {
  section: "staged" | "changes" | "commit";
  color: "green" | "orange" | "accent";
  title: string;
  files: readonly GitFile[];
  /** The scope the rows' folders are written under (the Mac's `displayPath`). */
  scope: string | undefined;
  selected: GitFile | undefined;
  /** The row in the tab order. */
  focusable: string | undefined;
  onSelect(file: GitFile): void;
  actions: ReactNode;
  rowActions(file: GitFile): ReactNode;
}) {
  const connected = useContext(GitConnected);
  const { section, title, files, selected, scope } = props;
  const titleId = useId();
  // As the Mac's: folded and unfolded with its chevron, for as long as the tab is shown.
  const [expanded, setExpanded] = useState(true);
  return (
    <section className="koe-git-section" data-section={section} data-expanded={expanded}>
      <div className="koe-git-section-header">
        <Button variant="plain" className="koe-git-section-toggle" aria-expanded={expanded} onClick={() => setExpanded((now) => !now)}>
          <Icon name="chevron.right" size={GIT_PICKER_ICON_SIZE} className="koe-git-chevron" />
          <Badge className="koe-git-count" data-color={props.color} count={files.length} tint={props.color === "accent" ? "var(--koe-accent)" : props.color} />
          <span className="koe-git-section-title" id={titleId}>
            {title}
          </span>
        </Button>
        <span className="koe-git-actions">{props.actions}</span>
      </div>
      {expanded ? (
        <div className="koe-git-files" role="listbox" aria-labelledby={titleId}>
          {files.map((file) => {
            const { name, folder } = gitFileName(scopedPath(file.path, scope));
            const key = gitFileKey(file);
            const isSelected = selected !== undefined && gitFileKey(selected) === key;
            return (
              <ListRow
                key={key}
                role="option"
                density="compact"
                className="koe-git-row"
                data-key={key}
                data-path={file.path}
                data-kind={file.kind}
                selected={isSelected}
                tabIndex={key === props.focusable ? 0 : -1}
                tooltip={file.path}
                aria-disabled={!connected}
                onSelect={connected ? () => props.onSelect(file) : undefined}
                title={<span className="koe-git-name">{name}</span>}
                subtitle={folder === "" ? undefined : <span className="koe-git-folder">{folder}</span>}
                accessory={
                  <>
                    <span className="koe-git-actions">{props.rowActions(file)}</span>
                    <span className="koe-git-letter" data-color={gitLetterColor(file.kind)}>
                      {file.kind}
                    </span>
                  </>
                }
              />
            );
          })}
        </div>
      ) : null}
    </section>
  );
}

function PendingDialog({ pending, onConfirm, onCancel }: { pending: Pending; onConfirm(): void; onCancel(): void }) {
  const t = useText();
  switch (pending.kind) {
    case "discard_all":
      return <ConfirmDialog title={t("git_discard_all_title")} message={t("git_discard_message")} confirm={t("git_discard_all_changes")} destructive onConfirm={onConfirm} onCancel={onCancel} />;
    case "delete":
      return <ConfirmDialog title={t("git_delete_title", gitFileName(pending.file.path).name)} message={t("git_delete_message")} confirm={t("git_delete_file")} destructive onConfirm={onConfirm} onCancel={onCancel} />;
    case "discard":
      return <ConfirmDialog title={t("git_discard_confirm_title", gitFileName(pending.file.path).name)} message={t("git_discard_message")} confirm={t("git_discard_changes")} destructive onConfirm={onConfirm} onCancel={onCancel} />;
  }
}

/** The commit's message and «Commit» (Android's `CommitBox`). */
function CommitBox({
  calls,
  repoRoot,
  canCommit,
  remembered,
  onCommitted,
}: {
  calls: GitCalls;
  repoRoot: string;
  canCommit: boolean;
  remembered: { message: string };
  onCommitted(): void;
}) {
  const t = useText();
  const problemText = useActionProblemText();
  const [message, setMessageState] = useState(remembered.message);
  const [error, setError] = useState<ActionResult<unknown> | undefined>(undefined);
  const [committing, setCommitting] = useState(false);
  const setMessage = (text: string) => {
    remembered.message = text;
    setMessageState(text);
    setError(undefined);
  };
  const ready = canCommit && message.trim() !== "" && !committing;

  const commit = async () => {
    if (!ready) return;
    const text = message.trim();
    setCommitting(true);
    const result = await calls.commit(repoRoot, text);
    setCommitting(false);
    if (result.kind === "done") {
      // What the user wrote meanwhile stays.
      if (remembered.message.trim() === text) setMessage("");
    } else {
      setError(result);
    }
    onCommitted();
  };

  return (
    <form
      className="koe-git-commit"
      onSubmit={(event) => {
        event.preventDefault();
        void commit();
      }}
    >
      <TextArea
        className="koe-git-message"
        aria-label={t("git_commit_message_hint")}
        placeholder={t("git_commit_message_hint")}
        rows={3}
        value={message}
        onChange={setMessage}
        onKeyDown={(event) => {
          if (event.key === "Enter" && (event.ctrlKey || event.metaKey)) {
            event.preventDefault();
            void commit();
          }
        }}
      />
      {error === undefined ? null : (
        <Notice tone="error" className="koe-git-commit-error" data-error="commit">
          {t("git_commit_failed", gitRefusalMessage(error) ?? problemText(error) ?? "")}
        </Notice>
      )}
      <Button type="submit" variant="primary" className="koe-git-commit-button" data-action="commit" disabled={!ready}>
        {t("git_commit_action")}
      </Button>
    </form>
  );
}

export function GitTab({ sessionRef }: { sessionRef: SessionRef }) {
  const connected = useEngine(sessionRef.engineId)?.isConnected === true;
  const session = useSession(sessionRef);
  if (session === undefined) return null;
  // A session moved to another folder has other repositories.
  return (
    <GitConnected.Provider value={connected}>
      <GitPanel key={session.fullPath} sessionRef={sessionRef} folder={session.fullPath} />
    </GitConnected.Provider>
  );
}

/** Files changed over every repository of a session, as the Mac's `gitChangesCount`: the loaded ones only. */
export function gitChangesCount(summaries: SessionGitSummaries): number {
  return (summaries ?? []).reduce((sum, { state }) => sum + (state.phase === "ready" ? state.summary.filesChanged : 0), 0);
}

/**
 * The Mac's tab `git`, on a session whose folder is in a repository, as its
 * `hiddenTabs` (`!session.isGitRepository`): hidden until `git.repos` answered. Its badge is the files changed over
 * every repository, in orange (`ContentViewPieces.swift`).
 */
export const gitTab: TabContribution = Object.freeze<TabContribution>({
  id: "git",
  icon: "arrow.triangle.branch",
  title: "session_tab_git",
  projectTab: false,
  available: ({ ref, canCall, app }) => canCall(ref.engineId, RpcMethods.GitRepos.name) && (gitSummariesOf(app).repos(ref)?.length ?? 0) > 0,
  watch: (app, changed) => gitSummariesOf(app).subscribeAll(changed),
  follow: ({ ref, app }) => {
    gitSummariesOf(app).remember(ref);
    return undefined;
  },
  badge: ({ ref, app }) => ({ count: gitChangesCount(gitSummariesOf(app).summaries(ref)), tint: "orange" }),
  render: ({ ref }: { ref: SessionRef }) => <GitTab key={refKey(ref)} sessionRef={ref} />,
});
