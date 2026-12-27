/**
 * Checks the texts of the desktop app and fails (exit code 1) naming every problem: a visible literal in the interface
 * code, JSX text with letters, a {"…"} child, or a title, aria-label, placeholder or alt attribute written as a literal
 * (read from the TypeScript AST, not with grep).
 *
 *     node scripts/check-texts.ts [--root DIR]
 *
 * The packages are app/ and packages/*, and their code src/**\/*.{ts,tsx} (tests, *.test.* and *.spec.*, are not
 * interface code). The texts themselves are the common catalog's (../assets/texts): that every key has its text in
 * every language and is written once is its check (`texts check`), and that the code uses keys that reach the desktop,
 * with their arguments, is the types' (src/generated/keys.ts).
 */
import { parse } from "@babel/parser";
import { existsSync, readdirSync, readFileSync, statSync } from "node:fs";
import { basename, dirname, join, relative, resolve } from "node:path";
import { fileURLToPath } from "node:url";

/** desktop/, from this file (packages/texts/tools). */
export const DESKTOP_ROOT = resolve(dirname(fileURLToPath(import.meta.url)), "..", "..", "..");

/** Attributes whose value the user sees or hears. */
export const VISIBLE_ATTRIBUTES: ReadonlySet<string> = new Set(["title", "aria-label", "placeholder", "alt"]);
const LETTER = /\p{L}/u;

interface PackageInfo {
  name: string;
  dir: string;
}

export function listPackages(root: string): PackageInfo[] {
  const dirs = [join(root, "app")];
  const packages = join(root, "packages");
  if (existsSync(packages)) for (const name of readdirSync(packages).sort()) dirs.push(join(packages, name));
  return dirs
    .filter((dir) => existsSync(join(dir, "package.json")))
    .map((dir) => {
      const manifest = JSON.parse(readFileSync(join(dir, "package.json"), "utf8")) as { name?: string };
      return { name: manifest.name ?? relative(root, dir), dir };
    });
}

function walk(dir: string, out: string[] = []): string[] {
  if (!existsSync(dir)) return out;
  for (const name of readdirSync(dir).sort()) {
    const path = join(dir, name);
    if (statSync(path).isDirectory()) {
      if (name !== "node_modules" && name !== "__tests__") walk(path, out);
    } else if (/\.tsx?$/.test(name) && !/\.(test|spec)\.tsx?$/.test(name) && !name.endsWith(".d.ts")) {
      out.push(path);
    }
  }
  return out;
}

interface Located {
  type: string;
  loc?: { start: { line: number } } | null;
  [key: string]: unknown;
}

function isNode(value: unknown): value is Located {
  return typeof value === "object" && value !== null && typeof (value as { type?: unknown }).type === "string";
}

function visit(node: unknown, f: (node: Located) => void): void {
  if (Array.isArray(node)) {
    for (const child of node) visit(child, f);
    return;
  }
  if (!isNode(node)) return;
  f(node);
  for (const [key, value] of Object.entries(node)) {
    if (key === "loc" || key === "start" || key === "end" || key === "extra" || key.endsWith("Comments")) continue;
    if (typeof value === "object" && value !== null) visit(value, f);
  }
}

/** The literal text of a JSX attribute value or child expression, if it is one. */
function literalText(node: unknown): string | null {
  if (!isNode(node)) return null;
  if (node.type === "StringLiteral") return String(node["value"]);
  if (node.type === "TemplateLiteral") {
    const expressions = node["expressions"] as unknown[];
    const quasis = node["quasis"] as { value: { cooked?: string; raw: string } }[];
    return expressions.length === 0 ? quasis.map((q) => q.value.cooked ?? q.value.raw).join("") : null;
  }
  if (node.type === "JSXExpressionContainer") return literalText(node["expression"]);
  return null;
}

/** The visible literals of one source file, as "file:line: …" problems. */
export function findLiterals(file: string, source: string, displayPath: string = file): string[] {
  const plugins: ("jsx" | "typescript")[] = file.endsWith(".tsx") ? ["jsx", "typescript"] : ["typescript"];
  const ast = parse(source, { sourceType: "module", plugins });
  const found: { line: number; problem: string }[] = [];
  const report = (node: Located, what: string, text: string) => {
    const line = node.loc?.start.line ?? 0;
    found.push({ line, problem: `${displayPath}:${line}: visible literal ${what}: "${text.trim().replace(/\s+/g, " ")}"` });
  };
  visit(ast.program, (node) => {
    if (node.type === "JSXText") {
      const text = String(node["value"]);
      if (LETTER.test(text)) report(node, "text", text);
    } else if (node.type === "JSXElement" || node.type === "JSXFragment") {
      for (const child of node["children"] as unknown[]) {
        if (isNode(child) && child.type === "JSXExpressionContainer") {
          const text = literalText(child);
          if (text !== null && LETTER.test(text)) report(child, "text", text);
        }
      }
    } else if (node.type === "JSXAttribute") {
      const name = node["name"] as { type: string; name: unknown };
      const attr = name.type === "JSXIdentifier" ? String(name.name) : "";
      if (!VISIBLE_ATTRIBUTES.has(attr)) return;
      const text = literalText(node["value"]);
      if (text !== null && LETTER.test(text)) report(node, `${attr}=`, text);
    }
  });
  // In line order (a stable sort keeps the order of the attributes within a line).
  return found.sort((a, b) => a.line - b.line).map((f) => f.problem);
}

/** Every problem of the texts under root (an empty list when all is right). */
export function checkTexts(root: string = DESKTOP_ROOT): string[] {
  const problems: string[] = [];
  for (const pkg of listPackages(root)) {
    for (const file of walk(join(pkg.dir, "src"))) {
      try {
        problems.push(...findLiterals(file, readFileSync(file, "utf8"), relative(root, file)));
      } catch (e) {
        problems.push(`${relative(root, file)}: cannot be parsed: ${e instanceof Error ? e.message : String(e)}`);
      }
    }
  }
  return problems;
}

export function main(argv: readonly string[]): number {
  const index = argv.indexOf("--root");
  const root = index >= 0 ? (argv[index + 1] ?? DESKTOP_ROOT) : DESKTOP_ROOT;
  const problems = checkTexts(root);
  if (problems.length === 0) {
    console.log(`check-texts: ok (${basename(root)})`);
    return 0;
  }
  for (const problem of problems) console.error(problem);
  console.error(`check-texts: ${problems.length} problem(s)`);
  return 1;
}
