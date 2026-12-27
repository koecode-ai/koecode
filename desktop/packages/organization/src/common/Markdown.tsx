/*
 * Markdown as the plan documents, the builders' reports and the verdicts write it (the Mac's
 * `MarkdownDocumentView`): headings, paragraphs, lists with checkboxes, quotes, code, tables, rules, and
 * inline code, bold, italic and links. It builds React elements, never HTML from the text, so nothing the
 * agents write runs in the app. Links are shown with their address as help, without navigating the window
 * away from the app.
 */
import { Checkbox } from "@koe/shell";
import { type ReactNode, memo } from "react";

export type MarkdownBlock =
  | { readonly kind: "heading"; readonly level: number; readonly text: string }
  | { readonly kind: "paragraph"; readonly text: string }
  | { readonly kind: "code"; readonly language: string; readonly text: string }
  | { readonly kind: "quote"; readonly blocks: readonly MarkdownBlock[] }
  | { readonly kind: "list"; readonly ordered: boolean; readonly start: number; readonly items: readonly MarkdownItem[] }
  | { readonly kind: "table"; readonly header: readonly string[]; readonly align: readonly Align[]; readonly rows: readonly (readonly string[])[] }
  | { readonly kind: "rule" };

export interface MarkdownItem {
  /** `- [ ]` false, `- [x]` true, a plain item undefined. */
  readonly checked: boolean | undefined;
  readonly blocks: readonly MarkdownBlock[];
}

type Align = "left" | "center" | "right" | undefined;

const FENCE = /^ {0,3}(`{3,}|~{3,})\s*([^`\s]*)/;
const HEADING = /^ {0,3}(#{1,6})(?:\s+(.*?))?\s*#*\s*$/;
const RULE = /^ {0,3}([-*_])(?:\s*\1){2,}\s*$/;
const QUOTE = /^ {0,3}>\s?/;
const ITEM = /^(\s*)([-*+]|\d{1,9}[.)])(\s+|$)(.*)$/;
const TABLE_SEPARATOR = /^\s*\|?\s*:?-+:?\s*(\|\s*:?-+:?\s*)*\|?\s*$/;
/** Deep enough for any document; a deeper one is read as text. */
const MAX_DEPTH = 8;

/** The blocks of `text`. */
export function parseMarkdown(text: string, depth = 0): MarkdownBlock[] {
  const lines = text.replace(/\r\n?/g, "\n").replace(/\t/g, "    ").split("\n");
  const blocks: MarkdownBlock[] = [];
  let i = 0;
  while (i < lines.length) {
    const line = lines[i] ?? "";
    if (line.trim() === "") {
      i++;
      continue;
    }
    const fence = FENCE.exec(line);
    if (fence !== null) {
      const marker = fence[1] ?? "```";
      const body: string[] = [];
      i++;
      while (i < lines.length && !(lines[i] ?? "").trim().startsWith(marker)) body.push(lines[i++] ?? "");
      i++;
      blocks.push({ kind: "code", language: fence[2] ?? "", text: body.join("\n") });
      continue;
    }
    const heading = HEADING.exec(line);
    if (heading !== null) {
      blocks.push({ kind: "heading", level: heading[1]?.length ?? 1, text: heading[2] ?? "" });
      i++;
      continue;
    }
    if (RULE.test(line)) {
      blocks.push({ kind: "rule" });
      i++;
      continue;
    }
    if (QUOTE.test(line) && depth < MAX_DEPTH) {
      const body: string[] = [];
      while (i < lines.length && (lines[i] ?? "").trim() !== "" && (QUOTE.test(lines[i] ?? "") || body.length > 0)) {
        const current = lines[i] ?? "";
        if (!QUOTE.test(current) && startsBlock(lines, i)) break;
        body.push(current.replace(QUOTE, ""));
        i++;
      }
      blocks.push({ kind: "quote", blocks: parseMarkdown(body.join("\n"), depth + 1) });
      continue;
    }
    if (isTableStart(lines, i)) {
      const header = cells(line);
      const align = cells(lines[i + 1] ?? "").map(alignOf);
      const rows: string[][] = [];
      i += 2;
      while (i < lines.length && (lines[i] ?? "").includes("|") && (lines[i] ?? "").trim() !== "") rows.push(cells(lines[i++] ?? ""));
      blocks.push({ kind: "table", header, align, rows: rows.map((row) => header.map((_, index) => row[index] ?? "")) });
      continue;
    }
    const item = ITEM.exec(line);
    if (item !== null && depth < MAX_DEPTH) {
      i = parseList(lines, i, depth, blocks);
      continue;
    }
    const paragraph: string[] = [line.trim()];
    i++;
    while (i < lines.length && (lines[i] ?? "").trim() !== "" && !startsBlock(lines, i)) paragraph.push((lines[i++] ?? "").trim());
    blocks.push({ kind: "paragraph", text: paragraph.join("\n") });
  }
  return blocks;
}

/** Whether line `i` begins a block that ends a paragraph. */
function startsBlock(lines: readonly string[], i: number): boolean {
  const line = lines[i] ?? "";
  return FENCE.test(line) || HEADING.test(line) || RULE.test(line) || QUOTE.test(line) || ITEM.test(line) || isTableStart(lines, i);
}

function isTableStart(lines: readonly string[], i: number): boolean {
  const line = lines[i] ?? "";
  const next = lines[i + 1] ?? "";
  return line.includes("|") && next.includes("-") && TABLE_SEPARATOR.test(next);
}

function cells(line: string): string[] {
  let text = line.trim();
  if (text.startsWith("|")) text = text.slice(1);
  if (text.endsWith("|") && !text.endsWith("\\|")) text = text.slice(0, -1);
  return text.split(/(?<!\\)\|/).map((cell) => cell.trim().replace(/\\\|/g, "|"));
}

function alignOf(cell: string): Align {
  const left = cell.startsWith(":");
  const right = cell.endsWith(":");
  return left && right ? "center" : right ? "right" : left ? "left" : undefined;
}

/** A list from line `start`: its items at the first item's indentation, each with what is indented under it. */
function parseList(lines: readonly string[], start: number, depth: number, blocks: MarkdownBlock[]): number {
  const first = ITEM.exec(lines[start] ?? "")!;
  const indent = first[1]?.length ?? 0;
  const ordered = /\d/.test(first[2] ?? "");
  const items: MarkdownItem[] = [];
  let i = start;
  while (i < lines.length) {
    const match = ITEM.exec(lines[i] ?? "");
    if (match === null || (match[1]?.length ?? 0) !== indent || /\d/.test(match[2] ?? "") !== ordered) break;
    const contentIndent = indent + (match[2]?.length ?? 1) + Math.max(1, match[3]?.length ?? 1);
    const body: string[] = [match[4] ?? ""];
    i++;
    while (i < lines.length) {
      const line = lines[i] ?? "";
      if (line.trim() === "") {
        // A blank line stays in the item only when what follows is indented under it.
        const next = lines.slice(i + 1).find((candidate) => candidate.trim() !== "");
        if (next === undefined || leading(next) <= indent) break;
        body.push("");
        i++;
        continue;
      }
      const lead = leading(line);
      if (lead > indent) body.push(line.slice(Math.min(lead, contentIndent)));
      else if (!startsBlock(lines, i) && body.at(-1) !== "") body.push(line.trim());
      else break;
      i++;
    }
    let text = body.join("\n");
    let checked: boolean | undefined;
    const box = /^\[([ xX])\](?:\s+|$)/.exec(text);
    if (box !== null) {
      checked = box[1] !== " ";
      text = text.slice(box[0].length);
    }
    items.push({ checked, blocks: parseMarkdown(text, depth + 1) });
    // Blank lines between items of the same list.
    let next = i;
    while (next < lines.length && (lines[next] ?? "").trim() === "") next++;
    const again = ITEM.exec(lines[next] ?? "");
    if (next > i && again !== null && (again[1]?.length ?? 0) === indent) i = next;
  }
  blocks.push({ kind: "list", ordered, start: ordered ? Number.parseInt(first[2] ?? "1", 10) : 1, items });
  return i;
}

function leading(line: string): number {
  return line.length - line.trimStart().length;
}

// ------------------------------------------------------------------------------------------------ inline

/** Inline Markdown: code, bold, italic, links and escapes; line breaks inside a paragraph kept. */
export function renderInline(text: string, keyPrefix = "i"): ReactNode[] {
  const nodes: ReactNode[] = [];
  let plain = "";
  let i = 0;
  let key = 0;
  const flush = () => {
    if (plain !== "") nodes.push(plain);
    plain = "";
  };
  const push = (node: ReactNode) => {
    flush();
    nodes.push(node);
  };
  while (i < text.length) {
    const char = text[i] ?? "";
    const rest = text.slice(i);
    if (char === "\\" && i + 1 < text.length && /[\\`*_[\]()#+\-.!|>~]/.test(text[i + 1] ?? "")) {
      plain += text[i + 1];
      i += 2;
      continue;
    }
    if (char === "\n") {
      push(<br key={`${keyPrefix}${key++}`} />);
      i++;
      continue;
    }
    if (char === "`") {
      const ticks = /^`+/.exec(rest)?.[0] ?? "`";
      const end = text.indexOf(ticks, i + ticks.length);
      if (end > 0) {
        push(<code key={`${keyPrefix}${key++}`}>{text.slice(i + ticks.length, end).trim()}</code>);
        i = end + ticks.length;
        continue;
      }
    }
    if (char === "[") {
      const link = /^\[([^\]]*)\]\(([^)\s]+)(?:\s+"[^"]*")?\)/.exec(rest);
      if (link !== null) {
        push(
          <span key={`${keyPrefix}${key++}`} className="koe-md-link" title={link[2]}>
            {renderInline(link[1] ?? "", `${keyPrefix}${key}l`)}
          </span>,
        );
        i += link[0].length;
        continue;
      }
    }
    if ((char === "*" || char === "_") && text[i + 1] === char) {
      const marker = char + char;
      const end = text.indexOf(marker, i + 2);
      if (end > i + 2 && canOpen(text, i, char)) {
        push(<strong key={`${keyPrefix}${key++}`}>{renderInline(text.slice(i + 2, end), `${keyPrefix}${key}b`)}</strong>);
        i = end + 2;
        continue;
      }
    }
    if ((char === "*" || char === "_") && text[i + 1] !== char && canOpen(text, i, char)) {
      const end = closing(text, i + 1, char);
      if (end > i + 1) {
        push(<em key={`${keyPrefix}${key++}`}>{renderInline(text.slice(i + 1, end), `${keyPrefix}${key}e`)}</em>);
        i = end + 1;
        continue;
      }
    }
    plain += char;
    i++;
  }
  flush();
  return nodes;
}

/** An emphasis may open here: followed by text, and `_` not inside a word (`snake_case`). */
function canOpen(text: string, i: number, char: string): boolean {
  const after = text[i + (text[i + 1] === char ? 2 : 1)] ?? " ";
  if (/\s/.test(after)) return false;
  return char === "*" || !/[\p{L}\p{N}]/u.test(text[i - 1] ?? " ");
}

/** Where a single `char` emphasis opened before `from` closes; -1 when it does not. */
function closing(text: string, from: number, char: string): number {
  for (let j = from; j < text.length; j++) {
    if (text[j] === "\\") {
      j++;
      continue;
    }
    if (text[j] !== char || text[j + 1] === char || /\s/.test(text[j - 1] ?? " ")) continue;
    if (char === "_" && /[\p{L}\p{N}]/u.test(text[j + 1] ?? " ")) continue;
    return j;
  }
  return -1;
}

// ------------------------------------------------------------------------------------------------ render

function renderBlocks(blocks: readonly MarkdownBlock[], prefix: string): ReactNode[] {
  return blocks.map((block, index) => {
    const key = `${prefix}${index}`;
    switch (block.kind) {
      case "heading": {
        const Tag = `h${Math.min(6, block.level)}` as "h1";
        return <Tag key={key}>{renderInline(block.text, key)}</Tag>;
      }
      case "paragraph":
        return <p key={key}>{renderInline(block.text, key)}</p>;
      case "code":
        return (
          <pre key={key} data-language={block.language || undefined}>
            <code>{block.text}</code>
          </pre>
        );
      case "quote":
        return <blockquote key={key}>{renderBlocks(block.blocks, `${key}q`)}</blockquote>;
      case "rule":
        return <hr key={key} />;
      case "list": {
        const items = block.items.map((item, at) => (
          <li key={`${key}-${at}`} data-checked={item.checked === undefined ? undefined : item.checked}>
            {item.checked !== undefined && <Checkbox className="koe-md-check" checked={item.checked} readOnly disabled tabIndex={-1} aria-hidden="true" />}
            {renderItem(item, `${key}-${at}`)}
          </li>
        ));
        return block.ordered ? (
          <ol key={key} start={block.start === 1 ? undefined : block.start}>
            {items}
          </ol>
        ) : (
          <ul key={key}>{items}</ul>
        );
      }
      case "table":
        return (
          <div key={key} className="koe-md-table">
            <table>
              <thead>
                <tr>
                  {block.header.map((cell, at) => (
                    <th key={at} style={block.align[at] === undefined ? undefined : { textAlign: block.align[at] }}>
                      {renderInline(cell, `${key}h${at}`)}
                    </th>
                  ))}
                </tr>
              </thead>
              <tbody>
                {block.rows.map((row, at) => (
                  <tr key={at}>
                    {row.map((cell, column) => (
                      <td key={column} style={block.align[column] === undefined ? undefined : { textAlign: block.align[column] }}>
                        {renderInline(cell, `${key}r${at}c${column}`)}
                      </td>
                    ))}
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        );
    }
  });
}

/** A tight item (a single paragraph) without its paragraph margins. */
function renderItem(item: MarkdownItem, key: string): ReactNode {
  const [first, ...rest] = item.blocks;
  if (first?.kind !== "paragraph") return renderBlocks(item.blocks, key);
  return (
    <>
      <span>{renderInline(first.text, `${key}p`)}</span>
      {renderBlocks(rest, `${key}r`)}
    </>
  );
}

/** `text` rendered as Markdown; parsed again only when the text changes. */
export const Markdown = memo(function Markdown({ text, className }: { text: string; className?: string }) {
  return <div className={className === undefined ? "koe-md" : `koe-md ${className}`}>{renderBlocks(parseMarkdown(text), "b")}</div>;
});
