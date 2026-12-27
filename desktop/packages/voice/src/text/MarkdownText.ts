/**
 * `core:voice` `text/MarkdownText`: the agent's markdown as plain text, what the voice reads of the agent's words. Pure: regular expressions built once.
 */

const KEPT = /\u0000(\d+)\u0000/g;
// A backtick fence's info string has no backtick (CommonMark): «```npm test```» is inline code, not a fence.
const FENCE = /^\s*(?:(`{3,})[^`]*|(~{3,}).*)$/;
const CODE = /(`+)(.+?)\1/g;
const HEADING = /^\s{0,3}#{1,6}\s+(.*?)(\s+#+)?\s*$/;
const QUOTE = /^\s*(>\s?)+/;
const ITEM = /^\s*([-*+•]|\d{1,3}[.)])\s+(\[[ xX]\]\s+)?/;
const RULE = /^\s*([-*_])(\s*\1){2,}\s*$/;
const TABLE_ROW = /^\s*\|.*\|\s*$/;
const TABLE_SEPARATOR = /^\s*\|?(\s*:?-+:?\s*\|)+(\s*:?-+:?\s*)?\|?\s*$/;
const IMAGE = /!\[([^\]]*)\]\([^)]*\)/g;
const LINK = /\[([^\]]+)\]\((?:[^()]|\([^)]*\))*\)/g;
// Not inside a word, nor before an extension: «__init__.py», «2**10».
const STRONG = /(?<![\w*])(\*\*|__)(?=\S)(.+?)(?<=\S)\1(?![\w*]|\.\w)/g;
const STRIKE = /~~(?=\S)(.+?)(?<=\S)~~/g;
// Not in a path or a glob either: «src/*.kt».
const EMPHASIS_STAR = /(?<![\w*/])\*(?=[^\s*/])([^*\n]*?[^\s*/])\*(?![\w*/]|\.\w)/g;
const EMPHASIS_UNDERSCORE = /(?<![\w_])_(?=[^\s_])([^_\n]*?[^\s_])_(?![\w_]|\.\w)/g;

/** `code` set aside, so nothing in it reads as markdown; {@link MarkdownText.plain} puts it back at the end. */
function keep(code: string, kept: string[]): string {
  kept.push(code);
  return `\u0000${kept.length - 1}\u0000`;
}

/** One line outside a code block without its markdown; null for a line that is only markup (a rule). */
function plainLine(line: string, code: string[]): string | null {
  if (RULE.test(line) || TABLE_SEPARATOR.test(line)) return null;
  let out = line.replace(CODE, (_match, _ticks: string, inner: string) => keep(inner, code));
  out = out.replace(HEADING, "$1");
  out = out.replace(QUOTE, "");
  out = out.replace(ITEM, "");
  if (TABLE_ROW.test(out)) {
    let row = out.trim();
    if (row.startsWith("|")) row = row.slice(1);
    if (row.endsWith("|")) row = row.slice(0, -1);
    out = row
      .split("|")
      .map((cell) => cell.trim())
      .filter((cell) => cell.length > 0)
      .join(", ");
  }
  out = out.replace(IMAGE, "$1");
  out = out.replace(LINK, "$1");
  // Twice: emphasis inside emphasis («**muy _importante_**»).
  for (let pass = 0; pass < 2; pass++) {
    out = out.replace(STRONG, "$2");
    out = out.replace(STRIKE, "$1");
    out = out.replace(EMPHASIS_STAR, "$1");
    out = out.replace(EMPHASIS_UNDERSCORE, "$1");
  }
  return out;
}

export const MarkdownText = {
  /**
   * `text` without its markdown, keeping every word:
   * - no `**`, `__`, `*`, `_` or `~~` around emphasis;
   * - no `#` before a heading, no bullet or number before a list item (nor its `[ ]`), no `>` before a quote;
   * - no backticks or code fences, the code kept;
   * - a link's or an image's text without its address;
   * - a table's cells joined by commas, its separator row and rule lines (`---`) gone.
   *
   * What is not markdown is left as it is: `snake_case`, `2 * 3`, a lone asterisk. Each line stays a line, so the
   * sentence splitter still ends a sentence at a heading or an item.
   */
  plain(text: string): string {
    const code: string[] = [];
    const lines: string[] = [];
    let fence: string | null = null;
    for (const line of text.split("\n")) {
      const match = FENCE.exec(line);
      const marker = match === null ? null : (match[1] ?? match[2] ?? null);
      if (fence !== null && marker !== null && marker.startsWith(fence)) {
        fence = null;
      } else if (fence !== null) {
        lines.push(keep(line, code));
      } else if (marker !== null) {
        fence = marker;
      } else {
        const plain = plainLine(line, code);
        if (plain !== null) lines.push(plain);
      }
    }
    return lines.join("\n").replace(KEPT, (_match, index: string) => code[Number(index)]!);
  },
};
