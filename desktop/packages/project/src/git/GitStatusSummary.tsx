/*
 * The git summary of a session, in the Agent tab's status bar (slot `session.agentStatus`). The sidebar's session row
 * has none, as the Mac's. As in the Mac's `SharedStatusBarView`, one repository is its branch and `+N −M`; several are
 * «N repos» with the sums, and a list of each one. A click opens the Git tab on that repository. The numbers are the shared state's ({@link useGitSummaries}), the same sums as the Git tab's.
 *
 * The status bar is the selected session's, so it remembers the session (asks `git.repos` once and follows its
 * repositories). Without a repository or before the first load, it is empty.
 */
import { Button, Icon, ListRow, Pill, Popover, type SlotContribution, slot, useApp } from "@koe/shell";
import type { SessionRef } from "@koe/state";
import { useText } from "@koe/texts";
import { useRef, useState } from "react";
import type { GitRepoSummary, SessionGitSummaries } from "./GitSummaries";
import { openGitTab } from "./openGitTab";
import { useGitSummaries } from "./useGitRepository";
import "./git.css";

/** One loaded repository's line: its name and root, branch and lines. */
export interface GitSummaryLine {
  readonly name: string;
  readonly root: string;
  readonly branch: string | undefined;
  readonly additions: number;
  readonly deletions: number;
}

/**
 * The repositories whose state is `ready`, as lines. One still loading, or whose engine does not answer (`failed`),
 * is left out: the slot stays empty rather than showing numbers it cannot vouch for.
 */
export function gitSummaryLines(summaries: SessionGitSummaries): GitSummaryLine[] {
  return (summaries ?? []).flatMap(({ repo, state }: GitRepoSummary) =>
    state.phase === "ready" ? [{ name: repo.name, root: repo.root, branch: state.summary.branch, additions: state.summary.additions, deletions: state.summary.deletions }] : [],
  );
}

function Counts({ additions, deletions }: { additions: number; deletions: number }) {
  return (
    <>
      {additions > 0 ? <span className="koe-git-summary-added" data-count="added">{`+${additions}`}</span> : null}
      {deletions > 0 ? <span className="koe-git-summary-removed" data-count="removed">{`−${deletions}`}</span> : null}
    </>
  );
}

/** What the summary says: the branch of one repository, or «N repos» and the sums of several. */
function SummaryBody({ lines }: { lines: readonly GitSummaryLine[] }) {
  const t = useText();
  const single = lines.length === 1 ? lines[0] : undefined;
  const additions = lines.reduce((sum, line) => sum + line.additions, 0);
  const deletions = lines.reduce((sum, line) => sum + line.deletions, 0);
  return (
    <>
      <Icon name="arrow.triangle.branch" size={GIT_SUMMARY_ICON_SIZE} />
      <span className="koe-git-summary-branch" data-note={single === undefined ? "repos" : "branch"}>
        {single === undefined ? t("git_repos_count", lines.length) : (single.branch ?? "—")}
      </span>
      <Counts additions={additions} deletions={deletions} />
    </>
  );
}

/** The px size of the chip's and the list's symbols: the Mac's 10 pt (`SharedStatusBarView.swift`). */
const GIT_SUMMARY_ICON_SIZE = 10;
/** The width of the list of repositories, the Mac's (`SharedStatusBarView.swift`). */
const GIT_REPOS_POPOVER_WIDTH = 260;

/** The status bar's git chip of `sessionRef`; several repositories open their list in the shared popover. */
export function GitStatusBar({ sessionRef }: { sessionRef: SessionRef }) {
  const app = useApp();
  const t = useText();
  const lines = gitSummaryLines(useGitSummaries(sessionRef));
  const [listOpen, setListOpen] = useState(false);
  const chip = useRef<HTMLButtonElement>(null);

  if (lines.length === 0) return null;
  const open = (repoRoot?: string) => {
    setListOpen(false);
    openGitTab(app.context, sessionRef, repoRoot === undefined ? {} : { repoRoot });
  };
  const several = lines.length > 1;

  return (
    <>
      <Button
        ref={chip}
        variant="plain"
        className="koe-git-summary"
        data-git-summary={several ? "repos" : "repo"}
        title={t("view_git_changes")}
        aria-label={t("view_git_changes")}
        aria-expanded={several ? listOpen : undefined}
        aria-haspopup={several ? "dialog" : undefined}
        onClick={() => (several ? setListOpen((was) => !was) : open(lines[0]!.root))}
      >
        <SummaryBody lines={lines} />
      </Button>
      <Popover
        open={several && listOpen}
        onClose={() => setListOpen(false)}
        anchor={chip}
        placement="below"
        width={GIT_REPOS_POPOVER_WIDTH}
        label={t("workspace_repos_title")}
        className="koe-git-repos-list"
      >
        <div className="koe-git-repos-list-header">
          <span>{t("workspace_repos_title")}</span>
          <Pill className="koe-git-repos-list-count">{lines.length}</Pill>
        </div>
        <div className="koe-git-repos-list-rows">
          {lines.map((line) => (
            <ListRow
              key={line.root}
              density="compact"
              className="koe-git-repos-list-row"
              data-repo={line.root}
              tooltip={line.root}
              leading={<Icon name="folder" size={GIT_SUMMARY_ICON_SIZE} />}
              title={<span className="koe-git-repos-list-name">{line.name}</span>}
              subtitle={<span className="koe-git-summary-branch">{line.branch ?? "—"}</span>}
              accessory={<Counts additions={line.additions} deletions={line.deletions} />}
              onSelect={() => open(line.root)}
            />
          ))}
        </div>
        <Button size="sm" icon="square.split.2x1" className="koe-git-repos-list-open" data-action="open-changes" onClick={() => open()}>
          {t("git_open_changes")}
        </Button>
      </Popover>
    </>
  );
}

/** Git in the Agent tab's status bar (the Mac's `AgentStatusHeader`), after the state, tool and usage, before voice. */
export const gitStatusBarSlot: SlotContribution = slot("session.agentStatus", { id: "git", order: 10, render: ({ ref }) => <GitStatusBar sessionRef={ref} /> });

