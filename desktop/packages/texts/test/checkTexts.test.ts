import { mkdirSync, mkdtempSync, rmSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { dirname, join } from "node:path";
import { afterEach, beforeEach, describe, expect, it } from "vitest";
import { checkTexts, findLiterals } from "../tools/check-texts.ts";

let root: string;

function write(path: string, content: string) {
  const file = join(root, path);
  mkdirSync(dirname(file), { recursive: true });
  writeFileSync(file, content);
}

function pkg(dir: string, name: string) {
  write(`${dir}/package.json`, JSON.stringify({ name }));
}

beforeEach(() => {
  root = mkdtempSync(join(tmpdir(), "koe-check-texts-"));
});
afterEach(() => rmSync(root, { recursive: true, force: true }));

describe("check-texts: visible literals", () => {
  it("finds JSX text, literal children and visible attributes, with file and line", () => {
    const source = [
      "export function A({ t }: { t: (k: string) => string }) {",
      "  return (",
      "    <div>",
      "      <span>Hola</span>",
      '      <button title="Cerrar" aria-label={"Close"} placeholder={`Type`} alt="Logo" />',
      '      {"Literal child"}',
      "    </div>",
      "  );",
      "}",
    ].join("\n");
    const problems = findLiterals("Comp.tsx", source);
    expect(problems).toEqual([
      'Comp.tsx:4: visible literal text: "Hola"',
      'Comp.tsx:5: visible literal title=: "Cerrar"',
      'Comp.tsx:5: visible literal aria-label=: "Close"',
      'Comp.tsx:5: visible literal placeholder=: "Type"',
      'Comp.tsx:5: visible literal alt=: "Logo"',
      'Comp.tsx:6: visible literal text: "Literal child"',
    ]);
  });

  it("accepts translated texts, symbols, class names and non-visible attributes", () => {
    const source = [
      "export function B({ t, n }: { t: (k: string) => string; n: number }) {",
      "  return (",
      '    <div className="sidebar" data-testid="row" role="button" title={t("settings")}>',
      "      {t('settings')} · {n} / — {' '} {`${n}`}",
      '      <img alt="" src="x.png" />',
      "    </div>",
      "  );",
      "}",
    ].join("\n");
    expect(findLiterals("B.tsx", source)).toEqual([]);
  });
});

describe("check-texts: packages", () => {
  it("passes a tree without problems", () => {
    pkg("packages/shell", "@koe/shell");
    write("packages/shell/src/A.tsx", 'export const A = ({ t }: { t: (k: string) => string }) => <b>{t("settings")}</b>;\n');
    expect(checkTexts(root)).toEqual([]);
  });

  it("fails naming the file and line of a literal in the interface code, but not in tests", () => {
    pkg("packages/shell", "@koe/shell");
    write("packages/shell/src/views/Row.tsx", "export const Row = () => (\n  <span>Hola</span>\n);\n");
    write("packages/shell/src/views/Row.test.tsx", "export const T = () => <span>Hola</span>;\n");
    write("packages/shell/test/X.test.tsx", "export const T = () => <span>Hola</span>;\n");
    expect(checkTexts(root)).toEqual(['packages/shell/src/views/Row.tsx:2: visible literal text: "Hola"']);
  });

  it("reads the app's code too, and no table of texts (they are the common catalog's)", () => {
    pkg("app", "@koe/app");
    write("app/src/Boot.tsx", "export const Boot = () => <p>Starting</p>;\n");
    write("app/texts/desktop.en.json", JSON.stringify({ settings: "Settings", only_en: "Only" }));
    expect(checkTexts(root)).toEqual(['app/src/Boot.tsx:1: visible literal text: "Starting"']);
  });
});
