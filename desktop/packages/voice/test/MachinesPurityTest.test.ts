/*
 * The desktop's own check that the state machines stay pure, with no Kotlin original: the
 * code of the voice and route machines and of what they use (time, history, state, PcmClip) has no visible text and
 * depends on nothing but itself — no audio service, no Tauri, no KoeWire client, no texts package, no Node. Read from the
 * AST, like scripts/check-texts.ts, which already checks the JSX side for every package (there is none here).
 */
import { parse } from "@babel/parser";
import { readdirSync, readFileSync, statSync } from "node:fs";
import { dirname, join, relative, resolve } from "node:path";
import { describe, expect, it } from "vitest";

const SRC = resolve(dirname(new URL(import.meta.url).pathname), "../src");

/** The folders of the machines and of what they use. */
const MACHINE_DIRS = ["fsm", "route", "time", "history", "state"];

/** Files outside those folders that the machines may import: plain values, no service. */
const ALLOWED_OUTSIDE = new Set(["audio/PcmClip.ts"]);

function sources(dir: string, out: string[] = []): string[] {
  for (const name of readdirSync(dir).sort()) {
    const path = join(dir, name);
    if (statSync(path).isDirectory()) sources(path, out);
    else out.push(path);
  }
  return out;
}

const files = MACHINE_DIRS.flatMap((dir) => sources(join(SRC, dir)));

interface Node {
  type: string;
  [key: string]: unknown;
}

function visit(node: unknown, f: (node: Node) => void): void {
  if (Array.isArray(node)) {
    for (const child of node) visit(child, f);
    return;
  }
  if (typeof node !== "object" || node === null || typeof (node as { type?: unknown }).type !== "string") return;
  f(node as Node);
  for (const [key, value] of Object.entries(node)) {
    if (key === "loc" || key === "extra" || key.endsWith("Comments")) continue;
    if (typeof value === "object" && value !== null) visit(value, f);
  }
}

interface Found {
  readonly imports: string[];
  readonly literals: string[];
}

function scan(file: string): Found {
  const ast = parse(readFileSync(file, "utf8"), { sourceType: "module", plugins: ["typescript"] });
  const imports: string[] = [];
  const literals: string[] = [];
  visit(ast.program, (node) => {
    if (
      (node.type === "ImportDeclaration" || node.type === "ExportNamedDeclaration" || node.type === "ExportAllDeclaration") &&
      node["source"]
    ) {
      imports.push(String((node["source"] as { value: unknown }).value));
    } else if (node.type === "ImportExpression" || (node.type === "CallExpression" && (node["callee"] as Node).type === "Import")) {
      imports.push("dynamic import");
    } else if (node.type === "StringLiteral") {
      literals.push(String(node["value"]));
    } else if (node.type === "TemplateElement") {
      literals.push(String((node["value"] as { cooked: unknown }).cooked));
    }
  });
  return { imports, literals };
}

/**
 * What a visible text would look like: a letter outside ASCII (an accent, «ñ», «¿»…) or a phrase of three words or
 * more. The machines' strings are identifiers, codes and debug shapes such as `startCapture(bt:true)`.
 */
function looksVisible(literal: string): boolean {
  return /[^\x00-\x7F]/.test(literal) || /\p{L}+\s+\p{L}+\s+\p{L}+/u.test(literal);
}

describe("the machines are pure", () => {
  it("their folders exist and hold TypeScript only, no JSX", () => {
    expect(files.length).toBeGreaterThan(10);
    expect(files.filter((file) => !file.endsWith(".ts")).map((file) => relative(SRC, file))).toEqual([]);
  });

  it("import nothing but each other and plain values: no audio, Tauri, KoeWire, texts nor Node", () => {
    const problems: string[] = [];
    for (const file of files) {
      for (const specifier of scan(file).imports) {
        const at = relative(SRC, file);
        if (!specifier.startsWith(".")) {
          problems.push(`${at}: ${specifier}`);
          continue;
        }
        const target = relative(SRC, resolve(dirname(file), `${specifier}.ts`));
        const inside = MACHINE_DIRS.some((dir) => target.startsWith(`${dir}/`)) || ALLOWED_OUTSIDE.has(target);
        if (!inside) problems.push(`${at}: ${specifier}`);
      }
    }
    expect(problems).toEqual([]);
  });

  it("have no visible text, only identifiers and codes", () => {
    const problems = files.flatMap((file) =>
      scan(file)
        .literals.filter(looksVisible)
        .map((literal) => `${relative(SRC, file)}: ${JSON.stringify(literal)}`),
    );
    expect(problems).toEqual([]);
  });

  it("the check sees what it looks for", () => {
    expect(looksVisible("Micrófono ocupado")).toBe(true);
    expect(looksVisible("the mic is busy")).toBe(true);
    expect(looksVisible("startCapture(bt:")).toBe(false);
    expect(looksVisible("can speak")).toBe(false);
  });
});
