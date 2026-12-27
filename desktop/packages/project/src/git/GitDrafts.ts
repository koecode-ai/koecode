/*
 * What the user typed over a diff in the Git tab and has not saved, by file, while the app runs: another file, another
 * tab or another session may show meanwhile. Each draft keeps the engine's text it was typed over, so that saving it
 * later still notices a file changed by another program.
 */
import { type ReadonlyState, StateValue } from "@koe/koewire-client";
import type { GitFile } from "./GitChanges";

/** The engine's text a draft is typed over: shared with the saves on their way, each written over the last. */
export interface GitDraftBase {
  text: string;
  /** The engine's version of `text`, for `git.save`. */
  version: string | undefined;
  /** The file's changes were discarded: what was typed over this goes too. */
  discarded: boolean;
}

export interface GitDraft {
  readonly repoRoot: string;
  readonly file: GitFile;
  readonly base: GitDraftBase;
  readonly text: string;
}

const isOf = (draft: GitDraft, repoRoot: string, path: string): boolean => draft.repoRoot === repoRoot && draft.file.path === path;

/** The unsaved texts of a session's Git tab. */
export class GitDrafts {
  private readonly mutable = new StateValue<readonly GitDraft[]>([]);

  get all(): ReadonlyState<readonly GitDraft[]> {
    return this.mutable;
  }

  of(repoRoot: string, path: string): GitDraft | undefined {
    return this.mutable.value.find((draft) => isOf(draft, repoRoot, path));
  }

  /** The file's text is `draft`'s now; the engine's own text is no draft. */
  typed(draft: GitDraft): void {
    if (draft.base.discarded) return;
    const { repoRoot, file, base, text } = draft;
    const before = this.of(repoRoot, file.path);
    if (before?.text === text && before.base === base) return;
    const others = this.mutable.value.filter((each) => each !== before);
    if (text !== base.text) this.mutable.set([...others, draft]);
    else if (before !== undefined) this.mutable.set(others);
  }

  /** `text` was saved over `base`, as `version`: the draft goes, unless more was typed meanwhile. */
  saved(base: GitDraftBase, text: string, version: string | undefined): void {
    base.text = text;
    base.version = version;
    const left = this.mutable.value.filter((draft) => draft.base !== base || draft.text !== text);
    if (left.length !== this.mutable.value.length) this.mutable.set(left);
  }

  /** The changes of `paths` in `repoRoot` were discarded. */
  discard(repoRoot: string, paths: readonly string[]): void {
    const gone = this.mutable.value.filter((draft) => paths.some((path) => isOf(draft, repoRoot, path)));
    if (gone.length === 0) return;
    for (const draft of gone) draft.base.discarded = true;
    this.mutable.set(this.mutable.value.filter((draft) => !gone.includes(draft)));
  }
}
