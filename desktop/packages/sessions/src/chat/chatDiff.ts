/*
 * What the chat's diff card draws for a file edit: the Mac's `ChatDiffModel` (apple/Shared/Views/Chat/ChatDiffModel.swift).
 * Every line of every hunk with its number (the new file's for additions and context, the old file's for deletions),
 * the counts, and whether it is long: more than 10 lines open folded, showing the first 5.
 */
import type { Diff } from "@koecode/koewire";

/** A line's role: added, removed, or context. */
export type DiffLineKind = "added" | "removed" | "context";

export interface DiffLine {
  readonly kind: DiffLineKind;
  /** The line without its `+`, `-` or space. */
  readonly content: string;
  /** The new file's line number for additions and context, the old file's for deletions. */
  readonly number: number;
}

export interface ChatDiffModel {
  /** The last component of the path. */
  readonly fileName: string;
  readonly filePath: string;
  readonly isNewFile: boolean;
  readonly lines: readonly DiffLine[];
  readonly additions: number;
  readonly deletions: number;
  /** More than {@link COLLAPSED_LINE_THRESHOLD} lines: it opens folded. */
  readonly isLong: boolean;
  /** The lines shown while it is folded. */
  readonly preview: readonly DiffLine[];
  /** How many lines the fold hides. */
  readonly hiddenLineCount: number;
}

/** Up to this many lines a diff opens unfolded (`ChatDiffModel.collapsedLineThreshold`). */
export const COLLAPSED_LINE_THRESHOLD = 10;
/** The lines a folded diff shows (`ChatDiffModel.previewLineCount`). */
export const PREVIEW_LINE_COUNT = 5;

/** The kind of a hunk line by its first character; a line the format does not mark (`\ No newline…`) is context. */
function kindOf(line: string): DiffLineKind {
  if (line.startsWith("+")) return "added";
  if (line.startsWith("-")) return "removed";
  return "context";
}

/** The card's model of `diff`. */
export function chatDiffModel(diff: Diff): ChatDiffModel {
  const lines: DiffLine[] = [];
  let additions = 0;
  let deletions = 0;
  for (const hunk of diff.hunks) {
    let oldLine = hunk.oldStart;
    let newLine = hunk.newStart;
    for (const raw of hunk.lines) {
      const kind = kindOf(raw);
      const content = raw.startsWith("+") || raw.startsWith("-") || raw.startsWith(" ") ? raw.slice(1) : raw;
      let number: number;
      if (kind === "added") {
        number = newLine++;
        additions++;
      } else if (kind === "removed") {
        number = oldLine++;
        deletions++;
      } else {
        number = newLine++;
        oldLine++;
      }
      lines.push({ kind, content, number });
    }
  }
  const isLong = lines.length > COLLAPSED_LINE_THRESHOLD;
  const fileName = diff.filePath.split("/").filter((part) => part !== "").pop() ?? diff.filePath;
  return {
    fileName,
    filePath: diff.filePath,
    isNewFile: diff.isNewFile,
    lines,
    additions,
    deletions,
    isLong,
    preview: lines.slice(0, PREVIEW_LINE_COUNT),
    hiddenLineCount: isLong ? lines.length - PREVIEW_LINE_COUNT : 0,
  };
}
