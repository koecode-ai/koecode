/*
 * The agent's markdown, painted as React elements (never as HTML: the text comes from an agent, so nothing in it
 * can inject markup or scripts). What the iPhone's and Android's renderers show in a chat: paragraphs, headings
 * at chat size, lists, quotes, code blocks, tables, rules, and inline code, bold, italics, strikethrough and
 * links (http, https and mailto only). A click on a link goes to `openLink` (the system's browser through the core):
 * the window never follows it.
 *
 * A single line break is kept, not joined into the paragraph as plain markdown would: the agent writes one item
 * per line without a blank line between them, as a terminal shows it (Android's `eolAsNewLine`).
 */
import { Checkbox } from "@koe/shell";
import { Fragment, useId, type MouseEvent, type ReactNode } from "react";

interface ListItem {
  readonly blocks: readonly MarkdownBlock[];
  readonly task?: { readonly checked: boolean; readonly lines: readonly string[] };
}

/** A block of the text. */
export type MarkdownBlock =
  | { readonly kind: "paragraph"; readonly lines: readonly string[] }
  | { readonly kind: "heading"; readonly level: number; readonly text: string }
  | { readonly kind: "code"; readonly language: string; readonly text: string }
  | { readonly kind: "quote"; readonly blocks: readonly MarkdownBlock[] }
  | { readonly kind: "list"; readonly ordered: boolean; readonly start: number; readonly items: readonly ListItem[] }
  | { readonly kind: "table"; readonly alignments: readonly ("left" | "center" | "right")[]; readonly header: readonly string[]; readonly rows: readonly (readonly string[])[] }
  | { readonly kind: "rule" };

const FENCE = /^ {0,3}(`{3,}|~{3,})\s*([^`\s]*)/;
const HEADING = /^ {0,3}(#{1,6})\s+(.*?)\s*#*\s*$/;
const RULE = /^ {0,3}([-*_])(\s*\1){2,}\s*$/;
const QUOTE = /^ {0,3}>\s?(.*)$/;
const BULLET = /^( {0,3})([-*+])\s+(.*)$/;
const ORDERED = /^( {0,3})(\d{1,9})[.)]\s+(.*)$/;
const TASK = /^\[([ xX])\](?:[ \t]+|$)/;
const TABLE_SEPARATOR = /^\s*\|?\s*:?-{1,}:?\s*(\|\s*:?-{1,}:?\s*)*\|?\s*$/;

function isBlank(line: string): boolean {
  return line.trim() === "";
}

function tableCells(line: string): string[] {
  let text = line.trim();
  if (text.startsWith("|")) text = text.slice(1);
  if (text.endsWith("|") && !text.endsWith("\\|")) text = text.slice(0, -1);
  return text.split(/(?<!\\)\|/).map((cell) => cell.trim().replace(/\\\|/g, "|"));
}

/** Whether `line` starts a block other than a paragraph (it ends the paragraph before it). */
function startsBlock(line: string, next: string | undefined): boolean {
  return (
    FENCE.test(line) ||
    HEADING.test(line) ||
    RULE.test(line) ||
    QUOTE.test(line) ||
    BULLET.test(line) ||
    ORDERED.test(line) ||
    (line.includes("|") && next !== undefined && TABLE_SEPARATOR.test(next) && next.includes("-"))
  );
}

/** The blocks of `text`. */
export function parseMarkdown(text: string): MarkdownBlock[] {
  return parseLines(text.replace(/\r\n?/g, "\n").split("\n"));
}

function parseLines(lines: readonly string[]): MarkdownBlock[] {
  const blocks: MarkdownBlock[] = [];
  let i = 0;
  while (i < lines.length) {
    const line = lines[i] as string;
    if (isBlank(line)) {
      i++;
      continue;
    }
    const fence = FENCE.exec(line);
    if (fence !== null) {
      const marker = fence[1] as string;
      const body: string[] = [];
      i++;
      while (i < lines.length && !(lines[i] as string).trim().startsWith(marker)) body.push(lines[i++] as string);
      i++; // The closing fence, or the end of the text.
      blocks.push({ kind: "code", language: fence[2] ?? "", text: body.join("\n") });
      continue;
    }
    const heading = HEADING.exec(line);
    if (heading !== null) {
      blocks.push({ kind: "heading", level: (heading[1] as string).length, text: heading[2] ?? "" });
      i++;
      continue;
    }
    if (RULE.test(line)) {
      blocks.push({ kind: "rule" });
      i++;
      continue;
    }
    if (QUOTE.test(line)) {
      const body: string[] = [];
      while (i < lines.length && QUOTE.test(lines[i] as string)) body.push((QUOTE.exec(lines[i++] as string) as RegExpExecArray)[1] ?? "");
      blocks.push({ kind: "quote", blocks: parseLines(body) });
      continue;
    }
    const next = lines[i + 1];
    if (line.includes("|") && next !== undefined && next.includes("-") && TABLE_SEPARATOR.test(next)) {
      const header = tableCells(line);
      const rows: string[][] = [];
      i += 2;
      while (i < lines.length && !isBlank(lines[i] as string) && (lines[i] as string).includes("|")) rows.push(tableCells(lines[i++] as string));
      const alignments = tableCells(next).map((cell): "left" | "center" | "right" =>
        !cell.endsWith(":") ? "left" : cell.startsWith(":") ? "center" : "right",
      );
      blocks.push({ kind: "table", header, rows, alignments });
      continue;
    }
    const bullet = BULLET.exec(line);
    const ordered = bullet === null ? ORDERED.exec(line) : null;
    if (bullet !== null || ordered !== null) {
      const isOrdered = ordered !== null;
      const marker = isOrdered ? ORDERED : BULLET;
      const items: ListItem[] = [];
      while (i < lines.length) {
        const match = marker.exec(lines[i] as string);
        if (!match) break;
        i++;
        const first = match[3] ?? "";
        // Continuations start under the text, including the marker's indent, digits and padding.
        // Test that column before matching a sibling, then let parseLines handle the next level.
        const markerEnd = (match[1]?.length ?? 0) + (match[2]?.length ?? 0) + (isOrdered ? 1 : 0);
        const textStart = match[0].length - first.length;
        // Beyond four spaces, only the first one belongs to the marker.
        const column = textStart - markerEnd > 4 ? markerEnd + 1 : textStart;
        const indent = " ".repeat(column);
        const body = [match[0].slice(column)];
        while (i < lines.length) {
          const line = lines[i] as string;
          if (isBlank(line)) {
            const next = lines[i + 1];
            if (next === undefined || !next.startsWith(indent)) break;
            body.push("");
          } else if (line.startsWith(indent)) {
            body.push(line.slice(indent.length));
          } else if (startsBlock(line, lines[i + 1])) {
            break;
          } else {
            body.push(line); // Lazy continuation of the paragraph.
          }
          i++;
        }
        const blocks = parseLines(body);
        const head = blocks[0];
        const task = TASK.exec(body[0] as string);
        if (task && head?.kind === "paragraph") {
          const lines = [first.slice(task[0].length), ...head.lines.slice(1)];
          items.push({ blocks: blocks.slice(1), task: { checked: task[1] !== " ", lines } });
        } else {
          items.push({ blocks });
        }
        if (i < lines.length && isBlank(lines[i] as string) && marker.test(lines[i + 1] ?? "")) i++;
      }
      const start = isOrdered ? Number(ordered[2]) : 1;
      blocks.push({ kind: "list", ordered: isOrdered, start, items });
      continue;
    }
    const paragraph: string[] = [];
    while (i < lines.length && !isBlank(lines[i] as string) && (paragraph.length === 0 || !startsBlock(lines[i] as string, lines[i + 1]))) {
      paragraph.push((lines[i] as string).trim());
      i++;
    }
    blocks.push({ kind: "paragraph", lines: paragraph });
  }
  return blocks;
}

// --- Inline ------------------------------------------------------------------------------------------

/** The link targets the chat opens; anything else is shown as text. */
export function safeHref(url: string): string | null {
  const trimmed = url.trim();
  return /^(https?:\/\/|mailto:)/i.test(trimmed) ? trimmed : null;
}

const CODE_SPAN = "(`+)([\\s\\S]*?[^`])\\1(?!`)";
const PROMPT_CODE = new RegExp(CODE_SPAN, "u");
const INLINE = new RegExp(
  [
    CODE_SPAN, // 1, 2: code span
    "\\[([^\\]]*)\\]\\(\\s*<?([^\\s)>]*)>?(?:\\s+\"[^\"]*\")?\\s*\\)", // 3, 4: link
    "<((?:https?:\\/\\/|mailto:)[^\\s>]+)>", // 5: autolink
    "(\\*\\*|__)(?=\\S)([\\s\\S]*?\\S)\\6", // 6, 7: bold
    "~~(?=\\S)([\\s\\S]*?\\S)~~", // 8: strikethrough
    "\\*(?=[^\\s*])([\\s\\S]*?[^\\s*])\\*", // 9: italics with *
    "(?<![\\p{L}\\p{N}_])_(?=\\S)([\\s\\S]*?\\S)_(?![\\p{L}\\p{N}_])", // 10: italics with _
    "(https?:\\/\\/[^\\s<>()\\[\\]]*[^\\s<>()\\[\\].,;:!?'\"])", // 11: a bare URL
  ].join("|"),
  "u",
);

/** Prompts keep all other markup literal. */
export function renderPrompt(text: string): ReactNode[] {
  return renderInline(text, "prompt", true);
}

/** The inline elements of `text`; `key` prefixes their React keys. */
export function renderInline(text: string, key = "i", codeOnly = false): ReactNode[] {
  const out: ReactNode[] = [];
  let rest = text;
  let n = 0;
  while (rest.length > 0) {
    const match = (codeOnly ? PROMPT_CODE : INLINE).exec(rest);
    if (match === null) {
      out.push(rest);
      break;
    }
    if (match.index > 0) out.push(rest.slice(0, match.index));
    const k = `${key}.${n++}`;
    if (match[1] !== undefined) {
      out.push(<code key={k}>{(match[2] ?? "").replace(/^ (.*) $/s, "$1")}</code>);
    } else if (match[3] !== undefined) {
      const href = safeHref(match[4] ?? "");
      const label = renderInline(match[3], k);
      out.push(
        href === null ? (
          <Fragment key={k}>{label}</Fragment>
        ) : (
          <a key={k} href={href} target="_blank" rel="noopener noreferrer">
            {label}
          </a>
        ),
      );
    } else if (match[5] !== undefined || match[11] !== undefined) {
      const url = (match[5] ?? match[11]) as string;
      out.push(
        <a key={k} href={url} target="_blank" rel="noopener noreferrer">
          {url}
        </a>,
      );
    } else if (match[7] !== undefined) {
      out.push(<strong key={k}>{renderInline(match[7], k)}</strong>);
    } else if (match[8] !== undefined) {
      out.push(<del key={k}>{renderInline(match[8], k)}</del>);
    } else if (match[9] !== undefined || match[10] !== undefined) {
      out.push(<em key={k}>{renderInline((match[9] ?? match[10]) as string, k)}</em>);
    }
    rest = rest.slice(match.index + match[0].length);
  }
  return out;
}

// --- Blocks ------------------------------------------------------------------------------------------

function Lines({ lines, prefix }: { lines: readonly string[]; prefix: string }) {
  return (
    <>
      {lines.map((line, index) => (
        <Fragment key={index}>
          {index > 0 && <br />}
          {renderInline(line, `${prefix}.${index}`)}
        </Fragment>
      ))}
    </>
  );
}

function ListEntry({ item, id }: { item: ListItem; id: string }) {
  const label = useId();
  if (!item.task) return <li><Blocks blocks={item.blocks} prefix={id} tight /></li>;
  return (
    <li className="koe-md-task">
      <Checkbox checked={item.task.checked} readOnly aria-readonly="true" aria-labelledby={label} />
      <div>
        <span id={label}><Lines lines={item.task.lines} prefix={id} /></span>
        <Blocks blocks={item.blocks} prefix={id} />
      </div>
    </li>
  );
}

function Block({ block, id }: { block: MarkdownBlock; id: string }): ReactNode {
  switch (block.kind) {
    case "paragraph":
      return (
        <p>
          <Lines lines={block.lines} prefix={id} />
        </p>
      );
    case "heading": {
      // Chat-sized: h1 and h2 a bit larger than the text, the rest as strong text.
      const Tag = (["h3", "h4", "h5", "h6", "h6", "h6"] as const)[block.level - 1] ?? "h6";
      return <Tag data-level={block.level}>{renderInline(block.text, id)}</Tag>;
    }
    case "code":
      return (
        <pre data-language={block.language === "" ? undefined : block.language}>
          <code>{block.text}</code>
        </pre>
      );
    case "quote":
      return (
        <blockquote>
          <Blocks blocks={block.blocks} prefix={id} />
        </blockquote>
      );
    case "list": {
      const items = block.items.map((item, index) => (
        <ListEntry key={index} item={item} id={`${id}.${index}`} />
      ));
      return block.ordered ? <ol start={block.start === 1 ? undefined : block.start}>{items}</ol> : <ul>{items}</ul>;
    }
    case "table":
      return (
        <div className="koe-md-table">
          <table>
            <thead>
              <tr>
                {block.header.map((cell, index) => (
                  <th key={index} style={{ textAlign: block.alignments[index] }}>{renderInline(cell, `${id}.h${index}`)}</th>
                ))}
              </tr>
            </thead>
            <tbody>
              {block.rows.map((row, r) => (
                <tr key={r}>
                  {block.header.map((_, c) => (
                    <td key={c} style={{ textAlign: block.alignments[c] }}>{renderInline(row[c] ?? "", `${id}.${r}.${c}`)}</td>
                  ))}
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      );
    case "rule":
      return <hr />;
  }
}

/** `blocks`; with `tight` (a list item) a lone paragraph is its lines without a `<p>` around them. */
function Blocks({ blocks, prefix, tight = false }: { blocks: readonly MarkdownBlock[]; prefix: string; tight?: boolean }) {
  const only = blocks[0];
  if (tight && blocks.length === 1 && only?.kind === "paragraph") return <Lines lines={only.lines} prefix={prefix} />;
  return (
    <>
      {blocks.map((block, index) => (
        <Block key={index} block={block} id={`${prefix}.${index}`} />
      ))}
    </>
  );
}

/** What a click on a link of the chat opens: `http` and `https` (a `mailto:` is only shown). */
export function openableHref(href: string | null): string | null {
  return href !== null && /^https?:\/\//i.test(href) ? href : null;
}

/**
 * The agent's `text` with its markdown painted. A click on one of its links never moves the window: an `http`/`https`
 * one goes to `openLink`.
 */
export function Markdown({ text, openLink, inline = false }: { text: string; inline?: boolean; openLink?: (url: string) => void }) {
  const onClick = (event: MouseEvent<HTMLDivElement>) => {
    const link = (event.target as Element | null)?.closest?.("a");
    if (link === null || link === undefined) return;
    event.preventDefault();
    const url = openableHref(link.getAttribute("href"));
    if (url !== null) openLink?.(url);
  };
  return (
    <div className="koe-markdown" onClick={onClick}>
      {inline ? renderInline(text) : <Blocks blocks={parseMarkdown(text)} prefix="m" />}
    </div>
  );
}
