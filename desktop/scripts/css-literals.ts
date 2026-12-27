/**
 * The guard against literal values in the window's stylesheets: every colour, type size, radius and shadow comes
 * from the design tokens (packages/shell/src/theme/tokens.css), so a feature stylesheet says `var(--koe-…)`, never
 * `#fff`, `rgb(…)`, `font-size: 12px`, `border-radius: 7px` or `box-shadow: 0 2px 4px …`; and every `var(--koe-…)`
 * it says names a token that exists.
 *
 *     node scripts/css-literals.ts      prints what the guard finds (exit code 1 if any)
 *
 * The test scripts/test/cssLiterals.test.ts runs the same check in `npm test`.
 *
 * What it reads: every `.css` under `packages/<name>/src/` and `app/src/`, except `packages/shell/src/theme/`
 * (the tokens and the base, where the literal values live). Comments are skipped, and only declaration values are
 * looked at, so a `#id` selector is not a colour.
 *
 * What it flags, wherever it is in a value (also as a `var()` fallback):
 *
 *   - a hex colour, `#rgb`, `#rgba`, `#rrggbb` or `#rrggbbaa` (outside `url(…)`);
 *   - an `rgb()`, `rgba()`, `hsl()` or `hsla()` colour;
 *   - a px size in `font-size`, or the size in the `font` shorthand (`font: 600 12px/1.4 …`);
 *   - a length (px, em, rem) in a `*radius` property, written `border-radius:7px`; a pill (999px or more), a
 *     percentage (`50%`) and `0` pass;
 *   - a length other than 0 in `box-shadow`, written `box-shadow:2px` (a shadow is a token, or `none`);
 *   - a `var(--koe-…)` whose name is not declared in the theme (`packages/shell/src/theme/*.css`), nor in the same
 *     stylesheet, nor set inline by the code (a `"--koe-…"` string in the `.ts`/`.tsx` sources, as a project's
 *     colour or a dynamic width), written `var(--koe-name)`.
 *
 * `color-mix(…, transparent)`, `currentColor` and named colours are not literals for it.
 */
import { existsSync, readFileSync, readdirSync } from "node:fs";
import { dirname, join, relative, sep } from "node:path";
import { fileURLToPath } from "node:url";

export const DESKTOP_ROOT = join(dirname(fileURLToPath(import.meta.url)), "..");
/** Where the literal values belong. */
const ALLOWED_DIR = "packages/shell/src/theme/";
/** A radius this long or longer is a pill, not a literal. */
const PILL_PX = 999;

export interface Literal {
  /** From desktop/, with `/`. */
  readonly file: string;
  readonly line: number;
  readonly literal: string;
}

/** The text with its comments blanked out (their line breaks kept, so the lines still count right). */
function withoutComments(css: string): string {
  return css.replace(/\/\*[\s\S]*?\*\//g, (comment) => comment.replace(/[^\n]/g, " "));
}

/** `url(…)` contents blanked out: a fragment `url(#a)` or a data URI is not a colour. */
function withoutUrls(value: string): string {
  return value.replace(/url\(\s*(?:"[^"]*"|'[^']*'|[^)]*)\)/gi, (url) => " ".repeat(url.length));
}

const HEX = /#(?:[0-9a-f]{8}|[0-9a-f]{6}|[0-9a-f]{3,4})(?![0-9a-z_-])/gi;
const COLOR_FUNCTION = /(?<![\w-])(rgba?|hsla?)\(([^()]*)\)/gi;
const PX = /(?<![\w./-])(\d*\.?\d+)px\b/gi;
const LENGTH = /(?<![\w.$-])(-?\d*\.?\d+)(px|r?em)\b/gi;
const TOKEN_USE = /var\(\s*(--koe-[\w-]+)/g;
const TOKEN_DECLARATION = /(--koe-[\w-]+)\s*:/g;

function normaliseFunction(name: string, args: string): string {
  const inside = args.trim().replace(/\s+/g, " ").replace(/\s*,\s*/g, ", ").replace(/\s*\/\s*/g, " / ");
  return `${name.toLowerCase()}(${inside})`;
}

/** Each declaration of the sheet: its property, its value and where the value starts. */
function declarations(css: string): { property: string; value: string; at: number }[] {
  const found: { property: string; value: string; at: number }[] = [];
  // A property, a colon, and a value that ends at `;` or `}`: a selector (`a:hover {`) or an at-rule's condition
  // (`(max-width: 600px) {`) ends at `{` and never matches.
  for (const match of css.matchAll(/([-\w]+)\s*:([^;{}]*)(?=[;}])/g)) {
    found.push({ property: match[1]!.toLowerCase(), value: match[2]!, at: match.index + match[0].length - match[2]!.length });
  }
  return found;
}

/**
 * The literals of one sheet; `file` is how they name it. With `known` (the token names declared elsewhere), a
 * `var(--koe-…)` that is neither in it nor declared in the sheet counts too.
 */
export function literalsOf(file: string, css: string, known?: ReadonlySet<string>): Literal[] {
  const text = withoutComments(css);
  const lineAt = (index: number) => text.slice(0, index).split("\n").length;
  const out: { index: number; literal: string }[] = [];
  const local = new Set([...text.matchAll(TOKEN_DECLARATION)].map((match) => match[1]!));
  for (const { property, value, at } of declarations(text)) {
    const scanned = withoutUrls(value);
    for (const match of scanned.matchAll(HEX)) out.push({ index: at + match.index, literal: match[0].toLowerCase() });
    for (const match of scanned.matchAll(COLOR_FUNCTION)) {
      out.push({ index: at + match.index, literal: normaliseFunction(match[1]!, match[2]!) });
    }
    if (property === "font-size" || property === "font") {
      for (const match of scanned.matchAll(PX)) {
        out.push({ index: at + match.index, literal: `font-size:${Number(match[1])}px` });
        if (property === "font") break; // the shorthand's size is its first length; a `/16px` line height is not
      }
    }
    if (property.endsWith("radius")) {
      for (const match of scanned.matchAll(LENGTH)) {
        const size = Number(match[1]);
        if (size === 0 || (match[2]!.toLowerCase() === "px" && size >= PILL_PX)) continue;
        out.push({ index: at + match.index, literal: `${property}:${size}${match[2]!.toLowerCase()}` });
      }
    }
    if (property === "box-shadow") {
      for (const match of scanned.matchAll(LENGTH)) {
        if (Number(match[1]) !== 0) out.push({ index: at + match.index, literal: `box-shadow:${Number(match[1])}${match[2]!.toLowerCase()}` });
      }
    }
    if (known !== undefined) {
      for (const match of value.matchAll(TOKEN_USE)) {
        if (!known.has(match[1]!) && !local.has(match[1]!)) out.push({ index: at + match.index, literal: `var(${match[1]})` });
      }
    }
  }
  return out.sort((a, b) => a.index - b.index).map(({ index, literal }) => ({ file, line: lineAt(index), literal }));
}

/** The folders of sources the guard reads, from `root`: `app/src` and every package's `src`. */
function sourceDirs(root: string): string[] {
  const sources = [join(root, "app", "src")];
  const packages = join(root, "packages");
  if (existsSync(packages)) {
    for (const entry of readdirSync(packages, { withFileTypes: true })) {
      if (entry.isDirectory()) sources.push(join(packages, entry.name, "src"));
    }
  }
  return sources.filter((dir) => existsSync(dir));
}

/** The files under the source folders whose name passes `keep`, from `root`, with `/`, sorted. */
function sourceFiles(root: string, keep: (file: string) => boolean): string[] {
  const files: string[] = [];
  for (const source of sourceDirs(root)) {
    for (const entry of readdirSync(source, { withFileTypes: true, recursive: true })) {
      if (!entry.isFile()) continue;
      const file = relative(root, join(entry.parentPath, entry.name)).split(sep).join("/");
      if (keep(file)) files.push(file);
    }
  }
  return files.sort();
}

/**
 * The files that declare the token names a stylesheet may use: the theme's sheets, and the code that sets a
 * `--koe-…` inline (`.ts`/`.tsx`, tests apart). From `root`, sorted.
 */
export function tokenSources(root = DESKTOP_ROOT): string[] {
  return sourceFiles(root, (file) => (file.startsWith(ALLOWED_DIR) && file.endsWith(".css")) || /(?<!\.d)\.tsx?$/.test(file));
}

/** The token names declared outside the feature sheets: in the theme, and set inline by the code. */
export function knownTokens(root = DESKTOP_ROOT): Set<string> {
  const known = new Set<string>();
  for (const file of tokenSources(root)) {
    const text = readFileSync(join(root, file), "utf8");
    if (file.endsWith(".css")) {
      for (const match of withoutComments(text).matchAll(TOKEN_DECLARATION)) known.add(match[1]!);
    } else {
      for (const match of text.matchAll(/["'`](--koe-[\w-]+)["'`]/g)) known.add(match[1]!);
    }
  }
  return known;
}

/** The stylesheets the guard reads, from desktop/, sorted. */
export function styleSheets(root = DESKTOP_ROOT): string[] {
  return sourceFiles(root, (file) => file.endsWith(".css") && !file.startsWith(ALLOWED_DIR));
}

/** Every literal of the tree's stylesheets, undefined tokens among them. */
export function treeLiterals(root = DESKTOP_ROOT): Literal[] {
  const known = knownTokens(root);
  return styleSheets(root).flatMap((file) => literalsOf(file, readFileSync(join(root, file), "utf8"), known));
}

export function checkLiterals(literals: readonly Literal[]): string[] {
  return literals.map(({ file, line, literal }) =>
    literal.startsWith("var(")
      ? `${file}:${line}: undefined token ${literal}: not in packages/shell/src/theme/, this sheet or the code`
      : `${file}:${line}: literal ${literal}: use a token of packages/shell/src/theme/tokens.css`,
  );
}

function main(): number {
  const problems = checkLiterals(treeLiterals());
  for (const problem of problems) console.error(problem);
  if (problems.length === 0) console.log("css-literals: ok");
  return problems.length === 0 ? 0 : 1;
}

if (process.argv[1] && fileURLToPath(import.meta.url) === process.argv[1]) process.exit(main());
